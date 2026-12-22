//go:build contract

package calendar_test

// The routes the organisation-wide calendar spike found (docs/research/2026-12-org-calendar-spike.md):
// a person shares their own calendar with a group using their own token, a group owns a calendar
// everyone reads, and a room books itself. They pin what the build of the organisation settings
// relies on, so an engine bump that changes one fails here.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/jmap"
)

// fresh is u's calendar on a new session, so accounts shared or joined since sign-in show.
func fresh(hc *http.Client, u user) (*calendar.Calendar, *jmap.Client) {
	jc := &jmap.Client{HTTP: hc, Server: base, Token: u.jc.Token}
	return calendar.New(jc), jc
}

func accountID(t *testing.T, hc *http.Client, u user) string {
	t.Helper()
	_, jc := fresh(hc, u)
	if err := jc.Session(context.Background()); err != nil {
		t.Fatal(err)
	}
	return jc.AccountID()
}

func domainID(t *testing.T, hc *http.Client, admin string) string {
	t.Helper()
	var dom struct {
		List []struct{ ID, Name string } `json:"list"`
	}
	adminCall(t, hc, admin, `["x:Domain/get",{"properties":["name"]},"0"]`, &dom)
	for _, d := range dom.List {
		if d.Name == domain {
			return d.ID
		}
	}
	t.Fatalf("domain %s not found", domain)
	return ""
}

// newPrincipal creates a group or resource with the admin and destroys it when the test ends.
// Create groups before their members: a group with members cannot be destroyed (objectIsLinked).
func newPrincipal(t *testing.T, hc *http.Client, admin string, obj map[string]any) string {
	t.Helper()
	create, _ := json.Marshal([]any{"x:Account/set", map[string]any{"create": map[string]any{"p": obj}}, "0"})
	var created struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	adminCall(t, hc, admin, string(create), &created)
	id := created.Created["p"].ID
	if id == "" {
		t.Fatalf("%v %v not created", obj["@type"], obj["name"])
	}
	t.Cleanup(func() {
		var out struct {
			Destroyed []string `json:"destroyed"`
		}
		adminCall(t, hc, admin, fmt.Sprintf(`["x:Account/set",{"destroy":[%q]},"0"]`, id), &out)
		if len(out.Destroyed) != 1 {
			t.Errorf("%v not removed", obj["name"])
		}
	})
	return id
}

// joinGroup adds the user to one group by patch, which leaves their other groups in place; a
// whole memberGroupIds map would replace them.
func joinGroup(t *testing.T, hc *http.Client, admin, userID, group string) {
	t.Helper()
	call, _ := json.Marshal([]any{"x:Account/set", map[string]any{"update": map[string]any{userID: map[string]any{"memberGroupIds/" + group: true}}}, "0"})
	var out struct {
		Updated map[string]any `json:"updated"`
	}
	adminCall(t, hc, admin, string(call), &out)
	if _, ok := out.Updated[userID]; !ok {
		t.Fatalf("%s not added to %s", userID, group)
	}
}

// call sends one method as u on a fresh session and returns its arguments.
func call(t *testing.T, hc *http.Client, u user, inv jmap.Invocation) json.RawMessage {
	t.Helper()
	_, jc := fresh(hc, u)
	res, err := jc.Call(context.Background(), inv)
	if err != nil {
		t.Fatalf("%s as %s: %v", inv[0], u.name, err)
	}
	return res[0]
}

