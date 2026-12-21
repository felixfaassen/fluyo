package drive

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
	"golang.org/x/net/webdav"
)

// stalwart fakes /jmap/session: the bearer token is the user name, groups[user] its groups.
type stalwart struct {
	mu     sync.Mutex
	groups map[string][]string
}

func (s *stalwart) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	gs, known := s.groups[user]
	s.mu.Unlock()
	if !ok || !known {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	acc := map[string]any{"p": map[string]any{"name": user + "@fluyo.test", "isPersonal": true}}
	for _, g := range gs {
		acc[g] = map[string]any{"name": g + "@fluyo.test", "isPersonal": false}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"username": user + "@fluyo.test", "accounts": acc})
}

type env struct {
	t   *testing.T
	d   *Drive
	st  *stalwart
	now time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, st: &stalwart{groups: map[string][]string{"anna": {"team"}, "ben": {"team"}, "carl": {}}}, now: time.Unix(1e9, 0)}
	srv := httptest.NewServer(e.st)
	t.Cleanup(srv.Close)
	d, err := Open(Config{Dir: t.TempDir(), Folders: map[string]string{"Team": "team", "Board": "board"}, Server: srv.URL, Now: func() time.Time { return e.now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	e.d = d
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

func TestGroupCheck(t *testing.T) {
	e := newEnv(t)
	if w := e.do("anna", "PUT", "/dav/drive/Team/a.txt", "hello"); w.Code != http.StatusCreated {
		t.Fatalf("anna PUT: %d %s", w.Code, w.Body)
	}
	if w := e.do("carl", "GET", "/dav/drive/Team/a.txt", ""); w.Code != http.StatusForbidden {
		t.Errorf("carl outside the group: %d, want 403", w.Code)
	}
	if w := e.do("anna", "GET", "/dav/drive/Board/", ""); w.Code != http.StatusForbidden {
		t.Errorf("anna on Board: %d, want 403", w.Code)
	}
	if w := e.do("anna", "PUT", "/dav/drive/x.txt", "no"); w.Code != http.StatusForbidden {
		t.Errorf("PUT in the root: %d, want 403", w.Code)
	}
	if w := e.do("anna", "DELETE", "/dav/drive/Team", ""); w.Code != http.StatusForbidden {
		t.Errorf("DELETE of a top-level folder: %d, want 403", w.Code)
	}
	if w := e.do("anna", "MOVE", "/dav/drive/Team/a.txt", "", "Destination", "http://x/dav/drive/Board/a.txt"); w.Code != http.StatusForbidden {
		t.Errorf("MOVE into Board: %d, want 403", w.Code)
	}
	w := e.do("anna", "PROPFIND", "/dav/drive/", "", "Depth", "1")
	if w.Code != http.StatusMultiStatus || !strings.Contains(w.Body.String(), "/dav/drive/Team/") || strings.Contains(w.Body.String(), "Board") {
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
	if w := e.do("anna", "GET", "/api/v1/drive/list?path=/Team", ""); w.Code != http.StatusForbidden {
		t.Errorf("API after removal: %d, want 403", w.Code)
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
	vs, err := e.d.Versions("/Team/deck.pptx")
	if err != nil || len(vs) != 2 {
		t.Fatalf("versions: %v %v", vs, err)
	}
	w := e.do("anna", "GET", "/api/v1/drive/version?path=/Team/deck.pptx&id="+vs[0].ID, "")
	if w.Body.String() != "first" {
		t.Errorf("first version reads %q, want %q", w.Body, "first")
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
	if w := e.do("anna", "GET", "/api/v1/drive/search?q=DECK", ""); !strings.Contains(w.Body.String(), `"/Team/deck.pptx"`) || strings.Contains(w.Body.String(), "~old") {
		t.Errorf("search: %s", w.Body)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

func TestLockRefusesOtherUser(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.docx", "v1")
	w := e.do("anna", "LOCK", "/dav/drive/Team/a.docx",
		`<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype><D:owner>anna</D:owner></D:lockinfo>`,
		"Timeout", "Second-600")
	tok := w.Header().Get("Lock-Token")
	if w.Code != http.StatusOK || tok == "" {
		t.Fatalf("LOCK: %d %s", w.Code, w.Body)
	}
	if w := e.do("ben", "PUT", "/dav/drive/Team/a.docx", "ben"); w.Code != http.StatusLocked {
		t.Errorf("ben PUT: %d, want 423", w.Code)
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
	tok, err := l.For("anna").Create(now, webdav.LockDetails{Root: "/Team/a.docx", Duration: time.Hour, ZeroDepth: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, l = open()
	defer func() { _ = db.Close() }()
	if _, err := l.For("ben").Create(now, webdav.LockDetails{Root: "/Team/a.docx", ZeroDepth: true}); !errors.Is(err, webdav.ErrLocked) {
		t.Errorf("ben after reopen: %v, want ErrLocked", err)
	}
	if _, err := l.For("ben").Create(now, webdav.LockDetails{Root: "/Team", Duration: -1}); !errors.Is(err, webdav.ErrLocked) {
		t.Errorf("ben's infinite lock above it: %v, want ErrLocked", err)
	}
	if _, err := l.For("ben").Confirm(now, "/Team/a.docx", "", webdav.Condition{Token: tok}); !errors.Is(err, webdav.ErrConfirmationFailed) {
		t.Errorf("ben confirming anna's token: %v", err)
	}
	release, err := l.For("anna").Confirm(now, "/Team/a.docx", "", webdav.Condition{Token: tok})
	if err != nil {
		t.Fatalf("anna after reopen: %v", err)
	}
	release()
	// An expired lock is gone.
	if _, err := l.For("ben").Create(now.Add(2*time.Hour), webdav.LockDetails{Root: "/Team/a.docx", ZeroDepth: true}); err != nil {
		t.Errorf("after expiry: %v", err)
	}
}

// A server killed during a PUT leaves the request's temporary lock in the index; reopening the drive
// drops it, so the file takes writes again. A lock a client took stays.
func TestCrashLeftoverLockDroppedOnReopen(t *testing.T) {
	dir := t.TempDir()
	st := &stalwart{groups: map[string][]string{"anna": {"team"}, "ben": {"team"}}}
	srv := httptest.NewServer(st)
	t.Cleanup(srv.Close)
	open := func() *env {
		d, err := Open(Config{Dir: dir, Folders: map[string]string{"Team": "team"}, Server: srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		return &env{t: t, d: d, st: st}
	}
	e := open()
	if w := e.do("anna", "PUT", "/dav/drive/Team/kill.bin", "v1"); w.Code != http.StatusCreated {
		t.Fatalf("PUT: %d", w.Code)
	}
	w := e.do("anna", "LOCK", "/dav/drive/Team/kept.docx",
		`<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype><D:owner>anna</D:owner></D:lockinfo>`,
		"Timeout", "Infinite", "Depth", "0")
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("LOCK: %d %s", w.Code, w.Body)
	}
	// The lock x/net/webdav takes for a PUT without an If header, never released: the server died mid-upload.
	if _, err := e.d.locks.For("anna").Create(time.Now(), webdav.LockDetails{Root: "/Team/kill.bin", Duration: -1, ZeroDepth: true}); err != nil {
		t.Fatal(err)
	}
	if w := e.do("ben", "PUT", "/dav/drive/Team/kill.bin", "v2"); w.Code != http.StatusLocked {
		t.Fatalf("PUT while the upload's lock is held: %d, want 423", w.Code)
	}
	if err := e.d.Close(); err != nil {
		t.Fatal(err)
	}
	e = open()
	defer func() { _ = e.d.Close() }()
	if w := e.do("ben", "PUT", "/dav/drive/Team/kill.bin", "v2"); w.Code != http.StatusCreated {
		t.Errorf("PUT after reopen: %d, want 201", w.Code)
	}
	if w := e.do("ben", "PUT", "/dav/drive/Team/kept.docx", "ben"); w.Code != http.StatusLocked {
		t.Errorf("PUT on a client's lock after reopen: %d, want 423", w.Code)
	}
}

func TestListStatus(t *testing.T) {
	e := newEnv(t)
	e.do("anna", "PUT", "/dav/drive/Team/a.txt", "hello")
	for _, c := range []struct {
		path string
		want int
	}{
		{"/Team", http.StatusOK},
		{"/Team/a.txt", http.StatusNotFound},
		{"/Team/missing", http.StatusNotFound},
		{"/Team/a%00b", http.StatusBadRequest},
	} {
		if w := e.do("anna", "GET", "/api/v1/drive/list?path="+c.path, ""); w.Code != c.want {
			t.Errorf("list %s: %d, want %d", c.path, w.Code, c.want)
		}
	}
}
