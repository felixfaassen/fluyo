package drive

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	bolt "go.etcd.io/bbolt"
	"golang.org/x/net/webdav"

	"github.com/felixfaassen/fluyo/internal/audit"
)

// stalwart fakes the JMAP session (at /jmap/session and /.well-known/jmap) and Principal lookups:
// the bearer token is the user name, groups[user] its groups. A group is an account named by its
// address with every capability; shared[user] are accounts shared with the user that carry only
// calendars, as a calendar share does.
type stalwart struct {
	mu        sync.Mutex
	groups    map[string][]string
	shared    map[string][]string
	directory map[string]string // address → principal type
	srv       *httptest.Server
}

func (s *stalwart) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	defer s.mu.Unlock()
	gs, known := s.groups[user]
	if !ok || !known {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodPost {
		var req struct{ MethodCalls [][3]json.RawMessage }
		_ = json.NewDecoder(r.Body).Decode(&req)
		var q struct{ Filter struct{ Email string } }
		_ = json.Unmarshal(req.MethodCalls[0][1], &q)
		ids, list := []string{}, []any{}
		if typ, ok := s.directory[q.Filter.Email]; ok {
			ids, list = []string{"x"}, []any{map[string]any{"id": "x", "type": typ, "email": q.Filter.Email}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": []any{
			[]any{"Principal/query", map[string]any{"ids": ids}, "q"},
			[]any{"Principal/get", map[string]any{"list": list}, "g"},
		}})
		return
	}
	// As Stalwart answers: a member owns the account and gets submission; someone a member shared a
	// calendar with sees the account with mail and calendars, without it.
	shared := map[string]any{"urn:ietf:params:jmap:mail": map[string]any{}, "urn:ietf:params:jmap:calendars": map[string]any{}}
	all := map[string]any{"urn:ietf:params:jmap:mail": map[string]any{}, "urn:ietf:params:jmap:calendars": map[string]any{},
		"urn:ietf:params:jmap:submission": map[string]any{}}
	name := user // a token with a domain is the user name itself, as typed (case kept)
	if !strings.Contains(user, "@") {
		name = user + "@fluyo.test"
	}
	acc := map[string]any{"p": map[string]any{"name": name, "isPersonal": true, "accountCapabilities": all}}
	for _, g := range gs {
		acc[g] = map[string]any{"name": g + "@fluyo.test", "isPersonal": false, "accountCapabilities": all}
	}
	for _, g := range s.shared[user] {
		acc["s"+g] = map[string]any{"name": g + "@fluyo.test", "isPersonal": false, "accountCapabilities": shared}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"username": name, "accounts": acc,
		"apiUrl": s.srv.URL + "/jmap/", "primaryAccounts": map[string]string{"urn:ietf:params:jmap:mail": "p"}})
}

