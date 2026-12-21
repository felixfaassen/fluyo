package calendar

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// person is a JSCalendar participant for the fake Stalwart.
func person(addr, status string, owner bool) map[string]any {
	p := map[string]any{"calendarAddress": "mailto:" + addr, "roles": map[string]bool{"attendee": true, "owner": owner}}
	if status != "" {
		p["participationStatus"] = status
	}
	return p
}

// Invitations counts the events the query returns where bob is invited by someone else and has not
// answered, leaving out cancelled ones; it asks Stalwart for the events bob takes part in that end after now, in one request.
func TestInvitations(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC)
	events := []any{
		// counted: needs-action, by someone else
		map[string]any{"id": "e1", "organizerCalendarAddress": "mailto:ann@x.test", "participants": map[string]any{
			"p0": person("ann@x.test", "accepted", true), "p1": person("bob@x.test", "needs-action", false)}},
		// counted: no status at all means needs-action; bob's address in another case
		map[string]any{"id": "e2", "organizerCalendarAddress": "mailto:ann@x.test", "participants": map[string]any{
			"p0": person("ann@x.test", "accepted", true), "p1": person("Bob@X.test", "", false)}},
		// answered: accepted, declined, tentative
		map[string]any{"id": "e3", "organizerCalendarAddress": "mailto:ann@x.test", "participants": map[string]any{
			"p0": person("ann@x.test", "accepted", true), "p1": person("bob@x.test", "accepted", false)}},
		map[string]any{"id": "e4", "organizerCalendarAddress": "mailto:ann@x.test", "participants": map[string]any{
			"p0": person("ann@x.test", "accepted", true), "p1": person("bob@x.test", "declined", false)}},
		map[string]any{"id": "e5", "organizerCalendarAddress": "mailto:ann@x.test", "participants": map[string]any{
			"p0": person("ann@x.test", "accepted", true), "p1": person("bob@x.test", "tentative", false)}},
		// bob's own event: he organizes it, even with his own answer left open
		map[string]any{"id": "e6", "organizerCalendarAddress": "mailto:bob@x.test", "participants": map[string]any{
			"p0": person("bob@x.test", "needs-action", true), "p1": person("ann@x.test", "needs-action", false)}},
		// cancelled by ann: bob's copy stays, unanswered
		map[string]any{"id": "e8", "status": "cancelled", "organizerCalendarAddress": "mailto:ann@x.test", "participants": map[string]any{
			"p0": person("ann@x.test", "accepted", true), "p1": person("bob@x.test", "needs-action", false)}},
		// an event where only ann is asked: the participant search matched on something else
		map[string]any{"id": "e7", "organizerCalendarAddress": "mailto:cas@x.test", "participants": map[string]any{
			"p0": person("cas@x.test", "accepted", true), "p1": person("ann@x.test", "needs-action", false)}},
	}
	var calls [][3]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = io.WriteString(w, `{"apiUrl":"`+"http://"+r.Host+`/api","primaryAccounts":{"urn:ietf:params:jmap:calendars":"a"},`+
				`"accounts":{"a":{"name":"bob@x.test","accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}}}}`)
			return
		}
		var req struct {
			MethodCalls [][3]json.RawMessage `json:"methodCalls"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var out [][3]any
		for _, c := range req.MethodCalls {
			var name, id string
			_ = json.Unmarshal(c[0], &name)
			_ = json.Unmarshal(c[2], &id)
			switch name {
			case "ParticipantIdentity/get":
				out = append(out, [3]any{name, map[string]any{"list": []any{map[string]any{"calendarAddress": "mailto:bob@x.test", "isDefault": true}}}, id})
			case "CalendarEvent/query":
				calls = append(calls, c)
				out = append(out, [3]any{name, map[string]any{"ids": []string{"e1", "e2", "e3", "e4", "e5", "e6", "e7", "e8"}}, id})
			case "CalendarEvent/get":
				calls = append(calls, c)
				out = append(out, [3]any{name, map[string]any{"list": events}, id})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": out})
	}))
	defer srv.Close()

	c := New(&jmap.Client{HTTP: srv.Client(), Server: srv.URL, Token: "key"})
	n, err := c.Invitations(context.Background(), now)
	if err != nil || n != 2 {
		t.Fatalf("Invitations = %d, %v; want 2", n, err)
	}
	if len(calls) != 2 {
		t.Fatalf("%d calendar calls, want a query and a get", len(calls))
	}
	var q struct {
		AccountID        string           `json:"accountId"`
		Filter           map[string]any   `json:"filter"`
		ExpandRecurrence *bool            `json:"expandRecurrences"`
		Sort             []map[string]any `json:"sort"`
		Limit            int              `json:"limit"`
	}
	_ = json.Unmarshal(calls[0][1], &q)
	if q.AccountID != "a" || q.Filter["after"] != "2026-12-21T09:30:00Z" || q.Filter["participant"] != "bob@x.test" || q.ExpandRecurrence != nil {
		t.Fatalf("query %s: want the own account, events ending after now with bob taking part, recurring ones once", calls[0][1])
	}
	if q.Limit != 500 || len(q.Sort) != 1 || q.Sort[0]["property"] != "start" {
		t.Fatalf("query %s: want the first 500 by start, so the get stays within Stalwart's 500 ids", calls[0][1])
	}
	var g struct {
		Properties []string       `json:"properties"`
		IDs        map[string]any `json:"#ids"`
	}
	_ = json.Unmarshal(calls[1][1], &g)
	if len(g.Properties) != 3 || g.IDs["resultOf"] != "q" {
		t.Fatalf("get %s: want only status, organizer and participants, of the query's ids", calls[1][1])
	}
}

// A series says it repeats when Stalwart gives its recurrenceRule (JSCalendar 2: one object), an
// occurrence by its recurrenceId; an event whose rule is null is a single event.
func TestEventRecurring(t *testing.T) {
	events := map[string]map[string]any{
		"series": {"id": "series", "start": "2026-12-01T10:00:00", "duration": "PT30M", "timeZone": "Europe/Amsterdam",
			"recurrenceRule": map[string]any{"@type": "RecurrenceRule", "frequency": "weekly", "count": 8}},
		"single": {"id": "single", "start": "2026-12-01T10:00:00", "duration": "PT30M", "timeZone": "Europe/Amsterdam", "recurrenceRule": nil},
		"occurrence": {"id": "occurrence", "start": "2026-12-08T10:00:00", "duration": "PT30M", "timeZone": "Europe/Amsterdam",
			"recurrenceId": "2026-12-08T10:00:00"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = io.WriteString(w, `{"apiUrl":"`+"http://"+r.Host+`/api","primaryAccounts":{"urn:ietf:params:jmap:calendars":"a"},`+
				`"accounts":{"a":{"name":"bob@x.test","accountCapabilities":{"urn:ietf:params:jmap:calendars":{}}}}}`)
			return
		}
		var req struct {
			MethodCalls [][3]json.RawMessage `json:"methodCalls"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var out [][3]any
		for _, c := range req.MethodCalls {
			var name, id string
			_ = json.Unmarshal(c[0], &name)
			_ = json.Unmarshal(c[2], &id)
			var args struct {
				IDs        []string `json:"ids"`
				Properties []string `json:"properties"`
			}
			_ = json.Unmarshal(c[1], &args)
			if name != "CalendarEvent/get" || len(args.IDs) != 1 {
				t.Errorf("unexpected call %s %s", name, c[1])
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if !slices.Contains(args.Properties, "recurrenceRule") {
				t.Errorf("the get asks for %v, without recurrenceRule", args.Properties)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			out = append(out, [3]any{name, map[string]any{"list": []any{events[args.IDs[0]]}}, id})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": out})
	}))
	defer srv.Close()

	c := New(&jmap.Client{HTTP: srv.Client(), Server: srv.URL, Token: "key"})
	for id, want := range map[string]bool{"series": true, "single": false, "occurrence": true} {
		e, err := c.Event(context.Background(), id)
		if err != nil || e.Recurring != want {
			t.Errorf("%s: recurring %v, %v; want %v", id, e.Recurring, err, want)
		}
	}
}
