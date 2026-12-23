package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/drive"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

// stalwartDrive fakes what the drive asks Stalwart: the JMAP session (token tok is bob, a member of
// team@x.test; alice is in no group) and a Principal lookup that knows the group.
func stalwartDrive(t *testing.T) string {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.Method == http.MethodPost {
			var req struct{ MethodCalls [][3]json.RawMessage }
			_ = json.NewDecoder(r.Body).Decode(&req)
			var q struct{ Filter struct{ Email string } }
			_ = json.Unmarshal(req.MethodCalls[0][1], &q)
			list := []any{}
			if q.Filter.Email == "team@x.test" {
				list = append(list, map[string]any{"id": "g", "type": "group", "email": "team@x.test"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": []any{
				[]any{"Principal/query", map[string]any{"ids": []string{}}, "q"}, []any{"Principal/get", map[string]any{"list": list}, "g"}}})
			return
		}
		user := "bob"
		if tok == "alice" {
			user = "alice"
		}
		mail := map[string]any{"urn:ietf:params:jmap:mail": map[string]any{}, "urn:ietf:params:jmap:submission": map[string]any{}}
		acc := map[string]any{"p": map[string]any{"name": user + "@x.test", "isPersonal": true, "accountCapabilities": mail}}
		if user == "bob" {
			acc["g"] = map[string]any{"name": "team@x.test", "isPersonal": false, "accountCapabilities": mail}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"username": user + "@x.test", "accounts": acc,
			"apiUrl": srv.URL + "/jmap/", "primaryAccounts": map[string]string{"urn:ietf:params:jmap:mail": "p"}})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func driveConfig(t *testing.T) Config {
	t.Helper()
	c := config(t, &fake{})
	d, err := drive.Open(drive.Config{Dir: t.TempDir(), Server: stalwartDrive(t), Log: c.Log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	c.Drive, c.Admins = d, []string{"bob@x.test"}
	return c
}

// The drive is off unless serve is given --drive-dir: no WebDAV, and its operations answer 501.
func TestDriveOff(t *testing.T) {
	c := config(t, &fake{})
	c.Admins = []string{"bob@x.test"}
	for _, p := range []string{"/dav/drive/", "/dav/drive/Team/a.txt"} {
		if rec := call(c, "PROPFIND", p, "tok", "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("drive off, %s: %d, want 404", p, rec.Code)
		}
	}
	for _, p := range []string{"/api/v1/drive/list", "/api/v1/admin/drive/folders"} {
		if rec := call(c, "GET", p, "tok", "", nil); rec.Code != http.StatusNotImplemented {
			t.Errorf("drive off, %s: %d, want 501", p, rec.Code)
		}
	}
}

// The admin makes a top-level folder for a group; a member lists, searches and reads versions; a
// person outside the group does not see it; locks are listed and broken; a leaver's folder passes on.
func TestDriveOperations(t *testing.T) {
	c := driveConfig(t)
	mux, _ := New(c)
	do := func(method, path, tok, body string, hdr ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("PUT", "/api/v1/admin/drive/folders/Clients", "alice", `{"groups":[{"group":"team@x.test","access":"write"}]}`); rec.Code != http.StatusForbidden {
		t.Fatalf("alice makes a folder: %d", rec.Code)
	}
	if rec := do("PUT", "/api/v1/admin/drive/folders/Clients", "tok", `{"groups":[{"group":"bob@x.test","access":"write"}]}`); rec.Code != 422 {
		t.Fatalf("a folder for an address that is no group: %d %s", rec.Code, rec.Body)
	}
	if rec := do("PUT", "/api/v1/admin/drive/folders/Clients", "tok", `{"groups":[{"group":"Team@x.test","access":"write"}]}`); rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), `"group":"team@x.test"`) {
		t.Fatalf("admin makes a folder: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/api/v1/admin/drive/folders", "tok", ""); !strings.Contains(rec.Body.String(), `"name":"Clients"`) {
		t.Fatalf("folders: %s", rec.Body)
	}
	for _, body := range []string{"v1", "v2"} {
		if rec := do("PUT", "/dav/drive/Clients/offer.docx", "tok", body); rec.Code != http.StatusCreated {
			t.Fatalf("WebDAV PUT: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := do("GET", "/api/v1/drive/list?path=/", "tok", ""); !strings.Contains(rec.Body.String(), `"name":"Clients"`) || !strings.Contains(rec.Body.String(), `"name":"People"`) {
		t.Fatalf("bob's root: %s", rec.Body)
	}
	if rec := do("GET", "/api/v1/drive/list?path=/", "alice", ""); strings.Contains(rec.Body.String(), "Clients") {
		t.Fatalf("alice's root shows Clients: %s", rec.Body)
	}
	if rec := do("GET", "/api/v1/drive/list?path=/Clients", "alice", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("alice lists Clients: %d", rec.Code)
	}
	if rec := do("GET", "/api/v1/drive/search?q=OFFER", "tok", ""); !strings.Contains(rec.Body.String(), `"/Clients/offer.docx"`) {
		t.Fatalf("search: %s", rec.Body)
	}
	var vs struct {
		Items []drive.FileVersion
		Keep  drive.Retention
	}
	_ = json.Unmarshal(do("GET", "/api/v1/drive/versions?path=/Clients/offer.docx", "tok", "").Body.Bytes(), &vs)
	if len(vs.Items) != 2 || vs.Items[0].By != "bob@x.test" || vs.Keep != drive.DefaultRetention {
		t.Fatalf("versions: %+v", vs)
	}
	rec := do("GET", "/api/v1/drive/versions/"+vs.Items[0].ID+"?path=/Clients/offer.docx", "tok", "")
	if b, _ := io.ReadAll(rec.Body); rec.Code != 200 || string(b) != "v1" {
		t.Fatalf("first version: %d %q", rec.Code, b)
	}
	if rec := do("DELETE", "/api/v1/admin/drive/folders/Clients", "tok", ""); rec.Code != http.StatusConflict {
		t.Fatalf("remove a folder with files: %d", rec.Code)
	}

	// A restore makes the first content the newest version, and the audit entry names the file.
	if rec := do("POST", "/api/v1/drive/versions/"+vs.Items[0].ID+"/restore?path=/Clients/offer.docx", "alice", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("alice restores: %d", rec.Code)
	}
	rec = do("POST", "/api/v1/drive/versions/"+vs.Items[0].ID+"/restore?path=/Clients/offer.docx", "tok", "")
	var restored drive.FileVersion
	if err := json.Unmarshal(rec.Body.Bytes(), &restored); rec.Code != 200 || err != nil || restored.ID == vs.Items[1].ID || restored.Size != 2 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/dav/drive/Clients/offer.docx", "tok", ""); rec.Body.String() != "v1" {
		t.Fatalf("after the restore: %q", rec.Body)
	}
	_ = json.Unmarshal(do("GET", "/api/v1/drive/versions?path=/Clients/offer.docx", "tok", "").Body.Bytes(), &vs)
	if len(vs.Items) != 3 || vs.Items[2].ID != restored.ID {
		t.Fatalf("versions after the restore: %+v", vs)
	}
	restores, _ := c.Log.Entries(func(e audit.Entry) bool { return e.Operation == "restore-drive-version" && e.Status == 200 })
	if len(restores) != 1 || restores[0].Actor != "bob@x.test" || !slices.Contains(restores[0].Targets, "/Clients/offer.docx") ||
		!slices.Contains(restores[0].Targets, vs.Items[0].ID) {
		t.Fatalf("audit of the restore: %+v", restores)
	}

	// The retention rule: the default, set by the admin only, checked, and applied at once.
	if rec := do("GET", "/api/v1/admin/drive/retention", "tok", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"days":365`) ||
		!strings.Contains(rec.Body.String(), `"max":100`) {
		t.Fatalf("default retention: %d %s", rec.Code, rec.Body)
	}
	if rec := do("PUT", "/api/v1/admin/drive/retention", "alice", `{"days":30,"max":2}`); rec.Code != http.StatusForbidden {
		t.Fatalf("alice sets the rule: %d", rec.Code)
	}
	if rec := do("PUT", "/api/v1/admin/drive/retention", "tok", `{"days":0,"max":2}`); rec.Code != 422 {
		t.Fatalf("a rule of 0 days: %d", rec.Code)
	}
	if rec := do("PUT", "/api/v1/admin/drive/retention", "tok", `{"days":30,"max":2}`); rec.Code != 200 {
		t.Fatalf("set the rule: %d %s", rec.Code, rec.Body)
	}
	_ = json.Unmarshal(do("GET", "/api/v1/drive/versions?path=/Clients/offer.docx", "tok", "").Body.Bytes(), &vs)
	if len(vs.Items) != 2 || vs.Items[1].ID != restored.ID || vs.Keep != (drive.Retention{Days: 30, Max: 2}) {
		t.Fatalf("versions after the rule of 2: %+v", vs)
	}

	// Locks: listed for the admin, broken by path; a locked file is not restored.
	if rec := do("LOCK", "/dav/drive/Clients/offer.docx", "tok", `<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype><D:owner>bob</D:owner></D:lockinfo>`, "Timeout", "Infinite"); rec.Code != 200 {
		t.Fatalf("LOCK: %d", rec.Code)
	}
	if rec := do("GET", "/api/v1/admin/drive/locks", "tok", ""); !strings.Contains(rec.Body.String(), `"path":"/Clients/offer.docx"`) {
		t.Fatalf("locks: %s", rec.Body)
	}
	if rec := do("POST", "/api/v1/drive/versions/"+vs.Items[0].ID+"/restore?path=/Clients/offer.docx", "tok", ""); rec.Code != http.StatusLocked {
		t.Fatalf("restore onto a locked file: %d %s", rec.Code, rec.Body)
	}
	if rec := do("DELETE", "/api/v1/admin/drive/locks?path=/Clients/offer.docx", "tok", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"broken":1`) {
		t.Fatalf("break: %d %s", rec.Code, rec.Body)
	}
	if rec := do("DELETE", "/api/v1/admin/drive/locks?path=/Clients/offer.docx", "tok", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("break again: %d", rec.Code)
	}

	// alice leaves; the admin takes her folder over.
	if rec := do("PUT", "/dav/drive/People/alice@x.test/notes.txt", "alice", "hers"); rec.Code != http.StatusCreated {
		t.Fatalf("alice's own folder: %d", rec.Code)
	}
	rec = do("POST", "/api/v1/admin/drive/people/alice@x.test/hand-over", "tok", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"folder":"/People/alice@x.test (left `) {
		t.Fatalf("hand-over: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/api/v1/drive/list?path=/People", "tok", ""); !strings.Contains(rec.Body.String(), `"name":"alice@x.test (left `) {
		t.Fatalf("People for the admin: %s", rec.Body)
	}

	// Every operation and every WebDAV write is in the log.
	all, _ := c.Log.Entries(func(audit.Entry) bool { return true })
	seen := map[string]bool{}
	for _, e := range all {
		seen[e.Operation] = true
	}
	for _, op := range []string{"put-drive-folder", "list-drive", "search-drive", "list-drive-versions", "read-drive-version",
		"restore-drive-version", "get-drive-retention", "set-drive-retention", "delete-drive-folder", "dav-put", "dav-lock", "list-drive-locks", "break-drive-lock", "hand-over-drive-folder"} {
		if !seen[op] {
			t.Errorf("no audit entry for %s", op)
		}
	}
}

// stubEditor is the editor's discovery: it opens docx and pptx.
type stubEditor struct{}

func (stubEditor) URL(_ context.Context, ext string) (string, bool, error) {
	if ext == "docx" || ext == "pptx" {
		return "https://office.x.test/browser/abc/cool.html?", true, nil
	}
	return "", false, nil
}

// open-drive-document gives a person a token for the editor; the editor reads and saves the file
// through the WOPI host with it, as the person, for as long as their web session lasts.
func TestOpenDriveDocument(t *testing.T) {
	c := driveConfig(t)
	c.Web = &Web{Now: time.Now, PublicURL: "https://mail.x.test", sessions: map[string]*session{
		"sid": {user: "bob@x.test", used: time.Now(), tok: oidc.Token{AccessToken: "tok", Expiry: time.Now().Add(time.Hour)}},
	}}
	c.WOPIURL = "http://fluyo.fluyo.svc:8080"
	mux, _ := New(c)
	do := func(method, path, tok, body string, hdr ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	do("PUT", "/api/v1/admin/drive/folders/Clients", "tok", `{"groups":[{"group":"team@x.test","access":"write"}]}`)
	do("PUT", "/dav/drive/Clients/offer.docx", "tok", "v1")
	do("PUT", "/dav/drive/Clients/notes.txt", "tok", "n")

	if rec := do("POST", "/api/v1/drive/open", "tok", `{"path":"/Clients/offer.docx"}`); rec.Code != http.StatusNotImplemented {
		t.Errorf("without an editor: %d", rec.Code)
	}
	c.Editor = stubEditor{}
	mux, _ = New(c)

	// From the web app, with the session cookie.
	req := httptest.NewRequest("POST", "/api/v1/drive/open", strings.NewReader(`{"path":"/Clients/offer.docx"}`))
	req.Header.Set(HeaderClient, "web")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "sid"})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out editorAccess
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	wantURL := "https://office.x.test/browser/abc/cool.html?WOPISrc=" + url.QueryEscape("http://fluyo.fluyo.svc:8080/wopi/files/"+out.FileID)
	if out.URL != wantURL || out.AccessToken == "" || out.ReadOnly || out.AccessTokenTTL != out.Expires.UnixMilli() {
		t.Errorf("open: %+v", out)
	}
	wopi := func(method, sub, body string, hdr ...string) *httptest.ResponseRecorder {
		p := "/wopi/files/" + out.FileID
		if sub != "" {
			p += "/" + sub
		}
		return do(method, p+"?access_token="+out.AccessToken, "", body, hdr...)
	}
	if rec := wopi("GET", "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"PostMessageOrigin":"https://mail.x.test"`) {
		t.Errorf("CheckFileInfo: %d %s", rec.Code, rec.Body)
	}
	wopi("POST", "", "", "X-WOPI-Override", "LOCK", "X-WOPI-Lock", "L")
	if rec := wopi("POST", "contents", "v2", "X-WOPI-Override", "PUT", "X-WOPI-Lock", "L"); rec.Code != http.StatusOK {
		t.Errorf("PutFile: %d", rec.Code)
	}
	all, _ := c.Log.Entries(func(e audit.Entry) bool {
		return e.Operation == "wopi-put-file" || e.Operation == "open-drive-document"
	})
	if len(all) != 3 || all[0].Operation != "wopi-put-file" || all[0].Client != "documents" || all[1].Client != "web" || all[1].Targets[0] != "/Clients/offer.docx" {
		t.Errorf("audit: %+v", all)
	}
	// Signing out ends the editor's access.
	c.Web.mu.Lock()
	delete(c.Web.sessions, "sid")
	c.Web.mu.Unlock()
	if rec := wopi("GET", "contents", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("after sign-out: %d", rec.Code)
	}

	// With a bearer token; a type the editor cannot open; a folder.
	// With a bearer token the editor's token ends when the bearer token does.
	ends := time.Now().Add(5 * time.Minute).Truncate(time.Millisecond)
	who := c.Who
	c.Who = func(ctx context.Context, tok string) (Identity, error) {
		id, err := who(ctx, tok)
		id.Expires = ends
		return id, err
	}
	mux, _ = New(c)
	rec = do("POST", "/api/v1/drive/open", "tok", `{"path":"/Clients/offer.docx"}`)
	var bearerOut editorAccess
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &bearerOut) != nil || !bearerOut.Expires.Equal(ends) || bearerOut.AccessTokenTTL != ends.UnixMilli() {
		t.Errorf("open with a bearer token: %d %s, want it to end at %s", rec.Code, rec.Body, ends)
	}
	if rec := do("POST", "/api/v1/drive/open", "tok", `{"path":"/Clients/notes.txt"}`); rec.Code != 422 {
		t.Errorf("a .txt: %d", rec.Code)
	}
	if rec := do("POST", "/api/v1/drive/open", "alice", `{"path":"/Clients/offer.docx"}`); rec.Code != http.StatusForbidden {
		t.Errorf("alice outside the group: %d", rec.Code)
	}

	// An agent gets no token, even with a grant for the operation.
	if rec := do("PUT", "/api/v1/agents/writer", "tok", `{"allow":["open-drive-document"],"client":"agent-client"}`); rec.Code != 200 {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}
	if rec := do("POST", "/api/v1/drive/open", "agent", `{"path":"/Clients/offer.docx"}`); rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "accessToken") {
		t.Errorf("an agent: %d %s", rec.Code, rec.Body)
	}
}

func TestEditorURL(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"https://o/cool.html?", "https://o/cool.html?WOPISrc=x"},
		{"https://o/cool.html", "https://o/cool.html?WOPISrc=x"},
		{"https://o/cool.html?lang=nl", "https://o/cool.html?lang=nl&WOPISrc=x"},
		{"https://o/cool.html?lang=nl&", "https://o/cool.html?lang=nl&WOPISrc=x"},
	} {
		if got := editorURL(c.src, "x"); got != c.want {
			t.Errorf("editorURL(%q) = %q, want %q", c.src, got, c.want)
		}
	}
}
