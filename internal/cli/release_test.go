package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The digest fluyo version reports is the one in the manifest on disk.
func TestVersionJSON(t *testing.T) {
	_, h := setup(t)
	if code := h.run("version", "--json"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.err.String())
	}
	var v struct {
		Version string   `json:"version"`
		Engines []engine `json:"engines"`
	}
	if err := json.Unmarshal(h.out.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	want := []engine{{"collabora", pinned(t, "collabora")}, {"fluyo", devImage}, {"stalwart", pinned(t, "stalwart")}}
	if v.Version != "dev" || !slices.Equal(v.Engines, want) {
		t.Errorf("got %+v, want %+v", v, want)
	}
}

// pinned reads the image of deploy/<name>/<name>.yaml, which must carry a digest.
func pinned(t *testing.T, name string) string {
	t.Helper()
	manifest, err := os.ReadFile(filepath.Join("..", "..", "deploy", name, name+".yaml")) //nolint:gosec // G304: a file of this repo
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`image: (\S+@sha256:[0-9a-f]{64})`).FindSubmatch(manifest)
	if m == nil {
		t.Fatalf("no pinned image in %s.yaml", name)
	}
	return string(m[1])
}

// api returns the API's entry among the engines.
func api(t *testing.T, es []engine) engine {
	t.Helper()
	for _, e := range es {
		if e.Name == "fluyo" {
			return e
		}
	}
	t.Fatalf("no fluyo engine in %+v", es)
	return engine{}
}

// A release build pins the API image to its own version.
func TestAPIImagePinned(t *testing.T) {
	defer func(v string) { Version = v }(Version)
	Version = "v1.2.3"
	es, err := engines()
	if err != nil || api(t, es) != (engine{"fluyo", "ghcr.io/felixfaassen/fluyo:v1.2.3"}) {
		t.Fatalf("%v %+v", err, es)
	}
}

// A declined prompt shows both digests and runs nothing after the read-only kubectl call.
func TestUpgradeDeclined(t *testing.T) {
	_, h := setup(t)
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	fake := "#!/bin/sh\necho \"$*\" >>" + log + "\necho 'stalwart docker.io/stalwartlabs/stalwart:v1.2.1@sha256:old'\n"
	if err := os.WriteFile(filepath.Join(bin, "kubectl"), []byte(fake), 0o755); err != nil { //nolint:gosec // test executable
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	h.app.in = strings.NewReader("n\n")
	if code := h.run("upgrade", "--context", "test-ctx"); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	es, err := engines()
	if err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	if !strings.Contains(out, "v1.2.1@sha256:old") || !strings.Contains(out, api(t, es).Image) {
		t.Errorf("current and target not shown:\n%s", out)
	}
	if !strings.Contains(h.err.String(), "nothing changed") {
		t.Errorf("stderr %q", h.err.String())
	}
	calls, _ := os.ReadFile(log)
	if got := string(calls); strings.Count(got, "--context") != 1 || !strings.HasPrefix(got, "--context test-ctx -n fluyo get deploy") {
		t.Errorf("kubectl calls: %q", got)
	}
}

// fakeBin puts executables named after the keys of scripts first on the PATH.
func fakeBin(t *testing.T, scripts map[string]string) {
	t.Helper()
	bin := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil { //nolint:gosec // test executable
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// --documents and --no-documents reach install.sh and smoke-test.sh; both at once is a usage error.
func TestUpgradeDocuments(t *testing.T) {
	for _, flag := range []string{"--documents", "--no-documents"} {
		_, h := setup(t)
		log := filepath.Join(t.TempDir(), "calls")
		fakeBin(t, map[string]string{"kubectl": "exit 0\n", "sh": "echo \"$*\" >>" + log + "\n"})
		if code := h.run("upgrade", "--yes", "--context", "test-ctx", flag); code != 0 {
			t.Fatalf("%s: exit %d: %s", flag, code, h.err.String())
		}
		calls, _ := os.ReadFile(log)
		lines := strings.Split(strings.TrimSpace(string(calls)), "\n")
		if len(lines) != 2 || !strings.HasSuffix(lines[0], "/install.sh --context test-ctx "+flag) ||
			!strings.HasSuffix(lines[1], "/smoke-test.sh --context test-ctx "+flag) {
			t.Errorf("%s: scripts run as %q", flag, lines)
		}
	}
	_, h := setup(t)
	fakeBin(t, map[string]string{"kubectl": "exit 0\n", "sh": "exit 0\n"})
	if code := h.run("upgrade", "--yes", "--documents", "--no-documents"); code != 2 {
		t.Fatalf("both flags: exit %d", code)
	}
}
