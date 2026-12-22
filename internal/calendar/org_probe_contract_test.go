//go:build contract

package calendar_test

// Temporary probe for review round 1 of #117: what a member can do with the mail of a group
// account (send as the group, a Sieve script on it), and whether disabling emailReceive and
// emailSend on the group stops it. Removed once the answers are in the spike doc.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

func rawCalls(hc *http.Client, u user, calls ...jmap.Invocation) string {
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

func adminRawCall(hc *http.Client, auth, call string) string {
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
	return fmt.Sprintf("HTTP %d %.1500s", resp.StatusCode, b)
}

// submit writes a message in acct's Drafts as u and submits it with the identity for from.
func submit(t *testing.T, hc *http.Client, u user, acct, from, to, subject string) string {
	t.Helper()
	var ids struct {
		List []struct{ ID, Email string } `json:"list"`
	}
	var mb struct{ IDs []string }
	_, jc := fresh(hc, u)
	res, err := jc.Call(context.Background(),
		jmap.Invocation{"Identity/get", map[string]any{"accountId": acct}, "i"},
		jmap.Invocation{"Mailbox/query", map[string]any{"accountId": acct, "filter": map[string]any{"role": "drafts"}}, "m"})
	if err != nil {
		return "identity/drafts: " + err.Error()
	}
	_ = json.Unmarshal(res[0], &ids)
	_ = json.Unmarshal(res[1], &mb)
	identity := ""
	for _, i := range ids.List {
		if strings.EqualFold(i.Email, from) {
			identity = i.ID
		}
	}
	if identity == "" || len(mb.IDs) == 0 {
		return fmt.Sprintf("no identity for %s (%s) or no drafts %v", from, res[0], mb.IDs)
	}
	return rawCalls(hc, u,
		jmap.Invocation{"Email/set", map[string]any{"accountId": acct, "create": map[string]any{"m": map[string]any{
			"mailboxIds": map[string]bool{mb.IDs[0]: true}, "keywords": map[string]bool{"$draft": true},
			"from": []map[string]string{{"email": from}}, "to": []map[string]string{{"email": to}}, "subject": subject,
			"textBody": []map[string]string{{"partId": "t", "type": "text/plain"}}, "bodyValues": map[string]any{"t": map[string]string{"value": "probe"}}}}}, "e"},
		jmap.Invocation{"EmailSubmission/set", map[string]any{"accountId": acct, "create": map[string]any{"s": map[string]any{
			"identityId": identity, "emailId": "#m"}}}, "s"})
}

// arrived waits up to 20 seconds for a message with subject in acct, readable by u, and returns its from.
func arrived(hc *http.Client, u user, acct, subject string) string {
	for range 10 {
		_, jc := fresh(hc, u)
		res, err := jc.Call(context.Background(),
			jmap.Invocation{"Email/query", map[string]any{"accountId": acct, "filter": map[string]any{"subject": subject}}, "q"},
			jmap.Invocation{"Email/get", map[string]any{"accountId": acct, "#ids": map[string]any{"resultOf": "q", "name": "Email/query", "path": "/ids"},
				"properties": []string{"from", "to", "subject", "mailboxIds"}}, "g"})
		if err == nil {
			var g struct{ List []json.RawMessage }
			_ = json.Unmarshal(res[1], &g)
			if len(g.List) > 0 {
				return string(res[1])
			}
		}
		time.Sleep(2 * time.Second)
	}
	return "nothing within 20s"
}

// uploadTo uploads body as u into acct and returns the blob id.
func uploadTo(hc *http.Client, u user, acct, body string) string {
	req, _ := http.NewRequest(http.MethodGet, base+"/.well-known/jmap", nil)
	req.Header.Set("Authorization", "Bearer "+u.jc.Token)
	resp, err := hc.Do(req)
	if err != nil {
		return ""
	}
	var s struct {
		UploadURL string `json:"uploadUrl"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&s)
	_ = resp.Body.Close()
	req, _ = http.NewRequest(http.MethodPost, strings.ReplaceAll(s.UploadURL, "{accountId}", acct), strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+u.jc.Token)
	req.Header.Set("Content-Type", "application/sieve")
	resp, err = hc.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	var up struct {
		BlobID string `json:"blobId"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&up)
	return up.BlobID
}

func TestOrgMailProbe(t *testing.T) {
	hc := httpClient(t)
	admin := adminAuth(t)
	tag := randHex(3)
	dom := domainID(t, hc, admin)
	gName := "orgmp-" + tag + "-everyone"
	gAddr := gName + "@" + domain
	g := newPrincipal(t, hc, admin, map[string]any{"@type": "Group", "name": gName, "domainId": dom})
	a := newUser(t, hc, admin, "orgmp-"+tag+"-a", true) // sends to the group from outside it
	b := newUser(t, hc, admin, "orgmp-"+tag+"-b", true) // a member
	aID, bID := accountID(t, hc, a), accountID(t, hc, b)
	t.Logf("PROBE b joins by patch: %s", adminRawCall(hc, admin, fmt.Sprintf(`["x:Account/set",{"update":{%q:{"memberGroupIds/%s":true}}},"0"]`, bID, g)))

	// Send as the group.
	t.Logf("PROBE b identities in the group account: %s", rawCalls(hc, b, jmap.Invocation{"Identity/get", map[string]any{"accountId": g}, "0"}))
	t.Logf("PROBE b creates an identity in the group account: %s", rawCalls(hc, b, jmap.Invocation{"Identity/set", map[string]any{"accountId": g,
		"create": map[string]any{"i": map[string]any{"email": gAddr, "name": "Everyone"}}}, "0"}))
	t.Logf("PROBE b identities in own account: %s", rawCalls(hc, b, jmap.Invocation{"Identity/get", map[string]any{"accountId": bID}, "0"}))
	subj := "Send-as " + tag
	t.Logf("PROBE b submits as %s from the group account: %s", gAddr, submit(t, hc, b, g, gAddr, a.addr, subj))
	t.Logf("PROBE a receives the send-as mail: %s", arrived(hc, a, aID, subj))

	subjOwn := "Send-as own " + tag
	t.Logf("PROBE b submits as %s from b's own account: %s", gAddr, submit(t, hc, b, bID, gAddr, a.addr, subjOwn))
	t.Logf("PROBE a receives send-as from b's own account: %s", arrived(hc, a, aID, subjOwn))

	// A Sieve script on the group that redirects its mail to b.
	script := fmt.Sprintf("redirect %q;\n", b.addr)
	blob := uploadTo(hc, b, g, script)
	t.Logf("PROBE b uploads a script into the group account: blob %q", blob)
	t.Logf("PROBE b sets the group's Sieve script: %s", rawCalls(hc, b, jmap.Invocation{"SieveScript/set", map[string]any{"accountId": g,
		"create": map[string]any{"s": map[string]any{"name": "probe", "blobId": blob}}, "onSuccessActivateScript": "#s"}, "0"}))
	subj2 := "To everyone " + tag
	t.Logf("PROBE a sends to the group: %s", submit(t, hc, a, aID, a.addr, gAddr, subj2))
	t.Logf("PROBE b receives the redirect: %s", arrived(hc, b, bID, subj2))
	t.Logf("PROBE group inbox holds it: %s", arrived(hc, b, g, subj2))

	// The mitigation: the group may neither receive nor send.
	t.Logf("PROBE admin disables emailReceive and emailSend on the group: %s", adminRawCall(hc, admin, fmt.Sprintf(
		`["x:Account/set",{"update":{%q:{"permissions":{"@type":"Merge","enabledPermissions":{},"disabledPermissions":{"emailReceive":true,"emailSend":true}}}}},"0"]`, g)))
	subj3 := "To everyone after " + tag
	t.Logf("PROBE a sends to the group after: %s", submit(t, hc, a, aID, a.addr, gAddr, subj3))
	t.Logf("PROBE group inbox after: %s", arrived(hc, b, g, subj3))
	t.Logf("PROBE b receives a redirect after: %s", arrived(hc, b, bID, subj3))
	time.Sleep(20 * time.Second)
	t.Logf("PROBE a's inbox after sending to the disabled group: %s", rawCalls(hc, a,
		jmap.Invocation{"Email/query", map[string]any{"accountId": aID, "sort": []map[string]any{{"property": "receivedAt", "isAscending": false}}, "limit": 5}, "q"},
		jmap.Invocation{"Email/get", map[string]any{"accountId": aID, "#ids": map[string]any{"resultOf": "q", "name": "Email/query", "path": "/ids"},
			"properties": []string{"from", "subject", "preview"}}, "g"}))
	subj4 := "Send-as after " + tag
	t.Logf("PROBE b submits as the group after: %s", submit(t, hc, b, g, gAddr, a.addr, subj4))
	t.Logf("PROBE a receives send-as after: %s", arrived(hc, a, aID, subj4))
	t.Logf("PROBE b reads the group calendar after: %s", rawCalls(hc, b, jmap.Invocation{"Calendar/get", map[string]any{"accountId": g, "properties": []string{"name", "myRights"}}, "0"}))
	t.Logf("PROBE b still can rewrite the script: %s", rawCalls(hc, b, jmap.Invocation{"SieveScript/get", map[string]any{"accountId": g}, "0"}))
	t.Logf("PROBE group account after: %s", adminRawCall(hc, admin, fmt.Sprintf(`["x:Account/get",{"ids":[%q],"properties":["permissions","memberGroupIds"]},"0"]`, g)))
	t.Logf("PROBE b account after: %s", adminRawCall(hc, admin, fmt.Sprintf(`["x:Account/get",{"ids":[%q],"properties":["memberGroupIds"]},"0"]`, bID)))
}