type env struct {
	t   *testing.T
	d   *Drive
	st  *stalwart
	log *audit.Log
	now time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, now: time.Unix(1e9, 0), st: &stalwart{
		groups: map[string][]string{"anna": {"team"}, "ben": {"team"}, "carl": {}, "dora": {"readers"}, "erik": {},
			"jan@a.example": {"team"}, "Jan@B.example": {"team"}},
		shared:    map[string][]string{"erik": {"team"}},
		directory: map[string]string{"team@fluyo.test": "group", "anna@fluyo.test": "individual"},
	}}
	e.st.srv = httptest.NewServer(e.st)
	t.Cleanup(e.st.srv.Close)
	log, err := audit.Open(filepath.Join(t.TempDir(), "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	e.log = log
	d, err := Open(Config{Dir: t.TempDir(), Server: e.st.srv.URL, Now: func() time.Time { return e.now }, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	e.d = d
	for _, f := range []TopFolder{
		{Name: "Team", Groups: []GroupLink{{Group: "team@fluyo.test", Access: Write}, {Group: "Readers@fluyo.test", Access: Read}}},
		{Name: "Board", Groups: []GroupLink{{Group: "board@fluyo.test", Access: Write}}},
	} {
		if _, err := d.PutFolder(f); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *env) do(user, method, path, body string, hdr ...string) *httptest.ResponseRecorder {
	e.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+user)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	e.d.ServeHTTP(w, r)
	return w
}

func (e *env) as(user string) *Person {
	e.t.Helper()
	p, err := e.d.As(context.Background(), "Bearer "+user)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func names(es []Item) string {
	var out []string
	for _, x := range es {
		out = append(out, x.Name)
	}
	return strings.Join(out, ",")
}

func TestGroupCheck(t *testing.T) {
	e := newEnv(t)
	if w := e.do("anna", "PUT", "/dav/drive/Team/a.txt", "hello"); w.Code != http.StatusCreated {
		t.Fatalf("anna PUT: %d %s", w.Code, w.Body)
	}
	if w := e.do("carl", "GET", "/dav/drive/Team/a.txt", ""); w.Code != http.StatusForbidden {
		t.Errorf("carl outside the group: %d, want 403", w.Code)
	}
	if w := e.do("erik", "GET", "/dav/drive/Team/a.txt", ""); w.Code != http.StatusForbidden {
		t.Errorf("erik, with a calendar of the group shared to him: %d, want 403", w.Code)
	}
	if w := e.do("anna", "GET", "/dav/drive/Board/", ""); w.Code != http.StatusForbidden {
		t.Errorf("anna on Board: %d, want 403", w.Code)
	}
	if w := e.do("anna", "PUT", "/dav/drive/x.txt", "no"); w.Code != http.StatusForbidden {
		t.Errorf("PUT in the root: %d, want 403", w.Code)
	}
	if w := e.do("anna", "MKCOL", "/dav/drive/New/", ""); w.Code != http.StatusForbidden {
		t.Errorf("MKCOL of a top-level folder: %d, want 403", w.Code)
	}
	if w := e.do("anna", "DELETE", "/dav/drive/Team", ""); w.Code != http.StatusForbidden {
		t.Errorf("DELETE of a top-level folder: %d, want 403", w.Code)
	}
	if w := e.do("anna", "MOVE", "/dav/drive/Team/a.txt", "", "Destination", "http://x/dav/drive/Board/a.txt"); w.Code != http.StatusForbidden {
		t.Errorf("MOVE into Board: %d, want 403", w.Code)
	}
	if w := e.do("anna", "MKCOL", "/dav/drive/Team/Sub/", ""); w.Code != http.StatusCreated {
		t.Errorf("a subfolder: %d, want 201", w.Code)
	}
	w := e.do("anna", "PROPFIND", "/dav/drive/", "", "Depth", "1")
	if w.Code != http.StatusMultiStatus || !strings.Contains(w.Body.String(), "/dav/drive/Team/") ||
		!strings.Contains(w.Body.String(), "/dav/drive/People/") || strings.Contains(w.Body.String(), "Board") {
		t.Errorf("root listing for anna: %d %s", w.Code, w.Body)
	}
	if w := e.do("nobody", "GET", "/dav/drive/Team/a.txt", ""); w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("unknown token: %d %q", w.Code, w.Header().Get("WWW-Authenticate"))
	}

	// Removal from the group closes the folder once the cached session expires.
	e.st.mu.Lock()
	e.st.groups["anna"] = nil
	e.st.mu.Unlock()
	if w := e.do("anna", "GET", "/dav/drive/Team/a.txt", ""); w.Code != http.StatusOK {
		t.Errorf("within the cache time: %d", w.Code)
	}
	e.now = e.now.Add(sessionTTL)
	if w := e.do("anna", "GET", "/dav/drive/Team/a.txt", ""); w.Code != http.StatusForbidden {
		t.Errorf("after removal from the group: %d, want 403", w.Code)
	}
	if _, err := e.as("anna").List("/Team"); !errors.Is(err, ErrForbidden) {
		t.Errorf("list after removal: %v, want ErrForbidden", err)
	}
	if es, _ := e.as("anna").List("/"); names(es) != "People" {
		t.Errorf("root after removal: %s", names(es))
	}
}

func TestReadAccess(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.txt", "hello")
	if w := e.do("dora", "GET", "/dav/drive/Team/a.txt", ""); w.Code != http.StatusOK || w.Body.String() != "hello" {
		t.Errorf("dora reads: %d %s", w.Code, w.Body)
	}
	for _, m := range []string{"PUT", "DELETE", "MKCOL", "LOCK"} {
		if w := e.do("dora", m, "/dav/drive/Team/b.txt", "x"); w.Code != http.StatusForbidden {
			t.Errorf("dora %s with read access: %d, want 403", m, w.Code)
		}
	}
	if res, _ := e.as("dora").Search("a.txt", 10); len(res) != 1 {
		t.Errorf("dora searches: %v", res)
	}
}

func TestOwnFolderAndHandOver(t *testing.T) {
	e := newEnv(t)
	const anna = "/dav/drive/People/anna@fluyo.test"
	if w := e.do("anna", "PUT", anna+"/notes.txt", "mine"); w.Code != http.StatusCreated {
		t.Fatalf("anna in her own folder: %d", w.Code)
	}
	if w := e.do("ben", "GET", anna+"/notes.txt", ""); w.Code != http.StatusForbidden {
		t.Errorf("ben in anna's folder: %d, want 403", w.Code)
	}
	if es, _ := e.as("ben").List("/People"); names(es) != "ben@fluyo.test" {
		t.Errorf("People for ben: %q, want only ben@fluyo.test", names(es))
	}
	if w := e.do("anna", "DELETE", anna, ""); w.Code != http.StatusForbidden {
		t.Errorf("anna removes her own folder: %d, want 403", w.Code)
	}
	if w := e.do("anna", "PUT", "/dav/drive/People/x.txt", "x"); w.Code != http.StatusForbidden {
		t.Errorf("a file in People: %d, want 403", w.Code)
	}
	e.now = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	folder, err := e.d.HandOver("Anna@fluyo.test", "Carl@fluyo.test")
	if err != nil || folder != "/People/anna@fluyo.test (left 2026-12-09)" {
		t.Fatalf("hand-over: %q %v", folder, err)
	}
	left := "/dav/drive" + strings.ReplaceAll(folder, " ", "%20")
	if w := e.do("carl", "GET", left+"/notes.txt", ""); w.Code != http.StatusOK || w.Body.String() != "mine" {
		t.Errorf("carl after the hand-over: %d %s", w.Code, w.Body)
	}
	if vs, _ := e.d.Versions(folder + "/notes.txt"); len(vs) != 1 {
		t.Errorf("the versions did not follow the folder: %v", vs)
	}
	if w := e.do("anna", "GET", left+"/notes.txt", ""); w.Code != http.StatusForbidden {
		t.Errorf("anna after the hand-over: %d, want 403", w.Code)
	}
	if es, _ := e.as("carl").List("/People"); names(es) != "anna@fluyo.test (left 2026-12-09),carl@fluyo.test" {
		t.Errorf("People for carl: %q", names(es))
	}
	// anna's account comes back (rehired): she gets a new, empty folder of her own.
	if w := e.do("anna", "GET", anna+"/notes.txt", ""); w.Code != http.StatusNotFound {
		t.Errorf("anna's new folder holds the old file: %d", w.Code)
	}
	if es, _ := e.as("anna").List("/People"); names(es) != "anna@fluyo.test" {
		t.Errorf("People for anna again: %q", names(es))
	}
	if _, err := e.d.HandOver("anna@fluyo.test (left 2026-12-09)", "carl@fluyo.test"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a second hand-over of the handed folder: %v", err)
	}
	if _, err := e.d.HandOver("nobody@fluyo.test", "carl@fluyo.test"); !errors.Is(err, ErrNotFound) {
		t.Errorf("hand-over of a folder that is not there: %v", err)
	}
}

// The locks in a handed-over folder end with the hand-over: they would hold the old paths, and
// the new folder of an account by that name takes a file of the same name.
func TestHandOverDropsLocks(t *testing.T) {
	e := newEnv(t)
	const carl = "/dav/drive/People/carl@fluyo.test"
	e.do("carl", "PUT", carl+"/plan.docx", "v1")
	if w := e.do("carl", "LOCK", carl+"/plan.docx", lockBody, "Timeout", "Second-600"); w.Code != http.StatusOK {
		t.Fatalf("LOCK: %d", w.Code)
	}
	e.do("carl", "MKCOL", carl+"/old", "")
	if w := e.do("carl", "LOCK", carl+"/old", lockBody, "Timeout", "Second-600", "Depth", "infinity"); w.Code != http.StatusOK {
		t.Fatalf("LOCK of a folder in it: %d", w.Code)
	}
	e.do("anna", "PUT", "/dav/drive/Team/keep.docx", "x")
	if w := e.do("anna", "LOCK", "/dav/drive/Team/keep.docx", lockBody, "Timeout", "Second-600"); w.Code != http.StatusOK {
		t.Fatalf("LOCK elsewhere: %d", w.Code)
	}
	if _, err := e.d.HandOver("carl@fluyo.test", "anna@fluyo.test"); err != nil {
		t.Fatal(err)
	}
	if ls, _ := e.d.Locks().List(); len(ls) != 1 || ls[0].Path != "/Team/keep.docx" {
		t.Errorf("locks after the hand-over: %+v", ls)
	}
	w := e.do("carl", "PUT", carl+"/plan.docx", "new")
	if w.Code != http.StatusCreated || w.Header().Get("Fluyo-Conflict-Copy") != "" {
		t.Fatalf("PUT in carl's new folder: %d %q", w.Code, w.Header().Get("Fluyo-Conflict-Copy"))
	}
	if w := e.do("carl", "GET", carl+"/plan.docx", ""); w.Body.String() != "new" {
		t.Errorf("carl's new file reads %q", w.Body)
	}
}

// Stalwart tells accounts apart by local part and domain: jan@a.example and jan@b.example are two
// people, with two folders and their own locks.
func TestTwoDomainsSameLocalPart(t *testing.T) {
	e := newEnv(t)
	const a, b = "jan@a.example", "Jan@B.example"
	if w := e.do(a, "PUT", "/dav/drive/People/jan@a.example/a.txt", "a's"); w.Code != http.StatusCreated {
		t.Fatalf("jan@a in their folder: %d", w.Code)
	}
	for _, m := range []string{"GET", "PUT"} {
		if w := e.do(b, m, "/dav/drive/People/jan@a.example/a.txt", "b's"); w.Code != http.StatusForbidden {
			t.Errorf("jan@b %s in jan@a's folder: %d, want 403", m, w.Code)
		}
	}
	if es, _ := e.as(b).List("/People"); names(es) != "jan@b.example" {
		t.Errorf("People for jan@b: %q", names(es))
	}
	e.do(a, "PUT", "/dav/drive/Team/plan.docx", "v1")
	w := e.do(a, "LOCK", "/dav/drive/Team/plan.docx", lockBody, "Timeout", "Second-600")
	tok := w.Header().Get("Lock-Token")
	if w.Code != http.StatusOK || tok == "" {
		t.Fatalf("LOCK: %d", w.Code)
	}
	if w := e.do(b, "PUT", "/dav/drive/Team/plan.docx", "b's", "If", "("+tok+")"); w.Code == http.StatusCreated {
		t.Error("jan@b wrote with jan@a's lock token")
	}
	if w := e.do(b, "UNLOCK", "/dav/drive/Team/plan.docx", "", "Lock-Token", tok); w.Code != http.StatusForbidden {
		t.Errorf("jan@b UNLOCK of jan@a's lock: %d, want 403", w.Code)
	}
	if ls, _ := e.d.Locks().List(); len(ls) != 1 || ls[0].User != "jan@a.example" {
		t.Errorf("locks: %+v", ls)
	}
	// A hand-over to an admin on one domain opens the folder to that admin only.
	if _, err := e.d.HandOver(a, "jan@b.example"); err != nil {
		t.Fatal(err)
	}
	if es, _ := e.as(b).List("/People"); !strings.Contains(names(es), "jan@a.example (left") {
		t.Errorf("People for jan@b after the hand-over: %q", names(es))
	}
	if es, _ := e.as(a).List("/People"); names(es) != "jan@a.example" {
		t.Errorf("People for jan@a after the hand-over: %q", names(es))
	}
}

// A member with read access copies a file out of the folder into their own.
func TestCopyNeedsReadOnTheSource(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.txt", "team's")
	if w := e.do("dora", "COPY", "/dav/drive/Team/a.txt", "", "Destination", "http://example.com/dav/drive/People/dora@fluyo.test/a.txt"); w.Code != http.StatusCreated {
		t.Errorf("dora COPY into her own folder: %d, want 201", w.Code)
	}
	if w := e.do("dora", "COPY", "/dav/drive/Team/a.txt", "", "Destination", "http://example.com/dav/drive/Team/b.txt"); w.Code != http.StatusForbidden {
		t.Errorf("dora COPY within the folder she reads: %d, want 403", w.Code)
	}
	if w := e.do("dora", "COPY", "/dav/drive/Board/x.txt", "", "Destination", "http://example.com/dav/drive/People/dora@fluyo.test/x.txt"); w.Code != http.StatusForbidden {
		t.Errorf("dora COPY from a folder she cannot open: %d, want 403", w.Code)
	}
}

func TestFolderTable(t *testing.T) {
	e := newEnv(t)
	for _, f := range []TopFolder{{Name: "People"}, {Name: "a/b"}, {Name: ".."}, {Name: "team"}, {Name: "x "},
		{Name: "X", Groups: []GroupLink{{Group: "a@b", Access: "all"}}}} {
		if _, err := e.d.PutFolder(f); !errors.Is(err, ErrInvalid) {
			t.Errorf("PutFolder %+v: %v, want ErrInvalid", f, err)
		}
	}
	created, err := e.d.PutFolder(TopFolder{Name: "Board", Groups: []GroupLink{{Group: "team@fluyo.test", Access: Read}}})
	if err != nil || created {
		t.Fatalf("relink Board: %v %v", created, err)
	}
	if w := e.do("anna", "GET", "/dav/drive/Board/", ""); w.Code == http.StatusForbidden {
		t.Errorf("anna on Board after the relink: %d", w.Code)
	}
	e.do("anna", "PUT", "/dav/drive/Team/a.txt", "x")
	if err := e.d.DeleteFolder("Team"); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("delete a folder with files: %v", err)
	}
	if err := e.d.DeleteFolder("Board"); err != nil {
		t.Errorf("delete an empty folder: %v", err)
	}
	if err := e.d.DeleteFolder("Board"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete it again: %v", err)
	}
	ctx := context.Background()
	if g, err := e.d.CheckGroup(ctx, "anna", " TEAM@fluyo.test"); err != nil || g != "team@fluyo.test" {
		t.Errorf("CheckGroup of the group: %q %v", g, err)
	}
	for _, a := range []string{"anna@fluyo.test", "none@fluyo.test", "team"} {
		if _, err := e.d.CheckGroup(ctx, "anna", a); !errors.Is(err, ErrNotGroup) {
			t.Errorf("CheckGroup %s: %v, want ErrNotGroup", a, err)
		}
	}
}

func TestPutKeepsPreviousVersion(t *testing.T) {
	e := newEnv(t)
	for _, body := range []string{"first", "second"} {
		if w := e.do("anna", "PUT", "/dav/drive/Team/deck.pptx", body); w.Code != http.StatusCreated {
			t.Fatalf("PUT %s: %d", body, w.Code)
		}
		e.now = e.now.Add(time.Second)
	}
	p := e.as("anna")
	vs, err := p.Versions("/Team/deck.pptx")
	if err != nil || len(vs) != 2 {
		t.Fatalf("versions: %v %v", vs, err)
	}
	f, err := p.OpenVersion("/Team/deck.pptx", vs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	_ = f.Close()
	if string(b) != "first" {
		t.Errorf("first version reads %q, want %q", b, "first")
	}
	if _, err := e.as("carl").Versions("/Team/deck.pptx"); !errors.Is(err, ErrForbidden) {
		t.Errorf("carl's versions: %v", err)
	}

	// An upload that breaks off leaves the file as it was and adds no version.
	r := httptest.NewRequest("PUT", "/dav/drive/Team/deck.pptx", io.MultiReader(strings.NewReader("par"), errReader{}))
	r.Header.Set("Authorization", "Bearer anna")
	e.d.ServeHTTP(httptest.NewRecorder(), r)
	if w := e.do("anna", "GET", "/dav/drive/Team/deck.pptx", ""); w.Body.String() != "second" {
		t.Errorf("after a broken upload the file reads %q, want %q", w.Body, "second")
	}
	if vs, _ := e.d.Versions("/Team/deck.pptx"); len(vs) != 2 {
		t.Errorf("a broken upload added a version: %d", len(vs))
	}

	// Office's save: write a temporary file, move the original away, move the new one in, delete the old.
	e.do("anna", "PUT", "/dav/drive/Team/~tmp1", "third")
	e.do("anna", "MOVE", "/dav/drive/Team/deck.pptx", "", "Destination", "/dav/drive/Team/~old")
	e.now = e.now.Add(time.Second)
	e.do("anna", "MOVE", "/dav/drive/Team/~tmp1", "", "Destination", "/dav/drive/Team/deck.pptx")
	e.do("anna", "DELETE", "/dav/drive/Team/~old", "")
	if vs, _ := e.d.Versions("/Team/deck.pptx"); len(vs) != 3 {
		t.Errorf("save by rename: %d versions, want 3", len(vs))
	}
	if res, _ := p.Search("DECK", 50); len(res) != 1 || res[0] != "/Team/deck.pptx" {
		t.Errorf("search: %v", res)
	}
}

func TestVersionsFollowFolderRename(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "MKCOL", "/dav/drive/Team/Old/", "")
	e.do("anna", "MKCOL", "/dav/drive/Team/Old/Sub/", "")
	for _, body := range []string{"v1", "v2"} {
		e.do("anna", "PUT", "/dav/drive/Team/Old/Sub/a.txt", body)
		e.now = e.now.Add(time.Second)
	}
	if w := e.do("anna", "MOVE", "/dav/drive/Team/Old/", "", "Destination", "/dav/drive/Team/New/"); w.Code != http.StatusCreated {
		t.Fatalf("MOVE: %d %s", w.Code, w.Body)
	}
	if vs, _ := e.d.Versions("/Team/New/Sub/a.txt"); len(vs) != 2 {
		t.Errorf("versions after the folder rename: %d, want 2", len(vs))
	}
	if vs, _ := e.d.Versions("/Team/Old/Sub/a.txt"); len(vs) != 0 {
		t.Errorf("versions left at the old path: %d", len(vs))
	}
}

// read returns the content of version id of the file at name.
func (e *env) read(name, id string) string {
	e.t.Helper()
	f, err := e.d.openVersion(name, id)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	b, _ := io.ReadAll(f)
	return string(b)
}

// Twenty saves the ways Office saves: a temporary file moved over the document, and the document
// moved away to a backup, the temporary file moved in and the backup deleted. Each save is one
// version, the history stays with the document, and nothing is left under the temporary names.
func TestTwentyOfficeSaves(t *testing.T) {
	e := newEnv(t)
	for i := range 20 {
		body := "save " + strconv.Itoa(i+1)
		if i%2 == 0 {
			e.do("anna", "PUT", "/dav/drive/Team/~WRD0000.tmp", body)
			if w := e.do("anna", "MOVE", "/dav/drive/Team/~WRD0000.tmp", "", "Destination", "/dav/drive/Team/report.docx", "Overwrite", "T"); w.Code >= 300 {
				t.Fatalf("save %d: MOVE %d", i+1, w.Code)
			}
		} else {
			e.do("anna", "PUT", "/dav/drive/Team/~WRD0001.tmp", body)
			e.do("anna", "MOVE", "/dav/drive/Team/report.docx", "", "Destination", "/dav/drive/Team/~WRL0001.tmp")
			e.do("anna", "MOVE", "/dav/drive/Team/~WRD0001.tmp", "", "Destination", "/dav/drive/Team/report.docx")
			if w := e.do("anna", "DELETE", "/dav/drive/Team/~WRL0001.tmp", ""); w.Code != http.StatusNoContent {
				t.Fatalf("save %d: DELETE %d", i+1, w.Code)
			}
		}
		e.now = e.now.Add(time.Second)
	}
	vs, err := e.as("ben").Versions("/Team/report.docx")
	if err != nil || len(vs) != 20 {
		t.Fatalf("versions: %d %v", len(vs), err)
	}
	for i, v := range vs {
		if got := e.read("/Team/report.docx", v.ID); got != "save "+strconv.Itoa(i+1) {
			t.Errorf("version %d reads %q", i+1, got)
		}
	}
	for _, tmp := range []string{"~WRD0000.tmp", "~WRD0001.tmp", "~WRL0001.tmp"} {
		if vs, _ := e.d.Versions("/Team/" + tmp); len(vs) != 0 {
			t.Errorf("%s keeps %d versions", tmp, len(vs))
		}
	}
}

// A renamed or moved file takes its history along; a new file at the old name starts its own.
func TestRenameKeepsHistory(t *testing.T) {
	e := newEnv(t)
	for _, body := range []string{"v1", "v2"} {
		e.do("anna", "PUT", "/dav/drive/Team/plan.txt", body)
		e.now = e.now.Add(time.Second)
	}
	if w := e.do("anna", "MOVE", "/dav/drive/Team/plan.txt", "", "Destination", "/dav/drive/Team/plan%202027.txt"); w.Code != http.StatusCreated {
		t.Fatalf("rename: %d", w.Code)
	}
	e.do("anna", "MKCOL", "/dav/drive/Team/Archive", "")
	if w := e.do("anna", "MOVE", "/dav/drive/Team/plan%202027.txt", "", "Destination", "/dav/drive/Team/Archive/plan%202027.txt"); w.Code != http.StatusCreated {
		t.Fatalf("move: %d", w.Code)
	}
	vs, _ := e.d.Versions("/Team/Archive/plan 2027.txt")
	if len(vs) != 2 || e.read("/Team/Archive/plan 2027.txt", vs[0].ID) != "v1" {
		t.Fatalf("history after a rename and a move: %+v", vs)
	}
	for _, old := range []string{"/Team/plan.txt", "/Team/plan 2027.txt"} {
		if vs, _ := e.d.Versions(old); len(vs) != 0 {
			t.Errorf("%s keeps %d versions", old, len(vs))
		}
	}
	e.do("anna", "PUT", "/dav/drive/Team/plan.txt", "new")
	if w := e.do("anna", "DELETE", "/dav/drive/Team/Archive/plan%202027.txt", ""); w.Code != http.StatusNoContent {
		t.Fatalf("DELETE: %d", w.Code)
	}
	if vs, _ := e.d.Versions("/Team/plan.txt"); len(vs) != 1 {
		t.Errorf("a new file at the old name: %d versions, want 1", len(vs))
	}
	if vs, _ := e.d.Versions("/Team/Archive/plan 2027.txt"); len(vs) != 2 {
		t.Errorf("a deleted file's history: %d versions, want 2", len(vs))
	}
}

// A file renamed away (A → B) and deleted: within a minute, while a new file A exists, its history
// joins A's, as Word's save by backup needs; after a minute it stays at B.
func TestRemovedRenamedFile(t *testing.T) {
	for _, c := range []struct {
		name string
		wait time.Duration
		a, b int // versions at A and B after the delete
	}{
		{name: "within", wait: 30 * time.Second, a: 3, b: 0},
		{name: "after", wait: savedAgain + time.Second, a: 1, b: 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			for _, body := range []string{"v1", "v2"} {
				e.do("anna", "PUT", "/dav/drive/Team/a.txt", body)
				e.now = e.now.Add(time.Second)
			}
			e.do("anna", "MOVE", "/dav/drive/Team/a.txt", "", "Destination", "/dav/drive/Team/b.txt")
			e.do("anna", "PUT", "/dav/drive/Team/a.txt", "new")
			e.now = e.now.Add(c.wait)
			if w := e.do("anna", "DELETE", "/dav/drive/Team/b.txt", ""); w.Code != http.StatusNoContent {
				t.Fatalf("DELETE: %d", w.Code)
			}
			va, _ := e.d.Versions("/Team/a.txt")
			vb, _ := e.d.Versions("/Team/b.txt")
			if len(va) != c.a || len(vb) != c.b {
				t.Fatalf("versions at a.txt %d, want %d; at b.txt %d, want %d", len(va), c.a, len(vb), c.b)
			}
			if got := e.read("/Team/a.txt", va[len(va)-1].ID); got != "new" {
				t.Errorf("a.txt's newest version reads %q", got)
			}
		})
	}
}

// A file renamed on (A → B → C) leaves no claim at B: a new B deleted within the minute keeps its
// history, while a new A exists.
func TestRenamedOnLeavesNoClaim(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.txt", "a")
	e.do("anna", "MOVE", "/dav/drive/Team/a.txt", "", "Destination", "/dav/drive/Team/b.txt")
	e.do("anna", "MOVE", "/dav/drive/Team/b.txt", "", "Destination", "/dav/drive/Team/c.txt")
	e.now = e.now.Add(time.Second)
	e.do("anna", "PUT", "/dav/drive/Team/a.txt", "new a")
	e.do("anna", "PUT", "/dav/drive/Team/b.txt", "new b")
	e.do("anna", "DELETE", "/dav/drive/Team/b.txt", "")
	if va, _ := e.d.Versions("/Team/a.txt"); len(va) != 1 {
		t.Errorf("a.txt has %d versions, want 1", len(va))
	}
	if vb, _ := e.d.Versions("/Team/b.txt"); len(vb) != 1 {
		t.Errorf("b.txt has %d versions, want 1", len(vb))
	}
	if vc, _ := e.d.Versions("/Team/c.txt"); len(vc) != 1 {
		t.Errorf("c.txt has %d versions, want 1", len(vc))
	}
}

// Word's save by backup on a file without history (put on the volume by hand): the rename away
// keeps the old content as a version newer than the new file's, and the new content still ends up
// the newest, so a rule of one version keeps it.
func TestSaveByBackupWithoutHistory(t *testing.T) {
	e := newEnv(t)
	if err := e.d.SetRetention(Retention{Days: 365, Max: 1}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.d.files, "Team", "doc.docx"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.do("anna", "PUT", "/dav/drive/Team/~WRD0001.tmp", "new")
	e.now = e.now.Add(time.Second)
	e.do("anna", "MOVE", "/dav/drive/Team/doc.docx", "", "Destination", "/dav/drive/Team/~WRL0001.tmp")
	e.do("anna", "MOVE", "/dav/drive/Team/~WRD0001.tmp", "", "Destination", "/dav/drive/Team/doc.docx")
	e.do("anna", "DELETE", "/dav/drive/Team/~WRL0001.tmp", "")
	vs, _ := e.d.Versions("/Team/doc.docx")
	if len(vs) != 1 || e.read("/Team/doc.docx", vs[0].ID) != "new" {
		t.Fatalf("versions: %+v", vs)
	}
}

// A restore makes a new version with the old content; nothing in between is lost. It needs write
// access, waits for a lock to go and brings back a deleted file.
func TestRestore(t *testing.T) {
	e := newEnv(t)
	for _, body := range []string{"first", "second", "third"} {
		e.do("anna", "PUT", "/dav/drive/Team/offer.docx", body)
		e.now = e.now.Add(time.Second)
	}
	vs, _ := e.d.Versions("/Team/offer.docx")
	if _, err := e.as("dora").Restore("/Team/offer.docx", vs[0].ID); !errors.Is(err, ErrForbidden) {
		t.Errorf("a reader restores: %v", err)
	}
	if _, err := e.as("carl").Restore("/Team/offer.docx", vs[0].ID); !errors.Is(err, ErrForbidden) {
		t.Errorf("someone outside the group restores: %v", err)
	}
	if _, err := e.as("anna").Restore("/Team/offer.docx", "123"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown version: %v", err)
	}
	v, err := e.as("ben").Restore("/Team/offer.docx", vs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if w := e.do("ben", "GET", "/dav/drive/Team/offer.docx", ""); w.Body.String() != "first" {
		t.Errorf("after the restore the file reads %q", w.Body)
	}
	after, _ := e.d.Versions("/Team/offer.docx")
	if len(after) != 4 || after[3].ID != v.ID || v.Size != 5 || e.read("/Team/offer.docx", after[2].ID) != "third" {
		t.Errorf("versions after the restore: %+v, new %+v", after, v)
	}
	// The restored content is a copy: a save after it leaves the first version as it was.
	e.do("anna", "PUT", "/dav/drive/Team/offer.docx", "fourth")
	if got := e.read("/Team/offer.docx", vs[0].ID); got != "first" {
		t.Errorf("the first version reads %q", got)
	}

	w := e.do("anna", "LOCK", "/dav/drive/Team/offer.docx", lockBody, "Timeout", "Second-600")
	if _, err := e.as("ben").Restore("/Team/offer.docx", vs[1].ID); !errors.Is(err, ErrLocked) {
		t.Errorf("a restore onto a locked file: %v", err)
	}
	e.do("anna", "UNLOCK", "/dav/drive/Team/offer.docx", "", "Lock-Token", w.Header().Get("Lock-Token"))

	e.do("anna", "DELETE", "/dav/drive/Team/offer.docx", "")
	if _, err := e.as("anna").Restore("/Team/offer.docx", vs[1].ID); err != nil {
		t.Fatalf("restore a deleted file: %v", err)
	}
	if w := e.do("anna", "GET", "/dav/drive/Team/offer.docx", ""); w.Body.String() != "second" {
		t.Errorf("the deleted file came back as %q", w.Body)
	}
	if res, _ := e.as("anna").Search("offer", 10); len(res) != 1 {
		t.Errorf("search after the restore: %v", res)
	}
}

// Each version names the account that saved it: a PUT, Word's save by rename and a restore. The
// note goes with its version when the file moves and when the rule prunes the version.
func TestVersionsSayWhoSaved(t *testing.T) {
	e := newEnv(t)
	if err := e.d.SetRetention(Retention{Days: 30, Max: 3}); err != nil {
		t.Fatal(err)
	}
	e.do("anna", "PUT", "/dav/drive/Team/offer.docx", "first")
	e.now = e.now.Add(time.Second)
	e.do("ben", "PUT", "/dav/drive/Team/~WRD0000.tmp", "second")
	e.do("ben", "MOVE", "/dav/drive/Team/~WRD0000.tmp", "", "Destination", "/dav/drive/Team/offer.docx", "Overwrite", "T")
	e.now = e.now.Add(time.Second)
	vs, _ := e.d.Versions("/Team/offer.docx")
	if _, err := e.as("anna").Restore("/Team/offer.docx", vs[0].ID); err != nil {
		t.Fatal(err)
	}
	e.do("anna", "MKCOL", "/dav/drive/Team/Archive", "")
	e.do("anna", "MOVE", "/dav/drive/Team/offer.docx", "", "Destination", "/dav/drive/Team/Archive/offer.docx")
	vs, _ = e.as("dora").Versions("/Team/Archive/offer.docx")
	var by []string
	for _, v := range vs {
		by = append(by, v.By)
	}
	want := []string{e.as("anna").Name(), e.as("ben").Name(), e.as("anna").Name()}
	if !slices.Equal(by, want) {
		t.Fatalf("saved by %q, want %q", by, want)
	}
	e.now = e.now.Add(time.Second)
	e.do("ben", "PUT", "/dav/drive/Team/Archive/offer.docx", "fourth")
	dir := filepath.Join(e.d.versions, "Team", "Archive", "offer.docx")
	es, _ := os.ReadDir(dir)
	if len(es) != 6 {
		t.Errorf("after pruning to 3 versions %s holds %d entries, want 3 versions and 3 notes", dir, len(es))
	}
	if vs, _ := e.d.Versions("/Team/Archive/offer.docx"); len(vs) != 3 || vs[2].By != e.as("ben").Name() {
		t.Errorf("versions after a fourth save: %+v", vs)
	}
}

// The retention rule prunes by count on every save and by age every day; the content of a file
// that exists stays.
func TestRetentionPrunes(t *testing.T) {
	e := newEnv(t)
	if r, err := e.d.Retention(); err != nil || r != DefaultRetention || r.Days != 365 || r.Max != 100 {
		t.Fatalf("default rule: %+v %v", r, err)
	}
	for _, bad := range []Retention{{Days: 0, Max: 10}, {Days: 10, Max: 0}, {Days: 4000, Max: 10}} {
		if err := e.d.SetRetention(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("rule %+v: %v", bad, err)
		}
	}
	if err := e.d.SetRetention(Retention{Days: 30, Max: 3}); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		e.do("anna", "PUT", "/dav/drive/Team/a.txt", strconv.Itoa(i))
		e.do("anna", "PUT", "/dav/drive/Team/b.txt", strconv.Itoa(i))
		e.now = e.now.Add(time.Hour)
	}
	vs, _ := e.d.Versions("/Team/a.txt")
	if len(vs) != 3 || e.read("/Team/a.txt", vs[0].ID) != "2" {
		t.Fatalf("at most 3 per file: %+v", vs)
	}
	e.do("anna", "DELETE", "/dav/drive/Team/b.txt", "")
	e.now = e.now.Add(31 * 24 * time.Hour)
	if err := e.d.Prune(); err != nil {
		t.Fatal(err)
	}
	if vs, _ := e.d.Versions("/Team/a.txt"); len(vs) != 1 || e.read("/Team/a.txt", vs[0].ID) != "4" {
		t.Errorf("an existing file after 31 days: %+v", vs)
	}
	if _, err := os.Stat(filepath.Join(e.d.versions, "Team", "b.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a deleted file's history after 31 days: %v", err)
	}
	// The rule survives a restart.
	if err := e.d.Close(); err != nil {
		t.Fatal(err)
	}
	d2, err := Open(Config{Dir: filepath.Dir(e.d.files), Server: e.st.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d2.Close() }()
	if r, _ := d2.Retention(); r != (Retention{Days: 30, Max: 3}) {
		t.Errorf("rule after reopening: %+v", r)
	}
}

const lockBody = `<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype><D:owner>anna</D:owner></D:lockinfo>`

// A folder goes with DELETE only when nothing in it is locked, whoever holds the lock; a folder whose
// name merely starts the same goes as usual.
func TestDeleteFolderRefusedWhileSomethingBelowIsLocked(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "MKCOL", "/dav/drive/Team/Plans", "")
	e.do("anna", "MKCOL", "/dav/drive/Team/Plans/2027", "")
	e.do("anna", "PUT", "/dav/drive/Team/Plans/2027/a.docx", "v1")
	e.do("anna", "MKCOL", "/dav/drive/Team/Plan", "")
	w := e.do("anna", "LOCK", "/dav/drive/Team/Plans/2027/a.docx", lockBody, "Timeout", "Second-600")
	tok := w.Header().Get("Lock-Token")
	if w.Code != http.StatusOK || tok == "" {
		t.Fatalf("LOCK: %d %s", w.Code, w.Body)
	}
	for _, who := range []string{"ben", "anna"} {
		if w := e.do(who, "DELETE", "/dav/drive/Team/Plans", ""); w.Code != http.StatusLocked || !strings.Contains(w.Body.String(), "/Team/Plans/2027/a.docx") {
			t.Errorf("%s DELETE Plans: %d %q, want 423 naming the file", who, w.Code, w.Body)
		}
	}
	if w := e.do("ben", "GET", "/dav/drive/Team/Plans/2027/a.docx", ""); w.Body.String() != "v1" {
		t.Errorf("the file reads %q after the refused delete", w.Body)
	}
	if w := e.do("ben", "DELETE", "/dav/drive/Team/Plan", ""); w.Code != http.StatusNoContent {
		t.Errorf("DELETE Plan beside it: %d", w.Code)
	}
	if w := e.do("anna", "UNLOCK", "/dav/drive/Team/Plans/2027/a.docx", "", "Lock-Token", tok); w.Code != http.StatusNoContent {
		t.Fatalf("UNLOCK: %d", w.Code)
	}
	if w := e.do("ben", "DELETE", "/dav/drive/Team/Plans", ""); w.Code != http.StatusNoContent {
		t.Errorf("ben DELETE Plans once closed: %d", w.Code)
	}
	if w := e.do("ben", "GET", "/dav/drive/Team/Plans/2027/a.docx", ""); w.Code != http.StatusNotFound {
		t.Errorf("the file after the delete: %d", w.Code)
	}
}

func TestLockRefusesOtherUser(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.docx", "v1")
	w := e.do("anna", "LOCK", "/dav/drive/Team/a.docx", lockBody, "Timeout", "Second-600")
	tok := w.Header().Get("Lock-Token")
	if w.Code != http.StatusOK || tok == "" {
		t.Fatalf("LOCK: %d %s", w.Code, w.Body)
	}
	if w := e.do("ben", "DELETE", "/dav/drive/Team/a.docx", ""); w.Code != http.StatusLocked {
		t.Errorf("ben DELETE: %d, want 423", w.Code)
	}
	if w := e.do("ben", "PUT", "/dav/drive/Team/a.docx", "ben", "If", "("+tok+")"); w.Code == http.StatusCreated {
		t.Error("ben wrote with anna's lock token")
	}
	if w := e.do("anna", "PUT", "/dav/drive/Team/a.docx", "v2", "If", "("+tok+")"); w.Code != http.StatusCreated {
		t.Errorf("anna PUT with her token: %d", w.Code)
	}
	if w := e.do("ben", "UNLOCK", "/dav/drive/Team/a.docx", "", "Lock-Token", tok); w.Code != http.StatusForbidden {
		t.Errorf("ben UNLOCK: %d, want 403", w.Code)
	}
}

// A write without the token onto a locked file is kept beside it; the original stays.
func TestConflictCopy(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/deck.pptx", "anna's")
	if w := e.do("anna", "LOCK", "/dav/drive/Team/deck.pptx", lockBody, "Timeout", "Second-600"); w.Code != http.StatusOK {
		t.Fatalf("LOCK: %d", w.Code)
	}
	e.now = time.Date(2026, 12, 9, 21, 4, 30, 0, time.UTC)
	w := e.do("ben", "PUT", "/dav/drive/Team/deck.pptx", "ben's")
	const cp = "/Team/deck (conflict ben@fluyo.test 2026-12-09 21.04 UTC).pptx"
	if w.Code != http.StatusCreated || w.Header().Get("Fluyo-Conflict-Copy") != cp {
		t.Fatalf("ben PUT: %d %q", w.Code, w.Header().Get("Fluyo-Conflict-Copy"))
	}
	if w := e.do("ben", "GET", "/dav/drive"+strings.ReplaceAll(cp, " ", "%20"), ""); w.Body.String() != "ben's" {
		t.Errorf("the copy reads %q", w.Body)
	}
	if w := e.do("ben", "GET", "/dav/drive/Team/deck.pptx", ""); w.Body.String() != "anna's" {
		t.Errorf("the original reads %q", w.Body)
	}
	// A save by rename onto the locked file: the MOVE lands beside it too, under the next free name.
	e.do("ben", "PUT", "/dav/drive/Team/~tmp", "ben again")
	w = e.do("ben", "MOVE", "/dav/drive/Team/~tmp", "", "Destination", "http://x/dav/drive/Team/deck.pptx")
	const cp2 = "/Team/deck (conflict ben@fluyo.test 2026-12-09 21.04 UTC 2).pptx"
	if w.Code != http.StatusCreated || w.Header().Get("Fluyo-Conflict-Copy") != cp2 {
		t.Fatalf("ben MOVE: %d %q", w.Code, w.Header().Get("Fluyo-Conflict-Copy"))
	}
	if w := e.do("ben", "GET", "/dav/drive/Team/deck.pptx", ""); w.Body.String() != "anna's" {
		t.Errorf("the original after the MOVE reads %q", w.Body)
	}
	all, _ := e.log.Entries(func(x audit.Entry) bool { return x.Operation == "dav-conflict-copy" })
	if len(all) != 2 || all[1].Actor != "ben@fluyo.test" || all[1].Targets[0] != "/Team/deck.pptx" || all[1].Targets[1] != cp || all[1].Client != "webdav" {
		t.Errorf("audit: %+v", all)
	}
}

// A locked file with a long name: the copy's stem is shortened so the name fits in 255 bytes.
func TestConflictCopyLongName(t *testing.T) {
	e := newEnv(t)
	long := strings.Repeat("é", 118) + ".docx" // 241 bytes
	p := "/dav/drive/Team/" + url.PathEscape(long)
	if w := e.do("anna", "PUT", p, "anna's"); w.Code != http.StatusCreated {
		t.Fatalf("PUT: %d", w.Code)
	}
	if w := e.do("anna", "LOCK", p, lockBody, "Timeout", "Second-600"); w.Code != http.StatusOK {
		t.Fatalf("LOCK: %d", w.Code)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- e.do("ben", "PUT", p, "ben's") }()
	select {
	case w := <-done:
		cp := w.Header().Get("Fluyo-Conflict-Copy")
		base := path.Base(cp)
		if w.Code != http.StatusCreated || len(base) > 255 || !utf8.ValidString(base) || !strings.HasSuffix(base, " UTC).docx") {
			t.Fatalf("ben PUT: %d %q (%d bytes)", w.Code, cp, len(base))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the write without the token hangs")
	}
}

// When the file system cannot say whether a name is free, the write is refused as any write onto a
// locked file is.
func TestConflictCopyStatError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	e := newEnv(t)
	e.do("anna", "MKCOL", "/dav/drive/Team/sub", "")
	e.do("anna", "PUT", "/dav/drive/Team/sub/a.txt", "anna's")
	if w := e.do("anna", "LOCK", "/dav/drive/Team/sub/a.txt", lockBody, "Timeout", "Second-600"); w.Code != http.StatusOK {
		t.Fatalf("LOCK: %d", w.Code)
	}
	dir := filepath.Join(e.d.files, "Team", "sub")
	if err := os.Chmod(dir, 0o300); err != nil { // write and search, no listing: Stat still works
		t.Fatal(err)
	}
	if _, ok := e.d.conflictName("/Team/sub/a.txt", "ben@fluyo.test"); !ok {
		t.Error("a folder without read permission blocks the name")
	}
	if err := os.Chmod(dir, 0o200); err != nil { // no search: every Stat inside fails
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o750) })
	if cp, ok := e.d.conflictName("/Team/sub/a.txt", "ben@fluyo.test"); ok {
		t.Errorf("a name was given while Stat fails: %q", cp)
	}
}

