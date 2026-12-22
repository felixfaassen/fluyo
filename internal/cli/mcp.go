package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/client"
	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/discover"
	"github.com/felixfaassen/fluyo/internal/mcp"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

const mcpUsage = `Usage:
  fluyo mcp install [--tool <tool>] [--yes]    register Fluyo in the AI tools on this machine
  fluyo mcp uninstall [--tool <tool>] [--yes]  remove that entry again
  fluyo mcp login --tool <tool>                sign the tool in, under a client registration of its own
  fluyo mcp enable | disable | status          let AI tools use your mail, or stop them
  fluyo mcp proxy --tool <tool>                the stdio bridge an AI tool starts; not for people

Tools: claude-code, claude-desktop, cursor, codex-cli, vs-code
`

// agentDefault is what the grant hint lets an AI tool do: read and triage, never send.
const agentDefault = "list-stream,search,list-files,read-message,read-thread,read-updates,list-stories,read-stories,list-hidden,mark-read,put-seen,delete-seen,put-to-reply,delete-to-reply,put-keep,delete-keep,decide-sender,move-sender,undecide-sender,clear-stream,restore-stream,list-folders,list-folder,archive,mark-unread,unread-from,restore,list-calendars,list-events,read-event,count-invitations,find-free-time,list-contacts,read-contact"

func slug(name string) string { return strings.ToLower(strings.ReplaceAll(name, " ", "-")) }

