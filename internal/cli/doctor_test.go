package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// aiFixtures are config files of every AI tool doctor knows, with a stand-in secret each.
var aiFixtures = map[string]string{
	".claude.json": `{"oauthAccount":{"emailAddress":"x@example.com"},"mcpServers":{"other":{"env":{"TOKEN":"stand-in-secret"}}}}`,
	"Library/Application Support/Claude/claude_desktop_config.json": `{"mcpServers":{"other":{"env":{"KEY":"stand-in-secret"}}}}`,
	".cursor/mcp.json":   `{"mcpServers":{}}`,
	".codex/config.toml": "[mcp_servers.other]\ncommand = \"x\"\nenv = { KEY = \"stand-in-secret\" }\n",
	"Library/Application Support/Code/User/mcp.json": `{"servers":{}}`,
	".kube/config": "apiVersion: v1\nkind: Config\n",
}

func snapshot(t *testing.T, root string) map[string][32]byte {
	m := map[string][32]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		m[p] = sha256.Sum256(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestDiscoveryIsReadOnly runs login <address> and doctor against a home full of AI tool configs:
// only Fluyo's own config file may change, and no env value is read.
func TestDiscoveryIsReadOnly(t *testing.T) {
	f, h := setup(t)
	home := t.TempDir()
	own := filepath.Join(home, "Library", "Application Support", "fluyo", "config.json")
	t.Setenv("FLUYO_CONFIG", own)
	t.Setenv("ANTHROPIC_API_KEY", "sk-stand-in-value")
	for rel, body := range aiFixtures {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// example.com reaches the fake over TLS through --connect-to; the OIDC endpoints it
	// advertises stay on the plain fake.
	ts := httptest.NewTLSServer(http.HandlerFunc(f.serve))
	defer ts.Close()
	hc, err := httpClient([]string{"example.com:443:" + ts.Listener.Addr().String()}, true)
	if err != nil {
		t.Fatal(err)
	}
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"models":[{"name":"llama3"}]}`))
	}))
	defer ollama.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	var envAsked []string
	var kubectlCalls []string
	h.app.http = hc
	h.app.machine = machine{
		home: home, goos: "darwin",
		hasEnv: func(k string) bool { envAsked = append(envAsked, k); return k == "ANTHROPIC_API_KEY" },
		lookupSRV: func(context.Context, string, string, string) (string, []*net.SRV, error) {
			return "", nil, &net.DNSError{Err: "no such host", IsNotFound: true}
		},
		lookPath: func(string) (string, error) { return filepath.Join(home, "bin", "kubectl"), nil },
		kubectl: func(_ context.Context, args ...string) ([]byte, error) {
			a := strings.Join(args, " ")
			kubectlCalls = append(kubectlCalls, a)
			switch {
			case a == "config current-context":
				return []byte("rancher-desktop\n"), nil
			case strings.HasSuffix(a, "get --raw /api/v1/nodes?limit=1"):
				return []byte(`{"items":[{"spec":{"providerID":"k3s://x"},"status":{"nodeInfo":{"kubeletVersion":"v1.35.5+k3s1"}}}]}`), nil
			}
			return nil, errors.New("exit status 1")
		},
		probe: http.DefaultClient,
	}
	before := snapshot(t, home)

	if code := h.run("login", "bob@example.com"); code != 0 {
		t.Fatalf("login exit %d: %s", code, h.err.String())
	}
	for _, s := range []string{"DNS SRV _jmap._tcp.example.com: no record", "https://example.com/.well-known/jmap: found https://example.com", "OIDC issuer", "LC9L-B6UA"} {
		if !strings.Contains(h.out.String(), s) {
			t.Errorf("login output lacks %q:\n%s", s, h.out.String())
		}
	}

	if code := h.run("doctor", "--json", "--api", api.URL, "--ollama-url", ollama.URL, "--lmstudio-url", "http://127.0.0.1:1"); code != 0 {
		t.Fatalf("doctor exit %d: %s%s", code, h.out.String(), h.err.String())
	}
	var got []check
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	for _, c := range got {
		status[c.Section+"/"+c.Name] = c.Status
	}
	for k, want := range map[string]string{
		"Instance/config file": "ok", "Instance/API reachable": "ok", "Instance/server reachable": "ok", "Instance/OIDC discovery": "ok", "Instance/logged in": "ok",
		"Cluster/context": "ok", "Cluster/distribution": "ok", "Cluster/namespace fluyo": "missing",
		"AI tools/Claude Code": "missing", "AI tools/Claude Desktop": "missing", "AI tools/VS Code": "missing",
		"Model runners/Ollama": "ok", "Model runners/LM Studio": "missing",
		"Model runners/ANTHROPIC_API_KEY": "ok", "Model runners/OPENAI_API_KEY": "missing",
	} {
		if status[k] != want {
			t.Errorf("%s = %q, want %q", k, status[k], want)
		}
	}
	if code := h.run("doctor", "--api", api.URL); code != 0 || !strings.Contains(h.out.String(), "Rancher Desktop (kubelet v1.35.5+k3s1)") {
		t.Errorf("doctor exit %d:\n%s", code, h.out.String())
	}

	after := snapshot(t, home)
	for p, sum := range after {
		if p == own {
			continue
		}
		if old, ok := before[p]; !ok {
			t.Errorf("new file %s", p)
		} else if old != sum {
			t.Errorf("changed %s", p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			t.Errorf("removed %s", p)
		}
	}
	for _, k := range envAsked {
		if k != "ANTHROPIC_API_KEY" && k != "OPENAI_API_KEY" {
			t.Errorf("env %s asked", k)
		}
	}
	for _, c := range kubectlCalls {
		if c != "config current-context" && !strings.Contains(c, " get --raw ") {
			t.Errorf("kubectl call is no read: %s", c)
		}
	}
	if strings.Contains(h.out.String()+h.err.String(), "stand-in") {
		t.Error("a secret value reached the output")
	}
}

func TestDoctorWithoutLogin(t *testing.T) {
	_, h := setup(t)
	h.app.machine = machine{
		home: t.TempDir(), hasEnv: func(string) bool { return false },
		lookPath: func(string) (string, error) { return "", errors.New("not found") },
		probe:    http.DefaultClient,
	}
	if code := h.run("doctor", "--ollama-url", "http://127.0.0.1:1", "--lmstudio-url", "http://127.0.0.1:1"); code != 1 {
		t.Errorf("exit %d", code)
	}
	for _, s := range []string{"missing  logged in", "fluyo login <address>", "kubectl  not on PATH", "missing  API reachable"} {
		if !strings.Contains(h.out.String(), s) {
			t.Errorf("output lacks %q:\n%s", s, h.out.String())
		}
	}
}

func TestLoginUnknownDomain(t *testing.T) {
	_, h := setup(t)
	h.app.lookupSRV = func(context.Context, string, string, string) (string, []*net.SRV, error) {
		return "", nil, &net.DNSError{Err: "no such host", IsNotFound: true}
	}
	h.app.http = &http.Client{Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no route")
	}}}
	if code := h.run("login", "bob@nowhere.test"); code != 1 || !strings.Contains(h.err.String(), "no Fluyo instance found for nowhere.test") {
		t.Errorf("exit %d: %s", code, h.err.String())
	}
	if code := h.run("login", "not-an-address"); code != 1 {
		t.Errorf("bad address: exit %d", code)
	}
}
