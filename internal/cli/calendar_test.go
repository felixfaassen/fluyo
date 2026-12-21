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

// stubCal records each call as JSON in f.op and answers with one event or contact.
type stubCal struct {
	f   *fakeStalwart
	tok string
}

func (s *stubCal) rec(name string, v any) {
	b, _ := json.Marshal(v)
	s.f.op = name + " " + string(b)
}

var stubEvent = calendar.Event{ID: "b", Title: "Kickoff", Start: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
	End: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC), Privacy: "public", Organizer: "bob@example.com",
	Attendees: []calendar.Attendee{{Email: "bob@example.com", Status: "accepted", Organizer: true}, {Email: "ines@example.com", Status: "needs-action"}}}

func (s *stubCal) Calendars(context.Context) ([]calendar.Cal, error) {
	s.rec("Calendars", nil)
	return []calendar.Cal{{ID: "b", Name: "Work", Owner: "bob@example.com", Mine: true, Default: true}}, nil
}

func (s *stubCal) Events(_ context.Context, after, before time.Time, cal string) ([]calendar.Event, error) {
	s.rec("Events", []any{after, before, cal})
	return []calendar.Event{stubEvent}, nil
}

func (s *stubCal) Event(_ context.Context, id string) (calendar.Event, error) {
	s.rec("Event", id)
	return stubEvent, nil
}

func (s *stubCal) Create(_ context.Context, n calendar.NewEvent) (calendar.Event, error) {
	s.rec("Create", n)
	return stubEvent, nil
}

func (s *stubCal) Update(_ context.Context, id string, ch calendar.EventChange) (calendar.Event, error) {
	s.rec("Update "+id, ch)
	return stubEvent, nil
}

func (s *stubCal) Delete(_ context.Context, id string) error { s.rec("Delete", id); return nil }

func (s *stubCal) Respond(_ context.Context, id, status string) (calendar.Event, error) {
	s.rec("Respond "+id, status)
	return stubEvent, nil
}

func (s *stubCal) Invitations(_ context.Context, now time.Time) (int, error) {
	s.rec("Invitations", nil)
	return 1, nil
}

func (s *stubCal) FreeTime(_ context.Context, q calendar.FreeQuery) (calendar.Free, error) {
	s.rec("FreeTime", q)
	return calendar.Free{Slots: []calendar.Period{{Start: stubEvent.Start, End: stubEvent.End}}, People: []calendar.Busy{{Email: "bob@example.com", Busy: []calendar.Period{}}}}, nil
}

func (s *stubCal) Contacts(_ context.Context, text string) ([]calendar.Contact, error) {
	s.rec("Contacts", text)
	return []calendar.Contact{{ID: "k", Name: "Ines de Wit", Emails: []string{"ines@example.com"}, Phones: []string{}}}, nil
}

func (s *stubCal) Contact(_ context.Context, id string) (calendar.Contact, error) {
	s.rec("Contact", id)
	return calendar.Contact{ID: id, Name: "Ines de Wit", Emails: []string{}, Phones: []string{}}, nil
}

func (s *stubCal) AddContact(_ context.Context, n calendar.NewContact) (calendar.Contact, error) {
	s.rec("AddContact", n)
	return calendar.Contact{ID: "k", Name: n.Name, Emails: n.Emails, Phones: n.Phones}, nil
}

func (s *stubCal) EditContact(_ context.Context, id string, ch calendar.ContactChange) (calendar.Contact, error) {
	s.rec("EditContact "+id, ch)
	return calendar.Contact{ID: id, Name: "Ines de Wit", Emails: []string{}, Phones: []string{}}, nil
}

