// Package cli is the fluyo command tree.
package cli

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/oidc"
	apiserver "github.com/felixfaassen/fluyo/internal/server"
)

const keyringService = "fluyo"

const usage = `Usage: fluyo <command> [flags]

Commands:
  login <address>               find the instance for a mail address and sign in
  login --server <url>          sign in to the given server with the device flow
  logout                        revoke the session and forget the token
  mail list [--limit N] [--json] newest messages in the inbox
  doctor [--json]               what the CLI found on this machine and what is missing
  version [--json]              this release and the engine images it installs
  upgrade [--context C] [--yes] install or upgrade the instance to this release
  serve [--listen ADDR] [--server <url>] [--data DIR]  run the Fluyo HTTP API
  audit [--since T] [--until T] [--agent A] [--operation OP] [--json]  your audit log
  agent grant|list|revoke       limit what an agent may do for you
  tui                           terminal UI (not implemented yet)
`

// errLogin means the user has to run `fluyo login` (again).
var errLogin = errors.New("not logged in")

// errUsage is a command-line mistake; the message is already printed.
var errUsage = errors.New("usage")

type app struct {
	in          io.Reader
	out, errOut io.Writer
	http        *http.Client
	now         func() time.Time
	sleep       func(context.Context, time.Duration) error
	openBrowser func(string)
	machine
}

// Run executes the command in args (without the program name) and returns the exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	g := flag.NewFlagSet("fluyo", flag.ContinueOnError)
	g.SetOutput(stderr)
	g.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	// Development aids for a server whose name does not resolve; hidden from the usage text.
	var connectTo []string
	g.Func("connect-to", "", func(v string) error { connectTo = append(connectTo, v); return nil })
	insecure := g.Bool("insecure", false, "")
	if err := g.Parse(args); err != nil {
		return 2
	}
	hc, err := httpClient(connectTo, *insecure)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "fluyo:", err)
		return 2
	}
	if *insecure {
		_, _ = fmt.Fprintln(stderr, "WARNING: --insecure: TLS certificates are not verified (development only)")
	}
	a := &app{in: os.Stdin, out: stdout, errOut: stderr, http: hc, now: time.Now, sleep: oidc.SleepCtx, openBrowser: openBrowser, machine: realMachine()}
	return a.run(context.Background(), g.Args())
}

func (a *app) run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(a.errOut, usage)
		return 2
	}
	var err error
	switch cmd := strings.Join(args[:min(2, len(args))], " "); {
	case args[0] == "login":
		err = a.login(ctx, args[1:])
	case args[0] == "logout":
		err = a.logout(ctx)
	case cmd == "mail list":
		err = a.mailList(ctx, args[2:])
	case args[0] == "doctor":
		return a.doctor(ctx, args[1:])
	case args[0] == "version":
		err = a.version(args[1:])
	case args[0] == "upgrade":
		err = a.upgrade(ctx, args[1:])
	case args[0] == "serve":
		err = a.serve(args[1:])
	case args[0] == "audit":
		err = a.audit(ctx, args[1:])
	case args[0] == "agent":
		err = a.agent(ctx, args[1:])
	case args[0] == "tui":
		_, _ = fmt.Fprintf(a.errOut, "fluyo %s: not implemented yet\n", args[0])
		return 2
	case args[0] == "help", args[0] == "-h", args[0] == "--help":
		_, _ = fmt.Fprint(a.out, usage)
		return 0
	default:
		_, _ = fmt.Fprintf(a.errOut, "fluyo: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		return 2
	case errors.Is(err, errLogin):
		_, _ = fmt.Fprintln(a.errOut, "fluyo: not logged in or session expired; run `fluyo login <address>`")
		return 1
	default:
		_, _ = fmt.Fprintln(a.errOut, "fluyo:", err)
		return 1
	}
}

