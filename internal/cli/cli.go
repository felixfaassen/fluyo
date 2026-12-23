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
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/documents"
	"github.com/felixfaassen/fluyo/internal/drive"
	"github.com/felixfaassen/fluyo/internal/mcp"
	"github.com/felixfaassen/fluyo/internal/oidc"
	apiserver "github.com/felixfaassen/fluyo/internal/server"
	"github.com/felixfaassen/fluyo/internal/web"
)

const keyringService = "fluyo"

// The local instance (docs/deploy.md): its public URL and the Fluyo API's origin.
const (
	localServer = "https://localhost:31443"
	localAPI    = "http://127.0.0.1:31880"
)

const usage = `Usage: fluyo <command> [flags]

Commands:
  login <address>               find the instance for a mail address and sign in
  login --server <url>          sign in to the given server with the device flow
  logout                        revoke the session and forget the token
  mail <verb> [flags]           read, search, send and triage mail through the Fluyo API; see fluyo mail --help
  calendar <verb> [flags]       your calendar: events, invitations and free time; see fluyo calendar --help
  contacts <verb> [flags]       your contacts: list, search, add and edit; see fluyo contacts --help
  booking <verb> [flags]        your booking page: its hours, free times and bookings; see fluyo booking --help
  doctor [--json]               what the CLI found on this machine and what is missing
  version [--json]              this release and the engine images it installs
  upgrade [--context C] [--yes] [--drive] [--documents|--no-documents]  install or upgrade the instance to this release; --drive switches the drive on, --documents browser editing (Collabora Online)
  serve [--listen ADDR] [--server <url>] [--data DIR] [--mcp on|off] [--public-url URL] [--admins A,B] [--everyone-group ADDR --calendars-group ADDR] [--drive-dir DIR] [--wopi-url URL] [--wopi-max-mb N] [--documents-url URL]  run the Fluyo API, MCP server, drive and web app
  drive <verb> [flags]          the organisation's drive: list, search, versions, and mount it; see fluyo drive --help
  app-password list|new|remove  app passwords for programs that cannot use this login (Office, DAVx5, the system's WebDAV mount); see fluyo app-password --help
  audit [--since T] [--until T] [--agent A] [--operation OP] [--json]  your audit log
  agent grant|list|revoke       limit what an agent may do for you
  mcp <verb>                    let AI tools use your mail; see fluyo mcp --help
  signature show|fields set     your signature, and your own fields in it; see fluyo signature --help
  admin booking|calendar|drive|signature ...  the booking policy, the calendar settings, the drive's folders and locks, and the signature for everyone (admins only); see fluyo admin --help
  tui [--api URL]               triage mail from the keyboard in a terminal UI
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
	tty         bool // stdout is a terminal, so the banner may show
	machine
}

// Run executes the command in args (without the program name) and returns the exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	g := flag.NewFlagSet("fluyo", flag.ContinueOnError)
	g.SetOutput(stderr)
	g.Usage = func() {}
	// Development aids for a server whose name does not resolve; hidden from the usage text.
	var connectTo []string
	g.Func("connect-to", "", func(v string) error { connectTo = append(connectTo, v); return nil })
	insecure := g.Bool("insecure", false, "")
	tty := isTerminal(stdout)
	if err := g.Parse(args); errors.Is(err, flag.ErrHelp) {
		banner(stdout, tty)
		_, _ = fmt.Fprint(stdout, usage)
		return 0
	} else if err != nil {
		_, _ = fmt.Fprint(stderr, usage)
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
	a := &app{in: os.Stdin, out: stdout, errOut: stderr, http: hc, now: time.Now, sleep: oidc.SleepCtx, openBrowser: openBrowser, tty: tty, machine: realMachine()}
	if ct, ok := hc.Transport.(*caTransport); ok {
		ct.refresh = a.fetchCA
	}
	return a.run(context.Background(), g.Args())
}

func (a *app) run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		banner(a.out, a.tty)
		_, _ = fmt.Fprint(a.errOut, usage)
		return 2
	}
	var err error
	switch args[0] {
	case "login":
		err = a.login(ctx, args[1:])
	case "logout":
		err = a.logout(ctx, args[1:])
	case "mail":
		err = a.mail(ctx, args[1:])
	case "calendar":
		err = a.verbs(ctx, "calendar", calendarVerbs, args[1:])
	case "contacts":
		err = a.verbs(ctx, "contacts", contactVerbs, args[1:])
	case "booking":
		err = a.verbs(ctx, "booking", bookingVerbs, args[1:])
	case "doctor":
		return a.doctor(ctx, args[1:])
	case "version":
		err = a.version(args[1:])
	case "upgrade":
		err = a.upgrade(ctx, args[1:])
	case "serve":
		err = a.serve(args[1:])
	case "audit":
		err = a.audit(ctx, args[1:])
	case "agent":
		err = a.agent(ctx, args[1:])
	case "mcp":
		err = a.mcp(ctx, args[1:])
	case "signature":
		err = a.signature(ctx, args[1:])
	case "admin":
		err = a.admin(ctx, args[1:])
	case "tui":
		err = a.tui(ctx, args[1:])
	case "drive":
		err = a.drive(ctx, args[1:])
	case "app-password":
		err = a.appPassword(ctx, args[1:])
	case "help", "-h", "--help":
		banner(a.out, a.tty)
		_, _ = fmt.Fprint(a.out, usage)
		return 0
	default:
		_, _ = fmt.Fprintf(a.errOut, "fluyo: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		return 2
	case errors.Is(err, errHelp):
		return 0
	case errors.Is(err, errLogin):
		_, _ = fmt.Fprintln(a.errOut, "fluyo: not logged in or session expired; run `fluyo login <address>` (the local instance: `fluyo login --server "+localServer+"`)")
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
	if err := parseFlags(fs, args); err != nil {
		return err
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
	register := func() error {
		if oc.ClientID, err = oc.Register(ctx); err != nil {
			return err
		}
		if cfg.Clients == nil {
			cfg.Clients = map[string]string{}
		}
		cfg.Clients[s] = oc.ClientID
		return config.Save(cfg)
	}
	if oc.ClientID == "" {
		if err := register(); err != nil {
			return err
		}
	}
	// shortcut: a client deleted on the server fails here with invalid_client; re-register on that error when it happens in practice.
	tok, err := a.deviceFlow(ctx, a.out, oc)
	if staleScope(err) {
		if err := register(); err != nil {
			return err
		}
		tok, err = a.deviceFlow(ctx, a.out, oc)
	}
	if err != nil {
		return err
	}
	if err := saveToken(s, tok); err != nil {
		return err
	}
	cfg.Server = s
	if u, err := url.Parse(s); err == nil && loopback(u.Hostname()) && cfg.API == "" {
		cfg.API = localAPI
	}
	if err := config.Save(cfg); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(a.out, "Logged in to %s\n", s)
	return nil
}

// staleScope: the client was registered before Fluyo asked for its current scopes (calendars and
// contacts came later), and Stalwart refuses a scope the client did not list at registration.
func staleScope(err error) bool {
	var oe *oidc.Error
	return errors.As(err, &oe) && oe.Code == "invalid_scope"
}

// deviceFlow shows the user the code to approve on w and waits for the token.
func (a *app) deviceFlow(ctx context.Context, w io.Writer, oc *oidc.Client) (oidc.Token, error) {
	d, err := oc.StartDevice(ctx)
	if err != nil {
		return oidc.Token{}, err
	}
	link := d.VerificationURIComplete
	if link == "" {
		link = d.VerificationURI
	}
	_, _ = fmt.Fprintf(w, "Open %s\nand enter the code %s\n\nWaiting for approval…\n", link, d.UserCode)
	a.openBrowser(link)
	ctx, cancel := context.WithTimeout(ctx, time.Duration(d.ExpiresIn)*time.Second)
	defer cancel()
	tok, err := oc.PollDevice(ctx, d)
	if errors.Is(err, context.DeadlineExceeded) {
		return tok, errors.New("the code expired before it was approved; run the command again")
	}
	return tok, err
}

func (a *app) logout(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("logout", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	if err := parseFlags(fs, args); err != nil {
		return err
	}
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

// serve runs the HTTP API until the process ends; each audit entry is synced to disk as it is written.
func (a *app) serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	listen := fs.String("listen", "127.0.0.1:8080", "address to listen on")
	server := fs.String("server", "", "Stalwart `url` (default: the server of the last fluyo login)")
	data := fs.String("data", "", "directory of the audit log, agent grants, settings and scheduler keys (default: the config directory)")
	mcpMode := fs.String("mcp", "on", "serve MCP at /mcp: on or off")
	admins := fs.String("admins", "", "comma-separated Stalwart account names (the login name) that may change the settings for everyone: the signature, the booking policy and the calendar settings; deploy/install.sh makes the members of group calendars match it")
	public := fs.String("public-url", "", "origin browsers reach this server on, for the web login's callback (default: http://<listen address>, with 127.0.0.1 for an empty host)")
	driveDir := fs.String("drive-dir", os.Getenv("FLUYO_DRIVE_DIR"), "directory of the drive: its files, versions and index, served over WebDAV at /dav/drive/; empty switches the drive off (env FLUYO_DRIVE_DIR)")
	wopi := fs.String("wopi-url", os.Getenv("FLUYO_WOPI_URL"), "origin the editor in the browser (Collabora) reaches this server on, for the WOPI host at /wopi/files/ (default: --public-url; env FLUYO_WOPI_URL)")
	maxSave := fs.Int64("wopi-max-mb", envInt64("FLUYO_WOPI_MAX_MB", drive.DefaultMaxSave>>20), "largest file in MiB the editor in the browser may save; a larger save answers 413 (env FLUYO_WOPI_MAX_MB)")
	everyone := fs.String("everyone-group", os.Getenv("FLUYO_EVERYONE_GROUP"), "address of the Stalwart group of every person, which deploy/install.sh makes; with --calendars-group it turns on the calendar settings for everyone (env FLUYO_EVERYONE_GROUP)")
	calendars := fs.String("calendars-group", os.Getenv("FLUYO_CALENDARS_GROUP"), "address of the Stalwart group of the admins, whose account holds the calendars shared with everyone (env FLUYO_CALENDARS_GROUP)")
	documentsURL := fs.String("documents-url", os.Getenv("FLUYO_DOCUMENTS_URL"), "`url` this server reaches Collabora Online on, for its WOPI discovery at <url>/hosting/discovery; empty switches browser editing off (env FLUYO_DOCUMENTS_URL)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *mcpMode != "on" && *mcpMode != "off" {
		_, _ = fmt.Fprintln(a.errOut, "fluyo serve: --mcp is on or off")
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
	org := calendar.Org{Everyone: strings.ToLower(strings.TrimSpace(*everyone)), Calendars: strings.ToLower(strings.TrimSpace(*calendars))}
	if (org.Everyone == "") != (org.Calendars == "") {
		_, _ = fmt.Fprintln(a.errOut, "fluyo serve: --everyone-group and --calendars-group go together")
		return errUsage
	}
	c, err := a.serveConfig(s, *data, org)
	if err != nil {
		return err
	}
	if *public == "" {
		*public = publicURL(*listen)
	}
	c.Web.PublicURL = strings.TrimRight(*public, "/")
	c.WOPIURL = strings.TrimRight(*wopi, "/")
	for _, s := range strings.Split(*admins, ",") {
		if s = strings.TrimSpace(s); s != "" {
			c.Admins = append(c.Admins, s)
		}
	}
	if *driveDir != "" {
		if *maxSave < 1 {
			_, _ = fmt.Fprintln(a.errOut, "fluyo serve: --wopi-max-mb is at least 1")
			return errUsage
		}
		d, err := drive.Open(drive.Config{Dir: *driveDir, Server: s, HTTP: a.http, Now: a.now, Log: c.Log, MaxSave: *maxSave << 20})
		if err != nil {
			return err
		}
		defer func() { _ = d.Close() }()
		c.Drive = d
	}
	c.Documents = documents.New(*documentsURL, a.http)
	docs := "off"
	if c.Documents != nil {
		docs = "on " + c.Documents.URL
	}
	mux, api := apiserver.New(c)
	var editor func() string
	if c.Documents != nil {
		editor = func() string {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return c.Documents.Origin(ctx)
		}
	}
	mux.Handle("/", web.Handler(c.StyleDomains, editor))
	if *mcpMode == "on" {
		h, err := mcp.Handler(mcp.Config{API: api, Handler: mux, Who: c.Who, Enabled: c.MCPEnabled, Version: Version})
		if err != nil {
			return err
		}
		mux.Handle("/mcp", h)
	} else {
		mux.HandleFunc("/mcp", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "MCP is switched off on this instance", http.StatusNotFound)
		})
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(a.out, "Serving the Fluyo API for %s on http://%s/api/v1/ (spec: /api/v1/openapi.json, MCP: /mcp %s, web app: %s/, documents %s)\n", s, ln.Addr(), *mcpMode, c.Web.PublicURL, docs)
	go c.Scheduler.Run(context.Background(), time.Minute)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	return srv.Serve(ln)
}

// publicURL is the default --public-url: the listen address over http, 127.0.0.1 for an empty host.
func publicURL(listen string) string {
	if strings.HasPrefix(listen, ":") {
		listen = "127.0.0.1" + listen
	}
	return "http://" + listen
}

// parseFlags parses fs; -h or --help prints "Usage: fluyo <name> [flags]" and the flags, and
// returns errHelp, so every command answers --help with exit 0.
func parseFlags(fs *flag.FlagSet, args []string) error {
	fs.Usage = func() {
		_, _ = fmt.Fprintf(fs.Output(), "Usage: fluyo %s [flags]\n", fs.Name())
		n := 0
		fs.VisitAll(func(*flag.Flag) { n++ })
		if n > 0 {
			_, _ = fmt.Fprint(fs.Output(), "\nFlags:\n")
			fs.PrintDefaults()
		}
	}
	err := fs.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return errHelp
	case err != nil:
		return errUsage
	}
	return nil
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
	if movedServer(err) {
		return "", "", fmt.Errorf("%s no longer answers under its name; if it was the local instance, it moved: run `fluyo login --server %s`", cfg.Server, localServer)
	}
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

// movedServer: the name does not resolve, or answers with a certificate for another name or CA,
// as a CLI still on https://mail.fluyo.test:31443 sees after the local instance moved to localhost.
func movedServer(err error) bool {
	var de *net.DNSError
	var ve *tls.CertificateVerificationError
	return errors.As(err, &de) && de.IsNotFound || errors.As(err, &ve)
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
		return &http.Client{Transport: tr, Timeout: 30 * time.Second}, nil
	}
	return &http.Client{Transport: newCATransport(tr), Timeout: 30 * time.Second}, nil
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

// envInt64 is the integer in the environment variable name, or def when it is unset or no integer.
func envInt64(name string, def int64) int64 {
	if n, err := strconv.ParseInt(os.Getenv(name), 10, 64); err == nil {
		return n
	}
	return def
}
