//go:build contract

package contract

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestCalendarMCP proves, against the deployed `fluyo serve`, that an MCP client plans a meeting
// for three people: find_free_time for the planner and two colleagues in one call, then
// create_event with both as attendees at the first free hour. Both calls are audited as mcp, and
// the colleagues find the invitation in their calendars. The three accounts are removed at the end.
func TestCalendarMCP(t *testing.T) {
	hc := httpClient(t, instanceTLS(t))
	admin := adminAuth(t)
	tag := randHex(3)
	names := []string{"calmcp-" + tag + "-ines", "calmcp-" + tag + "-ruben", "calmcp-" + tag + "-sara"}
	toks := make([]string, len(names))
	addrs := make([]string, len(names))
	for i, n := range names {
		toks[i], _ = login(t, hc, n, createAccount(t, hc, admin, n), "")
		addrs[i] = n + "@" + domain
	}
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	day := time.Now().In(ams).AddDate(0, 0, 1)
	for day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		day = day.AddDate(0, 0, 1)
	}
	at := func(h int) time.Time { return time.Date(day.Year(), day.Month(), day.Day(), h, 0, 0, 0, ams) }
	// Ruben is busy in the morning, through the API as himself.
	call(t, toks[1], nil, "POST", "/api/v1/calendar/events", map[string]any{"title": "Ruben's workshop", "start": at(9), "end": at(12)}, 201, nil)

	call(t, toks[0], nil, "PUT", "/api/v1/settings/mcp", map[string]bool{"enabled": true}, 200, nil)
	s, err := mcpConnect(toks[0])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	tool := func(name string, args map[string]any) string {
		t.Helper()
		in, _ := json.Marshal(args)
		r, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
		if err != nil || r.IsError {
			t.Fatalf("%s: %v %+v", name, err, r)
		}
		out := r.Content[0].(*sdk.TextContent).Text
		t.Logf("TRANSCRIPT → %s %s\nTRANSCRIPT ← %s", name, in, out)
		return out
	}

	var free struct {
		Slots []struct{ Start, End time.Time }
	}
	if err := json.Unmarshal([]byte(tool("find_free_time", map[string]any{
		"people": []string{addrs[1], addrs[2]}, "after": at(0).Format(time.RFC3339), "before": at(24).Format(time.RFC3339), "minutes": 60,
	})), &free); err != nil || len(free.Slots) == 0 {
		t.Fatalf("no free time: %v %+v", err, free)
	}
	if start := free.Slots[0].Start; !start.Equal(at(12)) {
		t.Fatalf("first free hour %v, want %v (Ruben is busy until 12:00)", start, at(12))
	}
	title := "Planning " + tag
	tool("create_event", map[string]any{"title": title, "start": free.Slots[0].Start.Format(time.RFC3339),
		"end":       free.Slots[0].Start.Add(time.Hour).Format(time.RFC3339),
		"attendees": []map[string]string{{"email": addrs[1]}, {"email": addrs[2]}}})

	for _, op := range []string{"find-free-time", "create-event"} {
		if e := newest(t, toks[0], "operation="+op); e.Client != "mcp" || e.Actor != addrs[0] || e.Status/100 != 2 {
			t.Fatalf("%s entry: %+v", op, e)
		}
		t.Logf("OK %s is in the audit log as mcp", op)
	}
	for i := 1; i < 3; i++ {
		if err := retry(func() error {
			var out struct{ Items []struct{ Title string } }
			call(t, toks[i], nil, "GET", "/api/v1/calendar/events?after="+urlTime(at(0))+"&before="+urlTime(at(24)), nil, 200, &out)
			for _, e := range out.Items {
				if e.Title == title {
					return nil
				}
			}
			return errors.New("not there yet")
		}); err != nil {
			t.Fatalf("%s has no invitation: %v", names[i], err)
		}
	}
	t.Log("OK both colleagues find the invitation in their calendar")
}

func urlTime(t time.Time) string { return strings.ReplaceAll(t.Format(time.RFC3339), "+", "%2B") }

// TestOldScopeAPI: a token from a client registered before calendars and contacts (mail scope
// only), as every CLI, MCP and web session holds until the person signs in again. Mail keeps
// working although every JMAP request names the calendar capabilities, and calendar and contact
// operations answer 401 "sign in again".
func TestOldScopeAPI(t *testing.T) {
	hc := httpClient(t, instanceTLS(t))
	name := "calsc-" + randHex(3)
	tok, _ := loginScope(t, hc, name, createAccount(t, hc, adminAuth(t), name), "", "openid offline_access urn:ietf:params:oauth:scope:mail")

	call(t, tok, nil, "GET", "/api/v1/mail/streams/inbox", nil, 200, nil)
	call(t, tok, nil, "GET", "/api/v1/mail/search?q=anything", nil, 200, nil)
	t.Log("OK mail works with a token without the calendars and contacts scopes")

	now := time.Now()
	for _, path := range []string{
		"/api/v1/calendar/events?after=" + urlTime(now) + "&before=" + urlTime(now.Add(24*time.Hour)),
		"/api/v1/calendar/events/b",
		"/api/v1/calendar/calendars",
		"/api/v1/contacts",
	} {
		var problem struct{ Detail string }
		call(t, tok, nil, "GET", path, nil, 401, &problem)
		if !strings.Contains(problem.Detail, "sign in again to use calendars and contacts") {
			t.Errorf("GET %s: %q", path, problem.Detail)
		}
	}
	t.Log("OK list-events, read-event, list-calendars and list-contacts answer 401 sign in again")
}
