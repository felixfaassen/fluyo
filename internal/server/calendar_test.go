package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
)

// fakeCal answers every call with err, or with an event or contact of id e1.
type fakeCal struct {
	Calendar // panics on a method the test does not expect
	err      error
	got      any
}

func (f *fakeCal) Create(_ context.Context, n calendar.NewEvent) (calendar.Event, error) {
	f.got = n
	return calendar.Event{ID: "e1", Title: n.Title}, f.err
}

func (f *fakeCal) Event(context.Context, string) (calendar.Event, error) {
	return calendar.Event{ID: "e1"}, f.err
}

func (f *fakeCal) FreeTime(_ context.Context, q calendar.FreeQuery) (calendar.Free, error) {
	f.got = q
	return calendar.Free{Slots: []calendar.Period{}}, f.err
}

func (f *fakeCal) Invitations(_ context.Context, now time.Time) (int, error) {
	f.got = now
	return 2, f.err
}

func TestCalendarRoutes(t *testing.T) {
	f := &fakeCal{}
	c := config(t, &fake{})
	c.Calendar = func(string) Calendar { return f }

	rec := call(c, "POST", "/api/v1/calendar/events", "tok",
		`{"title":"Kickoff","start":"2026-12-15T10:00:00+01:00","end":"2026-12-15T11:00:00+01:00","attendees":[{"email":"b@x.test"}]}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create-event: %d %s", rec.Code, rec.Body)
	}
	if n := f.got.(calendar.NewEvent); n.Title != "Kickoff" || len(n.Attendees) != 1 || !n.End.Equal(time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("create-event passed %+v", n)
	}
	if e := entries(t, c)[0]; e.Operation != "create-event" || !slices.Equal(e.Targets, []string{"e1"}) || e.Status != http.StatusCreated {
		t.Fatalf("audit entry %+v", e)
	}

	rec = call(c, "POST", "/api/v1/calendar/free-time", "tok", `{"people":["b@x.test","c@x.test"],"after":"2026-12-15T00:00:00Z","before":"2026-12-16T00:00:00Z"}`, nil)
	var free calendar.Free
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &free) != nil || free.Slots == nil {
		t.Fatalf("find-free-time: %d %s", rec.Code, rec.Body)
	}
	if e := entries(t, c)[0]; e.Operation != "find-free-time" || !slices.Equal(e.Targets, []string{"b@x.test", "c@x.test"}) {
		t.Fatalf("audit entry %+v", e)
	}

	before := time.Now()
	rec = call(c, "GET", "/api/v1/calendar/invitations/count", "tok", "", nil)
	var count struct{ Count int }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &count) != nil || count.Count != 2 {
		t.Fatalf("count-invitations: %d %s", rec.Code, rec.Body)
	}
	if now := f.got.(time.Time); now.Before(before) || now.After(time.Now()) {
		t.Fatalf("count-invitations counted from %v, want now", now)
	}
	f.err = calendar.ErrScope
	if rec := call(c, "GET", "/api/v1/calendar/invitations/count", "tok", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("count-invitations with a token without calendars: %d", rec.Code)
	}
	f.err = nil

	for err, want := range map[error]int{
		calendar.ErrNotFound: http.StatusNotFound, calendar.ErrInvalid: http.StatusBadRequest,
		calendar.ErrForbidden: http.StatusForbidden, calendar.ErrScope: http.StatusUnauthorized,
	} {
		f.err = err
		if rec := call(c, "GET", "/api/v1/calendar/events/bem.c", "tok", "", nil); rec.Code != want {
			t.Errorf("%v: %d, want %d", err, rec.Code, want)
		}
	}

	c.Calendar = nil
	if rec := call(c, "GET", "/api/v1/calendar/events/e1", "tok", "", nil); rec.Code != http.StatusNotImplemented {
		t.Errorf("without a calendar opener: %d", rec.Code)
	}
}
