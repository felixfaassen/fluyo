package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
)

// The web app reaches WebDAV with its session cookie: reads as they are, writes only with
// Fluyo-Client: web, and what it serves opens sandboxed and unsniffed.
func TestDriveWebDAVWithCookie(t *testing.T) {
	s := newStalwart(t)
	c := driveConfig(t)
	c.Web = &Web{
		HTTP: s.Client(), Server: s.URL, PublicURL: "https://fluyo.test", ClientFile: filepath.Join(t.TempDir(), "web-client.json"),
		Who: c.Who, Now: time.Now,
	}
	mux, _ := New(c)
	if rec := call(c, "PUT", "/api/v1/admin/drive/folders/Clients", "tok", `{"groups":[{"group":"team@x.test","access":"write"}]}`, nil); rec.Code != 200 {
		t.Fatalf("folder: %d %s", rec.Code, rec.Body)
	}
	b := &browser{h: mux, cookies: map[string]*http.Cookie{}}
	if rec := b.do("PUT", "/dav/drive/Clients/a.html", nil, "<script>x</script>"); rec.Code != 401 {
		t.Fatalf("before signing in: %d", rec.Code)
	}
	signIn(t, b, "good")
	web := map[string]string{HeaderClient: "web"}
	if rec := b.do("PUT", "/dav/drive/Clients/a.html", nil, "<script>x</script>"); rec.Code != http.StatusForbidden {
		t.Fatalf("a write with the cookie and no Fluyo-Client: %d", rec.Code)
	}
	for _, step := range []struct {
		method, path string
		hdr          map[string]string
		want         int
	}{
		{"PUT", "/dav/drive/Clients/a.html", web, http.StatusCreated},
		{"PUT", "/dav/drive/Clients/b.pdf", web, http.StatusCreated},
		{"MKCOL", "/dav/drive/Clients/Phase%202", web, http.StatusCreated},
		{"MOVE", "/dav/drive/Clients/b.pdf", map[string]string{HeaderClient: "web", "Destination": "/dav/drive/Clients/Phase%202/b.pdf"}, http.StatusCreated},
		{"DELETE", "/dav/drive/Clients/Phase%202", map[string]string{HeaderClient: "web"}, http.StatusNoContent},
		{"PROPFIND", "/dav/drive/Clients/", map[string]string{"Depth": "1"}, http.StatusMultiStatus},
	} {
		var body []string
		if step.method == "PUT" {
			body = []string{"<script>x</script>"}
		}
		if rec := b.do(step.method, step.path, step.hdr, body...); rec.Code != step.want {
			t.Fatalf("%s %s: %d, want %d: %s", step.method, step.path, rec.Code, step.want, rec.Body)
		}
	}
	rec := b.do("GET", "/dav/drive/Clients/a.html", nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Security-Policy"), "sandbox") || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("an HTML file: %d %v", rec.Code, rec.Header())
	}
	if rec := b.do("PUT", "/dav/drive/Clients/c.pdf", web, "%PDF-1.4"); rec.Code != http.StatusCreated {
		t.Fatalf("a PDF: %d", rec.Code)
	}
	if rec := b.do("GET", "/dav/drive/Clients/c.pdf", nil); rec.Header().Get("Content-Security-Policy") != "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("a PDF shows in the browser's viewer: %v", rec.Header())
	}
	all, _ := c.Log.Entries(func(e audit.Entry) bool { return e.Operation == "dav-put" })
	if len(all) == 0 || all[len(all)-1].Client != "web" {
		t.Fatalf("a write from the web app is audited as web: %+v", all)
	}
}

