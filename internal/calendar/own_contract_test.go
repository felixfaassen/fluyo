//go:build contract

package calendar_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

// TestOwnAddressesContract: a person in a group with an alias, renamed by the admin. Stalwart lists
// the group's alias among the person's sending identities and calendar addresses, and the session
// does not show it; Fluyo asks the directory whose each address is, so the alias stays a recipient
// of a reply to everyone and is no calendar address of the person's. After the rename Stalwart
// keeps the old calendar address as the default and sends no invitation from it; Fluyo organises
// from the new address, also with a booking key, and makes it the default with the person's token,
// after which invitations go out again.
func TestOwnAddressesContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(3)
	dom := domainID(t, hc, admin)
	groupAddr := "ownct-" + tag + "-team@" + domain
	aliasAddr := "ownct-" + tag + "-alias@" + domain
	group := newPrincipal(t, hc, admin, map[string]any{"@type": "Group", "name": "ownct-" + tag + "-team", "domainId": dom,
		"aliases": map[string]any{"0": map[string]any{"name": "ownct-" + tag + "-alias", "domainId": dom, "enable": true}}})
	u := newScopedUser(t, hc, admin, "ownct-"+tag+"-u", true, oidc.WebScopes)
	b := newUser(t, hc, admin, "ownct-"+tag+"-b", true)
	uID := accountID(t, hc, u)
	joinGroup(t, hc, admin, uID, group)

	// What Stalwart gives the member: the group's alias as an identity and a calendar address, and
	// the directory names the group as its owner.
	var ids struct {
		List []struct{ Email string } `json:"list"`
	}
	_ = json.Unmarshal(call(t, hc, u, jmap.Invocation{"Identity/get", map[string]any{"accountId": uID}, "0"}), &ids)
	if !slices.ContainsFunc(ids.List, func(i struct{ Email string }) bool { return strings.EqualFold(i.Email, aliasAddr) }) {
		t.Fatalf("Identity/get %+v; want the group's alias %s among them", ids.List, aliasAddr)
	}
	if pi := call(t, hc, u, jmap.Invocation{"ParticipantIdentity/get", map[string]any{"accountId": uID}, "0"}); !strings.Contains(string(pi), "mailto:"+aliasAddr) {
		t.Fatalf("ParticipantIdentity/get lists no address for the group's alias: %s", pi)
	}
	var q struct {
		IDs []string `json:"ids"`
	}
	_ = json.Unmarshal(call(t, hc, u, jmap.Invocation{"Principal/query", map[string]any{"accountId": uID, "filter": map[string]any{"email": aliasAddr}}, "0"}), &q)
	if !slices.Equal(q.IDs, []string{group}) {
		t.Fatalf("Principal/query by the alias: %v, want [%s]", q.IDs, group)
	}
	t.Log("OK Stalwart lists the group's alias as the member's identity and calendar address; the directory names the group")

	ucal, _ := fresh(hc, u)
	me, err := ucal.Me(ctx)
	if err != nil || !slices.Equal(me, []string{u.addr}) {
		t.Fatalf("calendar Me = %v, %v; want [%s] without %s and %s", me, err, u.addr, groupAddr, aliasAddr)
	}
	subject := "Own addresses " + tag
	bm := mail.New(&jmap.Client{HTTP: hc, Server: base, Token: b.jc.Token})
	if _, err := bm.Send(ctx, mail.Draft{To: []jmap.Address{{Email: u.addr}, {Email: aliasAddr}, {Email: groupAddr}}, Subject: subject, Text: "x"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	um := mail.New(&jmap.Client{HTTP: hc, Server: base, Token: u.jc.Token})
	var msg string
	retry(t, "the message reaches u", func() error {
		res, err := um.Search(ctx, mail.Query{Text: "addresses " + tag}, mail.Page{Limit: 5})
		if err != nil || len(res) == 0 {
			return fmt.Errorf("not there (%w)", err)
		}
		msg = res[0].ID
		return nil
	})
	to, _, err := um.Everyone(ctx, msg)
	var got []string
	for _, a := range to {
		got = append(got, strings.ToLower(a.Email))
	}
	slices.Sort(got)
	want := []string{aliasAddr, b.addr, groupAddr}
	slices.Sort(want)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Everyone = %v, %v; want %v: the group and its alias stay, the own address goes", got, err, want)
	}
	t.Log("OK the calendar leaves the group's alias out of the own addresses, and a reply to everyone keeps it")

	// The booking key is made before the rename, as a booking page's is.
	key, err := u.cal.BookingKey(ctx)
	if err != nil {
		t.Fatalf("BookingKey: %v", err)
	}
	newName := "ownct-" + tag + "-renamed"
	newAddr := newName + "@" + domain
	upd, _ := json.Marshal([]any{"x:Account/set", map[string]any{"update": map[string]any{uID: map[string]any{"name": newName}}}, "0"})
	var out struct {
		Updated map[string]any `json:"updated"`
	}
	adminCall(t, hc, admin, string(upd), &out)
	if _, ok := out.Updated[uID]; !ok {
		t.Fatalf("%s not renamed", u.addr)
	}
	if pi := call(t, hc, u, jmap.Invocation{"ParticipantIdentity/get", map[string]any{"accountId": uID}, "0"}); strings.Contains(string(pi), "mailto:"+newAddr) {
		t.Fatalf("ParticipantIdentity/get already lists the new address: %s; Stalwart refreshes it now", pi)
	}
	t.Logf("OK after the rename to %s Stalwart's calendar addresses still hold only the old one", newAddr)

	// A booking with the key before the person opens Fluyo again: organised from the new address.
	page := calendar.New(&jmap.Client{HTTP: hc, Server: base, Token: key})
	bk := calendar.DefaultBooking()
	bk.On, bk.Title = true, "Renamed booking "+tag
	now := time.Now()
	busy, err := page.Busy(ctx, now, now.AddDate(0, 0, 14))
	if err != nil {
		t.Fatalf("Busy with the key: %v", err)
	}
	slots := bk.Slots(busy, nil, 30*time.Minute, now, now.AddDate(0, 0, 14), now)
	if len(slots) == 0 {
		t.Fatal("an empty calendar offers no times")
	}
	ev, err := page.Book(ctx, bk, calendar.BookRequest{Start: slots[0].Start, Minutes: 30, Name: "Guest", Email: b.addr}, nil, now)
	if err != nil || ev.Organizer != newAddr {
		t.Fatalf("Book with the key after the rename: %+v, %v; want organised from %s", ev, err, newAddr)
	}
	day := slots[0].Start.Truncate(24 * time.Hour)
	if got := copyOf(t, b, bk.Title+": Guest", day.Add(-24*time.Hour), day.Add(48*time.Hour)); got.Organizer != newAddr {
		t.Fatalf("the guest's copy is organised by %s, want %s", got.Organizer, newAddr)
	}
	t.Log("OK a booking with the key after the rename is organised from the new address and reaches the guest")

	// The person's own token: the new address becomes the default, and invitations go out from it.
	ucal, _ = fresh(hc, u)
	if me, err := ucal.Me(ctx); err != nil || len(me) == 0 || me[0] != newAddr || slices.Contains(me, u.addr) {
		t.Fatalf("calendar Me after the rename = %v, %v; want %s first and no %s", me, err, newAddr, u.addr)
	}
	var pi struct {
		List []struct {
			CalendarAddress string `json:"calendarAddress"`
			IsDefault       bool   `json:"isDefault"`
		} `json:"list"`
	}
	_ = json.Unmarshal(call(t, hc, u, jmap.Invocation{"ParticipantIdentity/get", map[string]any{"accountId": uID}, "0"}), &pi)
	if !slices.ContainsFunc(pi.List, func(p struct {
		CalendarAddress string `json:"calendarAddress"`
		IsDefault       bool   `json:"isDefault"`
	}) bool {
		return p.IsDefault && strings.EqualFold(p.CalendarAddress, "mailto:"+newAddr)
	}) {
		t.Fatalf("ParticipantIdentity/get %+v; want %s the default", pi.List, newAddr)
	}
	at := time.Now().AddDate(0, 0, 20).Truncate(time.Hour)
	title := "Renamed invite " + tag
	if ev, err := ucal.Create(ctx, calendar.NewEvent{Title: title, Start: at, End: at.Add(time.Hour), Attendees: []jmap.Address{{Email: b.addr}}}); err != nil || ev.Organizer != newAddr {
		t.Fatalf("Create after the rename: %+v, %v; want organised from %s", ev, err, newAddr)
	}
	if got := copyOf(t, b, title, at.Add(-time.Hour), at.Add(2*time.Hour)); got.Organizer != newAddr {
		t.Fatalf("the attendee's copy is organised by %s, want %s", got.Organizer, newAddr)
	}
	if id, err := mail.New(&jmap.Client{HTTP: hc, Server: base, Token: u.jc.Token}).Me(ctx); err != nil || !strings.EqualFold(id.Email, newAddr) {
		t.Fatalf("mail Me after the rename = %+v, %v; want %s", id, err, newAddr)
	}
	t.Log("OK the person's token makes the new address the default; invitations and mail go out from it")
}
