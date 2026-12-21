//go:build contract

package calendar_test

// Probes for the organisation-wide calendar spike (#113). Each step logs what Stalwart answers,
// prefixed PROBE, so the spike doc can quote it; the steps that prove a usable route stay as
// contract tests, the rest go before the PR is ready.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/jmap"
)

// adminRaw sends one admin method call and returns the raw method response; it never fails the test.
func adminRaw(hc *http.Client, auth, call string) string {
	body := `{"using":["urn:ietf:params:jmap:core","urn:stalwart:jmap"],"methodCalls":[` + call + `]}`
	req, _ := http.NewRequest(http.MethodPost, base+"/jmap/", strings.NewReader(body))
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return "error: " + err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	var r struct {
		MethodResponses []json.RawMessage `json:"methodResponses"`
	}
	if json.Unmarshal(b, &r) != nil || len(r.MethodResponses) == 0 {
		return fmt.Sprintf("HTTP %d %.300s", resp.StatusCode, b)
	}
	return string(r.MethodResponses[0])
}

// userRaw sends calls as u with a fresh session and returns the responses, or the error, as text.
func userRaw(hc *http.Client, u user, calls ...jmap.Invocation) string {
	jc := &jmap.Client{HTTP: hc, Server: base, Token: u.jc.Token}
	res, err := jc.Call(context.Background(), calls...)
	if err != nil {
		return "error: " + err.Error()
	}
	out := make([]string, len(res))
	for i, r := range res {
		out[i] = string(r)
	}
	return strings.Join(out, " | ")
}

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
func newPrincipal(t *testing.T, hc *http.Client, admin string, obj map[string]any) string {
	t.Helper()
	create, _ := json.Marshal([]any{"x:Account/set", map[string]any{"create": map[string]any{"p": obj}}, "0"})
	raw := adminRaw(hc, admin, string(create))
	t.Logf("PROBE create %v %v: %s", obj["@type"], obj["name"], raw)
	var r []json.RawMessage
	var created struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	if json.Unmarshal([]byte(raw), &r) != nil || len(r) < 2 || json.Unmarshal(r[1], &created) != nil || created.Created["p"].ID == "" {
		t.Fatalf("%v %v not created", obj["@type"], obj["name"])
	}
	id := created.Created["p"].ID
	t.Cleanup(func() {
		t.Logf("PROBE destroy %v: %s", obj["name"], adminRaw(hc, admin, fmt.Sprintf(`["x:Account/set",{"destroy":[%q]},"0"]`, id)))
	})
	return id
}

func setGroups(t *testing.T, hc *http.Client, admin, userID string, groups ...string) {
	t.Helper()
	m := map[string]bool{}
	for _, g := range groups {
		m[g] = true
	}
	call, _ := json.Marshal([]any{"x:Account/set", map[string]any{"update": map[string]any{userID: map[string]any{"memberGroupIds": m}}}, "0"})
	t.Logf("PROBE memberGroupIds %s=%v: %s", userID, groups, adminRaw(hc, admin, string(call)))
}

