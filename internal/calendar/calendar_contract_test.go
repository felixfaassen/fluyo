//go:build contract

package calendar_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/jmap"
)

func status(e calendar.Event, addr string) string {
	for _, a := range e.Attendees {
		if a.Email == addr {
			return a.Status
		}
	}
	return ""
}

// copyOf waits for the event with uid-less title to land in u's own calendar and returns it.
func copyOf(t *testing.T, u user, title string, from, to time.Time) calendar.Event {
	t.Helper()
	var ev calendar.Event
	retry(t, fmt.Sprintf("%q reaches %s", title, u.name), func() error {
		l, err := u.cal.Events(context.Background(), from, to, "")
		if err != nil {
			return err
		}
		for _, e := range l {
			if e.Title == title {
				ev = e
				return nil
			}
		}
		return errors.New("not there")
	})
	return ev
}

// invitations waits until u has want invitations without an answer: the query reads the search
// index, which lags a write by a moment.
func invitations(t *testing.T, u user, want int, why string) {
	t.Helper()
	retry(t, fmt.Sprintf("%s has %d unanswered (%s)", u.name, want, why), func() error {
		n, err := u.cal.Invitations(context.Background(), time.Now())
		if err != nil {
			return err
		}
		if n != want {
			return fmt.Errorf("%d unanswered", n)
		}
		return nil
	})
}

