package discover

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func srvLookup(recs []*net.SRV, err error) LookupSRV {
	return func(_ context.Context, service, proto, name string) (string, []*net.SRV, error) {
		return "_" + service + "._" + proto + "." + name, recs, err
	}
}

var notFound = srvLookup(nil, &net.DNSError{Err: "no such host", IsNotFound: true})

// tlsWeb serves handler for every https host: all dials go to one TLS test server.
func tlsWeb(t *testing.T, handler http.HandlerFunc) *http.Client {
	ts := httptest.NewTLSServer(handler)
	t.Cleanup(ts.Close)
	tr := ts.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, ts.Listener.Addr().String())
	}
	return &http.Client{Transport: tr}
}

func TestDomain(t *testing.T) {
	for in, want := range map[string]string{"bob@Example.COM": "example.com", "a@mail.fluyo.test": "mail.fluyo.test"} {
		if got, err := Domain(in); err != nil || got != want {
			t.Errorf("Domain(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "bob", "@example.com", "bob@", "bob@localhost", "bob@evil.com/x", "bob@a.com:8443", "bob@-a.com"} {
		if _, err := Domain(in); err == nil {
			t.Errorf("Domain(%q) accepted", in)
		}
	}
}

func TestFindSRV(t *testing.T) {
	for port, want := range map[uint16]string{443: "https://jmap.example.com", 8443: "https://jmap.example.com:8443"} {
		lookup := srvLookup([]*net.SRV{{Target: "jmap.example.com.", Port: port}}, nil)
		in, err := Find(context.Background(), lookup, http.DefaultClient, "example.com")
		if err != nil || in.Server != want || in.Source != "DNS SRV _jmap._tcp.example.com" || len(in.Attempts) != 1 {
			t.Errorf("port %d: %+v, %v", port, in, err)
		}
	}
	if _, err := SRV(context.Background(), srvLookup([]*net.SRV{{Target: ".", Port: 0}}, nil), "example.com"); err == nil {
		t.Error(`target "." accepted`)
	}
}

func TestFindWellKnown(t *testing.T) {
	hc := tlsWeb(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "mail.example.com" && r.URL.Path == "/.well-known/jmap" {
			http.Redirect(w, r, "https://mail.example.com:8443/jmap/session", http.StatusTemporaryRedirect)
			return
		}
		http.NotFound(w, r)
	})
	in, err := Find(context.Background(), notFound, hc, "example.com")
	if err != nil || in.Server != "https://mail.example.com:8443" || in.Source != "https://mail.example.com/.well-known/jmap" {
		t.Fatalf("%+v, %v", in, err)
	}
	want := []Attempt{
		{"DNS SRV _jmap._tcp.example.com", "no record"},
		{"https://example.com/.well-known/jmap", "HTTP 404"},
		{"https://mail.example.com/.well-known/jmap", "found https://mail.example.com:8443"},
	}
	for i, a := range want {
		if in.Attempts[i] != a {
			t.Errorf("attempt %d = %+v, want %+v", i, in.Attempts[i], a)
		}
	}
}

func TestFindNothing(t *testing.T) {
	hc := tlsWeb(t, http.NotFound)
	_, err := Find(context.Background(), notFound, hc, "example.com")
	if err == nil {
		t.Fatal("found an instance in nothing")
	}
	for _, s := range []string{"example.com", "_jmap._tcp.example.com", "https://example.com/.well-known/jmap", "https://mail.example.com/.well-known/jmap", "--server"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q does not name %q", err, s)
		}
	}
	// A DNS failure other than "not found" is reported as it is.
	if _, err := SRV(context.Background(), srvLookup(nil, errors.New("timeout")), "example.com"); err == nil || err.Error() != "timeout" {
		t.Errorf("SRV error = %v", err)
	}
}

func TestDistribution(t *testing.T) {
	for _, c := range []struct{ ctx, provider, kubelet, want string }{
		{"rancher-desktop", "k3s://lima-rancher-desktop", "v1.35.5+k3s1", "Rancher Desktop"},
		{"kind-dev", "kind://docker/dev/dev-control-plane", "v1.33.0", "kind"},
		{"prod", "hcloud://123", "v1.33.0", "Hetzner Cloud"},
		{"arn:aws:eks:eu-west-1:1:cluster/x", "aws:///eu-west-1a/i-1", "v1.33.0-eks", "AWS"},
		{"edge", "", "v1.33.0+k3s1", "k3s"},
		{"mystery", "", "v1.33.0", "unknown"},
	} {
		if got := Distribution(c.ctx, c.provider, c.kubelet); got != c.want {
			t.Errorf("Distribution(%q, %q, %q) = %q, want %q", c.ctx, c.provider, c.kubelet, got, c.want)
		}
	}
}

func TestAITools(t *testing.T) {
	home := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".claude.json", `{"projects":{"/src/x":{"mcpServers":{"fluyo":{"command":"fluyo"}}}}}`)
	write(".cursor/mcp.json", `{"mcpServers":{"other":{}}}`)
	write(".codex/config.toml", "model = \"x\"\n\n[mcp_servers.fluyo]\ncommand = \"fluyo\"\n")
	write(".config/Code/User/settings.json", `{}`)
	got := map[string]Tool{}
	for _, tl := range AITools(home, "linux") {
		got[tl.Name] = tl
	}
	for name, want := range map[string][2]bool{
		"Claude Code": {true, true}, "Claude Desktop": {false, false}, "Cursor": {true, false},
		"Codex CLI": {true, true}, "VS Code": {true, false},
	} {
		if tl := got[name]; tl.Present != want[0] || tl.Registered != want[1] {
			t.Errorf("%s: %+v, want present=%v registered=%v", name, tl, want[0], want[1])
		}
	}
}

func TestRunners(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"llama3"},{"name":"qwen"}]}`))
		case "/v1/models":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"m"}]}`))
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	if r := Ollama(ctx, srv.Client(), srv.URL); r.Err != nil || r.Models != 2 {
		t.Errorf("Ollama: %+v", r)
	}
	if r := LMStudio(ctx, srv.Client(), srv.URL); r.Err != nil || r.Models != 1 {
		t.Errorf("LM Studio: %+v", r)
	}
	if r := Ollama(ctx, srv.Client(), "http://127.0.0.1:1"); r.Err == nil {
		t.Error("closed port reported reachable")
	}
}