// Removing a folder removes the versions of files deleted from it: a folder made later under the
// same name, for another group, starts without them.
func TestDeleteFolderTakesItsVersions(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/pay.xlsx", "v1")
	e.do("anna", "PUT", "/dav/drive/Team/pay.xlsx", "v2")
	if w := e.do("anna", "DELETE", "/dav/drive/Team/pay.xlsx", ""); w.Code != http.StatusNoContent {
		t.Fatalf("DELETE: %d", w.Code)
	}
	if err := e.d.DeleteFolder("Team"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.PutFolder(TopFolder{Name: "Team", Groups: []GroupLink{{Group: "readers@fluyo.test", Access: Read}}}); err != nil {
		t.Fatal(err)
	}
	if vs, err := e.as("dora").Versions("/Team/pay.xlsx"); len(vs) != 0 {
		t.Errorf("the new folder's reader sees the old versions: %v %v", vs, err)
	}
}

// A lock lasts at most MaxLock, whatever the client asks; an admin breaks it.
func TestLockCapAndBreak(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.docx", "v1")
	w := e.do("anna", "LOCK", "/dav/drive/Team", lockBody, "Timeout", "Infinite", "Depth", "infinity")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Second-3600") {
		t.Fatalf("LOCK Infinite: %d %s", w.Code, w.Body)
	}
	ls, err := e.d.Locks().List()
	if err != nil || len(ls) != 1 || ls[0].Path != "/Team" || ls[0].Depth != "infinity" || ls[0].User != "anna@fluyo.test" || ls[0].Expires.After(time.Now().Add(MaxLock)) || ls[0].Expires.Before(time.Now().Add(MaxLock-time.Minute)) {
		t.Fatalf("locks: %+v %v", ls, err)
	}
	if w := e.do("ben", "PUT", "/dav/drive/Team/b.txt", "x"); w.Code != http.StatusLocked {
		t.Errorf("ben under anna's folder lock: %d, want 423", w.Code)
	}
	if n, err := e.d.Locks().Break("/Team/"); err != nil || n != 1 {
		t.Fatalf("Break: %d %v", n, err)
	}
	if w := e.do("ben", "PUT", "/dav/drive/Team/b.txt", "x"); w.Code != http.StatusCreated {
		t.Errorf("ben after the break: %d", w.Code)
	}
	// x/net/webdav hands the lock system the wall clock; a lock taken two hours ago is gone.
	if _, err := e.d.Locks().For("anna", true).Create(time.Now().Add(-2*time.Hour), webdav.LockDetails{Root: "/Team/a.docx", Duration: -1, ZeroDepth: true}); err != nil {
		t.Fatal(err)
	}
	if locked, err := e.d.Locks().Locked("/Team/a.docx"); err != nil || locked {
		t.Errorf("a lock past MaxLock: locked %v %v", locked, err)
	}
	if lockDuration("Second-60, Infinite") != time.Minute || lockDuration("Second-0") != MaxLock || lockDuration("") != MaxLock {
		t.Error("lockDuration")
	}
}

