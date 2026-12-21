package audit

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/felixfaassen/fluyo/internal/calendar"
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

// Two writers of the Org entry at once, the booking policy and the signature, keep each other's field.
func TestSettingsUpdateKeepsOtherFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := OpenSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := s.Update(Org, func(v *Setting) { v.Signature = fmt.Sprintf("{name} %d", i) }); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := s.Update(Org, func(v *Setting) { v.BookingPolicy = &calendar.Policy{Allowed: true, Ahead: 7 + i} }); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	s, err = OpenSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if v := s.Get(Org); v.Signature == "" || v.BookingPolicy == nil {
		t.Fatalf("a writer lost the other's field: %+v", v)
	}
}
