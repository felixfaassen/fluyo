package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/client"
	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
	apiserver "github.com/felixfaassen/fluyo/internal/server"
)

// serveConfig opens the audit log and the grants in data, the config directory when empty.
func (a *app) serveConfig(server, data string, org calendar.Org) (apiserver.Config, error) {
	if data == "" {
		p, err := config.Path()
		if err != nil {
			return apiserver.Config{}, err
		}
		data = filepath.Dir(p)
	}
	log, err := audit.Open(filepath.Join(data, "audit.jsonl"))
	if err != nil {
		return apiserver.Config{}, err
	}
	grants, err := audit.OpenGrants(filepath.Join(data, "grants.json"))
	if err != nil {
		return apiserver.Config{}, err
	}
	settings, err := audit.OpenSettings(filepath.Join(data, "settings.json"))
	if err != nil {
		return apiserver.Config{}, err
	}
	who := apiserver.Introspect(a.http, server, a.now)
	stories := &mail.StoryStore{Dir: filepath.Join(data, "stories")} // each newsletter's stories, split once
	sched, err := apiserver.OpenScheduler(filepath.Join(data, "scheduler.json"), func(key string) apiserver.Returner {
		return mail.New(&jmap.Client{HTTP: a.http, Server: server, Token: key}).WithStories(stories)
	}, log, a.now)
	if err != nil {
		return apiserver.Config{}, err
	}
	bookings, err := apiserver.OpenBookings(filepath.Join(data, "bookings.json"), a.now)
	if err != nil {
		return apiserver.Config{}, err
	}
	return apiserver.Config{
		Scheduler: sched,
		Bookings:  bookings,
		Settings:  settings,
		Web: &apiserver.Web{
			HTTP: a.http, Server: server, ClientFile: filepath.Join(data, "web-client.json"), Who: who, Now: a.now,
		},
		Open: func(tok string) apiserver.Mailer {
			return mail.New(&jmap.Client{HTTP: a.http, Server: server, Token: tok}).WithStories(stories)
		},
		Calendar: func(tok string) apiserver.Calendar {
			return calendar.New(&jmap.Client{HTTP: a.http, Server: server, Token: tok}).Hiding(org)
		},
		Org: org, Who: who, Log: log, Grants: grants,
	}, nil
}

// apiFlag adds --api to fs.
func apiFlag(fs *flag.FlagSet) *string {
	return fs.String("api", "", "Fluyo API base URL, e.g. http://127.0.0.1:31880 (default: config key api)")
}

// loginErr turns the API's token rejection into the login hint.
func loginErr(err error) error {
	if errors.Is(err, client.ErrUnauthorized) {
		return errLogin
	}
	return err
}

func (a *app) writeJSON(v any) error {
	enc := json.NewEncoder(a.out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (a *app) audit(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	base := apiFlag(fs)
	since := fs.String("since", "", "only entries at or after this time (RFC 3339)")
	until := fs.String("until", "", "only entries before this time (RFC 3339)")
	agent := fs.String("agent", "", "only entries of this agent")
	op := fs.String("operation", "", "only entries of this operation id")
	limit := fs.Int("limit", 50, "number of entries")
	asJSON := fs.Bool("json", false, "print a JSON array")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	q := url.Values{"limit": {fmt.Sprint(*limit)}}
	for k, v := range map[string]string{"since": *since, "until": *until, "agent": *agent, "operation": *op} {
		if v != "" {
			q.Set(k, v)
		}
	}
	cl, err := a.apiClient(ctx, *base)
	if err != nil {
		return err
	}
	items, _, err := cl.Audit(ctx, q)
	if err != nil {
		return loginErr(err)
	}
	if *asJSON {
		return a.writeJSON(items)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "TIME\tACTOR\tAGENT\tFOR\tCLIENT\tOPERATION\tSTATUS\tTARGETS\tINSTRUCTION")
	for _, e := range items {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n", e.Time.Local().Format("2006-01-02 15:04:05"),
			e.Actor, dash(e.Agent), dash(e.OnBehalfOf), e.Client, e.Operation, e.Status, dash(strings.Join(e.Targets, ",")), dash(e.Instruction))
	}
	return tw.Flush()
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

const agentUsage = `Usage:
  fluyo agent grant <name> --allow <op,...> --client <oidc client id>
  fluyo agent list [--json]
  fluyo agent revoke <name>
`

func (a *app) agent(ctx context.Context, args []string) error {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		_, _ = fmt.Fprint(a.out, agentUsage)
		return errHelp
	}
	if len(args) == 0 || (args[0] != "list" && len(args) < 2) {
		_, _ = fmt.Fprint(a.errOut, agentUsage)
		return errUsage
	}
	fs := flag.NewFlagSet("agent "+args[0], flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	base := apiFlag(fs)
	rest := args[1:]
	name := ""
	if args[0] != "list" && args[1] != "-h" && args[1] != "--help" {
		name, rest = args[1], args[2:]
	}
	var cl *client.Client
	connect := func() (err error) {
		cl, err = a.apiClient(ctx, *base)
		return err
	}
	switch args[0] {
	case "grant":
		allow := fs.String("allow", "", "comma-separated operation ids the agent may call")
		clientID := fs.String("client", "", "OIDC client id the agent signs in with")
		if err := parseFlags(fs, rest); err != nil {
			return err
		}
		if *clientID == "" {
			_, _ = fmt.Fprint(a.errOut, "fluyo agent grant: --client is required\n"+agentUsage)
			return errUsage
		}
		if cfg, err := config.Load(); err == nil && cfg.Clients[cfg.Server] == *clientID {
			_, _ = fmt.Fprintln(a.errOut, "fluyo agent grant: --client is the fluyo CLI's own client; every command you run would count as the agent's. "+
				"The agent needs a client registration of its own.")
			return errUsage
		}
		ops := []string{}
		for _, op := range strings.Split(*allow, ",") {
			if op = strings.TrimSpace(op); op != "" {
				ops = append(ops, op)
			}
		}
		if err := connect(); err != nil {
			return err
		}
		g, _, err := cl.Grant(ctx, audit.Grant{Name: name, Allow: ops, Client: *clientID})
		if err != nil {
			return loginErr(err)
		}
		_, _ = fmt.Fprintf(a.out, "Agent %s may: %s\n", g.Name, dash(strings.Join(g.Allow, ", ")))
		return nil
	case "list":
		asJSON := fs.Bool("json", false, "print a JSON array")
		if err := parseFlags(fs, rest); err != nil {
			return err
		}
		if err := connect(); err != nil {
			return err
		}
		grants, _, err := cl.Agents(ctx)
		if err != nil {
			return loginErr(err)
		}
		if *asJSON {
			return a.writeJSON(grants)
		}
		tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "AGENT\tALLOW\tCLIENT")
		for _, g := range grants {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", g.Name, dash(strings.Join(g.Allow, ",")), g.Client)
		}
		return tw.Flush()
	case "revoke":
		if err := parseFlags(fs, rest); err != nil {
			return err
		}
		if err := connect(); err != nil {
			return err
		}
		if err := cl.Revoke(ctx, name); err != nil {
			return loginErr(err)
		}
		_, _ = fmt.Fprintf(a.out, "Revoked agent %s\n", name)
		return nil
	default:
		_, _ = fmt.Fprint(a.errOut, agentUsage)
		return errUsage
	}
}
