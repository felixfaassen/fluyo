package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/felixfaassen/fluyo/internal/config"
)

// TestAppPassword: each fluyo app-password command signs in once more, as a client of its own
// registered for the security scope, uses that token, and revokes it; the token of fluyo login
// stays as it was.
func TestAppPassword(t *testing.T) {
	f, h := setup(t)
	if code := h.run("login", "--server", f.srv.URL); code != 0 {
		t.Fatalf("login exit %d: %s", code, h.err.String())
	}
	stored, _ := keyring.Get(keyringService, f.srv.URL)

	f.next = "swc1.security-client"
	f.calls = nil
	if code := h.run("app-password", "new", "Office on the laptop", "--api", f.srv.URL); code != 0 {
		t.Fatalf("new exit %d: %s", code, h.err.String())
	}
	if out := h.out.String(); !strings.Contains(out, "Password:  app_s3cret") || !strings.Contains(out, "User name: bob@example.com") ||
		!strings.Contains(out, "fluyo app-password remove ap2") || f.op != "CreateAppPassword Office on the laptop" {
		t.Errorf("new printed %q, ran %q", out, f.op)
	}
	if !strings.Contains(h.err.String(), "for this command only") || !strings.Contains(h.out.String()+h.err.String(), "LC9L-B6UA") {
		t.Errorf("no sign-in shown: %q", h.err.String())
	}
	for _, c := range []string{"POST /auth/register", "POST /auth/device", "POST /auth/revoke"} {
		if !slices.Contains(f.calls, c) {
			t.Errorf("no %s in %v", c, f.calls)
		}
	}
	cfg, _ := config.Load()
	if cfg.SecurityClients[f.srv.URL] != "swc1.security-client" || cfg.Clients[f.srv.URL] != "swc1.test-client" {
		t.Errorf("clients: %+v %+v", cfg.Clients, cfg.SecurityClients)
	}
	if now, _ := keyring.Get(keyringService, f.srv.URL); now != stored {
		t.Error("the one-off sign-in replaced the token of fluyo login")
	}

	// The registered client is used again; no second registration.
	f.calls = nil
	if code := h.run("app-password", "list", "--api", f.srv.URL); code != 0 {
		t.Fatalf("list exit %d: %s", code, h.err.String())
	}
	if !strings.Contains(h.out.String(), "ap1") || !strings.Contains(h.out.String(), "Phone (DAVx5)") || slices.Contains(f.calls, "POST /auth/register") {
		t.Errorf("list %q, calls %v", h.out.String(), f.calls)
	}

	if code := h.run("app-password", "remove", "ap1", "--api", f.srv.URL); code != 0 || !strings.Contains(h.out.String(), "Revoked app password ap1") {
		t.Fatalf("remove exit %d: %s %s", code, h.out.String(), h.err.String())
	}
	if code := h.run("app-password", "remove", "nope", "--api", f.srv.URL); code != 1 {
		t.Errorf("remove of an unknown id: exit %d", code)
	}
	if code := h.run("app-password", "new", "--api", f.srv.URL); code != 2 {
		t.Errorf("new without a device: exit %d", code)
	}
}
