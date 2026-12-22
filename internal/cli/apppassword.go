package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/felixfaassen/fluyo/internal/client"
	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

// appPasswordVerbs are the verbs of `fluyo app-password`. Each signs in for itself (securityClient).
var appPasswordVerbs = []mailVerb{
	{name: "list", summary: "your app passwords: the device each is for and when it was made, never the password", nargs: 0,
		example: "fluyo app-password list", ops: []string{"list-app-passwords"}, run: (*app).appPasswordList},
	{name: "new", args: "<device>", summary: "make an app password for one device, shown this once: the system's own WebDAV mount, Office over WebDAV, DAVx5 or a mail app signs in with your user name and it",
		nargs: 1, example: `fluyo app-password new "Office on the laptop"`, ops: []string{"create-app-password"}, run: (*app).appPasswordNew},
	{name: "remove", args: "<id>", summary: "revoke an app password by the id `fluyo app-password list` shows: the device is refused from then on",
		nargs: 1, example: "fluyo app-password remove ap1", ops: []string{"delete-app-password"}, run: (*app).appPasswordRemove},
}

// appPassword runs one verb. Ctrl-C (or SIGTERM) cancels its context, so the request in flight
// ends and the deferred revocation of the one-off sign-in still runs.
func (a *app) appPassword(ctx context.Context, args []string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	return a.verbs(ctx, "app-password", appPasswordVerbs, args)
}

// securityClient signs in once more with the device flow, as a client of its own that asks for
// Stalwart's security scope, which app passwords need, under the client name "fluyo app passwords"
// so the consent page says what is approved. The token of `fluyo login`, which agents and the MCP
// server use too, never holds that scope; this one is used for one command and then revoked, never
// stored. done revokes it. The code prompt goes to stderr, so --json output stays one document.
func (a *app) securityClient(ctx context.Context, c *mailCmd) (cl *client.Client, done func(), err error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	api := *c.api
	if api == "" {
		api = cfg.API
	}
	if !strings.HasPrefix(api, "https://") && !strings.HasPrefix(api, "http://") {
		return nil, nil, fmt.Errorf("no Fluyo API set: pass --api <url>")
	}
	s := cfg.Server
	if s == "" {
		return nil, nil, errLogin
	}
	p, err := oidc.Discover(ctx, a.http, s)
	if err != nil {
		return nil, nil, err
	}
	oc := a.oidc(p, cfg.SecurityClients[s])
	oc.Scope, oc.Name = oidc.WebScopes, "fluyo app passwords"
	register := func() error {
		if oc.ClientID, err = oc.Register(ctx); err != nil {
			return err
		}
		if cfg.SecurityClients == nil {
			cfg.SecurityClients = map[string]string{}
		}
		cfg.SecurityClients[s] = oc.ClientID
		return config.Save(cfg)
	}
	if oc.ClientID == "" {
		if err := register(); err != nil {
			return nil, nil, err
		}
	}
	_, _ = fmt.Fprintln(a.errOut, "App passwords need a sign-in that may manage your credentials; Fluyo uses it for this command only.")
	tok, err := a.deviceFlow(ctx, a.errOut, oc)
	if staleScope(err) {
		if err := register(); err != nil {
			return nil, nil, err
		}
		tok, err = a.deviceFlow(ctx, a.errOut, oc)
	}
	if err != nil {
		return nil, nil, err
	}
	done = func() {
		if err := oc.Revoke(context.WithoutCancel(ctx), tok); err != nil {
			_, _ = fmt.Fprintln(a.errOut, "fluyo: the sign-in for app passwords was not revoked; it ends when it expires:", err)
		}
	}
	return client.New(a.http, api, tok.AccessToken, "cli"), done, nil
}

func (a *app) appPasswordList(ctx context.Context, c *mailCmd) error {
	cl, done, err := a.securityClient(ctx, c)
	if err != nil {
		return err
	}
	defer done()
	ps, raw, err := cl.AppPasswords(ctx)
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	if len(ps) == 0 {
		_, err := fmt.Fprintln(a.out, "No app passwords")
		return err
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, p := range ps {
		until := "no end"
		if p.Expires != nil {
			until = "until " + p.Expires.Local().Format("2006-01-02")
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\tmade %s\t%s\n", p.ID, p.Device, p.Created.Local().Format("2006-01-02 15:04"), until)
	}
	return tw.Flush()
}

func (a *app) appPasswordNew(ctx context.Context, c *mailCmd) error {
	cl, done, err := a.securityClient(ctx, c)
	if err != nil {
		return err
	}
	defer done()
	p, raw, err := cl.CreateAppPassword(ctx, c.args[0])
	if err != nil || *c.json {
		return a.printJSON(raw, err)
	}
	_, err = fmt.Fprintf(a.out, "App password for %s (id %s); it is shown this once:\n\n  User name: %s\n  Password:  %s\n\n"+
		"Sign in with these in the program on that device. Revoke it with fluyo app-password remove %s.\n",
		p.Device, p.ID, p.User, p.Secret, p.ID)
	return err
}

func (a *app) appPasswordRemove(ctx context.Context, c *mailCmd) error {
	cl, done, err := a.securityClient(ctx, c)
	if err != nil {
		return err
	}
	defer done()
	return a.printDone(c, "Revoked app password "+c.args[0], cl.DeleteAppPassword(ctx, c.args[0]))
}
