package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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

// webSchedule is an API with a scheduler and bob signed in to the web app.
func webSchedule(t *testing.T) (*fake, Config, *browser) {
	f := &fake{}
	c := config(t, f)
	dir := t.TempDir()
	var err error
	if c.Scheduler, err = OpenScheduler(filepath.Join(dir, "scheduler.json"), func(string) Returner { return &fakeAccount{} }, c.Log, time.Now); err != nil {
		t.Fatal(err)
	}
	s := newStalwart(t)
	c.Web = &Web{HTTP: s.Client(), Server: s.URL, PublicURL: "https://fluyo.test", ClientFile: filepath.Join(dir, "web-client.json"), Who: c.Who, Now: time.Now}
	mux, _ := New(c)
	b := &browser{h: mux, cookies: map[string]*http.Cookie{}}
	signIn(t, b, "good")
	return f, c, b
}

func keyEntries(t *testing.T, c Config) []int {
	t.Helper()
	entries, err := c.Log.Entries(func(e audit.Entry) bool { return e.Operation == "create-scheduler-key" })
	if err != nil {
		t.Fatal(err)
	}
	var out []int
	for _, e := range entries {
		out = append(out, e.Status)
	}
	return out
}

// A visit to Updates in the web app creates the scheduler key once, so new newsletters are split
// as they arrive; a token visit and the other streams create none.
func TestUpdatesVisitCreatesSchedulerKey(t *testing.T) {
	f, c, b := webSchedule(t)
	web := map[string]string{HeaderClient: "web"}
	for _, u := range []string{"/api/v1/mail/streams/updates?limit=5", "/api/v1/mail/streams/inbox"} {
		if rec := call(c, "GET", u, "tok", "", map[string]string{HeaderClient: "mcp"}); rec.Code != 200 {
			t.Fatalf("token %s: %d %s", u, rec.Code, rec.Body)
		}
	}
	if rec := b.do("GET", "/api/v1/mail/streams/inbox", web); rec.Code != 200 || c.Scheduler.Has("bob@x.test") {
		t.Fatalf("the Inbox creates no key: %d %v", rec.Code, f.calls)
	}
	for _, u := range []string{"/api/v1/mail/updates/stories", "/api/v1/mail/streams/updates", "/api/v1/mail/updates/stories?offset=30"} {
		if rec := b.do("GET", u, web); rec.Code != 200 {
			t.Fatalf("web %s: %d %s", u, rec.Code, rec.Body)
		}
	}
	if !c.Scheduler.Has("bob@x.test") || strings.Count(strings.Join(f.calls, " "), "SchedulerKey") != 1 {
		t.Fatalf("one key for bob: %v %q", c.Scheduler.Has("bob@x.test"), f.calls)
	}
	if got := keyEntries(t, c); !slices.Equal(got, []int{201}) {
		t.Errorf("audit: %v, want one create-scheduler-key 201", got)
	}
}

// A key Stalwart refuses (a session from before the security scope) leaves Updates working: the
// failure is audited once, the next visits stop asking, and newsletters are split when they are read.
func TestUpdatesVisitWithoutKeyStillLoads(t *testing.T) {
	f, c, b := webSchedule(t)
	f.keyErr = mail.ErrForbidden
	for range 3 {
		rec := b.do("GET", "/api/v1/mail/updates/stories", map[string]string{HeaderClient: "web"})
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "The school street stays") {
			t.Fatalf("stories: %d %s", rec.Code, rec.Body)
		}
	}
	if c.Scheduler.Has("bob@x.test") {
		t.Error("a refused key is kept")
	}
	if n := strings.Count(strings.Join(f.calls, " "), "SchedulerKey"); n != 1 {
		t.Errorf("asked Stalwart %d times, want once", n)
	}
	if got := keyEntries(t, c); !slices.Equal(got, []int{403}) {
		t.Errorf("audit: %v, want one create-scheduler-key 403", got)
	}
}

// slowKey is a Mailer whose key takes a while to make, so two first visits overlap.
type slowKey struct {
	*fake
	made atomic.Int32
}

func (s *slowKey) SchedulerKey(context.Context) (string, error) {
	s.made.Add(1)
	time.Sleep(50 * time.Millisecond)
	return "key", nil
}

// Two first visits at once make one key and one audit entry.
func TestConcurrentFirstVisitsMakeOneKey(t *testing.T) {
	_, c, _ := webSchedule(t)
	x := &slowKey{fake: &fake{}}
	ctx := context.WithValue(context.Background(), cookieKey{}, true)
	ctx = context.WithValue(ctx, identityKey{}, Identity{User: "bob@x.test"})
	ctx = context.WithValue(ctx, entryKey{}, audit.Entry{})
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { updatesKey(ctx, c, x) })
	}
	wg.Wait()
	if n := x.made.Load(); n != 1 || !c.Scheduler.Has("bob@x.test") {
		t.Errorf("keys made: %d, has: %v; want one", n, c.Scheduler.Has("bob@x.test"))
	}
	if got := keyEntries(t, c); !slices.Equal(got, []int{201}) {
		t.Errorf("audit: %v, want one create-scheduler-key 201", got)
	}
}