// TestCalendarContract runs every calendar call against the instance: invitations, answers, a
// move that asks the attendees again, an added attendee, privacy towards a colleague, free time
// for three people (one of whom never opened Fluyo) and a cancellation.
func TestCalendarContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(3)
	a := newUser(t, hc, admin, "calct-"+tag+"-a", true)
	b := newUser(t, hc, admin, "calct-"+tag+"-b", true)
	c := newUser(t, hc, admin, "calct-"+tag+"-c", true)
	d := newUser(t, hc, admin, "calct-"+tag+"-d", false) // never signed in, so never opened Fluyo
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	day := time.Now().In(ams).AddDate(0, 0, 7)
	for day.Weekday() != time.Tuesday {
		day = day.AddDate(0, 0, 1)
	}
	at := func(h, m int) time.Time { return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, ams) }
	from, to := at(0, 0), at(23, 59)

	cals, err := a.cal.Calendars(ctx)
	if err != nil || len(cals) == 0 || !cals[0].Mine || cals[0].ReadOnly || !slices.ContainsFunc(cals, func(x calendar.Cal) bool { return x.Default }) {
		t.Fatalf("Calendars: %v %+v", err, cals)
	}

	// A private event with an attendee: the attendee gets the invitation in their calendar and inbox.
	title := "Kickoff " + tag
	ev, err := a.cal.Create(ctx, calendar.NewEvent{Title: title, Start: at(10, 0), End: at(11, 0), Location: "Room Amstel",
		Description: "agenda", Private: true, Attendees: []jmap.Address{{Email: b.addr, Name: "Bee"}}})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if ev.Title != title || !ev.Start.Equal(at(10, 0)) || !ev.End.Equal(at(11, 0)) || ev.Privacy != "private" || ev.TimeZone != "Europe/Amsterdam" ||
		ev.Location != "Room Amstel" || ev.Organizer != a.addr || status(ev, a.addr) != "accepted" || status(ev, b.addr) != "needs-action" {
		t.Fatalf("Create returned %+v", ev)
	}
	t.Log("OK create: private event with an attendee, organizer accepted, attendee needs-action")
	bev := copyOf(t, b, title, from, to)
	retry(t, "invitation mail reaches b", func() error {
		res, err := b.jc.Call(ctx, jmap.Invocation{"Email/query", map[string]any{"accountId": b.jc.AccountID(), "filter": map[string]any{"subject": title}}, "0"})
		if err != nil {
			return err
		}
		var q struct{ IDs []string }
		_ = json.Unmarshal(res[0], &q)
		if len(q.IDs) == 0 {
			return errors.New("no invitation yet")
		}
		res, err = b.jc.Call(ctx, jmap.Invocation{"Email/get", map[string]any{"accountId": b.jc.AccountID(), "ids": q.IDs[:1],
			"properties": []string{"htmlBody", "bodyValues"}, "fetchHTMLBodyValues": true}, "0"})
		if err != nil {
			return err
		}
		// The install points the answer links at the public URL, not the server hostname.
		if !strings.Contains(string(res[0]), base+"/calendar/rsvp?i=") {
			t.Fatalf("the invitation's answer links do not open %s/calendar/rsvp", base)
		}
		return nil
	})
	t.Log("OK the attendee receives the invitation: in their calendar and as mail, its answer links on the public URL")
	invitations(t, b, 1, "invited")
	invitations(t, a, 0, "a organizes it")
	t.Log("OK count invitations: the invitee has one to answer, the organizer none")

	got, err := a.cal.Event(ctx, ev.ID)
	if err != nil || got.ID != ev.ID || got.Description != "agenda" {
		t.Fatalf("Event: %v %+v", err, got)
	}
	if _, err := a.cal.Event(ctx, "zzzz"); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("Event of a missing id: %v, want ErrNotFound", err)
	}

	// b accepts; a's copy follows.
	if _, err := b.cal.Respond(ctx, bev.ID, "accepted"); err != nil {
		t.Fatalf("Respond: %v", err)
	}
	retry(t, "a sees b's answer", func() error {
		e, err := a.cal.Event(ctx, ev.ID)
		if err != nil {
			return err
		}
		if s := status(e, b.addr); s != "accepted" {
			return fmt.Errorf("b is %s", s)
		}
		return nil
	})
	if _, err := c.cal.Respond(ctx, "zzzz", "accepted"); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("Respond to a missing id: %v", err)
	}
	t.Log("OK respond: the organizer's copy shows the answer")
	invitations(t, b, 0, "b accepted")
	t.Log("OK count invitations: an answer takes the invitation off the count")

	// A move keeps the length and asks b again.
	moved, err := a.cal.Update(ctx, ev.ID, calendar.EventChange{Start: ptr(at(14, 0))})
	if err != nil {
		t.Fatalf("Update (move): %v", err)
	}
	if !moved.Start.Equal(at(14, 0)) || !moved.End.Equal(at(15, 0)) || status(moved, b.addr) != "needs-action" || status(moved, a.addr) != "accepted" {
		t.Fatalf("after the move: %+v", moved)
	}
	retry(t, "b's copy moves and asks again", func() error {
		e, err := b.cal.Event(ctx, bev.ID)
		if err != nil {
			return err
		}
		if !e.Start.Equal(at(14, 0)) || status(e, b.addr) != "needs-action" {
			return fmt.Errorf("b's copy %v %s", e.Start, status(e, b.addr))
		}
		return nil
	})
	t.Log("OK move: the other attendees are back to needs-action, in the organizer's and their own copy")
	invitations(t, b, 1, "the move asks b again")

	// An added attendee receives the invitation; the user's own address, added too, stays the
	// organizer only.
	added, err := a.cal.Update(ctx, ev.ID, calendar.EventChange{AddAttendees: []jmap.Address{{Email: c.addr}, {Email: strings.ToUpper(a.addr)}}})
	if err != nil {
		t.Fatalf("Update (add attendee): %v", err)
	}
	if n := len(slices.DeleteFunc(slices.Clone(added.Attendees), func(x calendar.Attendee) bool { return x.Email != a.addr })); n != 1 {
		t.Fatalf("the organizer is on the event %d times: %+v", n, added.Attendees)
	}
	cev := copyOf(t, c, title, from, to)
	if status(cev, c.addr) != "needs-action" {
		t.Fatalf("c's copy: %+v", cev)
	}
	t.Log("OK an added attendee receives the invitation")

	// d (who never opened Fluyo) shares nothing; a public and a private event of a's.
	if _, err := a.cal.Create(ctx, calendar.NewEvent{Title: "Lunch " + tag, Start: at(12, 0), End: at(12, 30)}); err != nil {
		t.Fatal(err)
	}
	// a shares the calendar with c: c reads the public event whole and the private one as busy time only.
	if _, err := a.jc.Call(ctx, jmap.Invocation{"Calendar/set", map[string]any{"accountId": a.jc.AccountID(), "update": map[string]any{
		"b": map[string]any{"shareWith": map[string]any{principal(t, a, c.addr): map[string]bool{"mayReadFreeBusy": true, "mayReadItems": true}}}}}, "0"}); err != nil {
		t.Fatalf("sharing: %v", err)
	}
	// A new session sees the share, as the API's next request does.
	c.cal = calendar.New(&jmap.Client{HTTP: hc, Server: base, Token: c.jc.Token})
	ccals, err := c.cal.Calendars(ctx)
	if err != nil || !slices.ContainsFunc(ccals, func(x calendar.Cal) bool { return !x.Mine && x.ReadOnly && x.Owner == a.addr }) {
		t.Fatalf("c's calendars: %v %+v", err, ccals)
	}
	shared, err := c.cal.Events(ctx, from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	var sawLunch, sawPrivate bool
	for _, e := range shared {
		if e.ID == cev.ID {
			continue // c's own copy of the invitation
		}
		switch {
		case e.Title == "Lunch "+tag:
			sawLunch = true
		case e.Privacy == "private":
			sawPrivate = e.Title == "" && e.Location == "" && e.Description == "" && len(e.Attendees) == 0 && e.Start.Equal(at(14, 0))
		}
	}
	if !sawLunch || !sawPrivate {
		t.Fatalf("c reads a's calendar: lunch %v, private as busy only %v: %+v", sawLunch, sawPrivate, shared)
	}
	t.Log("OK a private event shows to a colleague as busy time only, a public one whole")

	// Free time for three people in one request, d found by address though d never opened Fluyo.
	free, err := c.cal.FreeTime(ctx, calendar.FreeQuery{People: []string{a.addr, d.addr}, After: at(9, 0), Before: at(17, 0), Minutes: 60})
	if err != nil {
		t.Fatalf("FreeTime: %v", err)
	}
	if len(free.People) != 3 || free.People[0].Email != c.addr || free.People[1].Email != a.addr || free.People[2].Email != d.addr {
		t.Fatalf("FreeTime people: %+v", free.People)
	}
	var privateBusy bool
	for _, p := range free.People[1].Busy {
		if p.Start.Equal(at(14, 0)) {
			privateBusy = p.Title == ""
		}
	}
	if !privateBusy {
		t.Fatalf("a's private event is not busy without a title: %+v", free.People[1].Busy)
	}
	for _, s := range free.Slots {
		if s.Start.Before(at(15, 0)) && s.End.After(at(14, 0)) || s.Start.Before(at(12, 30)) && s.End.After(at(12, 0)) || s.End.Sub(s.Start) < time.Hour {
			t.Fatalf("slot %v–%v overlaps a busy period or is short", s.Start, s.End)
		}
	}
	want := []calendar.Period{{Start: at(9, 0), End: at(12, 0)}, {Start: at(12, 30), End: at(14, 0)}, {Start: at(15, 0), End: at(17, 0)}}
	if len(free.Slots) != len(want) {
		t.Fatalf("slots %+v, want %+v", free.Slots, want)
	}
	for i, w := range want {
		if !free.Slots[i].Start.Equal(w.Start) || !free.Slots[i].End.Equal(w.End) {
			t.Fatalf("slots %+v, want %+v", free.Slots, want)
		}
	}
	if _, err := c.cal.FreeTime(ctx, calendar.FreeQuery{People: []string{"nobody-" + tag + "@" + domain}, After: at(9, 0), Before: at(17, 0)}); !errors.Is(err, calendar.ErrInvalid) {
		t.Fatalf("FreeTime for an unknown address: %v, want ErrInvalid", err)
	}
	t.Log("OK find free time: three people in one request, a colleague who never opened Fluyo found by address")

	// Delete cancels: b's copy is gone or cancelled.
	if err := a.cal.Delete(ctx, ev.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := a.cal.Event(ctx, ev.ID); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("after Delete: %v", err)
	}
	retry(t, "b's copy is cancelled", func() error {
		res, err := b.jc.Call(ctx, jmap.Invocation{"CalendarEvent/get", map[string]any{"accountId": b.jc.AccountID(), "ids": []string{bev.ID}, "properties": []string{"status"}}, "0"})
		if err != nil {
			return err
		}
		var g struct{ List []struct{ Status string } }
		_ = json.Unmarshal(res[0], &g)
		if len(g.List) > 0 && g.List[0].Status != "cancelled" {
			return fmt.Errorf("b's copy is %q", g.List[0].Status)
		}
		return nil
	})
	t.Log("OK delete: the attendee's copy is cancelled")
	invitations(t, b, 0, "the event is cancelled")
	t.Log("OK count invitations: a cancelled invitation is off the count")
}