// The request's own lock of a DELETE covers its whole tree: it cannot be taken while something below
// is locked, and while it is held no LOCK below can be taken. Checking and locking are one step.
func TestDeleteLockCoversTheTree(t *testing.T) {
	db, err := bolt.Open(t.TempDir()+"/index.db", 0o600, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	l, err := NewLocks(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	held, err := l.ForDelete("ben").Create(now, webdav.LockDetails{Root: "/Team/Plans", Duration: -1, ZeroDepth: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.For("anna", true).Create(now, webdav.LockDetails{Root: "/Team/Plans/2027/a.docx", Duration: time.Hour, ZeroDepth: true}); !errors.Is(err, webdav.ErrLocked) {
		t.Errorf("LOCK below a folder being deleted: %v, want ErrLocked", err)
	}
	if _, err := l.For("anna", true).Create(now, webdav.LockDetails{Root: "/Team/Plan/a.docx", Duration: time.Hour, ZeroDepth: true}); err != nil {
		t.Errorf("LOCK in a folder beside it: %v", err)
	}
	if err := l.For("ben", false).Unlock(now, held); err != nil {
		t.Fatal(err)
	}
	if _, err := l.For("anna", true).Create(now, webdav.LockDetails{Root: "/Team/Plans/2027/a.docx", Duration: time.Hour, ZeroDepth: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ForDelete("ben").Create(now, webdav.LockDetails{Root: "/Team/Plans", Duration: -1, ZeroDepth: true}); !errors.Is(err, webdav.ErrLocked) {
		t.Errorf("DELETE lock over a locked file: %v, want ErrLocked", err)
	}
	if _, err := l.For("ben", false).Create(now, webdav.LockDetails{Root: "/Team/Plans", Duration: -1, ZeroDepth: true}); err != nil {
		t.Errorf("a depth-0 request lock beside the file's lock: %v", err)
	}
}

func TestLocksSurviveReopen(t *testing.T) {
	path := t.TempDir() + "/index.db"
	now := time.Unix(1e9, 0)
	open := func() (*bolt.DB, *Locks) {
		db, err := bolt.Open(path, 0o600, nil)
		if err != nil {
			t.Fatal(err)
		}
		l, err := NewLocks(db)
		if err != nil {
			t.Fatal(err)
		}
		return db, l
	}
	db, l := open()
	tok, err := l.For("anna", true).Create(now, webdav.LockDetails{Root: "/Team/a.docx", Duration: time.Hour, ZeroDepth: true})
	if err != nil {
		t.Fatal(err)
	}
	// A request's own lock stays in memory: the server dies mid-upload and it is gone.
	if _, err := l.For("anna", false).Create(now, webdav.LockDetails{Root: "/Team/kill.bin", Duration: -1, ZeroDepth: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, l = open()
	defer func() { _ = db.Close() }()
	if _, err := l.For("ben", false).Create(now, webdav.LockDetails{Root: "/Team/kill.bin", Duration: -1, ZeroDepth: true}); err != nil {
		t.Errorf("a request's lock after reopen: %v", err)
	}
	if _, err := l.For("ben", true).Create(now, webdav.LockDetails{Root: "/Team/a.docx", ZeroDepth: true}); !errors.Is(err, webdav.ErrLocked) {
		t.Errorf("ben after reopen: %v, want ErrLocked", err)
	}
	if _, err := l.For("ben", true).Create(now, webdav.LockDetails{Root: "/Team", Duration: -1}); !errors.Is(err, webdav.ErrLocked) {
		t.Errorf("ben's infinite lock above it: %v, want ErrLocked", err)
	}
	if _, err := l.For("ben", false).Confirm(now, "/Team/a.docx", "", webdav.Condition{Token: tok}); !errors.Is(err, webdav.ErrConfirmationFailed) {
		t.Errorf("ben confirming anna's token: %v", err)
	}
	release, err := l.For("anna", false).Confirm(now, "/Team/a.docx", "", webdav.Condition{Token: tok})
	if err != nil {
		t.Fatalf("anna after reopen: %v", err)
	}
	release()
	if _, err := l.For("ben", true).Create(now.Add(2*time.Hour), webdav.LockDetails{Root: "/Team/a.docx", ZeroDepth: true}); err != nil {
		t.Errorf("after expiry: %v", err)
	}
}

func TestAuditEveryWrite(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.txt", "x")
	e.do("anna", "GET", "/dav/drive/Team/a.txt", "")
	e.do("anna", "MOVE", "/dav/drive/Team/a.txt", "", "Destination", "/dav/drive/Team/b.txt")
	e.do("carl", "DELETE", "/dav/drive/Team/b.txt", "")
	all, err := e.log.Entries(func(audit.Entry) bool { return true })
	if err != nil || len(all) != 2 {
		t.Fatalf("entries: %+v %v", all, err)
	}
	if m := all[0]; m.Operation != "dav-move" || m.Status != http.StatusCreated || len(m.Targets) != 2 || m.Targets[1] != "/Team/b.txt" || m.RequestID == "" {
		t.Errorf("move entry: %+v", m)
	}
	if p := all[1]; p.Operation != "dav-put" || p.Actor != "anna@fluyo.test" || p.Client != "webdav" || p.Targets[0] != "/Team/a.txt" {
		t.Errorf("put entry: %+v", p)
	}
}

func TestListStatus(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.txt", "hello")
	p := e.as("anna")
	for _, c := range []struct {
		path string
		want error
	}{
		{"/Team", nil},
		{"/", nil},
		{"/Team/a.txt", ErrNotFound},
		{"/Team/missing", ErrNotFound},
		{"/Team/a\x00b", ErrInvalid},
		{"/Board", ErrForbidden},
	} {
		if _, err := p.List(c.path); !errors.Is(err, c.want) {
			t.Errorf("list %q: %v, want %v", c.path, err, c.want)
		}
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }
