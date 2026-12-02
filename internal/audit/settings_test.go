package audit

import (
	"path/filepath"
	"testing"
)

func TestSettingsPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := OpenSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Get("bob@x.test").MCP {
		t.Fatal("MCP is on by default")
	}
	if err := s.Put("bob@x.test", Setting{MCP: true}); err != nil {
		t.Fatal(err)
	}
	s, err = OpenSettings(path)
	if err != nil || !s.Get("bob@x.test").MCP || s.Get("alice@x.test").MCP {
		t.Fatalf("after reopen: %v %+v %+v", err, s.Get("bob@x.test"), s.Get("alice@x.test"))
	}
}