// TestInvitationSeries: a weekly series whose first meeting has passed, with meetings still to
// come, counts as one invitation for the invitee until they answer it.
func TestInvitationSeries(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(3)
	a := newUser(t, hc, admin, "calser-"+tag+"-a", true)
	b := newUser(t, hc, admin, "calser-"+tag+"-b", true)
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	now := time.Now().In(ams)
	first := time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, ams).AddDate(0, 0, -21)
	cals, err := a.cal.Calendars(ctx)
	if err != nil {
		t.Fatal(err)
	}
	calID := ""
	for _, x := range cals {
		if x.Default {
			calID = x.ID
		}
	}
	title := "Weekly sync " + tag
	res, err := a.jc.Call(ctx, jmap.Invocation{"CalendarEvent/set", map[string]any{"accountId": a.jc.AccountID(), "sendSchedulingMessages": true,
		"create": map[string]any{"e": map[string]any{
			"@type": "Event", "calendarIds": map[string]bool{calID: true}, "title": title,
			"start": first.Format("2006-01-02T15:04:05"), "timeZone": "Europe/Amsterdam", "duration": "PT30M",
			"recurrenceRules":          []any{map[string]any{"@type": "RecurrenceRule", "frequency": "weekly", "count": 8}},
			"organizerCalendarAddress": "mailto:" + a.addr,
			"participants": map[string]any{
				"p0": map[string]any{"@type": "Participant", "calendarAddress": "mailto:" + a.addr, "roles": map[string]bool{"owner": true, "attendee": true}, "participationStatus": "accepted"},
				"p1": map[string]any{"@type": "Participant", "calendarAddress": "mailto:" + b.addr, "roles": map[string]bool{"attendee": true}, "participationStatus": "needs-action", "expectReply": true},
			},
		}}}, "0"})
	if err != nil {
		t.Fatalf("creating the series: %v", err)
	}
	var set struct {
		Created    map[string]struct{ ID string } `json:"created"`
		NotCreated map[string]json.RawMessage     `json:"notCreated"`
	}
	if err := json.Unmarshal(res[0], &set); err != nil || set.Created["e"].ID == "" {
		t.Fatalf("creating the series: %s", res[0])
	}
	// What Stalwart keeps and how it expands the series, for the log.
	if res, err := a.jc.Call(ctx, jmap.Invocation{"CalendarEvent/get", map[string]any{"accountId": a.jc.AccountID(), "ids": []string{set.Created["e"].ID},
		"properties": []string{"start", "duration", "timeZone", "recurrenceRules", "calendarIds"}}, "0"}); err == nil {
		t.Logf("a's series as stored: %s", res[0])
	}
	if l, err := a.cal.Events(ctx, first.Add(-time.Hour), first.AddDate(0, 0, 60), ""); err == nil {
		for _, e := range l {
			t.Logf("a's occurrence: %s %v recurring=%v", e.Title, e.Start, e.Recurring)
		}
	} else {
		t.Logf("a's events: %v", err)
	}
	next := first.AddDate(0, 0, 28)
	if aev := copyOf(t, a, title, next.Add(-time.Hour), next.Add(time.Hour)); !aev.Recurring {
		t.Fatalf("a's series: %+v", aev)
	}
	t.Log("OK a's series begun three weeks ago shows its meeting in four weeks")
	// The series reaches b: found by title, without a time window.
	retry(t, "the series reaches b", func() error {
		res, err := b.jc.Call(ctx,
			jmap.Invocation{"CalendarEvent/query", map[string]any{"accountId": b.jc.AccountID(), "filter": map[string]any{"title": title}}, "q"},
			jmap.Invocation{"CalendarEvent/get", map[string]any{"accountId": b.jc.AccountID(), "properties": []string{"start", "recurrenceRules"},
				"#ids": map[string]any{"resultOf": "q", "name": "CalendarEvent/query", "path": "/ids"}}, "g"})
		if err != nil {
			return err
		}
		var g struct{ List []json.RawMessage }
		_ = json.Unmarshal(res[1], &g)
		if len(g.List) == 0 {
			return errors.New("not there")
		}
		t.Logf("b's copy: %s", g.List[0])
		return nil
	})
	invitations(t, b, 1, "a series begun three weeks ago, with meetings to come")
	invitations(t, a, 0, "a organizes the series")
	t.Log("OK count invitations: a series whose first meeting has passed counts once while meetings are to come")
}

