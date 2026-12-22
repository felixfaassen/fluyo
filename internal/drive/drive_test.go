package drive

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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
	acc := map[string]any{"p": map[string]any{"name": user + "@fluyo.test", "isPersonal": true, "accountCapabilities": all}}
	for _, g := range gs {
		acc[g] = map[string]any{"name": g + "@fluyo.test", "isPersonal": false, "accountCapabilities": all}
	}
	for _, g := range s.shared[user] {
		acc["s"+g] = map[string]any{"name": g + "@fluyo.test", "isPersonal": false, "accountCapabilities": shared}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"username": user + "@fluyo.test", "accounts": acc,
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
		groups:    map[string][]string{"anna": {"team"}, "ben": {"team"}, "carl": {}, "dora": {"readers"}, "erik": {}},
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
	if w := e.do("anna", "PUT", "/dav/drive/People/anna/notes.txt", "mine"); w.Code != http.StatusCreated {
		t.Fatalf("anna in her own folder: %d", w.Code)
	}
	if w := e.do("ben", "GET", "/dav/drive/People/anna/notes.txt", ""); w.Code != http.StatusForbidden {
		t.Errorf("ben in anna's folder: %d, want 403", w.Code)
	}
	if es, _ := e.as("ben").List("/People"); names(es) != "ben" {
		t.Errorf("People for ben: %q, want only ben", names(es))
	}
	if w := e.do("anna", "DELETE", "/dav/drive/People/anna", ""); w.Code != http.StatusForbidden {
		t.Errorf("anna removes her own folder: %d, want 403", w.Code)
	}
	if w := e.do("anna", "PUT", "/dav/drive/People/x.txt", "x"); w.Code != http.StatusForbidden {
		t.Errorf("a file in People: %d, want 403", w.Code)
	}
	if err := e.d.HandOver("anna", "carl@fluyo.test"); err != nil {
		t.Fatal(err)
	}
	if w := e.do("carl", "GET", "/dav/drive/People/anna/notes.txt", ""); w.Code != http.StatusOK || w.Body.String() != "mine" {
		t.Errorf("carl after the hand-over: %d %s", w.Code, w.Body)
	}
	if w := e.do("anna", "GET", "/dav/drive/People/anna/notes.txt", ""); w.Code != http.StatusForbidden {
		t.Errorf("anna after the hand-over: %d, want 403", w.Code)
	}
	if es, _ := e.as("carl").List("/People"); names(es) != "anna,carl" {
		t.Errorf("People for carl: %q", names(es))
	}
	if err := e.d.HandOver("nobody", "carl"); !errors.Is(err, ErrNotFound) {
		t.Errorf("hand-over of a folder that is not there: %v", err)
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

const lockBody = `<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype><D:owner>anna</D:owner></D:lockinfo>`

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
	const cp = "/Team/deck (conflict ben 2026-12-09 21.04).pptx"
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
	const cp2 = "/Team/deck (conflict ben 2026-12-09 21.04 2).pptx"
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

// A lock lasts at most MaxLock, whatever the client asks; an admin breaks it.
func TestLockCapAndBreak(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.docx", "v1")
	w := e.do("anna", "LOCK", "/dav/drive/Team", lockBody, "Timeout", "Infinite", "Depth", "infinity")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Second-3600") {
		t.Fatalf("LOCK Infinite: %d %s", w.Code, w.Body)
	}
	ls, err := e.d.Locks().List()
	if err != nil || len(ls) != 1 || ls[0].Path != "/Team" || ls[0].Depth != "infinity" || ls[0].User != "anna" || ls[0].Expires.After(time.Now().Add(MaxLock)) || ls[0].Expires.Before(time.Now().Add(MaxLock-time.Minute)) {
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