// TestOrgCalendarContract: a default shared with a group by its owner, read by a member who joins
// later; a group-owned calendar that members read and cannot change; a room that accepts a free
// time and declines a clash.
func TestOrgCalendarContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(3)
	dom := domainID(t, hc, admin)
	everyoneName := "orgct-" + tag + "-everyone"
	everyone := newPrincipal(t, hc, admin, map[string]any{"@type": "Group", "name": everyoneName, "domainId": dom})
	shared := newPrincipal(t, hc, admin, map[string]any{"@type": "Group", "name": "orgct-" + tag + "-shared", "domainId": dom})
	room := newPrincipal(t, hc, admin, map[string]any{"@type": "Resource", "name": "orgct-" + tag + "-room", "domainId": dom, "kind": "room",
		"booking": map[string]any{"@type": "Automatic", "allowConflicts": false, "allowRecurring": true, "allowExternal": false}})
	roomAddr := "orgct-" + tag + "-room@" + domain
	a := newUser(t, hc, admin, "orgct-"+tag+"-a", true)
	b := newUser(t, hc, admin, "orgct-"+tag+"-b", true)
	adm := newUser(t, hc, admin, "orgct-"+tag+"-adm", true)
	aID, bID, admID := accountID(t, hc, a), accountID(t, hc, b), accountID(t, hc, adm)
	joinGroup(t, hc, admin, aID, everyone)
	joinGroup(t, hc, admin, bID, everyone)
	joinGroup(t, hc, admin, admID, everyone)
	joinGroup(t, hc, admin, admID, shared)
	var mg struct {
		List []struct {
			MemberGroupIDs map[string]bool `json:"memberGroupIds"`
		} `json:"list"`
	}
	adminCall(t, hc, admin, fmt.Sprintf(`["x:Account/get",{"ids":[%q],"properties":["memberGroupIds"]},"0"]`, admID), &mg)
	if len(mg.List) != 1 || !mg.List[0].MemberGroupIDs[everyone] || !mg.List[0].MemberGroupIDs[shared] {
		t.Fatalf("groups after two patches: %+v, want %s and %s", mg.List, everyone, shared)
	}
	t.Log("OK a membership patch leaves the person's other groups in place")

	ams, _ := time.LoadLocation("Europe/Amsterdam")
	day := time.Now().In(ams).AddDate(0, 0, 8)
	for day.Weekday() != time.Wednesday {
		day = day.AddDate(0, 0, 1)
	}
	at := func(h, m int) time.Time { return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, ams) }
	from, to := at(0, 0), at(23, 59)
	titles := func(u user) []string {
		c, _ := fresh(hc, u)
		l, err := c.Events(ctx, from, to, "")
		if err != nil {
			t.Fatalf("Events as %s: %v", u.name, err)
		}
		var out []string
		for _, e := range l {
			out = append(out, e.Title+"@"+e.Location)
		}
		return out
	}
	has := func(l []string, s string) bool {
		for _, x := range l {
			if x == s {
				return true
			}
		}
		return false
	}

	// The owner finds the group by its address and shares their default calendar with it.
	var q struct{ IDs []string }
	_ = json.Unmarshal(call(t, hc, a, jmap.Invocation{"Principal/query", map[string]any{"accountId": aID,
		"filter": map[string]any{"email": everyoneName + "@" + domain}}, "0"}), &q)
	if len(q.IDs) != 1 || q.IDs[0] != everyone {
		t.Fatalf("Principal/query by the group's address: %v, want [%s]", q.IDs, everyone)
	}
	title := "Org share " + tag
	if _, err := a.cal.Create(ctx, calendar.NewEvent{Title: title, Start: at(10, 0), End: at(11, 0), Location: "Room Amstel"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	cals, err := a.cal.Calendars(ctx)
	if err != nil {
		t.Fatal(err)
	}
	def := ""
	for _, c := range cals {
		if c.Default {
			def = c.ID
		}
	}
	share := func(rights any) {
		t.Helper()
		var s struct {
			Updated    map[string]any `json:"updated"`
			NotUpdated map[string]any `json:"notUpdated"`
		}
		_ = json.Unmarshal(call(t, hc, a, jmap.Invocation{"Calendar/set", map[string]any{"accountId": aID,
			"update": map[string]any{def: map[string]any{"shareWith/" + everyone: rights}}}, "0"}), &s)
		if _, ok := s.Updated[def]; !ok {
			t.Fatalf("Calendar/set shareWith as the owner: %v", s.NotUpdated)
		}
	}
	// A share of the owner's own stays through every change of the group's entry.
	var own struct {
		Updated map[string]any `json:"updated"`
	}
	_ = json.Unmarshal(call(t, hc, a, jmap.Invocation{"Calendar/set", map[string]any{"accountId": aID,
		"update": map[string]any{def: map[string]any{"shareWith/" + admID: map[string]any{"mayReadFreeBusy": true}}}}, "0"}), &own)
	if _, ok := own.Updated[def]; !ok {
		t.Fatal("the owner cannot share with one colleague")
	}
	share(map[string]any{"mayReadFreeBusy": true, "mayReadItems": true})
	if !has(titles(b), title+"@Room Amstel") {
		t.Fatalf("a member does not read %q with its location through the group share", title)
	}
	t.Log("OK the owner shares their default calendar with a group, with their own token; a member reads title and place")

	// Free/busy only is the same as no share: busy time is open to the whole instance.
	share(map[string]any{"mayReadFreeBusy": true, "mayReadItems": false})
	if l := titles(b); has(l, title+"@Room Amstel") {
		t.Fatalf("a member still reads %q with free/busy only: %v", title, l)
	}
	share(nil)
	var sw struct {
		List []struct {
			ShareWith map[string]json.RawMessage `json:"shareWith"`
		} `json:"list"`
	}
	_ = json.Unmarshal(call(t, hc, a, jmap.Invocation{"Calendar/get", map[string]any{"accountId": aID, "ids": []string{def}, "properties": []string{"shareWith"}}, "0"}), &sw)
	if len(sw.List) != 1 || sw.List[0].ShareWith[admID] == nil || sw.List[0].ShareWith[everyone] != nil {
		t.Fatalf("shareWith after removing the group's entry: %+v, want %s only", sw.List, admID)
	}
	t.Log("OK removing the group's entry leaves the owner's other shares in place")
	var av struct {
		List []struct {
			Event json.RawMessage `json:"event"`
		} `json:"list"`
	}
	_ = json.Unmarshal(call(t, hc, b, jmap.Invocation{"Principal/getAvailability", map[string]any{"accountId": bID, "id": aID,
		"utcStart": from.UTC().Format(time.RFC3339), "utcEnd": to.UTC().Format(time.RFC3339), "showDetails": true}, "0"}), &av)
	if len(av.List) != 1 || string(av.List[0].Event) != "null" {
		t.Fatalf("availability without a share: %+v, want one busy period without details", av.List)
	}
	t.Log("OK without a share a colleague sees busy time only")

	// A colleague who joins the group later reads the share without the owner doing anything.
	share(map[string]any{"mayReadFreeBusy": true, "mayReadItems": true})
	c := newUser(t, hc, admin, "orgct-"+tag+"-c", true)
	if has(titles(c), title+"@Room Amstel") {
		t.Fatal("a non-member reads the group share")
	}
	joinGroup(t, hc, admin, accountID(t, hc, c), everyone)
	retry(t, "a new member reads the share", func() error {
		if !has(titles(c), title+"@Room Amstel") {
			return fmt.Errorf("not yet")
		}
		return nil
	})
	t.Log("OK a member who joins later reads the share at once")

	// A member of the group "shared" makes a calendar in the group's account, shared read-only with everyone.
	var mk struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	_ = json.Unmarshal(call(t, hc, adm, jmap.Invocation{"Calendar/set", map[string]any{"accountId": shared, "create": map[string]any{"oc": map[string]any{
		"name": "Office closures", "shareWith": map[string]any{everyone: map[string]any{"mayReadFreeBusy": true, "mayReadItems": true}}}}}, "0"}), &mk)
	oc := mk.Created["oc"].ID
	if oc == "" {
		t.Fatal("a group member cannot create a calendar in the group's account")
	}
	closed := "Office closed " + tag
	ev := map[string]any{"calendarIds": map[string]bool{oc: true}, "title": closed, "start": at(0, 0).Format("2006-01-02T15:04:05"),
		"duration": "P1D", "showWithoutTime": true, "freeBusyStatus": "free"}
	raw := call(t, hc, adm, jmap.Invocation{"CalendarEvent/set", map[string]any{"accountId": shared, "create": map[string]any{"e": ev}}, "0"})
	if !strings.Contains(string(raw), `"created"`) {
		t.Fatalf("a group member cannot add an event: %s", raw)
	}
	if !has(titles(b), closed+"@") {
		t.Fatalf("a reader does not see %q", closed)
	}
	ev["title"] = "Not allowed " + tag
	raw = call(t, hc, b, jmap.Invocation{"CalendarEvent/set", map[string]any{"accountId": shared, "create": map[string]any{"e": ev}}, "0"})
	if !strings.Contains(string(raw), `"forbidden"`) {
		t.Fatalf("a reader writes to the group calendar: %s", raw)
	}
	t.Log("OK a group-owned calendar: its members write, everyone reads, readers cannot write")

	// The room is listed for every user and answers invitations itself.
	var rq struct{ IDs []string }
	_ = json.Unmarshal(call(t, hc, a, jmap.Invocation{"Principal/query", map[string]any{"accountId": aID, "filter": map[string]any{"type": "location"}}, "0"}), &rq)
	if !has(rq.IDs, room) {
		t.Fatalf("Principal/query type location: %v, want %s in it", rq.IDs, room)
	}
	book := func(u user, what string, h int) string {
		t.Helper()
		e, err := u.cal.Create(ctx, calendar.NewEvent{Title: what + " " + tag, Start: at(h, 0), End: at(h+1, 0), Attendees: []jmap.Address{{Email: roomAddr, Name: "Room"}}})
		if err != nil {
			t.Fatalf("booking the room: %v", err)
		}
		st := ""
		retry(t, "the room answers "+what, func() error {
			got, err := u.cal.Event(ctx, e.ID)
			if err != nil {
				return err
			}
			if st = status(got, roomAddr); st == "needs-action" {
				return fmt.Errorf("no answer yet")
			}
			return nil
		})
		return st
	}
	if st := book(a, "Room booking", 14); st != "accepted" {
		t.Fatalf("the room answers a free time with %q", st)
	}
	if st := book(b, "Room clash", 14); st != "declined" {
		t.Fatalf("the room answers a clash with %q", st)
	}
	t.Log("OK a room accepts a free time and declines a clash by itself")
}
