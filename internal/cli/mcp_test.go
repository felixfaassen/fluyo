package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/discover"
	"github.com/felixfaassen/fluyo/internal/mcp"
)

// TestMCPInstall writes the fluyo entry into a fixture config of every AI tool, then removes
// it: each file keeps a .bak, every other byte stays, and doctor sees the entry.
func TestMCPInstall(t *testing.T) {
	_, h := setup(t)
	home := t.TempDir()
	h.app.machine = machine{home: home, goos: "darwin"}
	for rel, body := range aiFixtures {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tools := discover.AITools(home, "darwin")

	// Without a yes nothing is written.
	h.app.in = strings.NewReader("n\n")
	if code := h.run("mcp", "install"); code != 0 || !strings.Contains(h.out.String(), "Write these changes?") {
		t.Fatalf("install, answered no: exit %d %s %s", code, h.out.String(), h.err.String())
	}
	for _, tl := range discover.AITools(home, "darwin") {
		if tl.Registered {
			t.Fatalf("%s written without confirmation", tl.Name)
		}
	}

	if code := h.run("mcp", "install", "--yes"); code != 0 {
		t.Fatalf("install exit %d: %s", code, h.err.String())
	}
	if !strings.Contains(h.out.String(), "fluyo mcp login --tool claude-code") || !strings.Contains(h.out.String(), "fluyo mcp enable") {
		t.Errorf("no next steps:\n%s", h.out.String())
	}
	for _, tl := range discover.AITools(home, "darwin") {
		if !tl.Registered {
			t.Errorf("%s: doctor does not see the entry", tl.Name)
		}
	}
	for _, tl := range tools {
		orig := aiFixtures[strings.TrimPrefix(tl.Path, home+"/")]
		if bak, err := os.ReadFile(tl.Path + ".bak"); err != nil || string(bak) != orig {
			t.Errorf("%s: .bak %q, %v", tl.Name, bak, err)
		}
		got, _ := os.ReadFile(tl.Path)
		if !strings.Contains(string(got), `"mcp", "proxy", "--tool", "`+slug(tl.Name)+`"`) &&
			!strings.Contains(string(got), `"args":["mcp","proxy","--tool","`+slug(tl.Name)+`"]`) {
			t.Errorf("%s: no proxy entry:\n%s", tl.Name, got)
		}
		var back []byte
		if tl.TOML {
			back, _ = mcp.RemoveTOML(got)
		} else {
			if !json.Valid(got) {
				t.Errorf("%s: invalid JSON:\n%s", tl.Name, got)
			}
			back, _, _ = mcp.RemoveJSON(got, tl.Servers)
		}
		if string(back) != orig {
			t.Errorf("%s: more than the fluyo entry changed:\n%s", tl.Name, got)
		}
	}

	if code := h.run("mcp", "uninstall", "--yes", "--tool", "cursor"); code != 0 {
		t.Fatalf("uninstall exit %d: %s", code, h.err.String())
	}
	if got, _ := os.ReadFile(filepath.Join(home, ".cursor", "mcp.json")); string(got) != aiFixtures[".cursor/mcp.json"] {
		t.Errorf("cursor after uninstall: %s", got)
	}
	if got, _ := os.ReadFile(filepath.Join(home, ".claude.json")); !strings.Contains(string(got), `"fluyo"`) {
		t.Error("uninstall --tool cursor touched Claude Code")
	}
	if code := h.run("mcp", "install", "--tool", "emacs"); code != 2 {
		t.Errorf("unknown tool: exit %d", code)
	}
}

// TestMCPProxy signs a tool in, switches MCP on and drives the real /mcp through the proxy.
func TestMCPProxy(t *testing.T) {
	f, h := loggedIn(t)
	h.app.in = strings.NewReader("")
	if code := h.run("mcp", "proxy", "--tool", "cursor"); code != 0 {
		t.Fatalf("proxy on empty input: exit %d", code)
	}
	h.app.in = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	if code := h.run("mcp", "proxy", "--tool", "cursor"); code != 0 || !strings.Contains(h.out.String(), "fluyo mcp login --tool cursor") {
		t.Fatalf("proxy before login: exit %d %s", code, h.out.String())
	}

	if code := h.run("mcp", "login", "--tool", "cursor"); code != 0 {
		t.Fatalf("mcp login exit %d: %s", code, h.err.String())
	}
	if !strings.Contains(h.out.String(), "fluyo agent grant cursor --client swc1.test-client --allow list-stream,") {
		t.Errorf("no grant hint:\n%s", h.out.String())
	}

	h.app.in = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	if code := h.run("mcp", "proxy", "--tool", "cursor"); code != 0 || !strings.Contains(h.out.String(), "fluyo mcp enable") {
		t.Fatalf("proxy with MCP off: exit %d %s", code, h.out.String())
	}

	if code := h.run("mcp", "enable"); code != 0 || !strings.Contains(h.out.String(), "MCP is on") {
		t.Fatalf("enable: exit %d %s %s", code, h.out.String(), h.err.String())
	}
	if code := h.run("mcp", "status"); code != 0 || !strings.Contains(h.out.String(), "MCP is on") {
		t.Fatalf("status: exit %d %s", code, h.out.String())
	}
	h.app.in = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_stream","arguments":{"stream":"inbox"}}}
`)
	if code := h.run("mcp", "proxy", "--tool", "cursor"); code != 0 {
		t.Fatalf("proxy exit %d: %s", code, h.err.String())
	}
	lines := strings.Split(strings.TrimSpace(h.out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"serverInfo"`) || !strings.Contains(lines[1], "spike message 1") ||
		strings.Contains(lines[1], `"isError":true`) {
		t.Fatalf("proxy output:\n%s", h.out.String())
	}
	if !strings.HasPrefix(f.op, "List inbox") || f.header.Get("Fluyo-Client") != "mcp" {
		t.Errorf("API call: op %q client %q", f.op, f.header.Get("Fluyo-Client"))
	}
}

