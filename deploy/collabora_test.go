package deploy

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a file of this repo
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// deploy/collabora/ is browser editing, off until install.sh --documents: it is not part of
// deploy/, and the binary carries it. Its addresses match the others: the WOPI host it accepts is
// the API's Service, the API reaches it on its own Service port, and the browser on the NodePort
// common.sh names.
func TestCollabora(t *testing.T) {
	if slices.Contains(resources(t, "kustomization.yaml"), "collabora") {
		t.Error("deploy/kustomization.yaml installs Collabora; it is optional (install.sh --documents)")
	}
	if _, err := Files.ReadFile("collabora/collabora.yaml"); err != nil {
		t.Errorf("the binary does not carry deploy/collabora/: %v", err)
	}
	c, api, common, install := read(t, "collabora/collabora.yaml"), read(t, "fluyo/fluyo.yaml"),
		read(t, "common.sh"), read(t, "install.sh")
	for _, want := range []struct{ file, text, in string }{
		// Only the API is a WOPI host, as Collabora reaches it.
		{"collabora.yaml", "aliasgroup1: http://fluyo:8080\n", c},
		{"fluyo.yaml", "- {name: http, port: 8080, targetPort: http, nodePort: 31880}", api},
		// The browser reaches the editor on the NodePort, the API on the Service port.
		{"collabora.yaml", "server_name: 127.0.0.1:31980\n", c},
		{"collabora.yaml", "- {name: http, port: 9980, targetPort: http, nodePort: 31980}", c},
		{"common.sh", "DOCUMENTS_PORT=31980\n", common},
		{"install.sh", "DOCUMENTS_URL=http://collabora:9980\n", install},
		// Every WOPISrc names the API by its Service, the one host aliasgroup1 accepts.
		{"install.sh", "WOPI_URL=http://fluyo:8080\n", install},
		{"install.sh", `--from-literal=FLUYO_WOPI_URL="$WOPI_URL"`, install},
		// The web app, at the API's public URL, may frame the editor.
		{"collabora.yaml", "--o:net.frame_ancestors=127.0.0.1:31880\n", c},
		{"fluyo.yaml", "- --public-url=http://127.0.0.1:31880\n", api},
		// One replica, no second WOPI host or alias.
		{"collabora.yaml", "replicas: 1\n", c},
		// Jails by copying, as the pod gets no extra capabilities.
		{"collabora.yaml", "--o:mount_jail_tree=false\n", c},
		// Information level and below print WOPI URLs with their access_token.
		{"collabora.yaml", "--o:logging.level=warning\n", c},
		{"collabora.yaml", "--o:logging.level_startup=warning\n", c},
		{"collabora.yaml", "--o:logging.most_verbose_level_settable_from_client=warning\n", c},
	} {
		if !strings.Contains(want.in, want.text) {
			t.Errorf("%s lacks %q", want.file, want.text)
		}
	}
	if strings.Contains(c, "aliasgroup2") {
		t.Error("collabora.yaml allows a second WOPI host")
	}
}