func (a *app) login(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	server := fs.String("server", "", "server URL, e.g. https://mail.example.com")
	if err := fs.Parse(args); err != nil {
		return errUsage
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	s := strings.TrimRight(*server, "/")
	found := s == "" && fs.NArg() > 0
	if found {
		if s, err = a.find(ctx, fs.Arg(0)); err != nil {
			return err
		}
	}
	if s == "" {
		s = cfg.Server
	}
	if !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
		_, _ = fmt.Fprintln(a.errOut, "fluyo login: give a mail address or --server <url>, e.g. fluyo login bob@example.com")
		return errUsage
	}
	p, err := oidc.Discover(ctx, a.http, s)
	if err != nil {
		return err
	}
	if found {
		_, _ = fmt.Fprintf(a.out, "OIDC issuer %s\n\n", p.Issuer)
	}
	oc := a.oidc(p, cfg.Clients[s])
	if oc.ClientID == "" {
		if oc.ClientID, err = oc.Register(ctx); err != nil {
			return err
		}
		if cfg.Clients == nil {
			cfg.Clients = map[string]string{}
		}
		cfg.Clients[s] = oc.ClientID
		if err := config.Save(cfg); err != nil {
			return err
		}
	}
	// shortcut: a client deleted on the server fails here with invalid_client; re-register on that error when it happens in practice.
	d, err := oc.StartDevice(ctx)
	if err != nil {
		return err
	}
	link := d.VerificationURIComplete
	if link == "" {
		link = d.VerificationURI
	}
	_, _ = fmt.Fprintf(a.out, "Open %s\nand enter the code %s\n\nWaiting for approval…\n", link, d.UserCode)
	a.openBrowser(link)
	ctx, cancel := context.WithTimeout(ctx, time.Duration(d.ExpiresIn)*time.Second)
	defer cancel()
	tok, err := oc.PollDevice(ctx, d)
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("the code expired before it was approved; run `fluyo login` again")
	}
	if err != nil {
		return err
	}
	if err := saveToken(s, tok); err != nil {
		return err
	}
	cfg.Server = s
	if err := config.Save(cfg); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(a.out, "Logged in to %s\n", s)
	return nil
}

func (a *app) logout(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	tok, err := loadToken(cfg.Server)
	if err != nil {
		return err
	}
	p, err := oidc.Discover(ctx, a.http, cfg.Server)
	if err != nil {
		return err
	}
	// The token stays in the keychain when revocation fails, so a retry can still revoke it.
	if err := a.oidc(p, cfg.Clients[cfg.Server]).Revoke(ctx, tok); err != nil {
		return fmt.Errorf("revoke failed, still logged in: %w", err)
	}
	if err := keyring.Delete(keyringService, cfg.Server); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(a.out, "Logged out of %s\n", cfg.Server)
	return nil
}

// mailItem is the stable JSON shape of `mail list --json`.
type mailItem struct {
	ID         string       `json:"id"`
	ReceivedAt time.Time    `json:"receivedAt"`
	From       jmap.Address `json:"from"`
	Subject    string       `json:"subject"`
	Unread     bool         `json:"unread"`
}