// TestAgentDefaultLeavesOutUndo: undo takes the mailboxes from its caller, so it can move any
// message anywhere; the suggested agent grant keeps it out, with delete, spam and move, and drafts:
// they hold what the user wrote and did not send, so an agent reads them only on an explicit grant.
func TestAgentDefaultLeavesOutUndo(t *testing.T) {
	for _, op := range strings.Split(agentDefault, ",") {
		switch op {
		case "undo", "delete", "spam", "move", "delete-message", "empty-trash", "forward",
			"compose-info", "list-drafts", "save-draft", "read-draft", "delete-draft", "upload-attachment",
			"get-admin-booking", "set-admin-booking":
			t.Errorf("the default agent grant holds %s", op)
		}
	}
}

// staleMCPClient gives cursor a client registered before calendars and contacts: Stalwart
// refuses it the new scopes, and the next registration gets swc1.new-cursor.
func staleMCPClient(t *testing.T, f *fakeStalwart, api string) {
	t.Helper()
	cfg, _ := config.Load()
	cfg.MCPClients = map[string]map[string]string{cfg.Server: {"cursor": "swc1.old-cursor"}}
	if api != "" {
		cfg.API = api
	}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	f.stale = map[string]bool{"swc1.old-cursor": true}
	f.next = "swc1.new-cursor"
	f.calls = nil
}

// TestMCPLoginKeepsGrantOnStaleScope: re-registering a tool's client gives it a new client id,
// and grants are bound to the client id. fluyo mcp login moves the agent's grant to the new id,
// so the agent keeps its limits instead of acting with the user's full rights.
func TestMCPLoginKeepsGrantOnStaleScope(t *testing.T) {
	f, h := loggedIn(t)
	if code := h.run("agent", "grant", "cursor", "--client", "swc1.old-cursor", "--allow", "list-stream,read-message"); code != 0 {
		t.Fatalf("agent grant exit %d: %s", code, h.err.String())
	}
	staleMCPClient(t, f, "")
	if code := h.run("mcp", "login", "--tool", "cursor"); code != 0 {
		t.Fatalf("mcp login exit %d: %s", code, h.err.String())
	}
	if out := h.out.String(); !strings.Contains(out, "Agent cursor keeps its grant on the new client: list-stream, read-message") ||
		strings.Contains(out, "Without a grant") {
		t.Errorf("mcp login output:\n%s", out)
	}
	if cfg, _ := config.Load(); cfg.MCPClients[cfg.Server]["cursor"] != "swc1.new-cursor" {
		t.Errorf("new client id not saved: %+v", cfg.MCPClients)
	}
	calls := strings.Join(f.calls, "\n")
	if strings.Count(calls, "POST /auth/register") != 1 || strings.Count(calls, "POST /auth/device") != 2 {
		t.Errorf("want one registration and two device flows:\n%s", calls)
	}
	if _, err := loadToken(mcpAccount(f.srv.URL, "cursor")); err != nil {
		t.Errorf("tool token not saved: %v", err)
	}
	if code := h.run("agent", "list", "--json"); code != 0 {
		t.Fatalf("agent list exit %d: %s", code, h.err.String())
	}
	var grants []audit.Grant
	if err := json.Unmarshal(h.out.Bytes(), &grants); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range grants {
		if g.Name == "cursor" {
			found = true
			if g.Client != "swc1.new-cursor" || strings.Join(g.Allow, ",") != "list-stream,read-message" {
				t.Errorf("grant not moved: %+v", g)
			}
		}
	}
	if !found {
		t.Errorf("grant cursor gone: %+v", grants)
	}
}

