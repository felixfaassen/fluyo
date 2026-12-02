package audit

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func appendN(t *testing.T, path string, n int) {
	t.Helper()
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	for i := range n {
		if err := l.Append(Entry{Time: time.Unix(int64(i), 0).UTC(), Actor: "bob@x.test", Operation: "read-message", Status: 200}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	appendN(t, path, 3)
	appendN(t, path, 1) // a reopened log continues the chain
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(bytes.NewReader(b)); err != nil {
		t.Fatalf("intact log: %v", err)
	}
	lines := strings.SplitAfter(string(b), "\n")
	if len(lines) != 5 || lines[4] != "" {
		t.Fatalf("want 4 lines, got %q", lines)
	}
	for name, tampered := range map[string]string{
		"edited":        lines[0] + strings.Replace(lines[1], "bob@", "eve@", 1) + lines[2] + lines[3],
		"removed":       lines[0] + lines[2] + lines[3],
		"first removed": lines[1] + lines[2] + lines[3],
		"reordered":     lines[0] + lines[2] + lines[1] + lines[3],
		"garbage":       lines[0] + "x\n" + lines[1],
	} {
		if err := Verify(strings.NewReader(tampered)); !errors.Is(err, ErrBroken) {
			t.Errorf("%s: Verify = %v, want ErrBroken", name, err)
		}
		p := filepath.Join(t.TempDir(), "audit.jsonl")
		_ = os.WriteFile(p, []byte(tampered), 0o600)
		if _, err := Open(p); !errors.Is(err, ErrBroken) {
			t.Errorf("%s: Open = %v, want ErrBroken", name, err)
		}
	}
}

func TestEntriesNewestFirst(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"a", "b", "c"} {
		_ = l.Append(Entry{Operation: op})
	}
	got, err := l.Entries(func(e Entry) bool { return e.Operation != "b" })
	if err != nil || len(got) != 2 || got[0].Operation != "c" || got[1].Operation != "a" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestAppendFailureStopsTheLog(t *testing.T) {
	l, err := Open(filepath.Join(t.TempDir(), "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	_ = l.f.Close() // every write now fails
	if err := l.Append(Entry{}); err == nil || l.Err() == nil {
		t.Fatal("append to a closed file succeeded")
	}
	if err := l.Append(Entry{}); err == nil {
		t.Fatal("a failed log accepted a later entry")
	}
}

func TestGrants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grants.json")
	g, err := OpenGrants(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Put("bob", Grant{Name: "triager", Allow: []string{"list-stream"}, Client: "c1"}); err != nil {
		t.Fatal(err)
	}
	g, err = OpenGrants(path) // survives a restart
	if err != nil {
		t.Fatal(err)
	}
	if gr, ok := g.Get("bob", "triager"); !ok || !gr.Allows("list-stream") || gr.Allows("send-message") {
		t.Fatalf("grant: %+v %v", gr, ok)
	}
	if _, ok := g.Get("alice", "triager"); ok {
		t.Fatal("a grant belongs to the person who made it")
	}
	if gr, ok := g.ByClient("bob", "c1"); !ok || gr.Name != "triager" {
		t.Fatalf("ByClient: %+v %v", gr, ok)
	}
	if _, ok := g.ByClient("bob", ""); ok {
		t.Fatal("an empty client id matched")
	}
	if ok, err := g.Delete("bob", "triager"); !ok || err != nil || len(g.List("bob")) != 0 {
		t.Fatalf("Delete: %v %v %v", ok, err, g.List("bob"))
	}
}
