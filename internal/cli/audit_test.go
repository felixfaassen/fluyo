package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

func TestAuditAndAgentCommands(t *testing.T) {
	f, h := setup(t)
	if err := saveToken(f.srv.URL, oidc.Token{AccessToken: "tok", Expiry: h.clock.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if code := h.run("agent", "list"); code != 1 || !strings.Contains(h.err.String(), "--api <url>") {
		t.Fatalf("no API configured: exit %d %s", code, h.err.String())
	}
	if err := config.Save(config.Config{Server: f.srv.URL, Clients: map[string]string{f.srv.URL: "cli-client"}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLUYO_AGENT", "triager")
	var got []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.String()+" "+string(b))
		if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("Fluyo-Client") != "cli" || r.Header.Get("Fluyo-Agent") != "triager" {
			t.Errorf("headers: %v", r.Header)
		}
		switch {
		case r.URL.Path == "/api/v1/audit":
			_, _ = w.Write([]byte(`{"items":[{"time":"2026-12-02T16:00:00Z","actor":"bob@x.test","agent":"triager","onBehalfOf":"bob@x.test",` +
				`"client":"cli","operation":"send-message","status":403,"prev":"","hash":"h"}]}`))
		case r.Method == http.MethodPut:
			_, _ = w.Write([]byte(`{"name":"triager","allow":["list-stream","read-message"],"client":"c1"}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusUnauthorized)
		default:
			_, _ = w.Write([]byte(`{"items":[{"name":"triager","allow":["list-stream"],"client":"c1"}]}`))
		}
	}))
	defer api.Close()

	if code := h.run("audit", "--api", api.URL, "--operation", "send-message", "--json"); code != 0 {
		t.Fatalf("audit: exit %d %s", code, h.err.String())
	}
	var items []map[string]any
	if err := json.Unmarshal(h.out.Bytes(), &items); err != nil || len(items) != 1 || items[0]["status"] != 403.0 {
		t.Fatalf("audit --json: %v %s", err, h.out.String())
	}
	if code := h.run("audit", "--api", api.URL); code != 0 || !strings.Contains(h.out.String(), "OPERATION") ||
		!strings.Contains(h.out.String(), "send-message") {
		t.Fatalf("audit table: %d %s", code, h.out.String())
	}
	if code := h.run("agent", "grant", "triager", "--api", api.URL, "--allow", "list-stream, read-message", "--client", "c1"); code != 0 ||
		!strings.Contains(h.out.String(), "list-stream, read-message") {
		t.Fatalf("grant: %d %s %s", code, h.out.String(), h.err.String())
	}
	if code := h.run("agent", "grant", "triager", "--api", api.URL, "--allow", "x"); code != 2 {
		t.Fatalf("grant without --client: %d", code)
	}
	if code := h.run("agent", "grant", "triager", "--api", api.URL, "--allow", "x", "--client", "cli-client"); code != 2 ||
		!strings.Contains(h.err.String(), "own client") {
		t.Fatalf("grant on the CLI's client: %d %s", code, h.err.String())
	}
	if code := h.run("agent", "list", "--api", api.URL); code != 0 || !strings.Contains(h.out.String(), "triager") {
		t.Fatalf("list: %d %s", code, h.out.String())
	}
	if code := h.run("agent", "revoke", "triager", "--api", api.URL); code != 1 || !strings.Contains(h.err.String(), "fluyo login") {
		t.Fatalf("revoke on 401: %d %s", code, h.err.String())
	}
	want := []string{
		"GET /api/v1/audit?limit=50&operation=send-message ",
		"GET /api/v1/audit?limit=50 ",
		`PUT /api/v1/agents/triager {"allow":["list-stream","read-message"],"client":"c1"}`,
		"GET /api/v1/agents ",
		"DELETE /api/v1/agents/triager ",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
