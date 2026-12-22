package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/felixfaassen/fluyo/internal/config"
)

// fakeStalwart replays the responses recorded against Stalwart v1.2.2 in the spike.
type fakeStalwart struct {
	t     *testing.T
	srv   *httptest.Server
	mu    sync.Mutex
	pend  int    // device polls left that answer authorization_pending
	live  string // the access token the server accepts
	grant bool   // whether the refresh token's grant exists
	calls []string
	api   http.Handler // the Fluyo API, see newAPI
	admin atomic.Bool  // the API takes the caller for an admin (fluyo serve --admins), see newAPI
	// What the last API request carried and which mail operation it ran.
	header http.Header
	op     string
	// Client registration: next is the client id the next registration gets (the recorded
	// swc1.test-client when empty), stale the client ids /auth/device refuses with invalid_scope,
	// as Stalwart does for a client registered before Fluyo asked for calendars and contacts.
	next   string
	stale  map[string]bool
	issued map[string]bool
	deny   bool // the user turns the device code down (access_denied)
	// names are the client_name of each registration, in order.
	names []string
	// failGrant names an agent whose grant the API refuses to change (put-agent answers 500).
	failGrant string
}

func newFake(t *testing.T) *fakeStalwart {
	f := &fakeStalwart{t: t, pend: 1}
	f.api = newAPI(f)
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeStalwart) fixture(name string) []byte {
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		f.t.Fatal(err)
	}
	return bytes.ReplaceAll(b, []byte("BASE"), []byte(f.srv.URL))
}

func (f *fakeStalwart) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = r.ParseForm()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	oauthErr := func(code string) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"`+code+`"}`)
	}
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		_, _ = w.Write(f.fixture("openid-configuration.json"))
	case "/auth/register":
		var body struct {
			GrantTypes []string `json:"grant_types"`
			Scope      string   `json:"scope"`
			Name       string   `json:"client_name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.names = append(f.names, body.Name)
		if !strings.Contains(strings.Join(body.GrantTypes, " "), "authorization_code") || body.Scope == "" {
			oauthErr("invalid_client_metadata")
			return
		}
		b := f.fixture("register.json")
		if f.next != "" {
			b = bytes.ReplaceAll(b, []byte("swc1.test-client"), []byte(f.next))
			if f.issued == nil {
				f.issued = map[string]bool{}
			}
			f.issued[f.next] = true
		}
		_, _ = w.Write(b)
	case "/auth/device":
		id := r.Form.Get("client_id")
		if f.stale[id] {
			oauthErr("invalid_scope")
			return
		}
		if id != "swc1.test-client" && !f.issued[id] {
			oauthErr("invalid_client")
			return
		}
		_, _ = w.Write(f.fixture("device.json"))
	case "/auth/token":
		switch r.Form.Get("grant_type") {
		case "urn:ietf:params:oauth:grant-type:device_code":
			if f.deny {
				oauthErr("access_denied")
				return
			}
			if f.pend > 0 {
				f.pend--
				oauthErr("authorization_pending")
				return
			}
			f.grant = true
			f.issue(w, "access-1", "refresh-1")
		case "refresh_token":
			if !f.grant || r.Form.Get("refresh_token") != "refresh-1" {
				oauthErr("invalid_grant")
				return
			}
			// Stalwart's refresh response carries no ID token; the refresh token may stay the same.
			f.issue(w, "access-2", "")
		}
	case "/auth/revoke":
		if r.Form.Get("token") == "refresh-1" && r.Form.Get("client_id") == "swc1.test-client" {
			f.grant, f.live = false, ""
		}
	case "/.well-known/jmap":
		http.Redirect(w, r, "/jmap/session", http.StatusTemporaryRedirect)
	case "/jmap/session":
		if f.live == "" || r.Header.Get("Authorization") != "Bearer "+f.live {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"type":"about:blank","status":401,"title":"Unauthorized","detail":"You have to authenticate first."}`)
			return
		}
		_, _ = w.Write(f.fixture("session.json"))
	default:
		if f.failGrant != "" && r.Method == http.MethodPut && r.URL.Path == "/api/v1/agents/"+f.failGrant {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"status":500,"title":"Internal Server Error"}`)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" {
			f.header = r.Header.Clone()
			f.api.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	}
}

