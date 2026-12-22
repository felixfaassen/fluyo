//go:build contract

package contract

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/drive"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/server"
)

// TestDriveContract runs the drive in-process against the instance's Stalwart, with real groups
// and accounts: a top-level folder linked to a group, members who can and people who cannot open
// it (a calendar of the group shared with someone included), removal from the group closing it
// within a minute, a person's own folder passing to the admin, and the conflict copy of a write
// without the lock token, and versions: Office-style saves, a rename, a restore and the retention
// rule. For an account given Impersonate, the folder follows its session. It then checks
// that the deployed API runs with the drive on.
func TestDriveContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t, instanceTLS(t))
	admin := adminAuth(t)
	tag := randHex(3)

	// The group first, so its clean-up runs after its members are gone (a group with members
	// cannot be destroyed).
	var dom struct {
		List []struct{ ID, Name string } `json:"list"`
	}
	adminCall(t, hc, admin, `["x:Domain/get",{"properties":["name"]},"0"]`, &dom)
	domainID := ""
	for _, d := range dom.List {
		if d.Name == domain {
			domainID = d.ID
		}
	}
	groupName := "drvct-" + tag + "-team"
	groupAddr := groupName + "@" + domain
	create, _ := json.Marshal([]any{"x:Account/set", map[string]any{"create": map[string]any{"g": map[string]any{
		"@type": "Group", "name": groupName, "domainId": domainID}}}, "0"})
	var created struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	adminCall(t, hc, admin, string(create), &created)
	group := created.Created["g"].ID
	if group == "" {
		t.Fatal("group not created")
	}
	t.Cleanup(func() { destroyAccount(t, hc, admin, groupName, group) })

	type person struct{ name, id, tok, user string }
	newPerson := func(role string, permissions ...string) person {
		name := "drvct-" + tag + "-" + role
		pw := randHex(16)
		id := newAccount(t, hc, admin, name, pw)
		t.Cleanup(func() { destroyAccount(t, hc, admin, name, id) })
		if len(permissions) > 0 { // before sign-in: the token carries the permissions
			enabled := map[string]bool{}
			for _, p := range permissions {
				enabled[p] = true
			}
			patch, _ := json.Marshal([]any{"x:Account/set", map[string]any{"update": map[string]any{id: map[string]any{
				"permissions": map[string]any{"@type": "Merge", "enabledPermissions": enabled}}}}, "0"})
			var out struct {
				Updated map[string]any `json:"updated"`
			}
			adminCall(t, hc, admin, string(patch), &out)
			if _, ok := out.Updated[id]; !ok {
				t.Fatalf("permissions of %s not set", name)
			}
		}
		tok, _ := login(t, hc, name, pw, "")
		return person{name, id, tok, name + "@" + domain}
	}
	adm, mem, mem2, non, leaver := newPerson("adm"), newPerson("mem"), newPerson("mem2"), newPerson("non"), newPerson("leaver")
	imp := newPerson("imp", "impersonate")
	member := func(p person, in bool) {
		t.Helper()
		var v any = true
		if !in {
			v = nil
		}
		patch, _ := json.Marshal([]any{"x:Account/set", map[string]any{"update": map[string]any{p.id: map[string]any{"memberGroupIds/" + group: v}}}, "0"})
		var out struct {
			Updated map[string]any `json:"updated"`
		}
		adminCall(t, hc, admin, string(patch), &out)
		if _, ok := out.Updated[p.id]; !ok {
			t.Fatalf("membership of %s not changed", p.name)
		}
	}
	member(mem, true)
	member(mem2, true)

	// A member shares the group's calendar with someone outside the group: Stalwart then shows
	// that person the group's account, with calendars only.
	gc := &jmap.Client{HTTP: hc, Server: base, Token: mem.tok}
	res, err := gc.Call(ctx, jmap.Invocation{"Calendar/set", map[string]any{"accountId": group, "create": map[string]any{"c": map[string]any{
		"name": "Drive contract " + tag, "shareWith": map[string]any{
			non.id: map[string]any{"mayReadFreeBusy": true, "mayReadItems": true},
			imp.id: map[string]any{"mayReadFreeBusy": true, "mayReadItems": true}}}}}, "0"})
	var shared struct{ Created map[string]any }
	if err != nil || json.Unmarshal(res[0], &shared) != nil || len(shared.Created) != 1 {
		t.Fatalf("a calendar of the group shared with %s: %v %s", non.name, err, res)
	}
	t.Log("OK a member shares the group's calendar with someone outside it")

	// The drive and the API in this process, against the instance's Stalwart.
	dir := t.TempDir()
	log, err := audit.Open(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	grants, err := audit.OpenGrants(filepath.Join(dir, "grants.json"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := drive.Open(drive.Config{Dir: filepath.Join(dir, "drive"), Server: base, HTTP: hc, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	mux, _ := server.New(server.Config{Who: server.Introspect(hc, base, time.Now), Log: log, Grants: grants, Drive: d,
		Admins: []string{adm.name, adm.name + "@" + domain}})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	type reply struct {
		StatusCode int
		Header     http.Header
	}
	req := func(p person, method, path, body string, hdr ...string) (reply, string) {
		t.Helper()
		r, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+p.tok)
		r.Header.Set("Content-Type", "application/json")
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return reply{resp.StatusCode, resp.Header}, string(b)
	}
	want := func(what string, resp reply, body string, status int) {
		t.Helper()
		if resp.StatusCode != status {
			t.Fatalf("%s: HTTP %d, want %d: %s", what, resp.StatusCode, status, body)
		}
	}

	// ownFolder is the name of p's folder under People: their user name as the session gives it,
	// lower-cased, which the drive makes on their first visit.
	ownFolder := func(p person) string {
		t.Helper()
		resp, body := req(p, "GET", "/api/v1/drive/list?path=/People", "")
		var out struct{ Items []struct{ Name string } }
		if want("People for "+p.name, resp, body, 200); json.Unmarshal([]byte(body), &out) != nil || len(out.Items) != 1 ||
			!strings.HasPrefix(out.Items[0].Name, p.name) {
			t.Fatalf("People for %s: %s", p.name, body)
		}
		return out.Items[0].Name
	}

	folder := "Drvct " + tag
	enc := strings.ReplaceAll(folder, " ", "%20")
	resp, body := req(adm, "PUT", "/api/v1/admin/drive/folders/"+enc, fmt.Sprintf(`{"groups":[{"group":%q,"access":"write"}]}`, mem.name+"@"+domain))
	want("a folder for a person's address", resp, body, 422)
	resp, body = req(adm, "PUT", "/api/v1/admin/drive/folders/"+enc, fmt.Sprintf(`{"groups":[{"group":%q,"access":"write"}]}`, strings.ToUpper(groupAddr)))
	want("the admin links the group", resp, body, 200)
	resp, body = req(mem, "PUT", "/api/v1/admin/drive/folders/"+enc, `{"groups":[]}`)
	want("a member is no admin", resp, body, 403)
	t.Log("OK the admin makes a top-level folder for a group, found by its address")

	resp, body = req(mem, "PUT", "/dav/drive/"+enc+"/plan.txt", "v1")
	want("a member writes", resp, body, 201)
	resp, body = req(mem2, "GET", "/dav/drive/"+enc+"/plan.txt", "")
	want("another member reads", resp, body, 200)
	resp, body = req(mem, "GET", "/api/v1/drive/list?path=/", "")
	if want("a member lists the root", resp, body, 200); !strings.Contains(body, folder) {
		t.Fatalf("the member's root lacks the folder: %s", body)
	}
	for _, p := range []person{non, adm} {
		resp, body = req(p, "GET", "/dav/drive/"+enc+"/plan.txt", "")
		want(p.name+" outside the group", resp, body, 403)
		_, body = req(p, "GET", "/api/v1/drive/list?path=/", "")
		if strings.Contains(body, folder) {
			t.Fatalf("%s sees the folder: %s", p.name, body)
		}
	}
	t.Log("OK members open the folder; a person outside the group, also one the group's calendar is shared with, does not")

	// Stalwart's source counts a holder of Impersonate as a member of every account in their session
	// (AccessToken::is_member), which gives them submission there. Whatever this instance does for an
	// account given Impersonate, the drive follows the session: the folder opens exactly when the
	// session shows submission on the group's account.
	sreq, _ := http.NewRequest(http.MethodGet, base+"/jmap/session", nil)
	sreq.Header.Set("Authorization", "Bearer "+imp.tok)
	sresp, err := hc.Do(sreq)
	if err != nil {
		t.Fatal(err)
	}
	var sess struct {
		Accounts map[string]struct {
			Name         string                     `json:"name"`
			Capabilities map[string]json.RawMessage `json:"accountCapabilities"`
		} `json:"accounts"`
	}
	err = json.NewDecoder(sresp.Body).Decode(&sess)
	_ = sresp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	ga, seen := sess.Accounts[group]
	_, submission := ga.Capabilities["urn:ietf:params:jmap:submission"]
	resp, body = req(imp, "GET", "/dav/drive/"+enc+"/plan.txt", "")
	if submission {
		want("a holder of Impersonate with submission on the group's account", resp, body, 200)
	} else {
		want("a holder of Impersonate without submission on the group's account", resp, body, 403)
	}
	t.Logf("OK an account given Impersonate, the group's calendar shared with it: group's account in its session %v, submission %v; the folder answers %d",
		seen, submission, resp.StatusCode)

	// The conflict copy: mem locks, mem2 writes without the token.
	resp, body = req(mem, "LOCK", "/dav/drive/"+enc+"/plan.txt",
		`<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype><D:owner>mem</D:owner></D:lockinfo>`,
		"Timeout", "Infinite")
	want("LOCK", resp, body, 200)
	if !strings.Contains(body, "Second-3600") {
		t.Fatalf("an Infinite lock is not capped to an hour: %s", body)
	}
	resp, body = req(mem2, "PUT", "/dav/drive/"+enc+"/plan.txt", "mem2's")
	want("a write without the token", resp, body, 201)
	cp := resp.Header.Get("Fluyo-Conflict-Copy")
	if !strings.HasPrefix(cp, "/"+folder+"/plan (conflict "+ownFolder(mem2)+" ") || !strings.HasSuffix(cp, " UTC).txt") {
		t.Fatalf("conflict copy: %q", cp)
	}
	if _, body = req(mem, "GET", "/dav/drive/"+enc+"/plan.txt", ""); body != "v1" {
		t.Fatalf("the locked file reads %q, want v1", body)
	}
	if _, body = req(mem, "GET", "/dav/drive"+strings.ReplaceAll(cp, " ", "%20"), ""); body != "mem2's" {
		t.Fatalf("the copy reads %q", body)
	}
	t.Log("OK a write without the lock token lands beside the file as " + cp)
	resp, body = req(adm, "DELETE", "/api/v1/admin/drive/locks?path=/"+enc+"/plan.txt", "")
	want("the admin breaks the lock", resp, body, 200)

	// Versions: 20 Office-style saves (a temporary file moved over the document), a rename that
	// keeps the history, a restore, and the retention rule pruning.
	for i := range 20 {
		resp, body = req(mem, "PUT", "/dav/drive/"+enc+"/~WRD0000.tmp", fmt.Sprintf("save %d", i+1))
		want("save: the temporary file", resp, body, 201)
		resp, body = req(mem, "MOVE", "/dav/drive/"+enc+"/~WRD0000.tmp", "", "Destination", "/dav/drive/"+enc+"/report.docx", "Overwrite", "T")
		if resp.StatusCode != 201 && resp.StatusCode != 204 {
			t.Fatalf("save %d: MOVE answers %d %s", i+1, resp.StatusCode, body)
		}
	}
	resp, body = req(mem, "MOVE", "/dav/drive/"+enc+"/report.docx", "", "Destination", "/dav/drive/"+enc+"/report%202027.docx")
	want("rename", resp, body, 201)
	var vs struct{ Items []drive.FileVersion }
	versions := func() {
		t.Helper()
		resp, body := req(mem2, "GET", "/api/v1/drive/versions?path=/"+enc+"/report%202027.docx", "")
		vs.Items = nil
		if want("versions", resp, body, 200); json.Unmarshal([]byte(body), &vs) != nil {
			t.Fatalf("versions: %s", body)
		}
	}
	if versions(); len(vs.Items) != 20 {
		t.Fatalf("20 saves and a rename give %d versions", len(vs.Items))
	}
	t.Log("OK 20 Office-style saves give 20 versions, and a rename keeps them")
	first := vs.Items[0].ID
	resp, body = req(mem2, "POST", "/api/v1/drive/versions/"+first+"/restore?path=/"+enc+"/report%202027.docx", "")
	want("restore", resp, body, 200)
	if _, body = req(mem, "GET", "/dav/drive/"+enc+"/report%202027.docx", ""); body != "save 1" {
		t.Fatalf("after the restore the file reads %q", body)
	}
	if versions(); len(vs.Items) != 21 || vs.Items[0].ID != first {
		t.Fatalf("after the restore: %d versions", len(vs.Items))
	}
	rs, err := log.Entries(func(e audit.Entry) bool { return e.Operation == "restore-drive-version" })
	if err != nil || len(rs) != 1 || rs[0].Status != 200 || !strings.EqualFold(rs[0].Actor, ownFolder(mem2)) {
		t.Fatalf("audit of the restore: %+v %v", rs, err)
	}
	t.Log("OK a restore makes a 21st version with the first content, and is audited")
	resp, body = req(mem, "PUT", "/api/v1/admin/drive/retention", `{"days":365,"max":5}`)
	want("a member sets the retention rule", resp, body, 403)
	resp, body = req(adm, "PUT", "/api/v1/admin/drive/retention", `{"days":365,"max":5}`)
	want("the admin sets the retention rule", resp, body, 200)
	if versions(); len(vs.Items) != 5 || vs.Items[4].ID == first {
		t.Fatalf("after a rule of 5: %d versions", len(vs.Items))
	}
	t.Log("OK the retention rule prunes to 5 versions")

	// Removal from the group closes the folder within a minute.
	member(mem, false)
	start := time.Now()
	for {
		resp, _ := req(mem, "GET", "/dav/drive/"+enc+"/plan.txt", "")
		if resp.StatusCode == 403 {
			break
		}
		if time.Since(start) > time.Minute {
			t.Fatalf("still open %v after removal from the group: HTTP %d", time.Since(start), resp.StatusCode)
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("OK removal from the group closed the folder after %.0f s", time.Since(start).Seconds())

	// A person's own folder, named by their full user name, passes to the admin.
	leaverFolder := ownFolder(leaver)
	if leaverFolder != strings.ToLower(leaver.user) {
		t.Logf("note: the session names %s %q", leaver.name, leaverFolder)
	}
	own := "/dav/drive/People/" + leaverFolder
	resp, body = req(leaver, "PUT", own+"/notes.txt", "mine")
	want("a person writes in their own folder", resp, body, 201)
	resp, body = req(mem2, "GET", own+"/notes.txt", "")
	want("someone else in that folder", resp, body, 403)
	resp, body = req(adm, "POST", "/api/v1/admin/drive/people/"+leaverFolder+"/hand-over", "")
	want("hand-over", resp, body, 200)
	var handed struct{ Folder string }
	if err := json.Unmarshal([]byte(body), &handed); err != nil || !strings.HasPrefix(handed.Folder, "/People/"+leaverFolder+" (left ") {
		t.Fatalf("hand-over answers %s", body)
	}
	left := "/dav/drive" + strings.ReplaceAll(handed.Folder, " ", "%20")
	resp, body = req(adm, "GET", left+"/notes.txt", "")
	if want("the admin reads the folder", resp, body, 200); body != "mine" {
		t.Fatalf("the admin reads %q", body)
	}
	resp, body = req(leaver, "GET", left+"/notes.txt", "")
	want("the leaver after the hand-over", resp, body, 403)
	t.Log("OK a person's own folder passes to the admin as " + handed.Folder)

	// Every write is audited under its actor.
	es, err := log.Entries(func(e audit.Entry) bool { return e.Operation == "dav-conflict-copy" })
	if err != nil || len(es) != 1 || !strings.EqualFold(es[0].Actor, ownFolder(mem2)) || es[0].Targets[1] != cp {
		t.Fatalf("audit of the conflict copy: %+v %v", es, err)
	}
	t.Log("OK the conflict copy is audited")

	// The deployed API runs with the drive on (fluyo upgrade --drive): a person's root lists People.
	r, _ := http.NewRequest("PROPFIND", apiBase+"/dav/drive/", nil)
	r.Header.Set("Authorization", "Bearer "+mem2.tok)
	r.Header.Set("Depth", "1")
	dresp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(dresp.Body)
	_ = dresp.Body.Close()
	if dresp.StatusCode != http.StatusMultiStatus || !strings.Contains(string(b), "/dav/drive/People/") {
		t.Fatalf("the deployed drive: HTTP %d %s", dresp.StatusCode, b)
	}
	t.Log("OK the deployed API serves the drive on its volume")
}