func TestOrgCalendarProbe(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(3)
	dom := domainID(t, hc, admin)
	// Groups first, so their clean-up runs after the members are gone.
	everyone := newPrincipal(t, hc, admin, map[string]any{"@type": "Group", "name": "orgp-" + tag + "-everyone", "domainId": dom})
	shared := newPrincipal(t, hc, admin, map[string]any{"@type": "Group", "name": "orgp-" + tag + "-shared", "domainId": dom})
	a := newUser(t, hc, admin, "orgp-"+tag+"-a", true)     // shares their calendar
	b := newUser(t, hc, admin, "orgp-"+tag+"-b", true)     // a colleague
	adm := newUser(t, hc, admin, "orgp-"+tag+"-adm", true) // a Fluyo admin
	aID, bID, admID := accountID(t, hc, a), accountID(t, hc, b), accountID(t, hc, adm)

	setGroups(t, hc, admin, aID, everyone)
	setGroups(t, hc, admin, bID, everyone)
	setGroups(t, hc, admin, admID, everyone, shared)

	ams, _ := time.LoadLocation("Europe/Amsterdam")
	day := time.Now().In(ams).AddDate(0, 0, 8)
	for day.Weekday() != time.Wednesday {
		day = day.AddDate(0, 0, 1)
	}
	at := func(h, m int) time.Time { return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, ams) }
	from, to := at(0, 0), at(23, 59)

	// Q1: what principals does a user see; is there one for everybody?
	t.Logf("PROBE principals as b: %s", userRaw(hc, b,
		jmap.Invocation{"Principal/query", map[string]any{"accountId": bID}, "q"},
		jmap.Invocation{"Principal/get", map[string]any{"accountId": bID, "#ids": map[string]any{"resultOf": "q", "name": "Principal/query", "path": "/ids"}, "properties": []string{"name", "type", "email"}}, "g"},
	))
	t.Logf("PROBE principals type group as b: %s", userRaw(hc, b,
		jmap.Invocation{"Principal/query", map[string]any{"accountId": bID, "filter": map[string]any{"type": "group"}}, "q"}))
	_, bjc := fresh(hc, b)
	if accts, err := bjc.Accounts(ctx); err == nil {
		for id, ac := range accts {
			t.Logf("PROBE b session account %s name=%s personal=%v readOnly=%v", id, ac.Name, ac.IsPersonal, ac.IsReadOnly)
		}
	}
	// shareWith keyed by the domain id and by an unknown id.
	t.Logf("PROBE shareWith domain id %s: %s", dom, userRaw(hc, a,
		jmap.Invocation{"Calendar/set", map[string]any{"accountId": aID, "update": map[string]any{"b": map[string]any{"shareWith": map[string]any{dom: map[string]any{"mayReadItems": true}}}}}, "0"}))

	// Q2: a shares their default calendar with the group, with their own token.
	t.Logf("PROBE a finds the group by address: %s", userRaw(hc, a,
		jmap.Invocation{"Principal/query", map[string]any{"accountId": aID, "filter": map[string]any{"email": "orgp-" + tag + "-everyone@" + domain}}, "0"}))
	title := "Org probe " + tag
	if _, err := a.cal.Create(ctx, calendar.NewEvent{Title: title, Start: at(10, 0), End: at(11, 0), Location: "Room Amstel"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	cals, err := a.cal.Calendars(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defCal := ""
	for _, c := range cals {
		if c.Default {
			defCal = c.ID
		}
	}
	share := func(rights any) string {
		return userRaw(hc, a, jmap.Invocation{"Calendar/set", map[string]any{"accountId": aID, "update": map[string]any{defCal: map[string]any{"shareWith/" + everyone: rights}}}, "0"},
			jmap.Invocation{"Calendar/get", map[string]any{"accountId": aID, "ids": []string{defCal}, "properties": []string{"shareWith"}}, "1"})
	}
	t.Logf("PROBE a shares default calendar %s with details: %s", defCal, share(map[string]any{"mayReadFreeBusy": true, "mayReadItems": true}))
	readAs := func(u user, what string) []calendar.Event {
		c, _ := fresh(hc, u)
		l, err := c.Events(ctx, from, to, "")
		var seen []string
		for _, e := range l {
			seen = append(seen, fmt.Sprintf("%s title=%q location=%q privacy=%s", e.ID, e.Title, e.Location, e.Privacy))
		}
		t.Logf("PROBE %s reads (%s): err=%v events=%v", u.name, what, err, seen)
		return l
	}
	readAvail := func(u user, uid, what string) {
		t.Logf("PROBE %s availability of a (%s): %s", u.name, what, userRaw(hc, u, jmap.Invocation{"Principal/getAvailability", map[string]any{"accountId": uid, "id": aID,
			"utcStart": from.UTC().Format(time.RFC3339), "utcEnd": to.UTC().Format(time.RFC3339), "showDetails": true}, "0"}))
	}
	hasTitle := func(l []calendar.Event) bool {
		for _, e := range l {
			if e.Title == title {
				return true
			}
		}
		return false
	}
	if !hasTitle(readAs(b, "shared with details")) {
		t.Errorf("b does not read %q through the group share", title)
	}
	readAvail(b, bID, "shared with details")

	t.Logf("PROBE a narrows the share to free/busy: %s", share(map[string]any{"mayReadFreeBusy": true, "mayReadItems": false}))
	readAs(b, "free/busy share")
	readAvail(b, bID, "free/busy share")
	t.Logf("PROBE a removes the share: %s", share(nil))
	readAs(b, "no share")
	readAvail(b, bID, "no share")

	// Q2: a colleague who joins the group later reads the share without a doing anything.
	t.Logf("PROBE a shares again: %s", share(map[string]any{"mayReadFreeBusy": true, "mayReadItems": true}))
	c := newUser(t, hc, admin, "orgp-"+tag+"-c", true)
	cID := accountID(t, hc, c)
	if hasTitle(readAs(c, "before joining")) {
		t.Errorf("c reads %q before joining the group", title)
	}
	setGroups(t, hc, admin, cID, everyone)
	joined := false
	for range 10 {
		if hasTitle(readAs(c, "after joining")) {
			joined = true
			break
		}
		time.Sleep(2 * time.Second)
	}
	if !joined {
		t.Errorf("c does not read %q after joining the group", title)
	}

	// Q3: a calendar owned by the group "shared", made by its member adm, shared read-only with everyone.
	mk := userRaw(hc, adm, jmap.Invocation{"Calendar/set", map[string]any{"accountId": shared, "create": map[string]any{"oc": map[string]any{
		"name": "Office closures " + tag, "shareWith": map[string]any{everyone: map[string]any{"mayReadFreeBusy": true, "mayReadItems": true}}}}}, "0"})
	t.Logf("PROBE adm creates a calendar in the group account: %s", mk)
	var mkRes struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	_ = json.Unmarshal([]byte(strings.SplitN(mk, " | ", 2)[0]), &mkRes)
	ocID := mkRes.Created["oc"].ID
	closed := "Office closed " + tag
	ev := map[string]any{"calendarIds": map[string]bool{ocID: true}, "title": closed, "start": at(0, 0).Format("2006-01-02T15:04:05"),
		"duration": "P1D", "showWithoutTime": true, "freeBusyStatus": "free"}
	t.Logf("PROBE adm adds an all-day event to it: %s", userRaw(hc, adm, jmap.Invocation{"CalendarEvent/set", map[string]any{"accountId": shared, "create": map[string]any{"e": ev}}, "0"}))
	bl := readAs(b, "group-owned calendar")
	found := false
	for _, e := range bl {
		found = found || e.Title == closed
	}
	if !found {
		t.Errorf("b does not read %q from the group-owned calendar", closed)
	}
	ev["title"] = "b writes " + tag
	t.Logf("PROBE b writes to the group-owned calendar: %s", userRaw(hc, b, jmap.Invocation{"CalendarEvent/set", map[string]any{"accountId": shared, "create": map[string]any{"e": ev}}, "0"}))
	t.Logf("PROBE b calendars in the everyone account: %s", userRaw(hc, b, jmap.Invocation{"Calendar/get", map[string]any{"accountId": everyone, "properties": []string{"name", "myRights"}}, "0"}))
	t.Logf("PROBE b mailboxes in the everyone account: %s", userRaw(hc, b, jmap.Invocation{"Mailbox/get", map[string]any{"accountId": everyone, "properties": []string{"name", "myRights"}}, "0"}))
	t.Logf("PROBE b calendars in the shared account: %s", userRaw(hc, b, jmap.Invocation{"Calendar/get", map[string]any{"accountId": shared, "properties": []string{"name", "myRights", "shareWith"}}, "0"}))
	t.Logf("PROBE adm lists shared calendars: %s", userRaw(hc, adm, jmap.Invocation{"Calendar/get", map[string]any{"accountId": shared, "properties": []string{"name", "myRights", "shareWith"}}, "0"}))

	// Q3: a room with automatic booking.
	room := newPrincipal(t, hc, admin, map[string]any{"@type": "Resource", "name": "orgp-" + tag + "-room", "domainId": dom, "kind": "room",
		"capacity": 8, "location": "First floor", "booking": map[string]any{"@type": "Automatic", "allowConflicts": false, "allowRecurring": true, "allowExternal": false}})
	roomAddr := "orgp-" + tag + "-room@" + domain
	t.Logf("PROBE rooms as a: %s", userRaw(hc, a,
		jmap.Invocation{"Principal/query", map[string]any{"accountId": aID, "filter": map[string]any{"type": "location"}}, "q"},
		jmap.Invocation{"Principal/get", map[string]any{"accountId": aID, "#ids": map[string]any{"resultOf": "q", "name": "Principal/query", "path": "/ids"}}, "g"}))
	book := func(u user, what string, h int) {
		e, err := u.cal.Create(ctx, calendar.NewEvent{Title: what + " " + tag, Start: at(h, 0), End: at(h+1, 0), Attendees: []jmap.Address{{Email: roomAddr, Name: "Room"}}})
		if err != nil {
			t.Logf("PROBE %s books the room: %v", u.name, err)
			return
		}
		st := ""
		for range 10 {
			got, err := u.cal.Event(ctx, e.ID)
			if err == nil {
				st = status(got, roomAddr)
				if st != "needs-action" {
					break
				}
			}
			time.Sleep(2 * time.Second)
		}
		t.Logf("PROBE %s books the room (%s): room answers %q", u.name, what, st)
	}
	book(a, "Room booking", 14)
	book(b, "Room clash", 14)
	book(b, "Room later", 16)
	t.Logf("PROBE b availability of the room: %s", userRaw(hc, b, jmap.Invocation{"Principal/getAvailability", map[string]any{"accountId": bID, "id": room,
		"utcStart": from.UTC().Format(time.RFC3339), "utcEnd": to.UTC().Format(time.RFC3339), "showDetails": true}, "0"}))
	t.Logf("PROBE adm reads the room calendar: %s", userRaw(hc, adm, jmap.Invocation{"Calendar/get", map[string]any{"accountId": room}, "0"}))

	// Q2/Q4: can a user join a group themselves?
	t.Logf("PROBE b joins shared themselves: %s", userRaw(hc, b, jmap.Invocation{"x:Account/set", map[string]any{"update": map[string]any{bID: map[string]any{"memberGroupIds/" + shared: true}}}, "0"}))

	// Q4: the admin's own rights minus password changes and deletion; what can it do? (A key with
	// only authenticate and sysAccount{Get,Query,Update} may not update a user at all: it lacks the
	// permissions the user holds.)
	keyRes := adminRaw(hc, admin, `["x:ApiKey/set",{"create":{"k":{"description":"orgp probe","permissions":{"@type":"Disable","permissions":{"sysAccountPasswordUpdate":true,"sysAccountPasswordGet":true,"sysAccountDestroy":true}}}}},"0"]`)
	var kr []json.RawMessage
	var key struct {
		Created map[string]struct{ ID, Secret string } `json:"created"`
	}
	if json.Unmarshal([]byte(keyRes), &kr) == nil && len(kr) > 1 && json.Unmarshal(kr[1], &key) == nil && key.Created["k"].Secret != "" {
		t.Logf("PROBE admin API key created: id %s", key.Created["k"].ID)
		t.Cleanup(func() {
			t.Logf("PROBE destroy key: %s", adminRaw(hc, admin, fmt.Sprintf(`["x:ApiKey/set",{"destroy":[%q]},"0"]`, key.Created["k"].ID)))
		})
		k := "Bearer " + key.Created["k"].Secret
		t.Logf("PROBE key adds c to shared: %s", adminRaw(hc, k, fmt.Sprintf(`["x:Account/set",{"update":{%q:{"memberGroupIds/%s":true}}},"0"]`, cID, shared)))
		pw := randHex(16)
		t.Logf("PROBE key sets c's password: %s", strings.ReplaceAll(adminRaw(hc, k, fmt.Sprintf(`["x:Account/set",{"update":{%q:{"credentials":{"0":{"@type":"Password","secret":%q}}}}},"0"]`, cID, pw)), pw, "<pw>"))
		req, _ := http.NewRequest(http.MethodGet, base+"/.well-known/jmap", nil)
		req.SetBasicAuth(c.name, pw)
		if resp, err := hc.Do(req); err == nil {
			t.Logf("PROBE c signs in with the password the key set: HTTP %d", resp.StatusCode)
			_ = resp.Body.Close()
		}
		t.Logf("PROBE key reads settings: %s", adminRaw(hc, k, `["x:Sharing/get",{"ids":["singleton"]},"0"]`))
		kg := adminRaw(hc, k, fmt.Sprintf(`["x:Account/set",{"create":{"g":{"@type":"Group","name":"orgp-%s-keygroup","domainId":%q}}},"0"]`, tag, dom))
		t.Logf("PROBE key creates a group: %s", kg)
		var kgr []json.RawMessage
		var kgc struct {
			Created map[string]struct{ ID string } `json:"created"`
		}
		if json.Unmarshal([]byte(kg), &kgr) == nil && len(kgr) > 1 && json.Unmarshal(kgr[1], &kgc) == nil && kgc.Created["g"].ID != "" {
			t.Logf("PROBE destroy keygroup: %s", adminRaw(hc, admin, fmt.Sprintf(`["x:Account/set",{"destroy":[%q]},"0"]`, kgc.Created["g"].ID)))
		}
	} else {
		t.Logf("PROBE admin API key: %s", keyRes)
	}
}