func (a *app) mcp(ctx context.Context, args []string) error {
	if len(args) == 0 {
		_, _ = fmt.Fprint(a.errOut, mcpUsage)
		return errUsage
	}
	fs := flag.NewFlagSet("mcp "+args[0], flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	toolFlag := func() *string { return fs.String("tool", "", "AI tool: "+strings.Join(toolSlugs(), ", ")) }
	switch args[0] {
	case "enable", "disable", "status":
		base := apiFlag(fs)
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		return a.mcpSwitch(ctx, args[0], *base)
	case "install", "uninstall":
		tool := toolFlag()
		yes := fs.Bool("yes", false, "write without asking")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		return a.mcpInstall(ctx, args[0] == "install", *tool, *yes)
	case "login", "proxy":
		tool := toolFlag()
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		if !contains(toolSlugs(), *tool) {
			_, _ = fmt.Fprint(a.errOut, "fluyo mcp "+args[0]+": --tool is one of "+strings.Join(toolSlugs(), ", ")+"\n")
			return errUsage
		}
		if args[0] == "login" {
			return a.mcpLogin(ctx, *tool)
		}
		return a.mcpProxy(ctx, *tool)
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(a.out, mcpUsage)
		return errHelp
	}
	_, _ = fmt.Fprint(a.errOut, mcpUsage)
	return errUsage
}

func toolSlugs() []string {
	var out []string
	for _, t := range discover.AITools("", "") {
		out = append(out, slug(t.Name))
	}
	return out
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func (a *app) mcpSwitch(ctx context.Context, verb, base string) error {
	cl, err := a.apiClient(ctx, base)
	if err != nil {
		return err
	}
	on := verb == "enable"
	if verb == "status" {
		if on, err = cl.MCP(ctx); err != nil {
			return loginErr(err)
		}
	} else if err := cl.SetMCP(ctx, on); err != nil {
		return loginErr(err)
	}
	if on {
		_, _ = fmt.Fprintln(a.out, "MCP is on: AI tools signed in with `fluyo mcp login` can use your mail, within what `fluyo agent grant` allows.")
	} else {
		_, _ = fmt.Fprintln(a.out, "MCP is off: AI tools cannot use your mail. Switch it on with `fluyo mcp enable`.")
	}
	return nil
}

// mcpInstall adds (or removes) the fluyo entry in each AI tool found, after showing what changes.
func (a *app) mcpInstall(ctx context.Context, install bool, only string, yes bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	type change struct {
		t        discover.Tool
		old, new []byte
		existed  bool
		mode     fs.FileMode
	}
	var changes []change
	for _, t := range discover.AITools(a.home, a.goos) {
		if only != "" && slug(t.Name) != only || !t.Present && (only == "" || !install) {
			continue
		}
		c := change{t: t, mode: 0o600}
		info, err := os.Stat(t.Path)
		if err == nil {
			c.existed, c.mode = true, info.Mode().Perm()
			if c.old, err = os.ReadFile(t.Path); err != nil {
				return err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		args := []string{"mcp", "proxy", "--tool", slug(t.Name)}
		switch {
		case t.TOML && install:
			c.new = mcp.SetTOML(c.old, exe, args)
		case t.TOML:
			c.new, _ = mcp.RemoveTOML(c.old)
		case install:
			entry := map[string]any{"command": exe, "args": args}
			if t.Typed {
				entry["type"] = "stdio"
			}
			c.new, err = mcp.SetJSON(c.old, t.Servers, entry)
		case c.existed:
			c.new, _, err = mcp.RemoveJSON(c.old, t.Servers)
		default:
			c.new = c.old
		}
		if err != nil {
			return fmt.Errorf("%s: %w; the file was not changed", a.tilde(t.Path), err)
		}
		if !bytes.Equal(c.old, c.new) {
			changes = append(changes, c)
		}
	}
	if only != "" && !contains(toolSlugs(), only) {
		_, _ = fmt.Fprint(a.errOut, "fluyo mcp: --tool is one of "+strings.Join(toolSlugs(), ", ")+"\n")
		return errUsage
	}
	if len(changes) == 0 {
		if install {
			_, _ = fmt.Fprintln(a.out, "Nothing to change: every AI tool found already has the fluyo entry (or none was found; see fluyo doctor).")
		} else {
			_, _ = fmt.Fprintln(a.out, "Nothing to change: no AI tool has a fluyo entry.")
		}
		return nil
	}
	for _, c := range changes {
		where := "[mcp_servers.fluyo]"
		if !c.t.TOML {
			where = c.t.Servers + ".fluyo"
		}
		verb := "remove " + where
		if install {
			verb = "set " + where + " to: " + exe + " mcp proxy --tool " + slug(c.t.Name)
		}
		_, _ = fmt.Fprintf(a.out, "%s (%s): %s\n", a.tilde(c.t.Path), c.t.Name, verb)
	}
	if !yes {
		_, _ = fmt.Fprint(a.out, "Write these changes? A .bak copy of each file is kept. [y/N] ")
		line, _ := bufio.NewReader(a.in).ReadString('\n')
		if ans := strings.ToLower(strings.TrimSpace(line)); ans != "y" && ans != "yes" {
			_, _ = fmt.Fprintln(a.errOut, "Nothing written.")
			return nil
		}
	}
	for _, c := range changes {
		if c.existed {
			if err := os.WriteFile(c.t.Path+".bak", c.old, c.mode); err != nil {
				return err
			}
		} else if err := os.MkdirAll(filepath.Dir(c.t.Path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(c.t.Path, c.new, c.mode); err != nil {
			return err
		}
	}
	if !install {
		_, _ = fmt.Fprintln(a.out, "Removed. Restart the AI tools to drop Fluyo.")
		return nil
	}
	_, _ = fmt.Fprintln(a.out, "\nWritten. Next steps:")
	for _, c := range changes {
		_, _ = fmt.Fprintf(a.out, "  fluyo mcp login --tool %s\n", slug(c.t.Name))
	}
	_, _ = fmt.Fprintln(a.out, "  fluyo mcp enable\nThen restart the AI tools. `fluyo mcp login` prints the `fluyo agent grant` command that limits what a tool may do.")
	return nil
}

// mcpClient returns the client id registered for tool on the configured server, registering
// one under the tool's own name the first time.
func (a *app) mcpClient(ctx context.Context, p oidc.Provider, tool string) (string, error) {
	cfg, err := config.Load()
	if err != nil {
		return "", err
	}
	if id := cfg.MCPClients[cfg.Server][tool]; id != "" {
		return id, nil
	}
	id, err := a.register(ctx, p, mcpClientName(tool))
	if err != nil {
		return "", err
	}
	return id, saveMCPClient(cfg, tool, id)
}

// mcpClientName is the client name tool registers under: "Fluyo MCP (<the tool's name>)".
func mcpClientName(tool string) string {
	name := tool
	for _, t := range discover.AITools("", "") {
		if slug(t.Name) == tool {
			name = t.Name
		}
	}
	return "Fluyo MCP (" + name + ")"
}

// saveMCPClient records id as tool's client on the server of the last login.
func saveMCPClient(cfg config.Config, tool, id string) error {
	if cfg.MCPClients == nil {
		cfg.MCPClients = map[string]map[string]string{}
	}
	if cfg.MCPClients[cfg.Server] == nil {
		cfg.MCPClients[cfg.Server] = map[string]string{}
	}
	cfg.MCPClients[cfg.Server][tool] = id
	return config.Save(cfg)
}

// register creates a public client named name; Stalwart derives the client id from the
// registration, so each AI tool's name gives it a client id of its own.
func (a *app) register(ctx context.Context, p oidc.Provider, name string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"client_name":                name,
		"redirect_uris":              []string{"http://127.0.0.1/callback"},
		"grant_types":                []string{"authorization_code", "refresh_token", "urn:ietf:params:oauth:grant-type:device_code"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"scope":                      oidc.Scopes,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.RegistrationEndpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		ClientID string `json:"client_id"`
	}
	if resp.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out) != nil || out.ClientID == "" {
		return "", fmt.Errorf("registering %s: %w (HTTP %d)", name, oidc.ErrHTTP, resp.StatusCode)
	}
	return out.ClientID, nil
}

func mcpAccount(server, tool string) string { return server + " mcp " + tool }

func (a *app) mcpLogin(ctx context.Context, tool string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.Server == "" {
		return errLogin
	}
	p, err := oidc.Discover(ctx, a.http, cfg.Server)
	if err != nil {
		return err
	}
	id, err := a.mcpClient(ctx, p, tool)
	if err != nil {
		return err
	}
	tok, err := a.deviceFlow(ctx, a.out, a.oidc(p, id))
	var kept []audit.Grant
	if staleScope(err) {
		id, kept, err = a.renewMCPClient(ctx, cfg, p, tool, id)
		if err != nil {
			return err
		}
	} else {
		if err != nil {
			return err
		}
		if err := saveToken(mcpAccount(cfg.Server, tool), tok); err != nil {
			return err
		}
	}
	if len(kept) > 0 {
		_, _ = fmt.Fprintf(a.out, "Signed in for %s with its own client %s.\n", tool, id)
		for _, g := range kept {
			_, _ = fmt.Fprintf(a.out, "Agent %s keeps its grant on the new client: %s\n", g.Name, dash(strings.Join(g.Allow, ", ")))
		}
		return nil
	}
	_, _ = fmt.Fprintf(a.out, "Signed in for %s with its own client %s.\n"+
		"Without a grant it acts as you. To let it read and triage but not send, run:\n"+
		"  fluyo agent grant %s --client %s --allow %s\n", tool, id, tool, id, agentDefault)
	return nil
}

// renewMCPClient registers tool's client anew after Stalwart refused its scopes with
// invalid_scope (the client was registered before calendars and contacts), signs the tool in with
// it and saves the new client id and token. A grant is bound to the client id (the API keeps at
// most one per client) and the new registration gets a new id, so the grant on the old id moves to
// the new one. The order keeps the agent inside its grant at every step:
//
//  1. read the grants; when that fails, stop before changing anything;
//  2. register the new client and run its device flow; when the sign-in fails, nothing has moved
//     and the config still names the old client, so the next run starts over;
//  3. move the grant; when that fails, it stays on the old id and no token is saved;
//  4. save the new client id and the token, which takes the place of the old client's token.
func (a *app) renewMCPClient(ctx context.Context, cfg config.Config, p oidc.Provider, tool, old string) (string, []audit.Grant, error) {
	cl, err := a.apiClient(ctx, "")
	var grants []audit.Grant
	if err == nil {
		grants, _, err = cl.Agents(ctx)
	}
	if err != nil {
		if errors.Is(err, client.ErrUnauthorized) {
			err = errors.New("not logged in or session expired; run `fluyo login`")
		}
		return "", nil, fmt.Errorf("%s's client %s has to be registered anew for calendars and contacts, "+
			"and its agent grant could not be read: %w.\n"+
			"A grant on %s does not carry over to a new client, and without a grant the agent acts as you, so nothing was changed. "+
			"Once the Fluyo API answers, run `fluyo mcp login --tool %s` again: it moves the grant to the new client. "+
			"Or grant the agent again yourself after that sign-in: fluyo agent grant <name> --client <new client id> --allow <op,...>",
			tool, old, err, old, tool)
	}
	var kept []audit.Grant
	for _, g := range grants {
		if g.Client == old {
			kept = append(kept, g)
		}
	}
	id, err := a.register(ctx, p, mcpClientName(tool))
	if err != nil {
		return "", nil, err
	}
	tok, err := a.deviceFlow(ctx, a.out, a.oidc(p, id))
	if err != nil {
		return "", nil, fmt.Errorf("signing %s in with its new client %s: %w (its grants stay on %s; run `fluyo mcp login --tool %s` again)",
			tool, id, err, old, tool)
	}
	for i, g := range kept {
		g.Client = id
		if _, _, err := cl.Grant(ctx, g); err != nil {
			return "", nil, fmt.Errorf("registered %s anew as client %s, but agent %s's grant could not be moved to it: %w.\n"+
				"%s is not signed in with the new client, and the grant stays on %s. Run `fluyo mcp login --tool %s` again once the Fluyo API answers",
				tool, id, g.Name, loginErr(err), tool, old, tool)
		}
		kept[i] = g
	}
	if err := saveMCPClient(cfg, tool, id); err != nil {
		return "", nil, err
	}
	if err := saveToken(mcpAccount(cfg.Server, tool), tok); err != nil {
		return "", nil, err
	}
	return id, kept, nil
}

// mcpToken returns tool's access token, refreshed when it has expired.
func (a *app) mcpToken(ctx context.Context, cfg config.Config, tool string) (string, error) {
	account := mcpAccount(cfg.Server, tool)
	tok, err := loadToken(account)
	if err != nil || !tok.Expired(a.now()) {
		return tok.AccessToken, err
	}
	p, err := oidc.Discover(ctx, a.http, cfg.Server)
	if err != nil {
		return "", err
	}
	tok, err = a.oidc(p, cfg.MCPClients[cfg.Server][tool]).Refresh(ctx, tok)
	var oe *oidc.Error
	if errors.As(err, &oe) {
		return "", errLogin
	}
	if err != nil {
		return "", err
	}
	if err := saveToken(account, tok); err != nil {
		return "", err
	}
	return tok.AccessToken, nil
}

// mcpProxy bridges the AI tool's stdio to /mcp: one JSON-RPC message per line in, the answer
// per line out. A failure the tool cannot see otherwise becomes a JSON-RPC error that says
// what the user has to do.
// shortcut: one message at a time; overlap requests if a tool ever sends them concurrently and waits on a slow call.
func (a *app) mcpProxy(ctx context.Context, tool string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !strings.HasPrefix(cfg.API, "https://") && !strings.HasPrefix(cfg.API, "http://") {
		p, _ := config.Path()
		return fmt.Errorf("no Fluyo API set: set \"api\" in %s", p)
	}
	endpoint := strings.TrimRight(cfg.API, "/") + "/mcp"
	sc := bufio.NewScanner(a.in)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		out, err := a.forward(ctx, cfg, tool, endpoint, line)
		if err != nil {
			_, _ = fmt.Fprintln(a.errOut, "fluyo mcp proxy:", err)
			var msg struct {
				ID json.RawMessage `json:"id"`
			}
			if json.Unmarshal(line, &msg) != nil || len(msg.ID) == 0 {
				continue // a notification gets no answer
			}
			out, _ = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": msg.ID,
				"error": map[string]any{"code": -32000, "message": err.Error()}})
		}
		if len(out) == 0 {
			continue
		}
		var b bytes.Buffer
		if json.Compact(&b, out) != nil {
			b.Reset()
			b.Write(out)
		}
		b.WriteByte('\n')
		if _, err := a.out.Write(b.Bytes()); err != nil {
			return err
		}
	}
	return sc.Err()
}

func (a *app) forward(ctx context.Context, cfg config.Config, tool, endpoint string, msg []byte) ([]byte, error) {
	again := fmt.Sprintf("Tell the user to run `fluyo mcp login --tool %s` and restart this tool.", tool)
	tok, err := a.mcpToken(ctx, cfg, tool)
	if errors.Is(err, errLogin) {
		return nil, errors.New("fluyo is not signed in for this tool. " + again)
	}
	if err != nil {
		return nil, fmt.Errorf("fluyo could not refresh its sign-in (%w). %s", err, again)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(msg))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Fluyo-Client", "mcp")
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach Fluyo at %s. Tell the user to check that Fluyo runs (`fluyo doctor`)", endpoint)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusAccepted:
		return nil, nil
	case http.StatusOK:
		return body, nil
	case http.StatusUnauthorized:
		return nil, errors.New("fluyo did not accept this tool's sign-in. " + again)
	case http.StatusForbidden:
		return nil, errors.New("fluyo refused: " + strings.TrimSpace(string(body)) + ". Tell the user.")
	case http.StatusNotFound:
		return nil, errors.New("this Fluyo instance does not serve MCP. Tell the user to ask its administrator")
	}
	return nil, fmt.Errorf("fluyo answered HTTP %d. Tell the user to check `fluyo doctor`", resp.StatusCode)
}
