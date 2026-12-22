//go:build contract

package calendar_test

// Probe for #121: what Stalwart v1.2.2 answers about a person's own addresses. It logs and does not
// judge; it is removed before the PR is ready.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

func probeCall(t *testing.T, jc *jmap.Client, what string, calls ...jmap.Invocation) {
	t.Helper()
	res, err := jc.Call(context.Background(), calls...)
	if err != nil {
		t.Logf("PROBE %s: error %v", what, err)
		return
	}
	for i, r := range res {
		t.Logf("PROBE %s [%d]: %s", what, i, r)
	}
}

func probeSession(t *testing.T, hc *http.Client, token, what string) *jmap.Client {
	t.Helper()
	jc := &jmap.Client{HTTP: hc, Server: base, Token: token}
	if err := jc.Session(context.Background()); err != nil {
		t.Logf("PROBE %s session: error %v", what, err)
		return nil
	}
	acc, _ := jc.Accounts(context.Background())
	b, _ := json.Marshal(acc)
	t.Logf("PROBE %s session: primary %s accounts %s", what, jc.AccountID(), b)
	return jc
}

func TestOwnAddressesProbe(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(3)
	dom := domainID(t, hc, admin)
	groupName := "ownpr-" + tag + "-team"
	groupAddr := groupName + "@" + domain
	aliasAddr := "ownpr-" + tag + "-alias@" + domain
	group := newPrincipal(t, hc, admin, map[string]any{"@type": "Group", "name": groupName, "domainId": dom,
		"aliases": map[string]any{"0": map[string]any{"name": "ownpr-" + tag + "-alias", "domainId": dom, "enable": true}}})
	u := newScopedUser(t, hc, admin, "ownpr-"+tag+"-u", true, oidc.WebScopes)
	b := newUser(t, hc, admin, "ownpr-"+tag+"-b", true)
	uID := accountID(t, hc, u)
	joinGroup(t, hc, admin, uID, group)
	t.Logf("PROBE ids: user %s group %s; group %s alias %s", uID, group, groupAddr, aliasAddr)

	var g struct {
		List []map[string]any `json:"list"`
	}
	adminCall(t, hc, admin, `["x:Account/get",{"ids":["`+group+`"],"properties":["name","aliases","emailAddress"]},"0"]`, &g)
	gb, _ := json.Marshal(g.List)
	t.Logf("PROBE admin x:Account/get group: %s", gb)

	jc := probeSession(t, hc, u.jc.Token, "user")
	if jc == nil {
		t.Fatal("no session")
	}
	acct := jc.AccountID()
	probeCall(t, jc, "user Identity/get", jmap.Invocation{"Identity/get", map[string]any{"accountId": acct}, "0"})
	probeCall(t, jc, "user ParticipantIdentity/get", jmap.Invocation{"ParticipantIdentity/get", map[string]any{"accountId": acct}, "0"})
	probeCall(t, jc, "user Principal/get own+group", jmap.Invocation{"Principal/get", map[string]any{"accountId": acct, "ids": []string{acct, group}}, "0"})
	for _, a := range []string{u.addr, groupAddr, aliasAddr, "nobody-" + tag + "@" + domain, b.addr} {
		probeCall(t, jc, "user Principal/query "+a, jmap.Invocation{"Principal/query", map[string]any{"accountId": acct, "filter": map[string]any{"email": a}}, "0"})
	}
	me, err := calendar.New(&jmap.Client{HTTP: hc, Server: base, Token: u.jc.Token}).Me(ctx)
	t.Logf("PROBE user calendar Me: %v %v", me, err)

	key, err := u.cal.BookingKey(ctx)
	if err != nil {
		t.Fatalf("BookingKey: %v", err)
	}
	kc := probeSession(t, hc, key, "booking key")
	if kc != nil {
		probeCall(t, kc, "key Principal/get own", jmap.Invocation{"Principal/get", map[string]any{"accountId": kc.AccountID(), "ids": []string{kc.AccountID()}}, "0"})
		probeCall(t, kc, "key Principal/query own", jmap.Invocation{"Principal/query", map[string]any{"accountId": kc.AccountID(), "filter": map[string]any{"email": u.addr}}, "0"})
		probeCall(t, kc, "key ParticipantIdentity/get", jmap.Invocation{"ParticipantIdentity/get", map[string]any{"accountId": kc.AccountID()}, "0"})
		probeCall(t, kc, "key Identity/get", jmap.Invocation{"Identity/get", map[string]any{"accountId": kc.AccountID()}, "0"})
	}

	// The admin renames the user.
	newName := "ownpr-" + tag + "-renamed"
	newAddr := newName + "@" + domain
	upd, _ := json.Marshal([]any{"x:Account/set", map[string]any{"update": map[string]any{uID: map[string]any{"name": newName}}}, "0"})
	var out map[string]any
	adminCall(t, hc, admin, string(upd), &out)
	ob, _ := json.Marshal(out)
	t.Logf("PROBE rename %s -> %s: %s", u.addr, newAddr, ob)
	time.Sleep(2 * time.Second)

	jc = probeSession(t, hc, u.jc.Token, "user after rename")
	if jc == nil {
		t.Fatal("no session after rename")
	}
	acct = jc.AccountID()
	probeCall(t, jc, "renamed Identity/get", jmap.Invocation{"Identity/get", map[string]any{"accountId": acct}, "0"})
	probeCall(t, jc, "renamed ParticipantIdentity/get", jmap.Invocation{"ParticipantIdentity/get", map[string]any{"accountId": acct}, "0"})
	probeCall(t, jc, "renamed Principal/get own", jmap.Invocation{"Principal/get", map[string]any{"accountId": acct, "ids": []string{acct}}, "0"})
	for _, a := range []string{u.addr, newAddr} {
		probeCall(t, jc, "renamed Principal/query "+a, jmap.Invocation{"Principal/query", map[string]any{"accountId": acct, "filter": map[string]any{"email": a}}, "0"})
	}
	ucal := calendar.New(&jmap.Client{HTTP: hc, Server: base, Token: u.jc.Token})
	me, err = ucal.Me(ctx)
	t.Logf("PROBE renamed calendar Me: %v %v", me, err)

	at := time.Now().AddDate(0, 0, 9).Truncate(time.Hour)
	title := "Rename probe " + tag
	ev, err := ucal.Create(ctx, calendar.NewEvent{Title: title, Start: at, End: at.Add(time.Hour), Attendees: []jmap.Address{{Email: b.addr}}})
	evb, _ := json.Marshal(ev)
	t.Logf("PROBE renamed Create (organizer from Me): %s %v", evb, err)
	got := false
	for range 10 {
		l, err := b.cal.Events(ctx, at.Add(-time.Hour), at.Add(2*time.Hour), "")
		for _, e := range l {
			if e.Title == title {
				eb, _ := json.Marshal(e)
				t.Logf("PROBE attendee copy: %s", eb)
				got = true
			}
		}
		if got || err != nil {
			t.Logf("PROBE attendee events err %v", err)
			break
		}
		time.Sleep(2 * time.Second)
	}
	if !got {
		t.Log("PROBE the attendee got no copy of the renamed organizer's event")
	}

	// Refresh from Fluyo: a participant identity for the new address, made the default.
	probeCall(t, jc, "renamed ParticipantIdentity/set create new",
		jmap.Invocation{"ParticipantIdentity/set", map[string]any{"accountId": acct,
			"create":                map[string]any{"n": map[string]any{"calendarAddress": "mailto:" + newAddr}},
			"onSuccessSetIsDefault": "#n"}, "0"},
		jmap.Invocation{"ParticipantIdentity/get", map[string]any{"accountId": acct}, "1"})
	ucal = calendar.New(&jmap.Client{HTTP: hc, Server: base, Token: u.jc.Token})
	me, err = ucal.Me(ctx)
	t.Logf("PROBE refreshed calendar Me: %v %v", me, err)
	title2 := "Rename probe after refresh " + tag
	ev, err = ucal.Create(ctx, calendar.NewEvent{Title: title2, Start: at.Add(3 * time.Hour), End: at.Add(4 * time.Hour), Attendees: []jmap.Address{{Email: b.addr}}})
	evb, _ = json.Marshal(ev)
	t.Logf("PROBE refreshed Create: %s %v", evb, err)
	got = false
	for range 10 {
		l, _ := b.cal.Events(ctx, at.Add(2*time.Hour), at.Add(5*time.Hour), "")
		for _, e := range l {
			if e.Title == title2 {
				eb, _ := json.Marshal(e)
				t.Logf("PROBE attendee copy after refresh: %s", eb)
				got = true
			}
		}
		if got {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if !got {
		t.Log("PROBE the attendee got no copy after the refresh either")
	}
}
