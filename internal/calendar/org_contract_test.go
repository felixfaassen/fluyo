//go:build contract

package calendar_test

// The routes the organisation-wide calendar spike found (docs/research/2026-12-org-calendar-spike.md):
// a person shares their own calendar with a group using their own token, a group owns a calendar
// everyone reads, and a room books itself. They pin what the build of the organisation settings
// relies on, so an engine bump that changes one fails here.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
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
// time and declines a clash. Then the groups deploy/install.sh made: both exist and refuse mail, a
// member's Fluyo mail leaves from their own address, and Fluyo's own calls share a default
// calendar, make a calendar everyone reads, list the rooms and hide the group accounts.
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

	installGroups(t, ctx, hc, admin, tag, b, adm, roomAddr)
}

// installGroups checks the groups deploy/install.sh made (docs/deploy.md, "Groups for everyone")
// and Fluyo's calls on them. b and adm are users of the test; they join the install's groups by
// patch, as the install does, and leave them when they are destroyed.
func installGroups(t *testing.T, ctx context.Context, hc *http.Client, admin, tag string, b, adm user, roomAddr string) {
	t.Helper()
	out, err := exec.Command("kubectl", "--context", kubeContext, "-n", "fluyo", "get", "secret", "fluyo-groups",
		"-o", "jsonpath={.data.everyone}").Output()
	if err != nil {
		t.Fatalf("reading Secret fluyo-groups: %v", err)
	}
	name, err := base64.StdEncoding.DecodeString(string(out))
	if err != nil || !strings.HasPrefix(string(name), "everyone-") || len(name) < len("everyone-")+16 {
		t.Fatalf("Secret fluyo-groups names %q, want everyone-<16 hex>", name)
	}
	org := calendar.Org{Everyone: string(name) + "@" + domain, Calendars: "calendars@" + domain}
	var all struct {
		List []struct {
			ID             string          `json:"id"`
			Type           string          `json:"@type"`
			Name           string          `json:"name"`
			MemberGroupIDs map[string]bool `json:"memberGroupIds"`
			Permissions    struct {
				Disabled map[string]bool `json:"disabledPermissions"`
			} `json:"permissions"`
		} `json:"list"`
	}
	adminCall(t, hc, admin, `["x:Account/get",{"properties":["name","memberGroupIds","permissions"]},"0"]`, &all)
	ids := map[string]string{}
	for _, x := range all.List {
		ids[x.Name] = x.ID
		if x.Name == string(name) || x.Name == "calendars" {
			if x.Type != "Group" || !x.Permissions.Disabled["emailReceive"] || !x.Permissions.Disabled["emailSend"] {
				t.Fatalf("%s: type %q, disabled %v; want a group that takes no mail", x.Name, x.Type, x.Permissions.Disabled)
			}
		}
	}
	everyone, calendars := ids[string(name)], ids["calendars"]
	if everyone == "" || calendars == "" {
		t.Fatalf("the install's groups: everyone %q, calendars %q", everyone, calendars)
	}
	for _, x := range all.List {
		if (x.Name == "admin" || x.Name == "smoke") && x.MemberGroupIDs[everyone] {
			t.Fatalf("%s is in the group of everyone", x.Name)
		}
	}
	t.Log("OK the install made both groups, with their mail off, and left admin and smoke out")

	// Ten groups to share z's calendar with, for the share limit below; made before z, so they are
	// removed after z.
	var others []string
	dom := domainID(t, hc, admin)
	for i := range 10 {
		others = append(others, newPrincipal(t, hc, admin, map[string]any{"@type": "Group", "name": fmt.Sprintf("orgct-%s-fill%d", tag, i), "domainId": dom}))
	}

	// A person who joins before any mail call sends from their own address, not the group's.
	z := newUser(t, hc, admin, "orgct-"+tag+"-z", true)
	zID := accountID(t, hc, z)
	joinGroup(t, hc, admin, zID, everyone)
	joinGroup(t, hc, admin, accountID(t, hc, b), everyone)
	joinGroup(t, hc, admin, accountID(t, hc, adm), everyone)
	joinGroup(t, hc, admin, accountID(t, hc, adm), calendars)
	zm := mail.New(&jmap.Client{HTTP: hc, Server: base, Token: z.jc.Token})
	bm := mail.New(&jmap.Client{HTTP: hc, Server: base, Token: b.jc.Token})
	subject := "Org from " + tag
	if _, err := zm.Send(ctx, mail.Draft{To: []jmap.Address{{Email: b.addr}}, Subject: subject, Text: "From check"}); err != nil {
		t.Fatalf("Send as a new member: %v", err)
	}
	retry(t, "the new member's message arrives", func() error {
		res, err := bm.Search(ctx, mail.Query{Text: "Org from " + tag}, mail.Page{Limit: 5})
		if err != nil || len(res) == 0 {
			return fmt.Errorf("not there (%w)", err)
		}
		msg, err := bm.Read(ctx, res[0].ID)
		if err != nil {
			return err
		}
		if len(msg.From) != 1 || !strings.EqualFold(msg.From[0].Email, z.addr) {
			t.Fatalf("From %+v, want %s", msg.From, z.addr)
		}
		return nil
	})
	t.Log("OK a new member of the group sends through Fluyo from their own address")

	// Mail to the group is refused; the sender gets a bounce.
	if _, err := zm.Send(ctx, mail.Draft{To: []jmap.Address{{Email: org.Everyone}}, Subject: "To everyone " + tag, Text: "x"}); err != nil {
		t.Fatalf("Send to the group: %v", err)
	}
	retry(t, "the bounce of mail to the group arrives", func() error {
		var q struct{ IDs []string }
		_ = json.Unmarshal(call(t, hc, z, jmap.Invocation{"Email/query", map[string]any{"accountId": zID,
			"filter": map[string]any{"subject": "Failed to deliver"}}, "0"}), &q)
		if len(q.IDs) == 0 {
			return fmt.Errorf("no bounce yet")
		}
		return nil
	})
	t.Log("OK mail to the group is refused and bounces")

	// What colleagues see, with Fluyo's own call: the group is found by address, the entry patched.
	zc := calendar.New(&jmap.Client{HTTP: hc, Server: base, Token: z.jc.Token}).Hiding(org)
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	day := time.Now().In(ams).AddDate(0, 0, 9)
	start := time.Date(day.Year(), day.Month(), day.Day(), 10, 0, 0, 0, ams)
	title := "Org z " + tag
	if _, err := zc.Create(ctx, calendar.NewEvent{Title: title, Start: start, End: start.Add(time.Hour), Location: "Room Maas"}); err != nil {
		t.Fatal(err)
	}
	reads := func() bool {
		bc, _ := fresh(hc, b)
		l, err := bc.Events(ctx, start.Add(-time.Hour), start.Add(2*time.Hour), "")
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range l {
			if e.Title == title {
				return true
			}
		}
		return false
	}
	if err := zc.ShareDefault(ctx, true); err != nil {
		t.Fatalf("ShareDefault details: %v", err)
	}
	if !reads() {
		t.Fatal("a colleague does not read the title after ShareDefault details")
	}
	if err := zc.ShareDefault(ctx, false); err != nil {
		t.Fatalf("ShareDefault busy: %v", err)
	}
	if reads() {
		t.Fatal("a colleague still reads the title after ShareDefault busy")
	}
	t.Log("OK ShareDefault shares the default calendar with the install's group and takes it away")

	// The group accounts stay out of the lists.
	zc, _ = fresh(hc, z)
	cals, err := zc.Hiding(org).Calendars(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range cals {
		if strings.EqualFold(x.Owner, org.Everyone) || strings.EqualFold(x.Owner, org.Calendars) && !x.Org {
			t.Fatalf("Calendars lists %+v", x)
		}
	}
	t.Log("OK the group accounts stay out of the calendar list")

	// A calendar everyone reads, made by an admin in the calendars group's account.
	ac := calendar.New(&jmap.Client{HTTP: hc, Server: base, Token: adm.jc.Token}).Hiding(org)
	oc, err := ac.CreateShared(ctx, "Office closures "+tag)
	if err != nil {
		t.Fatalf("CreateShared: %v", err)
	}
	t.Cleanup(func() {
		acct, local, _ := strings.Cut(oc.ID, ".")
		_ = call(t, hc, adm, jmap.Invocation{"Calendar/set", map[string]any{"accountId": acct, "destroy": []string{local}, "onDestroyRemoveEvents": true}, "0"})
	})
	bc, _ := fresh(hc, b)
	bcals, err := bc.Hiding(org).Calendars(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range bcals {
		if x.ID == oc.ID && x.Org && x.ReadOnly {
			found = true
		}
	}
	if !found {
		t.Fatalf("a colleague's calendars %+v lack %+v as the organisation's, read-only", bcals, oc)
	}
	if s, err := ac.SetShared(ctx, oc.ID, false); err != nil || s.Shared {
		t.Fatalf("SetShared off: %+v %v", s, err)
	}
	list, err := ac.SharedCalendars(ctx)
	if err != nil || !slices.ContainsFunc(list, func(x calendar.SharedCal) bool { return x.ID == oc.ID && !x.Shared }) {
		t.Fatalf("SharedCalendars %+v %v", list, err)
	}
	if _, err := zc.Hiding(org).CreateShared(ctx, "Not allowed "+tag); !errors.Is(err, calendar.ErrNotEditor) {
		t.Fatalf("CreateShared as a reader: %v, want ErrNotEditor", err)
	}
	t.Log("OK an admin makes a calendar everyone reads, and keeps it for the admins")

	rooms, err := ac.Rooms(ctx)
	if err != nil || !slices.ContainsFunc(rooms, func(r calendar.Room) bool { return r.Email == roomAddr }) {
		t.Fatalf("Rooms %+v %v, want %s", rooms, err, roomAddr)
	}
	t.Log("OK Rooms lists the room")

	// A calendar shared with the most people Stalwart allows refuses the group's entry.
	zc, _ = fresh(hc, z)
	zcals, err := zc.Calendars(ctx)
	if err != nil {
		t.Fatal(err)
	}
	def := ""
	for _, x := range zcals {
		if x.Default {
			def = x.ID
		}
	}
	patch := map[string]any{}
	for _, id := range others {
		patch["shareWith/"+id] = map[string]bool{"mayReadFreeBusy": true}
	}
	raw := call(t, hc, z, jmap.Invocation{"Calendar/set", map[string]any{"accountId": zID, "update": map[string]any{def: patch}}, "0"})
	if !strings.Contains(string(raw), `"updated"`) {
		t.Fatalf("sharing with %d accounts: %s", len(others), raw)
	}
	if err := zc.Hiding(org).ShareDefault(ctx, true); !errors.Is(err, calendar.ErrShareLimit) {
		t.Fatalf("ShareDefault at %d shares: %v, want ErrShareLimit", len(others), err)
	}
	t.Log("OK a calendar at the share limit answers ErrShareLimit")
}
