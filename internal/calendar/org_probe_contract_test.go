//go:build contract

package calendar_test

// Temporary probe for review round 2 of #117: a group without an address, the DKIM signature of a
// message sent as the group, and which identity Fluyo's own send uses for a person whose name
// sorts after the group's and who joined it before their first mail call. Removed once the
// answers are in the spike doc.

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
	"github.com/felixfaassen/fluyo/internal/mail"
)

func probeRaw(hc *http.Client, u user, calls ...jmap.Invocation) string {
	_, jc := fresh(hc, u)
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

func probeAdmin(hc *http.Client, auth, call string) string {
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
	return fmt.Sprintf("HTTP %d %.1200s", resp.StatusCode, b)
}

// createdID returns the id of client id "p" in an x:Account/set answer probeAdmin returned, or "".
func createdID(raw string) string {
	i := strings.Index(raw, "{")
	if i < 0 {
		return ""
	}
	var r struct {
		MethodResponses [][3]json.RawMessage `json:"methodResponses"`
	}
	if json.Unmarshal([]byte(raw[i:]), &r) != nil || len(r.MethodResponses) == 0 {
		return ""
	}
	var c struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	_ = json.Unmarshal(r.MethodResponses[0][1], &c)
	return c.Created["p"].ID
}

// received waits for a message with subject in u's own account and returns its from and the
// names and start of its headers.
func received(hc *http.Client, u user, acct, subject string) string {
	for range 10 {
		_, jc := fresh(hc, u)
		res, err := jc.Call(context.Background(),
			jmap.Invocation{"Email/query", map[string]any{"accountId": acct, "filter": map[string]any{"subject": subject}}, "q"},
			jmap.Invocation{"Email/get", map[string]any{"accountId": acct, "#ids": map[string]any{"resultOf": "q", "name": "Email/query", "path": "/ids"},
				"properties": []string{"from", "sender", "headers"}}, "g"})
		if err == nil {
			var g struct {
				List []struct {
					From    json.RawMessage `json:"from"`
					Sender  json.RawMessage `json:"sender"`
					Headers []struct{ Name, Value string }
				} `json:"list"`
			}
			_ = json.Unmarshal(res[1], &g)
			if len(g.List) > 0 {
				m := g.List[0]
				var dkim []string
				for _, h := range m.Headers {
					if strings.EqualFold(h.Name, "DKIM-Signature") {
						v := strings.Join(strings.Fields(h.Value), " ")
						if j := strings.Index(v, " bh="); j > 0 {
							v = v[:j]
						}
						dkim = append(dkim, v)
					}
				}
				return fmt.Sprintf("from=%s sender=%s dkim=%q", m.From, m.Sender, dkim)
			}
		}
		time.Sleep(2 * time.Second)
	}
	return "nothing within 20s"
}

func TestOrgGroupAddressProbe(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(3)
	dom := domainID(t, hc, admin)
	destroy := func(id string) {
		t.Cleanup(func() {
			t.Logf("PROBE destroy %s: %s", id, probeAdmin(hc, admin, fmt.Sprintf(`["x:Account/set",{"destroy":[%q]},"0"]`, id)))
		})
	}

	// Q: a group without an address.
	var noAddr string
	for _, obj := range []map[string]any{
		{"@type": "Group", "name": "orgga-" + tag + "-noaddr1"},
		{"@type": "Group", "name": "orgga-" + tag + "-noaddr2", "domainId": nil},
		{"@type": "Group", "name": "orgga-" + tag + "-noaddr3", "domainId": ""},
	} {
		c, _ := json.Marshal([]any{"x:Account/set", map[string]any{"create": map[string]any{"p": obj}}, "0"})
		raw := probeAdmin(hc, admin, string(c))
		t.Logf("PROBE create group %v: %s", obj, raw)
		if id := createdID(raw); id != "" {
			destroy(id)
			t.Logf("PROBE get %s: %s", id, probeAdmin(hc, admin, fmt.Sprintf(`["x:Account/get",{"ids":[%q]},"0"]`, id)))
			if noAddr == "" {
				noAddr = id
			}
		}
	}

	// A group with an address, and a person whose name sorts after it, added before any mail call.
	gName := "orgga-" + tag + "-everyone"
	g := newPrincipal(t, hc, admin, map[string]any{"@type": "Group", "name": gName, "domainId": dom})
	gAddr := gName + "@" + domain
	a := newUser(t, hc, admin, "orgga-"+tag+"-a", true)
	z := newUser(t, hc, admin, "orgga-"+tag+"-zoe", true)
	aID, zID := accountID(t, hc, a), accountID(t, hc, z)
	joinGroup(t, hc, admin, zID, g)
	if noAddr != "" {
		joinGroup(t, hc, admin, zID, noAddr)
	}
	t.Logf("PROBE zoe Identity/get (first mail call): %s", probeRaw(hc, z, jmap.Invocation{"Identity/get", map[string]any{"accountId": zID}, "0"}))
	t.Logf("PROBE zoe ParticipantIdentity/get: %s", probeRaw(hc, z, jmap.Invocation{"ParticipantIdentity/get", map[string]any{"accountId": zID}, "0"}))
	if me, err := z.cal.Me(ctx); err == nil {
		t.Logf("PROBE zoe Calendar.Me: %v", me)
	} else {
		t.Logf("PROBE zoe Calendar.Me: %v", err)
	}
	_, zjc := fresh(hc, z)
	subj := "Fluyo send " + tag
	_, err := mail.New(zjc).Send(ctx, mail.Draft{To: []jmap.Address{{Email: a.addr}}, Subject: subj, Text: "probe"})
	t.Logf("PROBE zoe sends with mail.Send: err=%v", err)
	t.Logf("PROBE a receives zoe's Fluyo send: %s", received(hc, a, aID, subj))

	// DKIM of a message sent as the group from zoe's own account.
	var ids struct {
		List []struct{ ID, Email string } `json:"list"`
	}
	_ = json.Unmarshal(json.RawMessage(strings.SplitN(probeRaw(hc, z, jmap.Invocation{"Identity/get", map[string]any{"accountId": zID}, "0"}), " | ", 2)[0]), &ids)
	gid := ""
	for _, i := range ids.List {
		if strings.EqualFold(i.Email, gAddr) {
			gid = i.ID
		}
	}
	var mb struct{ IDs []string }
	_ = json.Unmarshal(json.RawMessage(probeRaw(hc, z, jmap.Invocation{"Mailbox/query", map[string]any{"accountId": zID, "filter": map[string]any{"role": "drafts"}}, "0"})), &mb)
	subj2 := "Send-as dkim " + tag
	if gid != "" && len(mb.IDs) > 0 {
		t.Logf("PROBE zoe sends as the group: %s", probeRaw(hc, z,
			jmap.Invocation{"Email/set", map[string]any{"accountId": zID, "create": map[string]any{"m": map[string]any{
				"mailboxIds": map[string]bool{mb.IDs[0]: true}, "keywords": map[string]bool{"$draft": true},
				"from": []map[string]string{{"email": gAddr}}, "to": []map[string]string{{"email": a.addr}}, "subject": subj2,
				"textBody": []map[string]string{{"partId": "t", "type": "text/plain"}}, "bodyValues": map[string]any{"t": map[string]string{"value": "probe"}}}}}, "e"},
			jmap.Invocation{"EmailSubmission/set", map[string]any{"accountId": zID, "create": map[string]any{"s": map[string]any{"identityId": gid, "emailId": "#m"}}}, "s"}))
		t.Logf("PROBE a receives the send-as: %s", received(hc, a, aID, subj2))
	} else {
		t.Logf("PROBE no group identity in zoe's account (%v) or no drafts (%v)", ids.List, mb.IDs)
	}

	// If a group without an address exists: share with it, a member reads, and the member's identities.
	if noAddr != "" {
		title := "Noaddr share " + tag
		ams, _ := time.LoadLocation("Europe/Amsterdam")
		at := time.Now().In(ams).AddDate(0, 0, 9).Truncate(24 * time.Hour).Add(10 * time.Hour)
		cals, _ := a.cal.Calendars(ctx)
		def := ""
		for _, c := range cals {
			if c.Default {
				def = c.ID
			}
		}
		_, err := a.cal.Create(ctx, calendar.NewEvent{Title: title, Start: at, End: at.Add(time.Hour)})
		t.Logf("PROBE a creates %q: %v", title, err)
		t.Logf("PROBE a shares with the address-less group: %s", probeRaw(hc, a, jmap.Invocation{"Calendar/set", map[string]any{"accountId": aID,
			"update": map[string]any{def: map[string]any{"shareWith/" + noAddr: map[string]any{"mayReadFreeBusy": true, "mayReadItems": true}}}}, "0"}))
		zc, _ := fresh(hc, z)
		l, err := zc.Events(ctx, at.Add(-time.Hour), at.Add(2*time.Hour), "")
		var seen []string
		for _, e := range l {
			seen = append(seen, e.Title)
		}
		t.Logf("PROBE zoe reads through the address-less group: err=%v %v", err, seen)
		t.Logf("PROBE a finds the address-less group: %s", probeRaw(hc, a, jmap.Invocation{"Principal/get", map[string]any{"accountId": aID, "ids": []string{noAddr}}, "0"}))
	}
}
