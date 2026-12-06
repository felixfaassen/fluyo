package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
	due      map[string]time.Time
	refused  bool
	fail     error           // what ReturnDue reports after returning the due ones
	followed []mail.Followed // what the next Follow reports
	splits   int             // SplitNew calls
}

func (a *fakeAccount) Follow(context.Context, time.Time) ([]mail.Followed, error) {
	out := a.followed
	a.followed = nil
	return out, nil
}

func (a *fakeAccount) SplitNew(context.Context, time.Time) (int, error) {
	a.splits++
	return 0, nil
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
	return out, a.fail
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
	s := newStalwart(t)
	c.Web = &Web{
		HTTP: s.Client(), Server: s.URL, PublicURL: "https://fluyo.test", ClientFile: filepath.Join(dir, "web-client.json"),
		Who: c.Who, Now: time.Now,
	}
	mux, _ := New(c)
	b := &browser{h: mux, cookies: map[string]*http.Cookie{}}
	signIn(t, b, "good")
	web := map[string]string{HeaderClient: "web"}
	remind := `{"ids":["m1"],"at":"2099-01-01T00:00:00Z"}`

	// Before the first web reminder, an agent's reminder asks for the web app and creates no key.
	if rec := call(c, "PUT", "/api/v1/mail/conversations/remind", "tok", remind, map[string]string{HeaderClient: "mcp"}); rec.Code != 409 ||
		!strings.Contains(rec.Body.String(), "Set your first reminder in the web app") {
		t.Fatalf("agent before the key: %d %s", rec.Code, rec.Body)
	}
	// A web session from before the security scope: Stalwart refuses the key, the web app asks to sign in again.
	f.err = mail.ErrForbidden
	if rec := b.do("PUT", "/api/v1/mail/conversations/remind", web, remind); rec.Code != 403 {
		t.Fatalf("web without the scope: %d %s", rec.Code, rec.Body)
	}
	f.err = nil

	// Two reminders from bob in the web app: one key, created on the first; then the agent may.
	for _, id := range []string{"m1", "m2"} {
		if rec := b.do("PUT", "/api/v1/mail/conversations/remind", web, `{"ids":["`+id+`"],"at":"2099-01-01T00:00:00Z"}`); rec.Code != 200 {
			t.Fatalf("put-remind %s: %d %s", id, rec.Code, rec.Body)
		}
	}
	if rec := call(c, "PUT", "/api/v1/mail/conversations/remind", "tok", `{"ids":["m2"],"at":"2099-01-01T00:00:00Z"}`, map[string]string{HeaderClient: "mcp"}); rec.Code != 200 {
		t.Fatalf("agent after the key: %d %s", rec.Code, rec.Body)
	}
	if n := strings.Count(strings.Join(f.calls, " "), "SchedulerKey"); n != 2 {
		t.Fatalf("SchedulerKey called %d times, want the refused one and one more: %q", n, f.calls)
	}
	if rec := call(c, "PUT", "/api/v1/mail/conversations/remind", "tok", `{"ids":["m1"],"at":"2001-01-01T00:00:00Z"}`, nil); rec.Code != 400 {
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
	accounts["key-secret"].followed = []mail.Followed{{Rule: "end-remind", IDs: []string{"a1"}}, {Rule: "follow-keep", IDs: []string{"k3", "k4"}}}
	now = now.Add(time.Hour)
	s2.Tick(context.Background())
	if len(accounts["key-secret"].due) != 0 {
		t.Fatalf("m2 did not come back: %v", accounts["key-secret"].due)
	}
	// A reminder that keeps failing to return does not hold up Follow.
	accounts["key-secret"].fail = errors.New("import m3: overQuota")
	accounts["key-secret"].followed = []mail.Followed{{Rule: "follow-to-reply", IDs: []string{"r1"}}}
	s2.Tick(context.Background())
	accounts["key-secret"].fail = nil
	if got := accounts["key-secret"].splits; got != 3 {
		t.Errorf("every tick splits new newsletters, also when a reminder fails: %d splits in 3 ticks", got)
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
		"put-remind mcp bob@x.test m1",
		"create-scheduler-key web bob@x.test ",
		"put-remind web bob@x.test m1",
		"create-scheduler-key web bob@x.test ",
		"put-remind web bob@x.test m1",
		"put-remind web bob@x.test m2",
		"put-remind mcp bob@x.test m2",
		"put-remind api bob@x.test m1",
		"return-remind scheduler bob@x.test m1,m1-back",
		"return-remind scheduler bob@x.test m2,m2-back",
		"end-remind scheduler bob@x.test a1",
		"follow-keep scheduler bob@x.test k3,k4",
		"follow-to-reply scheduler bob@x.test r1",
	}
	if strings.Join(ops, "\n") != strings.Join(want, "\n") {
		t.Errorf("audit:\n%s\nwant:\n%s", strings.Join(ops, "\n"), strings.Join(want, "\n"))
	}
	keys, _ := os.ReadFile(path) //nolint:gosec // G304: the test's temp file
	if !strings.Contains(string(keys), "key-secret") {
		t.Errorf("keys file lacks the key: %s", keys)
	}

	// A key Stalwart refuses is dropped; the next reminder creates a new one.
	accounts["key-secret"].refused = true
	s2.Tick(context.Background())
	s3, _ := OpenScheduler(path, open, c.Log, clock)
	if len(s3.keys) != 0 {
		t.Errorf("refused key kept: %d keys", len(s3.keys))
	}
}

// Without a scheduler key, reading a list applies Follow, and each change is a scheduler entry.
func TestFollowOnList(t *testing.T) {
	f := &fake{followed: []mail.Followed{{Rule: "follow-to-reply", IDs: []string{"m9"}}}}
	c := config(t, f)
	// A page load lists every stream: Follow runs once a minute, not per list.
	mux, _ := New(c)
	for _, s := range []string{"inbox", "updates", "keep"} {
		req := httptest.NewRequest("GET", "/api/v1/mail/streams/"+s, nil)
		req.Header.Set("Authorization", "Bearer tok")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("list %s: %d %s", s, rec.Code, rec.Body)
		}
	}
	if n := strings.Count(strings.Join(f.calls, "; "), "Follow"); n != 1 {
		t.Errorf("Follow ran %d times, want once: %q", n, f.calls)
	}
	entries, err := c.Log.Entries(func(e audit.Entry) bool { return e.Client == "scheduler" })
	if err != nil || len(entries) != 1 || entries[0].Operation != "follow-to-reply" || entries[0].Actor != "bob@x.test" ||
		strings.Join(entries[0].Targets, ",") != "m9" {
		t.Fatalf("scheduler entries: %+v %v", entries, err)
	}
}
