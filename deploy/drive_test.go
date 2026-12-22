package deploy

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// resources lists the entries under resources: in a kustomization file.
func resources(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a file of this repo
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	in := false
	for _, l := range strings.Split(string(b), "\n") {
		switch {
		case strings.HasPrefix(l, "resources:"):
			in = true
		case in && strings.HasPrefix(l, "  - "):
			out = append(out, strings.TrimPrefix(l, "  - "))
		case in:
			in = false
		}
	}
	return out
}

// deploy/drive/ is the instance with the drive on: it lists every resource of deploy/, so an
// instance does not lose a service when the drive is switched on.
func TestDriveOverlayHasEveryResource(t *testing.T) {
	base, drive := resources(t, "kustomization.yaml"), resources(t, "drive/kustomization.yaml")
	if len(base) == 0 {
		t.Fatal("deploy/kustomization.yaml lists no resources")
	}
	for _, r := range base {
		if !slices.Contains(drive, "../"+r) {
			t.Errorf("deploy/drive/kustomization.yaml lacks ../%s", r)
		}
	}
	if !slices.Contains(drive, "volume.yaml") {
		t.Error("deploy/drive/kustomization.yaml lacks the volume")
	}
	if _, err := Files.ReadFile("drive/api.yaml"); err != nil {
		t.Errorf("the binary does not carry deploy/drive/: %v", err)
	}
}
