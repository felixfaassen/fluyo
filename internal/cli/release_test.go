package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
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
	manifest, err := os.ReadFile(filepath.Join("..", "..", "deploy", "stalwart", "stalwart.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := regexp.MustCompile(`image: (\S+@sha256:[0-9a-f]{64})`).FindSubmatch(manifest)
	if want == nil {
		t.Fatal("no pinned image in stalwart.yaml")
	}
	if v.Version != "dev" || len(v.Engines) != 2 || v.Engines[0] != (engine{"fluyo", devImage}) ||
		v.Engines[1] != (engine{"stalwart", string(want[1])}) {
		t.Errorf("got %+v, want fluyo %s and stalwart %s", v, devImage, want[1])
	}
}

// A release build pins the API image to its own version.
func TestAPIImagePinned(t *testing.T) {
	defer func(v string) { Version = v }(Version)
	Version = "v1.2.3"
	es, err := engines()
	if err != nil || es[0] != (engine{"fluyo", "ghcr.io/felixfaassen/fluyo:v1.2.3"}) {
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
	if !strings.Contains(out, "v1.2.1@sha256:old") || !strings.Contains(out, es[0].Image) {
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
