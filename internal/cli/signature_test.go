package cli

import (
	"strings"
	"testing"
)

// TestSignatureCommands: a person fills in a field, sees the result, and may not set the
// signature for everyone when serve names no admins.
func TestSignatureCommands(t *testing.T) {
	_, h := loggedIn(t)
	if code := h.run("signature", "show"); code != 0 || !strings.Contains(h.err.String(), "No signature") {
		t.Fatalf("show without a template: exit %d %q %q", code, h.out.String(), h.err.String())
	}
	if code := h.run("signature", "fields", "set", "--role", "Consultant"); code != 0 || !strings.Contains(h.out.String(), "Saved") {
		t.Fatalf("fields set: exit %d %s %s", code, h.out.String(), h.err.String())
	}
	h.app.in = strings.NewReader("{name}\n{role}\n")
	if code := h.run("admin", "signature", "set"); code == 0 || !strings.Contains(h.err.String(), "only a Fluyo admin") {
		t.Errorf("admin set by a non-admin: exit %d %q", code, h.err.String())
	}
	if code := h.run("signature", "show", "--html"); code != 0 || !strings.Contains(h.err.String(), "No HTML signature") {
		t.Errorf("show --html without one: exit %d %q", code, h.err.String())
	}
	h.app.in = strings.NewReader(`{"mode":"code","code":"<b>{name}</b>"}`)
	if code := h.run("admin", "signature", "set", "--html"); code == 0 || !strings.Contains(h.err.String(), "only a Fluyo admin") {
		t.Errorf("admin set --html by a non-admin: exit %d %q", code, h.err.String())
	}
	h.app.in = strings.NewReader(`not json`)
	if code := h.run("admin", "signature", "set", "--html"); code == 0 || !strings.Contains(h.err.String(), "is JSON") {
		t.Errorf("admin set --html with bad JSON: exit %d %q", code, h.err.String())
	}
	if code := h.run("signature", "nonsense"); code != 2 {
		t.Errorf("unknown verb: exit %d", code)
	}
}