// An upload in parts: each part where the last stopped, a part out of place answers 409 with where
// it stands, and the last part puts the file in place; onto a locked file it lands as a conflict copy.
func TestDriveUploadInParts(t *testing.T) {
	c := driveConfig(t)
	do := func(method, path, body string, hdr map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		return call(c, method, path, "tok", body, hdr)
	}
	if rec := do("PUT", "/api/v1/admin/drive/folders/Clients", `{"groups":[{"group":"team@x.test","access":"write"}]}`, nil); rec.Code != 200 {
		t.Fatalf("folder: %d", rec.Code)
	}
	bin := map[string]string{"Content-Type": "application/octet-stream"}
	part := func(path, body string, size, offset int) *httptest.ResponseRecorder {
		t.Helper()
		return do("PUT", "/api/v1/drive/upload?path="+path+"&size="+strconv.Itoa(size)+"&offset="+strconv.Itoa(offset), body, bin)
	}
	if rec := part("/Clients/report.txt", "abcd", 10, 0); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"received":4`) || strings.Contains(rec.Body.String(), "done") {
		t.Fatalf("first part: %d %s", rec.Code, rec.Body)
	}
	if rec := part("/Clients/report.txt", "cdef", 10, 2); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "stands at 4 bytes") {
		t.Fatalf("a part out of place: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/api/v1/drive/upload?path=/Clients/report.txt&size=10", "", nil); !strings.Contains(rec.Body.String(), `"received":4`) {
		t.Fatalf("where it stands: %s", rec.Body)
	}
	if rec := part("/Clients/report.txt", "efghijk", 10, 4); rec.Code != 422 {
		t.Fatalf("more than the size: %d %s", rec.Code, rec.Body)
	}
	if rec := part("/Clients/report.txt", "efghij", 10, 4); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"done":{"path":"/Clients/report.txt"}`) {
		t.Fatalf("last part: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/dav/drive/Clients/report.txt", "", nil); rec.Body.String() != "abcdefghij" {
		t.Fatalf("the file: %q", rec.Body)
	}
	if rec := call(c, "PUT", "/api/v1/drive/upload?path=/Clients/x.txt&size=1&offset=0", "alice", "x", bin); rec.Code != http.StatusForbidden {
		t.Fatalf("alice uploads to Clients: %d", rec.Code)
	}

	// Someone has it open in Word: the upload lands beside it.
	if rec := do("LOCK", "/dav/drive/Clients/report.txt", `<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype><D:owner>Word</D:owner></D:lockinfo>`, nil); rec.Code != 200 {
		t.Fatalf("LOCK: %d", rec.Code)
	}
	rec := part("/Clients/report.txt", "new", 3, 0)
	var got struct {
		Done struct{ Path, ConflictOf string }
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != 200 || got.Done.ConflictOf != "/Clients/report.txt" || !strings.Contains(got.Done.Path, "(conflict bob@x.test ") {
		t.Fatalf("onto a locked file: %d %s", rec.Code, rec.Body)
	}

	// The listing says who has it open, how much a folder holds and who opens the folder.
	if rec := do("MKCOL", "/dav/drive/Clients/Drawings", "", nil); rec.Code != http.StatusCreated {
		t.Fatalf("MKCOL: %d", rec.Code)
	}
	var list struct {
		Items []struct {
			Name     string
			Items    *int
			LockedBy string
		}
		Access struct {
			Write  bool
			Own    bool
			Groups []struct{ Group string }
		}
	}
	_ = json.Unmarshal(do("GET", "/api/v1/drive/list?path=/Clients", "", nil).Body.Bytes(), &list)
	seen := map[string]bool{}
	for _, it := range list.Items {
		switch it.Name {
		case "report.txt":
			seen[it.Name] = it.LockedBy == "bob@x.test" && it.Items == nil
		case "Drawings":
			seen[it.Name] = it.Items != nil && *it.Items == 0 && it.LockedBy == ""
		}
	}
	if !seen["report.txt"] || !seen["Drawings"] || !list.Access.Write || list.Access.Own || len(list.Access.Groups) != 1 || list.Access.Groups[0].Group != "team@x.test" {
		t.Fatalf("listing: %+v", list)
	}
	_ = json.Unmarshal(do("GET", "/api/v1/drive/list?path=/People/bob@x.test", "", nil).Body.Bytes(), &list)
	if !list.Access.Own || !list.Access.Write || len(list.Access.Groups) != 0 {
		t.Fatalf("your own folder: %+v", list.Access)
	}
	all, _ := c.Log.Entries(func(e audit.Entry) bool { return e.Operation == "dav-put" || e.Operation == "dav-conflict-copy" })
	if len(all) == 0 || all[0].Client != "api" {
		t.Fatalf("the write that finishes an upload is audited under the caller's client: %+v", all)
	}
}

// A top-level folder keeps its links setting until the admin changes it, and the folders of people
// who left are listed with who owns them now.
func TestDriveFolderLinksAndLeavers(t *testing.T) {
	c := driveConfig(t)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		return call(c, method, path, "tok", body, nil)
	}
	if rec := do("PUT", "/api/v1/admin/drive/folders/Sales", `{"groups":[{"group":"team@x.test","access":"write"}]}`); !strings.Contains(rec.Body.String(), `"links":false`) {
		t.Fatalf("a new folder allows no links: %s", rec.Body)
	}
	if rec := do("PUT", "/api/v1/admin/drive/folders/Sales", `{"groups":[{"group":"team@x.test","access":"write"}],"links":true}`); !strings.Contains(rec.Body.String(), `"links":true`) {
		t.Fatalf("links on: %s", rec.Body)
	}
	if rec := do("PUT", "/api/v1/admin/drive/folders/Sales", `{"groups":[{"group":"team@x.test","access":"read"}]}`); !strings.Contains(rec.Body.String(), `"links":true`) {
		t.Fatalf("a change of groups keeps the links setting: %s", rec.Body)
	}
	if rec := do("GET", "/api/v1/admin/drive/folders", ""); !strings.Contains(rec.Body.String(), `"links":true`) {
		t.Fatalf("folders: %s", rec.Body)
	}
	if rec := call(c, "PUT", "/dav/drive/People/alice@x.test/a.txt", "alice", "a", nil); rec.Code != http.StatusCreated {
		t.Fatalf("alice's file: %d", rec.Code)
	}
	if rec := do("GET", "/api/v1/admin/drive/people", ""); rec.Code != 200 || rec.Body.String() != "{\"items\":[]}\n" {
		t.Fatalf("nobody left yet: %d %s", rec.Code, rec.Body)
	}
	if rec := do("POST", "/api/v1/admin/drive/people/alice@x.test/hand-over", ""); rec.Code != 200 {
		t.Fatalf("hand-over: %d", rec.Code)
	}
	rec := do("GET", "/api/v1/admin/drive/people", "")
	if !strings.Contains(rec.Body.String(), `"folder":"alice@x.test (left `) || !strings.Contains(rec.Body.String(), `"owner":"bob@x.test","items":1`) {
		t.Fatalf("leavers: %s", rec.Body)
	}
	if rec := call(c, "GET", "/api/v1/admin/drive/people", "alice", "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("alice lists leavers: %d", rec.Code)
	}
}