// TestMCPLoginStopsWhenGrantsUnreadable: when the grants cannot be read, a new client would lose
// the agent's grant without anyone noticing, so fluyo mcp login changes nothing and says why.
func TestMCPLoginStopsWhenGrantsUnreadable(t *testing.T) {
	f, h := loggedIn(t)
	staleMCPClient(t, f, "http://127.0.0.1:1")
	if code := h.run("mcp", "login", "--tool", "cursor"); code != 1 {
		t.Fatalf("mcp login exit %d, want 1: %s", code, h.out.String())
	}
	if e := h.err.String(); !strings.Contains(e, "does not carry over to a new client") ||
		!strings.Contains(e, "the agent acts as you, so nothing was changed") || !strings.Contains(e, "fluyo mcp login --tool cursor") ||
		!strings.Contains(e, "fluyo agent grant") {
		t.Errorf("error does not explain the grant:\n%s", e)
	}
	if cfg, _ := config.Load(); cfg.MCPClients[cfg.Server]["cursor"] != "swc1.old-cursor" {
		t.Errorf("client changed: %+v", cfg.MCPClients)
	}
	if strings.Contains(strings.Join(f.calls, "\n"), "/auth/register") {
		t.Errorf("registered a new client: %v", f.calls)
	}
	if _, err := loadToken(mcpAccount(f.srv.URL, "cursor")); err == nil {
		t.Error("tool signed in without its grant")
	}
}

// TestMCPLoginKeepsGrantWhenSignInFails: the new client is registered but its sign-in fails (the
// user turns the code down, or it expires). The grant has not moved: it stays on the old client
// id, which the config still names, and no token is saved, so the agent never acts without it.
func TestMCPLoginKeepsGrantWhenSignInFails(t *testing.T) {
	f, h := loggedIn(t)
	if code := h.run("agent", "grant", "cursor", "--client", "swc1.old-cursor", "--allow", "list-stream"); code != 0 {
		t.Fatalf("agent grant exit %d: %s", code, h.err.String())
	}
	staleMCPClient(t, f, "")
	f.deny = true
	if code := h.run("mcp", "login", "--tool", "cursor"); code != 1 {
		t.Fatalf("mcp login exit %d, want 1: %s", code, h.out.String())
	}
	if e := h.err.String(); !strings.Contains(e, "its grants stay on swc1.old-cursor") {
		t.Errorf("error does not say where the grant is:\n%s", e)
	}
	calls := strings.Join(f.calls, "\n")
	if strings.Count(calls, "POST /auth/register") != 1 || strings.Count(calls, "POST /auth/device") != 2 {
		t.Errorf("want one registration and two device flows:\n%s", calls)
	}
	if cfg, _ := config.Load(); cfg.MCPClients[cfg.Server]["cursor"] != "swc1.old-cursor" {
		t.Errorf("config names the new client before its sign-in: %+v", cfg.MCPClients)
	}
	if _, err := loadToken(mcpAccount(f.srv.URL, "cursor")); err == nil {
		t.Error("a token was saved although the sign-in failed")
	}
	f.deny = false
	if code := h.run("agent", "list", "--json"); code != 0 {
		t.Fatalf("agent list exit %d: %s", code, h.err.String())
	}
	var grants []audit.Grant
	if err := json.Unmarshal(h.out.Bytes(), &grants); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(grants, func(g audit.Grant) bool { return g.Name == "cursor" && g.Client == "swc1.old-cursor" }) {
		t.Errorf("grant moved although the sign-in failed: %+v", grants)
	}
}

// TestMCPLoginKeepsGrantWhenMoveFails: the new client signs in, but the API refuses to move the
// grant. It stays on the old client id, which the config still names, and no token is saved.
func TestMCPLoginKeepsGrantWhenMoveFails(t *testing.T) {
	f, h := loggedIn(t)
	if code := h.run("agent", "grant", "cursor", "--client", "swc1.old-cursor", "--allow", "list-stream"); code != 0 {
		t.Fatalf("agent grant exit %d: %s", code, h.err.String())
	}
	staleMCPClient(t, f, "")
	f.failGrant = "cursor"
	if code := h.run("mcp", "login", "--tool", "cursor"); code != 1 {
		t.Fatalf("mcp login exit %d, want 1: %s", code, h.out.String())
	}
	if e := h.err.String(); !strings.Contains(e, "agent cursor's grant could not be moved") || !strings.Contains(e, "the grant stays on swc1.old-cursor") {
		t.Errorf("mcp login error:\n%s", e)
	}
	if cfg, _ := config.Load(); cfg.MCPClients[cfg.Server]["cursor"] != "swc1.old-cursor" {
		t.Errorf("config names the new client: %+v", cfg.MCPClients)
	}
	if _, err := loadToken(mcpAccount(f.srv.URL, "cursor")); err == nil {
		t.Error("a token was saved although the grant did not move")
	}
	f.failGrant = ""
	if code := h.run("agent", "list", "--json"); code != 0 {
		t.Fatalf("agent list exit %d: %s", code, h.err.String())
	}
	var grants []audit.Grant
	if err := json.Unmarshal(h.out.Bytes(), &grants); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(grants, func(g audit.Grant) bool { return g.Name == "cursor" && g.Client == "swc1.old-cursor" }) {
		t.Errorf("grant not on the old client: %+v", grants)
	}
}