func (a *app) mailList(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("mail list", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	limit := fs.Int("limit", 20, "number of messages")
	asJSON := fs.Bool("json", false, "print a JSON array")
	if err := fs.Parse(args); err != nil {
		return errUsage
	}
	if *limit < 1 {
		_, _ = fmt.Fprintln(a.errOut, "fluyo mail list: --limit must be at least 1")
		return errUsage
	}
	server, tok, err := a.accessToken(ctx)
	if err != nil {
		return err
	}
	jc := &jmap.Client{HTTP: a.http, Server: server, Token: tok}
	emails, err := jc.Inbox(ctx, *limit)
	if errors.Is(err, jmap.ErrUnauthorized) {
		return errLogin
	}
	if err != nil {
		return err
	}
	items := make([]mailItem, 0, len(emails))
	for _, e := range emails {
		it := mailItem{ID: e.ID, ReceivedAt: e.ReceivedAt, Subject: e.Subject, Unread: !e.Keywords["$seen"]}
		if len(e.From) > 0 {
			it.From = e.From[0]
		}
		items = append(items, it)
	}
	if *asJSON {
		enc := json.NewEncoder(a.out)
		enc.SetIndent("", "  ")
		return enc.Encode(items)
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	for _, it := range items {
		mark, from := " ", it.From.Name
		if it.Unread {
			mark = "*"
		}
		if from == "" {
			from = it.From.Email
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", mark, it.ReceivedAt.Local().Format("2006-01-02 15:04"), from, it.Subject)
	}
	return tw.Flush()
}

// serve runs the HTTP API until the process ends; each audit entry is synced to disk as it is written.
func (a *app) serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	listen := fs.String("listen", "127.0.0.1:8080", "address to listen on")
	server := fs.String("server", "", "Stalwart URL (default: the server of the last `fluyo login`)")
	data := fs.String("data", "", "directory of the audit log and agent grants (default: the config directory)")
	if err := fs.Parse(args); err != nil {
		return errUsage
	}
	s := strings.TrimRight(*server, "/")
	if s == "" {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		s = cfg.Server
	}
	if !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
		_, _ = fmt.Fprintln(a.errOut, "fluyo serve: --server <url> is required when no `fluyo login` was done")
		return errUsage
	}
	c, err := a.serveConfig(s, *data)
	if err != nil {
		return err
	}
	mux, _ := apiserver.New(c)
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(a.out, "Serving the Fluyo API for %s on http://%s/api/v1/ (spec: /api/v1/openapi.json)\n", s, ln.Addr())
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	return srv.Serve(ln)
}

// accessToken returns the server and a valid access token, refreshing it when it has expired.
func (a *app) accessToken(ctx context.Context) (string, string, error) {
	cfg, err := config.Load()
	if err != nil {
		return "", "", err
	}
	tok, err := loadToken(cfg.Server)
	if err != nil {
		return "", "", err
	}
	if !tok.Expired(a.now()) {
		return cfg.Server, tok.AccessToken, nil
	}
	p, err := oidc.Discover(ctx, a.http, cfg.Server)
	if err != nil {
		return "", "", err
	}
	tok, err = a.oidc(p, cfg.Clients[cfg.Server]).Refresh(ctx, tok)
	var oe *oidc.Error
	if errors.As(err, &oe) {
		return "", "", errLogin
	}
	if err != nil {
		return "", "", err
	}
	return cfg.Server, tok.AccessToken, saveToken(cfg.Server, tok)
}

func (a *app) oidc(p oidc.Provider, clientID string) *oidc.Client {
	return &oidc.Client{HTTP: a.http, Provider: p, ClientID: clientID, Sleep: a.sleep, Now: a.now}
}

func loadToken(server string) (oidc.Token, error) {
	var t oidc.Token
	if server == "" {
		return t, errLogin
	}
	s, err := keyring.Get(keyringService, server)
	if errors.Is(err, keyring.ErrNotFound) {
		return t, errLogin
	}
	if err != nil {
		return t, err
	}
	if json.Unmarshal([]byte(s), &t) != nil {
		return t, errLogin
	}
	return t, nil
}

func saveToken(server string, t oidc.Token) error {
	b, err := json.Marshal(t) //nolint:gosec // G117: the token is meant for the keychain
	if err != nil {
		return err
	}
	return keyring.Set(keyringService, server, string(b))
}

// httpClient builds the HTTP client, with the development-only overrides when given.
// connectTo uses curl's syntax HOST:PORT:ADDR:PORT; TLS still checks the name HOST.
func httpClient(connectTo []string, insecure bool) (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	routes := map[string]string{}
	for _, c := range connectTo {
		// shortcut: no IPv6 literals in --connect-to; add bracket parsing if a dev setup needs it.
		p := strings.Split(c, ":")
		if len(p) != 4 {
			return nil, errors.New("--connect-to wants HOST:PORT:ADDR:PORT")
		}
		routes[net.JoinHostPort(p[0], p[1])] = net.JoinHostPort(p[2], p[3])
	}
	if len(routes) > 0 {
		dial := tr.DialContext
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if to, ok := routes[addr]; ok {
				addr = to
			}
			return dial(ctx, network, addr)
		}
	}
	if insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // dev-only flag, warned on every run
	}
	return &http.Client{Transport: tr, Timeout: 30 * time.Second}, nil
}

// openBrowser opens an http(s) link; the scheme check keeps a server-sent value from becoming
// a flag or a local file for the opener.
func openBrowser(url string) {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url) //nolint:gosec // G204: fixed program, scheme checked above
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url) //nolint:gosec // G204: as above
	default:
		cmd = exec.Command("xdg-open", url) //nolint:gosec // G204: as above
	}
	_ = cmd.Start() // the printed link is the fallback
}
