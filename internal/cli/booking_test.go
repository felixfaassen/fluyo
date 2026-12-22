package cli

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
)

func (s *stubCal) Busy(_ context.Context, after, before time.Time) ([]calendar.Period, error) {
	return []calendar.Period{}, nil
}

func (s *stubCal) Book(_ context.Context, b calendar.Booking, r calendar.BookRequest, _ []time.Time, _ time.Time) (calendar.Event, error) {
	s.rec("Book", r)
	if err := r.Check(b); err != nil {
		return calendar.Event{}, err
	}
	return calendar.Event{ID: "bk", Title: b.Title + ": " + r.Name, Start: r.Start, End: r.Start.Add(time.Duration(r.Minutes) * time.Minute)}, nil
}

func (s *stubCal) BookingKey(context.Context) (string, error) { return "key", nil }

func TestBookingVerbs(t *testing.T) {
	loc := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = loc })
	f, h := loggedIn(t)
	for _, tc := range []struct {
		args    []string
		op, out string
	}{
		{[]string{"booking", "show"}, "", "Page:      off"},
		{[]string{"booking", "set", "--title", "Intro call", "--lengths", "30,60", "--hours", "fri=", "--hours", "sat=10:00-12:00", "--notice", "240", "--max-per-day", "0"}, "", "Sat:       10:00–12:00"},
		{[]string{"booking", "show"}, "", "Lengths:   30, 60 minutes"},
		{[]string{"booking", "slots", "--minutes", "60", "--from", "2026-12-12", "--to", "2026-12-13"}, "", "Sat 12 Dec 09:00–10:00"}, // 10:00 in Amsterdam; the test prints UTC
		{[]string{"booking", "book", "--start", "2026-12-12 10:00", "--minutes", "30", "--name", "Yara Haddad", "--email", "yara@example.com"},
			`Book {"start":"2026-12-12T10:00:00Z","minutes":30,"name":"Yara Haddad","email":"yara@example.com"}`, "Booked Sat 12 Dec 10:00–10:30: Intro call: Yara Haddad; the invitation went to yara@example.com (event bk)"},
		{[]string{"booking", "list"}, "", "Yara Haddad <yara@example.com>"},
		{[]string{"booking", "new-link", "--yes"}, "", "New link: (shows once the page is on)"},
	} {
		f.op = ""
		h.out.Reset()
		if code := h.run(tc.args...); code != 0 {
			t.Errorf("%v: exit %d: %s", tc.args, code, h.err.String())
			continue
		}
		if f.op != tc.op {
			t.Errorf("%v: called\n  %s\nwant\n  %s", tc.args, f.op, tc.op)
		}
		if !strings.Contains(h.out.String(), tc.out) {
			t.Errorf("%v: output %q lacks %q", tc.args, h.out.String(), tc.out)
		}
	}
	// Turning the page on the first time belongs to the web app.
	if code := h.run("booking", "set", "--on=true"); code == 0 || !strings.Contains(h.err.String(), "web app") {
		t.Errorf("--on=true from the CLI: exit %d, %q", code, h.err.String())
	}
	for _, bad := range [][]string{
		{"booking", "set", "--on=maybe"},
		{"booking", "set", "--hours", "someday=09:00-10:00"},
		{"booking", "set", "--lengths", "half an hour"},
		{"booking", "book", "--start", "2026-12-12 10:00"},
		{"booking", "new-link"},
	} {
		if code := h.run(bad...); code != 2 {
			t.Errorf("%v: exit %d, want 2", bad, code)
		}
	}
}

// TestBookingCoversAPI fails when the spec has a Booking operation, other than the public page's, that no verb calls.
func TestBookingCoversAPI(t *testing.T) {
	b, err := os.ReadFile("../../docs/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string                 `json:"operationId"`
			Tags        []string               `json:"tags"`
			Security    *[]map[string][]string `json:"security"`
		}
	}
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	var covered []string
	for _, v := range bookingVerbs {
		covered = append(covered, v.ops...)
	}
	n := 0
	for _, ops := range spec.Paths {
		for _, op := range ops {
			if !slices.Contains(op.Tags, "Booking") || op.Security != nil && len(*op.Security) == 0 {
				continue // the public page is for visitors and outside agents, not the host's CLI
			}
			n++
			if !slices.Contains(covered, op.OperationID) {
				t.Errorf("%s has no `fluyo booking` verb", op.OperationID)
			}
		}
	}
	if n != 10 {
		t.Errorf("spec has %d booking operations for the host, want 10", n)
	}
}

func (s *stubCal) Rooms(context.Context) ([]calendar.Room, error) {
	s.rec("Rooms", nil)
	return []calendar.Room{{ID: "r1", Name: "Room Maas", Email: "maas@example.com", Description: "First floor"}}, nil
}

func (s *stubCal) ShareDefault(_ context.Context, details bool) error {
	s.rec("ShareDefault", details)
	return nil
}

func (s *stubCal) SharedCalendars(context.Context) ([]calendar.SharedCal, error) {
	return []calendar.SharedCal{{ID: "k.oc", Name: "Office closures", Shared: true}}, nil
}

func (s *stubCal) CreateShared(_ context.Context, name string) (calendar.SharedCal, error) {
	s.rec("CreateShared", name)
	return calendar.SharedCal{ID: "k.n", Name: name, Shared: true}, nil
}

func (s *stubCal) SetShared(_ context.Context, id string, on bool) (calendar.SharedCal, error) {
	s.rec("SetShared", []any{id, on})
	return calendar.SharedCal{ID: id, Name: "Board meetings", Shared: on}, nil
}