func (f *fakeStalwart) issue(w http.ResponseWriter, access, refresh string) {
	f.live = access
	tok := map[string]any{"access_token": access, "token_type": "bearer", "expires_in": 3600, "scope": "openid offline_access urn:ietf:params:oauth:scope:mail", "username": "bob@fluyo.test"}
	if refresh != "" {
		tok["refresh_token"] = refresh
	}
	_ = json.NewEncoder(w).Encode(tok)
}

type harness struct {
	app      *app
	out, err bytes.Buffer
	clock    time.Time
	opened   string
}

func setup(t *testing.T) (*fakeStalwart, *harness) {
	keyring.MockInit()
	t.Setenv("FLUYO_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	f := newFake(t)
	h := &harness{clock: time.Date(2026, 12, 2, 16, 0, 0, 0, time.UTC)}
	h.app = &app{
		out: &h.out, errOut: &h.err, http: f.srv.Client(),
		now:         func() time.Time { return h.clock },
		sleep:       func(context.Context, time.Duration) error { return nil },
		openBrowser: func(u string) { h.opened = u },
	}
	return f, h
}

func (h *harness) run(args ...string) int {
	h.out.Reset()
	h.err.Reset()
	return h.app.run(context.Background(), args)
}

func TestLoginListRefreshLogout(t *testing.T) {
	f, h := setup(t)

	if code := h.run("login", "--server", f.srv.URL+"/"); code != 0 {
		t.Fatalf("login exit %d: %s", code, h.err.String())
	}
	if !strings.Contains(h.out.String(), "LC9L-B6UA") || h.opened != f.srv.URL+"/device/?code=LC9L-B6UA" {
		t.Errorf("login did not show the code or open the browser: %q, opened %q", h.out.String(), h.opened)
	}
	cfg, _ := config.Load()
	if cfg.Server != f.srv.URL || cfg.Clients[f.srv.URL] != "swc1.test-client" {
		t.Errorf("config not saved: %+v", cfg)
	}
	if s, err := keyring.Get(keyringService, f.srv.URL); err != nil || !strings.Contains(s, "refresh-1") {
		t.Errorf("token not in keychain: %v", err)
	}

	if code := h.run("mail", "list", "--api", f.srv.URL); code != 0 {
		t.Fatalf("mail list exit %d: %s", code, h.err.String())
	}
	lines := strings.Split(strings.TrimSpace(h.out.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "*") || !strings.Contains(lines[0], "carol@fluyo.test") ||
		strings.HasPrefix(lines[1], "*") || !strings.Contains(lines[1], "Alice Test") || !strings.Contains(lines[1], "spike message 1") {
		t.Errorf("unexpected list:\n%s", h.out.String())
	}

	// An hour later the access token has expired: the next call refreshes transparently.
	h.clock = h.clock.Add(time.Hour)
	if code := h.run("mail", "list", "--api", f.srv.URL, "--json", "--limit", "5"); code != 0 {
		t.Fatalf("mail list --json exit %d: %s", code, h.err.String())
	}
	if f.header.Get("Authorization") != "Bearer access-2" || !strings.Contains(h.out.String(), `"id": "eaaaaab"`) {
		t.Errorf("not called with the refreshed token (%q): %s", f.header.Get("Authorization"), h.out.String())
	}
	if s, _ := keyring.Get(keyringService, f.srv.URL); !strings.Contains(s, "access-2") || !strings.Contains(s, "refresh-1") {
		t.Error("refreshed token not saved with the old refresh token kept")
	}

	if code := h.run("logout"); code != 0 {
		t.Fatalf("logout exit %d: %s", code, h.err.String())
	}
	if f.grant {
		t.Error("logout did not revoke the grant")
	}
	if _, err := keyring.Get(keyringService, f.srv.URL); !errors.Is(err, keyring.ErrNotFound) {
		t.Errorf("keychain entry not deleted: %v", err)
	}
	if code := h.run("mail", "list", "--api", f.srv.URL); code != 1 || !strings.Contains(h.err.String(), "fluyo login") {
		t.Errorf("mail list after logout: exit %d, %q", code, h.err.String())
	}
}

func TestFailedRefreshAsksForLogin(t *testing.T) {
	f, h := setup(t)
	if code := h.run("login", "--server", f.srv.URL); code != 0 {
		t.Fatalf("login exit %d: %s", code, h.err.String())
	}
	f.grant = false // an admin deleted the grant
	h.clock = h.clock.Add(2 * time.Hour)
	if code := h.run("mail", "list", "--api", f.srv.URL); code != 1 || !strings.Contains(h.err.String(), "fluyo login") {
		t.Errorf("exit %d, %q", code, h.err.String())
	}
}

func TestStubsAndUsage(t *testing.T) {
	_, h := setup(t)
	for _, args := range [][]string{{"serve"}, {"mail", "send"}, {}} {
		if code := h.run(args...); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if code := h.run("tui"); code != 1 || !strings.Contains(h.err.String(), "needs a terminal") {
		t.Errorf("tui in a pipe: exit %d, %q", code, h.err.String())
	}
	h.app.tty = true
	if code := h.run("tui", "--api", "http://127.0.0.1:1"); code != 1 || !strings.Contains(h.err.String(), "fluyo login") {
		t.Errorf("tui without login: exit %d, %q", code, h.err.String())
	}
	// Without a login there is no default server.
	if h.run("serve"); !strings.Contains(h.err.String(), "--server <url> is required") {
		t.Errorf("serve: %q", h.err.String())
	}
	if code := h.run("login"); code != 2 {
		t.Errorf("login without --server: exit %d", code)
	}
}

func TestConnectTo(t *testing.T) {
	f := newFake(t)
	addr := strings.TrimPrefix(f.srv.URL, "http://")
	hc, err := httpClient([]string{"mail.fluyo.test:80:" + addr}, false)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := hc.Get("http://mail.fluyo.test/.well-known/openid-configuration")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status %d", resp.StatusCode)
	}
	if _, err := httpClient([]string{"bad"}, false); err == nil {
		t.Error("malformed --connect-to accepted")
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// TestLoginRegistersAnewOnStaleScope: Stalwart refuses the calendars and contacts scopes to a
// client registered before Fluyo asked for them (invalid_scope). fluyo login then registers a
// new client, saves its id and runs the device flow again.
func TestLoginRegistersAnewOnStaleScope(t *testing.T) {
	f, h := setup(t)
	if err := config.Save(config.Config{Server: f.srv.URL, Clients: map[string]string{f.srv.URL: "swc1.old-client"}}); err != nil {
		t.Fatal(err)
	}
	f.stale = map[string]bool{"swc1.old-client": true}
	f.next = "swc1.new-client"
	if code := h.run("login", "--server", f.srv.URL); code != 0 {
		t.Fatalf("login exit %d: %s", code, h.err.String())
	}
	if cfg, _ := config.Load(); cfg.Clients[f.srv.URL] != "swc1.new-client" {
		t.Errorf("new client id not saved: %+v", cfg.Clients)
	}
	calls := strings.Join(f.calls, "\n")
	if n := strings.Count(calls, "POST /auth/register"); n != 1 {
		t.Errorf("%d registrations, want 1:\n%s", n, calls)
	}
	if n := strings.Count(calls, "POST /auth/device"); n != 2 {
		t.Errorf("%d device flows, want 2 (refused, then the new client):\n%s", n, calls)
	}
	if s, err := keyring.Get(keyringService, f.srv.URL); err != nil || !strings.Contains(s, "refresh-1") {
		t.Errorf("token not in keychain: %v", err)
	}
}
