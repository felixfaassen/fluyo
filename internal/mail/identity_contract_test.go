//go:build contract

package mail_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// TestOwnIdentityContract: a user whose address sorts after a group's, added to the group before
// any mail call, gets Stalwart's identities in alphabetical order with the group's first; Fluyo
// still sends from the user's own address, and the calendar's own addresses leave the group out.
func TestOwnIdentityContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(4)
	groupName := "idct-" + tag + "-a-team"
	groupAddr := groupName + "@" + domain
	// Created first, so it is destroyed after its member: a group with members cannot be.
	group := newGroup(t, hc, admin, groupName)
	zoe := newUser(t, hc, admin, "idct-"+tag+"-zoe")
	to := newUser(t, hc, admin, "idct-"+tag+"-to")
	if groupAddr >= zoe.addr {
		t.Fatalf("the group's address %s must sort before the user's %s", groupAddr, zoe.addr)
	}
	joinGroup(t, hc, admin, sessionAccount(t, hc, zoe), group)

	// What Stalwart gives the member: an identity for the group's address, listed first.
	var ids struct {
		List []struct{ Email string } `json:"list"`
	}
	res, err := zoe.jc.Call(ctx, jmap.Invocation{"Identity/get", map[string]any{"accountId": zoe.jc.AccountID()}, "0"})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(res[0], &ids); err != nil || len(ids.List) < 2 || !strings.EqualFold(ids.List[0].Email, groupAddr) {
		t.Fatalf("Identity/get: %v %+v; want the group's identity first, beside the user's own", err, ids.List)
	}

	subject := "own identity " + tag
	send(t, zoe, to, subject)
	var from []jmap.Address
	retry(t, "the message arrives", func() error {
		res, err := to.m.Search(ctx, mail.Query{Text: "identity " + tag}, mail.Page{Limit: 10})
		if err != nil || len(res) == 0 {
			return fmt.Errorf("not there (%w)", err)
		}
		msg, err := to.m.Read(ctx, res[0].ID)
		if err != nil {
			return err
		}
		from = msg.From
		return nil
	})
	t.Logf("From of the message sent through Fluyo: %+v (the group's identity: %s)", from, groupAddr)
	if len(from) != 1 || !strings.EqualFold(from[0].Email, zoe.addr) {
		t.Fatalf("From %+v, want %s", from, zoe.addr)
	}
	if me, err := zoe.m.Me(ctx); err != nil || !strings.EqualFold(me.Email, zoe.addr) {
		t.Fatalf("Me = %+v, %v; want %s", me, err, zoe.addr)
	}

	res, err = zoe.jc.Call(ctx, jmap.Invocation{"ParticipantIdentity/get", map[string]any{"accountId": zoe.jc.AccountID()}, "0"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(string(res[0])), "mailto:"+groupAddr) {
		t.Fatalf("ParticipantIdentity/get lists no address for the group: %s", res[0])
	}
	me, err := calendar.New(&jmap.Client{HTTP: hc, Server: base, Token: zoe.jc.Token}).Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("The calendar's own addresses: %v", me)
	if len(me) == 0 || me[0] != zoe.addr || slices.Contains(me, groupAddr) {
		t.Fatalf("calendar Me = %v; want %s first and no %s", me, zoe.addr, groupAddr)
	}
}

// sessionAccount is u's account id, read on a session of its own so u's client makes no call yet.
func sessionAccount(t *testing.T, hc *http.Client, u user) string {
	t.Helper()
	jc := &jmap.Client{HTTP: hc, Server: base, Token: u.jc.Token}
	if err := jc.Session(context.Background()); err != nil {
		t.Fatal(err)
	}
	return jc.AccountID()
}

// newGroup creates a group in the test domain with the admin and destroys it when the test ends.
func newGroup(t *testing.T, hc *http.Client, admin, name string) string {
	t.Helper()
	var dom struct {
		List []struct{ ID, Name string } `json:"list"`
	}
	adminCall(t, hc, admin, `["x:Domain/get",{"properties":["name"]},"0"]`, &dom)
	i := slices.IndexFunc(dom.List, func(d struct{ ID, Name string }) bool { return d.Name == domain })
	if i < 0 {
		t.Fatalf("domain %s not found; install the instance first", domain)
	}
	create, _ := json.Marshal([]any{"x:Account/set", map[string]any{"create": map[string]any{"g": map[string]any{
		"@type": "Group", "name": name, "domainId": dom.List[i].ID,
	}}}, "0"})
	var created struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	adminCall(t, hc, admin, string(create), &created)
	id := created.Created["g"].ID
	if id == "" {
		t.Fatalf("group %s not created", name)
	}
	t.Cleanup(func() {
		var out struct {
			Destroyed []string `json:"destroyed"`
		}
		adminCall(t, hc, admin, fmt.Sprintf(`["x:Account/set",{"destroy":[%q]},"0"]`, id), &out)
		if len(out.Destroyed) != 1 {
			t.Errorf("group %s not removed", name)
		}
	})
	return id
}

// joinGroup adds the account to one group by patch, which leaves its other groups in place; a whole
// memberGroupIds map would replace them.
func joinGroup(t *testing.T, hc *http.Client, admin, account, group string) {
	t.Helper()
	call, _ := json.Marshal([]any{"x:Account/set", map[string]any{"update": map[string]any{
		account: map[string]any{"memberGroupIds/" + group: true},
	}}, "0"})
	var out struct {
		Updated map[string]any `json:"updated"`
	}
	adminCall(t, hc, admin, string(call), &out)
	if _, ok := out.Updated[account]; !ok {
		t.Fatalf("%s not added to group %s", account, group)
	}
}
