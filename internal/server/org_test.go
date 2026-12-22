package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
)

// orgFake is one person's calendar as the organisation settings use it; shares records each
// ShareDefault by token.
type orgFake struct {
	Calendar
	tok string
	h   *orgHost
}

type orgHost struct {
	mu     sync.Mutex
	shares []string // token=details
	limit  bool     // ShareDefault answers the share limit
}

func (f orgFake) ShareDefault(_ context.Context, details bool) error {
	f.h.mu.Lock()
	defer f.h.mu.Unlock()
	f.h.shares = append(f.h.shares, f.tok+"="+map[bool]string{true: "details", false: "busy"}[details])
	if f.h.limit {
		return calendar.ErrShareLimit
	}
	return nil
}

func (f orgFake) Calendars(context.Context) ([]calendar.Cal, error) { return []calendar.Cal{}, nil }
func (f orgFake) Rooms(context.Context) ([]calendar.Room, error) {
	return []calendar.Room{{ID: "r1", Name: "Room Maas", Email: "maas@x.test"}}, nil
}

func (f orgFake) SharedCalendars(context.Context) ([]calendar.SharedCal, error) {
	return []calendar.SharedCal{{ID: "k.oc", Name: "Office closures", Shared: true}}, nil
}

func (f orgFake) CreateShared(_ context.Context, name string) (calendar.SharedCal, error) {
	return calendar.SharedCal{ID: "k.n", Name: name, Shared: true}, nil
}

func (f orgFake) SetShared(_ context.Context, id string, on bool) (calendar.SharedCal, error) {
	return calendar.SharedCal{ID: id, Name: "Board meetings", Shared: on}, nil
}

func (h *orgHost) got() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.shares)
}

// orgConfig is an API with the organisation's groups, alice as its admin, and a web login for bob.
func orgConfig(t *testing.T) (Config, *orgHost) {
	t.Helper()
	c := config(t, &fake{})
	var err error
	if c.Settings, err = audit.OpenSettings(filepath.Join(t.TempDir(), "settings.json")); err != nil {
		t.Fatal(err)
	}
	h := &orgHost{}
	c.Calendar = func(tok string) Calendar { return orgFake{tok: tok, h: h} }
	c.Admins = []string{"alice@x.test"}
	c.Org = calendar.Org{Everyone: "everyone-5f3a@x.test", Calendars: "calendars@x.test"}
	s := newStalwart(t)
	c.Web = &Web{HTTP: s.Client(), Server: s.URL, PublicURL: "https://fluyo.test", ClientFile: filepath.Join(t.TempDir(), "web-client.json"), Who: c.Who, Now: time.Now}
	return c, h
}