func TestCalendarVerbs(t *testing.T) {
	loc := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = loc })
	f, h := loggedIn(t)
	for _, tc := range []struct {
		args    []string
		op, out string
	}{
		{[]string{"calendar", "list"}, `Events ["2026-12-02T00:00:00Z","2026-12-09T00:00:00Z",""]`, "b  Tue 15 Dec 09:00–10:00  Kickoff  (2 attendees)"},
		{[]string{"calendar", "list", "--calendars"}, "Calendars null", "b  Work  bob@example.com  (default)"},
		{[]string{"calendar", "show", "b"}, `Event "b"`, "Attendee:  ines@example.com  needs-action"},
		{[]string{"calendar", "create", "--title", "Kickoff", "--start", "2026-12-15 10:00", "--minutes", "60", "--tz", "Europe/Amsterdam", "--attendee", "Ines <ines@example.com>", "--private"},
			`Create {"title":"Kickoff","start":"2026-12-15T10:00:00+01:00","end":"2026-12-15T11:00:00+01:00","timeZone":"Europe/Amsterdam","private":true,"attendees":[{"name":"Ines","email":"ines@example.com"}]}`, "Id:        b"},
		// Without --tz the event keeps this machine's zone.
		{[]string{"calendar", "create", "--title", "Standup", "--start", "2026-12-15 09:00", "--minutes", "15"},
			`Create {"title":"Standup","start":"2026-12-15T09:00:00Z","end":"2026-12-15T09:15:00Z","timeZone":"UTC"}`, "Id:        b"},
		{[]string{"calendar", "move", "b", "--start", "2026-12-15 14:00"}, `Update b {"start":"2026-12-15T14:00:00Z"}`, "Title:     Kickoff"},
		{[]string{"calendar", "move", "b", "--title", "Review", "--remove", "ines@example.com", "--private=false"}, `Update b {"title":"Review","private":false,"removeAttendees":["ines@example.com"]}`, ""},
		{[]string{"calendar", "delete", "b"}, `Delete "b"`, "Deleted b"},
		{[]string{"calendar", "respond", "b", "tentative"}, `Respond b "tentative"`, "Id:        b"},
		{[]string{"calendar", "invitations"}, "Invitations null", "1\n"},
		{[]string{"calendar", "free", "ines@example.com", "ruben@example.com", "--from", "2026-12-14", "--to", "2026-12-19", "--minutes", "60"},
			`FreeTime {"people":["ines@example.com","ruben@example.com"],"after":"2026-12-14T00:00:00Z","before":"2026-12-19T00:00:00Z","minutes":60,"timeZone":"UTC","dayStart":"09:00","dayEnd":"17:00"}`, "Tue 15 Dec 09:00–10:00"},
		{[]string{"contacts", "list"}, `Contacts ""`, "k  Ines de Wit  ines@example.com"},
		{[]string{"contacts", "search", "ines"}, `Contacts "ines"`, "Ines de Wit"},
		{[]string{"contacts", "show", "k"}, `Contact "k"`, "Name:         Ines de Wit"},
		{[]string{"contacts", "add", "--name", "Ines de Wit", "--email", "ines@example.com,ines@work.example", "--phone", "+31 6 1234"},
			`AddContact {"name":"Ines de Wit","emails":["ines@example.com","ines@work.example"],"phones":["+31 6 1234"]}`, "Name:         Ines de Wit"},
		{[]string{"contacts", "edit", "k", "--org", ""}, `EditContact k {"organization":""}`, "Id:           k"},
	} {
		f.op = ""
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
	for _, bad := range [][]string{
		{"calendar", "create", "--title", "x", "--start", "2026-12-15 10:00"},
		{"calendar", "create", "--title", "x", "--start", "tomorrowish", "--minutes", "30"},
		{"calendar", "respond", "b", "maybe"},
		{"contacts", "add"},
	} {
		if code := h.run(bad...); code != 2 {
			t.Errorf("%v: exit %d, want 2", bad, code)
		}
	}
}

// TestCalendarCoversAPI fails when the spec has a Calendar or Contacts operation that no verb calls.
func TestCalendarCoversAPI(t *testing.T) {
	b, err := os.ReadFile("../../docs/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string   `json:"operationId"`
			Tags        []string `json:"tags"`
		}
	}
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	var covered []string
	for _, v := range append(slices.Clone(calendarVerbs), contactVerbs...) {
		covered = append(covered, v.ops...)
	}
	n := 0
	for _, ops := range spec.Paths {
		for _, op := range ops {
			if slices.Contains(op.Tags, "Calendar") || slices.Contains(op.Tags, "Contacts") {
				n++
				if !slices.Contains(covered, op.OperationID) {
					t.Errorf("%s has no `fluyo calendar` or `fluyo contacts` verb", op.OperationID)
				}
			}
		}
	}
	if n != 13 {
		t.Errorf("spec has %d calendar and contact operations, want 13", n)
	}
}

// TestZoneName: an event takes this machine's zone when Go knows its IANA name, and the
// server's default when it does not.
func TestZoneName(t *testing.T) {
	loc := time.Local
	t.Cleanup(func() { time.Local = loc })
	lisbon, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		local    *time.Location
		tz, want string
	}{
		{lisbon, "", "Europe/Lisbon"},
		{lisbon, "Asia/Tokyo", "Asia/Tokyo"},
		{time.FixedZone("Local", 3600), "", ""},
		{time.FixedZone("+0100", 3600), "", ""},
	} {
		time.Local = tc.local
		if got := zoneName(tc.tz); got != tc.want {
			t.Errorf("zoneName(%q) with Local %s = %q, want %q", tc.tz, tc.local, got, tc.want)
		}
	}
}