// principal looks up addr's principal id as u, as FreeTime does.
func principal(t *testing.T, u user, addr string) string {
	t.Helper()
	res, err := u.jc.Call(context.Background(), jmap.Invocation{"Principal/query", map[string]any{"accountId": u.jc.AccountID(), "filter": map[string]any{"email": addr}}, "0"})
	if err != nil {
		t.Fatal(err)
	}
	var q struct{ IDs []string }
	_ = json.Unmarshal(res[0], &q)
	if len(q.IDs) == 0 {
		t.Fatalf("no principal for %s", addr)
	}
	return q.IDs[0]
}

func ptr[T any](v T) *T { return &v }

func TestContactsContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	tag := randHex(3)
	a := newUser(t, hc, adminAuth(t), "conct-"+tag, true)
	k, err := a.cal.AddContact(ctx, calendar.NewContact{Name: "Erin Example", Emails: []string{"erin-" + tag + "@example.invalid"},
		Phones: []string{"+31 20 123 4567"}, Organization: "Example BV"})
	if err != nil {
		t.Fatalf("AddContact: %v", err)
	}
	if k.ID == "" || k.Name != "Erin Example" || !slices.Equal(k.Emails, []string{"erin-" + tag + "@example.invalid"}) ||
		!slices.Equal(k.Phones, []string{"+31 20 123 4567"}) || k.Organization != "Example BV" {
		t.Fatalf("AddContact returned %+v", k)
	}
	retry(t, "search finds the contact", func() error {
		l, err := a.cal.Contacts(ctx, "erin-"+tag)
		if err != nil {
			return err
		}
		if len(l) != 1 || l[0].ID != k.ID {
			return fmt.Errorf("found %+v", l)
		}
		return nil
	})
	all, err := a.cal.Contacts(ctx, "")
	if err != nil || !slices.ContainsFunc(all, func(c calendar.Contact) bool { return c.ID == k.ID }) {
		t.Fatalf("Contacts: %v %+v", err, all)
	}
	e, err := a.cal.EditContact(ctx, k.ID, calendar.ContactChange{Organization: ptr("Example Holding BV"), Phones: []string{}})
	if err != nil || e.Organization != "Example Holding BV" || len(e.Phones) != 0 || e.Name != "Erin Example" || len(e.Emails) != 1 {
		t.Fatalf("EditContact: %v %+v", err, e)
	}
	if _, err := a.cal.Contact(ctx, "zzzz"); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("Contact of a missing id: %v", err)
	}
	t.Log("OK contacts: add, search, list, edit, read")
}
