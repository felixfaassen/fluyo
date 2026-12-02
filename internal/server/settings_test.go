package server

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/audit"
)

func TestMCPSetting(t *testing.T) {
	c := config(t, &fake{})
	var err error
	if c.Settings, err = audit.OpenSettings(filepath.Join(t.TempDir(), "settings.json")); err != nil {
		t.Fatal(err)
	}
	get := func(tok string) string {
		return strings.TrimSpace(call(c, "GET", "/api/v1/settings/mcp", tok, "", nil).Body.String())
	}
	if got := get("tok"); got != `{"enabled":false}` {
		t.Fatalf("default: %s", got)
	}
	if rec := call(c, "PUT", "/api/v1/settings/mcp", "tok", `{"enabled":true}`, nil); rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	if got := get("tok"); got != `{"enabled":true}` || !c.MCPEnabled("bob@x.test") {
		t.Fatalf("after put: %s", got)
	}
	if got := get("alice"); got != `{"enabled":false}` || c.MCPEnabled("alice@x.test") {
		t.Fatalf("another person: %s", got)
	}
}
