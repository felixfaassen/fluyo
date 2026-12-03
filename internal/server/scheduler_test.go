package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// fakeAccount holds reminders by message id and returns the due ones, as mail.ReturnDue does.
type fakeAccount struct {
	due     map[string]time.Time
	refused bool
}

func (a *fakeAccount) ReturnDue(_ context.Context, now time.Time) ([]mail.Returned, error) {
	if a.refused {
		return nil, jmap.ErrUnauthorized
	}
	var out []mail.Returned
	for id, at := range a.due {
		if !at.After(now) {
			out = append(out, mail.Returned{Old: id, New: id + "-back"})
			delete(a.due, id)
		}
	}
	return out, nil
}

func TestSchedulerKeyAndReturn(t *testing.T) {
	f := &fake{}
	c := config(t, f)
	dir := t.TempDir()
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	accounts := map[string]*fakeAccount{"key-secret": {due: map[string]time.Time{}}}
	open := func(key string) Returner { return accounts[key] }
	path := filepath.Join(dir, "scheduler.json")
	var err error
	if c.Scheduler, err = OpenScheduler(path, open, c.Log, clock); err != nil {
		t.Fatal(err)
	}

	// Two reminders from bob through an agent's client: one key, created on the first.
	for _, id := range []string{"m1", "m2"} {
		if rec := call(c, "PUT", "/api/v1/mail/messages/"+id+"/remind", "tok", `{"at":"2099-01-01T00:00:00Z"}`,
			map[string]string{HeaderClient: "mcp"}); rec.Code != 204 {
			t.Fatalf("put-remind %s: %d %s", id, rec.Code, rec.Body)
		}
	}
	if n := strings.Count(strings.Join(f.calls, " "), "SchedulerKey"); n != 1 {
		t.Fatalf("SchedulerKey called %d times: %q", n, f.calls)
	}
	if rec := call(c, "PUT", "/api/v1/mail/messages/m1/remind", "tok", `{"at":"2001-01-01T00:00:00Z"}`, nil); rec.Code != 400 {
		t.Errorf("a time in the past: %d, want 400", rec.Code)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("keys file: %v %v", st, err)
	}

	// A restart reads the key back; the scheduler returns what is due and leaves the rest.
	accounts["key-secret"].due = map[string]time.Time{"m1": now.Add(-time.Minute), "m2": now.Add(time.Hour)}
	s2, err := OpenScheduler(path, open, c.Log, clock)
	if err != nil {
		t.Fatal(err)
	}
	s2.Tick(context.Background())
	if _, ok := accounts["key-secret"].due["m2"]; !ok || len(accounts["key-secret"].due) != 1 {
		t.Fatalf("after the first tick: %v", accounts["key-secret"].due)
	}
	now = now.Add(time.Hour)
	s2.Tick(context.Background())
	if len(accounts["key-secret"].due) != 0 {
		t.Fatalf("m2 did not come back: %v", accounts["key-secret"].due)
	}

	entries, err := c.Log.Entries(func(audit.Entry) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	var ops []string
	for i := len(entries) - 1; i >= 0; i-- { // oldest first
		e := entries[i]
		ops = append(ops, e.Operation+" "+e.Client+" "+e.Actor+" "+strings.Join(e.Targets, ","))
	}
	want := []string{
		"create-scheduler-key mcp bob@x.test ",
		"put-remind mcp bob@x.test m1",
		"put-remind mcp bob@x.test m2",
		"put-remind api bob@x.test m1",
		"return-remind scheduler bob@x.test m1,m1-back",
		"return-remind scheduler bob@x.test m2,m2-back",
	}
	if strings.Join(ops, "\n") != strings.Join(want, "\n") {
		t.Errorf("audit:\n%s\nwant:\n%s", strings.Join(ops, "\n"), strings.Join(want, "\n"))
	}
	b, _ := os.ReadFile(path) //nolint:gosec // G304: the test's temp file
	if !strings.Contains(string(b), "key-secret") {
		t.Errorf("keys file lacks the key: %s", b)
	}

	// A key Stalwart refuses is dropped; the next reminder creates a new one.
	accounts["key-secret"].refused = true
	s2.Tick(context.Background())
	s3, _ := OpenScheduler(path, open, c.Log, clock)
	if len(s3.keys) != 0 {
		t.Errorf("refused key kept: %d keys", len(s3.keys))
	}
}