// TestOrgCalendarAdmin: only an admin reads and changes the settings for everyone, and only with
// the groups in place; the admin's choice applies to their own calendar at once.
func TestOrgCalendarAdmin(t *testing.T) {
	c, h := orgConfig(t)
	for _, r := range []struct{ method, path, body string }{
		{"GET", "/api/v1/admin/calendar", ""},
		{"PUT", "/api/v1/admin/calendar", `{"colleagues":"details"}`},
		{"POST", "/api/v1/admin/calendar/shared", `{"name":"Office closures"}`},
		{"PATCH", "/api/v1/admin/calendar/shared/k.oc", `{"shared":false}`},
	} {
		if rec := call(c, r.method, r.path, "bob", r.body, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as bob: %d %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
	got := decode[calendar.OrgSettings](t, call(c, "GET", "/api/v1/admin/calendar", "alice", "", nil).Body.Bytes())
	if got.Colleagues != "busy" || got.Applied != 0 || len(got.Calendars) != 1 || len(got.Rooms) != 1 {
		t.Fatalf("the default: %+v", got)
	}
	rec := call(c, "PUT", "/api/v1/admin/calendar", "alice", `{"colleagues":"details"}`, nil)
	got = decode[calendar.OrgSettings](t, rec.Body.Bytes())
	if rec.Code != http.StatusOK || got.Colleagues != "details" || got.Applied != 1 || !slices.Equal(h.got(), []string{"alice=details"}) {
		t.Fatalf("set details: %d %+v, shares %v", rec.Code, got, h.got())
	}
	if v := c.Settings.Get(audit.Org).OrgCalendar; v == nil || *v != (audit.OrgCalendar{Details: true, Version: 1}) {
		t.Fatalf("stored %+v", v)
	}
	// The same choice again keeps the version, so no one's calendar is changed again.
	call(c, "PUT", "/api/v1/admin/calendar", "alice", `{"colleagues":"details"}`, nil)
	if v := c.Settings.Get(audit.Org).OrgCalendar; v.Version != 1 || len(h.got()) != 1 {
		t.Fatalf("the same choice again: %+v, shares %v", v, h.got())
	}
	if es := ops(t, c, "share-calendar-org"); len(es) != 1 || es[0].Actor != "alice@x.test" || !slices.Equal(es[0].Targets, []string{"details"}) {
		t.Fatalf("audit of the share: %+v", es)
	}
	if rec := call(c, "POST", "/api/v1/admin/calendar/shared", "alice", `{"name":"Team holidays"}`, nil); rec.Code != http.StatusCreated {
		t.Fatalf("create-shared-calendar: %d %s", rec.Code, rec.Body)
	}
	if s := decode[calendar.SharedCal](t, call(c, "PATCH", "/api/v1/admin/calendar/shared/k.bm", "alice", `{"shared":false}`, nil).Body.Bytes()); s.Shared {
		t.Fatalf("set-shared-calendar: %+v", s)
	}
	c.Org = calendar.Org{}
	if rec := call(c, "GET", "/api/v1/admin/calendar", "alice", "", nil); rec.Code != http.StatusConflict {
		t.Fatalf("without the groups: %d %s", rec.Code, rec.Body)
	}
}

// via sends one request to mux. A test that counts on the minute a sign-in claims sends everything
// through one server, because that claim (orgTimes) lives in the server.
func via(mux http.Handler, method, path, token, body string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// TestOrgCalendarApplies: a person's calendar follows the choice at web sign-in, once per version;
// a list read applies a newer version; a calendar at the share limit is recorded and counted, and
// tried again at the next sign-in. A bearer token's list read changes nothing.
func TestOrgCalendarApplies(t *testing.T) {
	c, h := orgConfig(t)
	clock := time.Now()
	c.Web.Now = func() time.Time { return clock }
	mux, _ := New(c)
	via(mux, "PUT", "/api/v1/admin/calendar", "alice", `{"colleagues":"details"}`, nil)
	b := &browser{h: mux, cookies: map[string]*http.Cookie{}}
	signIn(t, b, "good")
	wait := func(n int) []string {
		t.Helper()
		for range 100 {
			if got := h.got(); len(got) >= n {
				return got
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("shares %v, want %d", h.got(), n)
		return nil
	}
	// The stub Stalwart names the token after its grant; the session's token is tok-authorization_code.
	if got := wait(2); got[1] != "tok-authorization_code=details" {
		t.Fatalf("after sign-in: %v", got)
	}
	if s := c.Settings.Get("bob@x.test").OrgShare; s == nil || *s != (audit.OrgShare{Version: 1}) {
		t.Fatalf("bob's applied version: %+v", s)
	}
	web := map[string]string{HeaderClient: "web"}
	b.do("GET", "/api/v1/calendar/calendars", web)
	via(mux, "GET", "/api/v1/calendar/calendars", "bob", "", nil)
	if got := h.got(); len(got) != 2 {
		t.Fatalf("a list read with the version applied changed it again: %v", got)
	}

	via(mux, "PUT", "/api/v1/admin/calendar", "alice", `{"colleagues":"busy"}`, nil)
	// The sign-in claimed the minute: a list read right after it leaves the change to the next one.
	b.do("GET", "/api/v1/calendar/calendars", web)
	if got := h.got(); len(got) != 3 {
		t.Fatalf("a list read in the sign-in's minute applied the change: %v", got)
	}
	clock = clock.Add(2 * time.Minute)
	h.mu.Lock()
	h.limit = true
	h.mu.Unlock()
	b.do("GET", "/api/v1/calendar/calendars", web)
	if got := h.got(); len(got) != 4 || got[3] != "tok-authorization_code=busy" {
		t.Fatalf("a list read after the change: %v", got)
	}
	if s := c.Settings.Get("bob@x.test").OrgShare; s == nil || *s != (audit.OrgShare{Version: 2, Limit: true}) {
		t.Fatalf("bob at the share limit: %+v", s)
	}
	got := decode[calendar.OrgSettings](t, via(mux, "GET", "/api/v1/admin/calendar", "alice", "", nil).Body.Bytes())
	if got.Applied != 1 || got.AtLimit != 1 { // alice applied busy before the limit; bob is at it
		t.Fatalf("counts %+v", got)
	}
	es := ops(t, c, "share-calendar-org")
	if es[0].Actor != "bob@x.test" || es[0].Client != "web" || es[0].Status != http.StatusConflict {
		t.Fatalf("audit of the refused share: %+v", es[0])
	}
	// The list reads stop trying at the limit; the next sign-in tries again.
	b.do("GET", "/api/v1/calendar/calendars", web)
	if len(h.got()) != 4 {
		t.Fatalf("a list read at the limit tried again: %v", h.got())
	}
	signIn(t, b, "good")
	wait(5)
}

// TestOrgCalendarListStream: reading a stream in the web app applies a new setting, as reading the
// calendars does, so a person who only reads mail follows it too; a CLI read changes nothing.
func TestOrgCalendarListStream(t *testing.T) {
	c, h := orgConfig(t)
	clock := time.Now()
	c.Web.Now = func() time.Time { return clock }
	mux, _ := New(c)
	via(mux, "PUT", "/api/v1/admin/calendar", "alice", `{"colleagues":"details"}`, nil)
	b := &browser{h: mux, cookies: map[string]*http.Cookie{}}
	signIn(t, b, "good")
	for i := 0; len(h.got()) < 2; i++ {
		if i == 100 {
			t.Fatalf("the sign-in did not apply the setting: %v", h.got())
		}
		time.Sleep(10 * time.Millisecond)
	}
	via(mux, "PUT", "/api/v1/admin/calendar", "alice", `{"colleagues":"busy"}`, nil)
	clock = clock.Add(2 * time.Minute)
	via(mux, "GET", "/api/v1/mail/streams/inbox", "bob", "", nil)
	if got := h.got(); len(got) != 3 {
		t.Fatalf("a CLI stream read applied the setting: %v", got)
	}
	web := map[string]string{HeaderClient: "web"}
	if rec := b.do("GET", "/api/v1/mail/streams/inbox", web); rec.Code != http.StatusOK {
		t.Fatalf("list-stream: %d %s", rec.Code, rec.Body)
	}
	if got := h.got(); len(got) != 4 || got[3] != "tok-authorization_code=busy" {
		t.Fatalf("after a web stream read: %v", got)
	}
	if s := c.Settings.Get("bob@x.test").OrgShare; s == nil || *s != (audit.OrgShare{Version: 2}) {
		t.Fatalf("bob's applied version: %+v", s)
	}
	if es := ops(t, c, "share-calendar-org"); len(es) != 4 || es[0].Actor != "bob@x.test" || es[0].Targets[0] != "busy" {
		t.Fatalf("audit: %+v", es)
	}
}
