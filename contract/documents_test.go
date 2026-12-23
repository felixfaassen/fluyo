//go:build contract

package contract

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/documents"
)

// FLUYO_DOCUMENTS is Collabora Online as the browser reaches it (deploy/collabora/, NodePort 31980).
var documentsBase = env("FLUYO_DOCUMENTS", "http://127.0.0.1:31980")

// TestDocumentsContract proves, against an instance installed with `fluyo upgrade --documents`,
// that Collabora's WOPI discovery offers editing for docx, xlsx and pptx at addresses the browser
// reaches, and that the deployed API runs with browser editing on.
func TestDocumentsContract(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	d, err := documents.New(documentsBase, nil).Discovery(ctx)
	if err != nil {
		t.Fatalf("Collabora on %s (fluyo upgrade --documents): %v", documentsBase, err)
	}
	for _, ext := range []string{"docx", "xlsx", "pptx"} {
		u, ok := d.URL(ext, "edit")
		// server_name in deploy/collabora/collabora.yaml: the editor's address is the NodePort, not the Service.
		if !ok || !strings.HasPrefix(u, documentsBase+"/browser/") {
			t.Errorf("edit %s: %q %v", ext, u, ok)
		}
	}
	t.Log("OK Collabora's discovery edits docx, xlsx and pptx on " + documentsBase)

	// The API's start line names its documents setting (FLUYO_DOCUMENTS_URL from ConfigMap fluyo-instance).
	out, err := exec.CommandContext(ctx, "kubectl", "--context", kubeContext, "-n", "fluyo", "logs", "deploy/fluyo").Output() //nolint:gosec // G204: fixed program, the context is the test's own setting
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "documents on http://collabora:9980") {
		t.Fatalf("the deployed API does not run with documents on:\n%s", out)
	}
	t.Log("OK the deployed API runs with documents on")
}
