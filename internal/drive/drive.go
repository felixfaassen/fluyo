// Package drive is Fluyo's drive: one folder tree for the organisation, kept as plain files on a
// volume and served over WebDAV at /dav/drive/. The admin creates the top-level folders and links
// Stalwart groups to them; access inherits downward. Each person has a folder of their own under
// People/. Locks survive a restart, a write without the lock token onto a locked file is kept as a
// conflict copy beside it, every save keeps a version (pruned by the admin's retention rule), and
// every write is in the audit log.
// `fluyo serve --drive-dir` switches it on; internal/server serves its JSON operations.
package drive

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
	"golang.org/x/net/webdav"

	"github.com/felixfaassen/fluyo/internal/audit"
)

const (
	davPrefix = "/dav/drive"
	// sessionTTL bounds how long a person removed from a group keeps access.
	sessionTTL = 30 * time.Second
	// People is the top-level folder that holds each person's own folder.
	People = "People"
	// MaxLock is the longest a WebDAV lock lasts; clients ask for longer (Infinite) and refresh anyway.
	MaxLock = time.Hour
)

// Config is what the drive runs on.
type Config struct {
	// Dir holds files/, versions/, tmp/ and index.db.
	Dir string
	// Server is Stalwart's URL; HTTP reaches it. A request's Authorization header (a bearer token from
	// `fluyo login`, or Basic with an app password) is checked against its JMAP session.
	Server string
	HTTP   *http.Client
	Now    func() time.Time
	// Log receives an entry for every write over WebDAV; nil writes none.
	Log *audit.Log
	// MaxSave is the largest file, in bytes, the editor in the browser may save (WOPI PutFile);
	// 0 is DefaultMaxSave.
	MaxSave int64
}

// Drive serves the drive over WebDAV at /dav/drive/; its methods serve the JSON operations.
type Drive struct {
	files, versions, tmp string
	server               string
	http                 *http.Client
	now                  func() time.Time
	log                  *audit.Log
	db                   *bolt.DB
	index                index
	locks                *Locks

	mu       sync.Mutex
	sessions map[[32]byte]Session
	handMu   sync.Mutex // one hand-over at a time, so two never pick the same name

	maxSave int64

	grantMu sync.Mutex
	grants  map[[32]byte]grant // the editor's access tokens, by their SHA-256; lost on a restart

	verMu     sync.Mutex // one change to versions/ at a time
	movedFrom map[string]moved
	stop      chan struct{}
	wg        sync.WaitGroup
	closeOnce sync.Once
}

// Open opens the drive in c.Dir, creates People/ and rebuilds the name index.
func Open(c Config) (*Drive, error) {
	d := &Drive{
		files: filepath.Join(c.Dir, "files"), versions: filepath.Join(c.Dir, "versions"), tmp: filepath.Join(c.Dir, "tmp"),
		server: strings.TrimRight(c.Server, "/"), http: c.HTTP, now: c.Now, log: c.Log,
		sessions: map[[32]byte]Session{}, movedFrom: map[string]moved{}, grants: map[[32]byte]grant{},
		stop: make(chan struct{}),
	}
	if d.http == nil {
		d.http = http.DefaultClient
	}
	if d.now == nil {
		d.now = time.Now
	}
	if d.maxSave = c.MaxSave; d.maxSave <= 0 {
		d.maxSave = DefaultMaxSave
	}
	for _, dir := range []string{d.files, d.versions, d.tmp, filepath.Join(d.files, People)} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, err
		}
	}
	// Leftovers of uploads cut off by a crash.
	if es, err := os.ReadDir(d.tmp); err == nil {
		for _, e := range es {
			_ = os.Remove(filepath.Join(d.tmp, e.Name()))
		}
	}
	db, err := bolt.Open(filepath.Join(c.Dir, "index.db"), 0o600, &bolt.Options{Timeout: 5 * time.Second})
	if err != nil {
		return nil, err
	}
	d.db, d.index = db, index{db}
	err = db.Update(func(tx *bolt.Tx) error {
		for _, b := range [][]byte{foldersBucket, ownersBucket, linksBucket, settingsBucket, idsBucket, pathsBucket} {
			if _, err := tx.CreateBucketIfNotExists(b); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		d.locks, err = NewLocks(db)
	}
	if err == nil {
		err = d.index.rebuild(d.files)
	}
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := d.Prune(); err != nil {
		slog.Error("drive: pruning versions", "err", err) // the drive works without; the next sweep tries again
	}
	d.wg.Add(1)
	go d.sweeper()
	return d, nil
}

// Close stops pruning and closes the index database.
func (d *Drive) Close() error {
	err := errors.New("drive: closed already")
	d.closeOnce.Do(func() {
		close(d.stop)
		d.wg.Wait()
		err = d.db.Close()
	})
	return err
}

// ServeHTTP serves WebDAV at /dav/drive/.
func (d *Drive) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rid := newRequestID()
	w.Header().Set("Fluyo-Request-Id", rid)
	s, err := d.Session(r.Context(), r.Header.Get("Authorization"))
	if errors.Is(err, ErrUnauthorized) {
		w.Header().Set("WWW-Authenticate", `Basic realm="Fluyo drive", charset="UTF-8"`)
		http.Error(w, "sign in with your account name and an app password, or a bearer token from fluyo login", http.StatusUnauthorized)
		return
	}
	if err != nil {
		slog.Error("drive: session", "err", err, "request_id", rid)
		http.Error(w, "the mail server did not answer", http.StatusBadGateway)
		return
	}
	v, err := d.view(s)
	if err != nil {
		slog.Error("drive: access", "err", err, "request_id", rid)
		http.Error(w, "drive error", http.StatusInternalServerError)
		return
	}
	write := writes[r.Method]
	if write && d.log != nil && d.log.Err() != nil {
		http.Error(w, "audit log unavailable", http.StatusServiceUnavailable)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, davPrefix)
	if !v.may(r.Method, name) {
		http.Error(w, "no access to this folder", http.StatusForbidden)
		return
	}
	dst := ""
	if h := r.Header.Get("Destination"); h != "" {
		u, err := url.Parse(h)
		if err != nil || !strings.HasPrefix(u.Path, davPrefix+"/") || !v.may(http.MethodPut, strings.TrimPrefix(u.Path, davPrefix)) {
			http.Error(w, "no access to the destination", http.StatusForbidden)
			return
		}
		dst = clean(strings.TrimPrefix(u.Path, davPrefix))
	}
	if r.Method == http.MethodDelete {
		// The lock system refuses the same (ForDelete); this check names the locked file in the answer.
		if held, err := d.lockBelow(name); err != nil {
			slog.Error("drive: reading the locks", "err", err, "request_id", rid)
			http.Error(w, "drive error", http.StatusInternalServerError)
			return
		} else if held != "" {
			http.Error(w, held+" is open in a program; delete the folder once it is closed", http.StatusLocked)
			return
		}
	}
	if r.Method == "LOCK" {
		capTimeout(r)
	}
	op, targets := "dav-"+strings.ToLower(r.Method), []string{clean(name)}
	if o, ok := r.Context().Value(operationKey{}).(string); ok {
		op = o
	}
	if dst != "" {
		targets = append(targets, dst)
	}
	if orig, cp, ok := d.conflictCopy(r, s, name, dst); ok {
		op, targets = "dav-conflict-copy", []string{orig, cp}
		w.Header().Set("Fluyo-Conflict-Copy", cp)
	}
	ctx := r.Context()
	if r.Method == http.MethodPut {
		b := &bodyState{}
		r.Body = errBody{r.Body, b}
		ctx = contextWith(ctx, b)
	}
	ls := lockSystem(d.locks, s.Name, r.Method)
	if r.Context().Value(wopiKey{}) != nil {
		ls = d.locks.forWOPI(s.Name)
	}
	h := &webdav.Handler{
		Prefix:     davPrefix,
		FileSystem: userFS{d, v},
		LockSystem: ls,
		Logger: func(r *http.Request, err error) {
			if err != nil {
				slog.Info("drive", "method", r.Method, "path", r.URL.Path, "user", s.User, "err", err, "request_id", rid)
			}
		},
	}
	sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
	h.ServeHTTP(sw, r.WithContext(ctx))
	if write {
		d.audit(audit.Entry{Actor: s.User, Client: clientOf(r.Context()), Operation: op, Targets: targets, Status: sw.status, RequestID: rid})
	}
}

// writes are the WebDAV methods that change the drive; each gets an audit entry.
var writes = map[string]bool{
	http.MethodPut: true, http.MethodDelete: true, "MKCOL": true, "MOVE": true, "COPY": true,
	"PROPPATCH": true, "LOCK": true, "UNLOCK": true,
}

// audit appends e to the log, if there is one. An entry that cannot be written is printed whole to
// the error log; the log then refuses every later write, as the API does.
func (d *Drive) audit(e audit.Entry) {
	if d.log == nil {
		return
	}
	e.Time = d.now().UTC()
	if err := d.log.Append(e); err != nil {
		slog.Error("AUDIT ENTRY NOT WRITTEN; the drive refuses every write until it restarts", "err", err, "entry", e)
	}
}

// lockSystem is the lock system for one request: a LOCK stores its lock, a DELETE locks the whole tree
// it removes, and every other request locks its target alone.
func lockSystem(l *Locks, user, method string) webdav.LockSystem {
	if method == http.MethodDelete {
		return l.ForDelete(user)
	}
	return l.For(user, method == "LOCK")
}

// lockBelow returns the path of a locked file or folder inside the folder name, or "" when name is
// a file or nothing in it is locked.
func (d *Drive) lockBelow(name string) (string, error) {
	fi, err := os.Stat(filepath.Join(d.files, filepath.FromSlash(clean(name)))) //nolint:gosec // G703: the name is clean, so it stays under files/
	if err != nil || !fi.IsDir() {
		return "", nil
	}
	return d.locks.below(name)
}

// capTimeout rewrites a LOCK's Timeout header to at most MaxLock, so the answer tells the client
// the time it really got.
func capTimeout(r *http.Request) {
	r.Header.Set("Timeout", "Second-"+strconv.FormatInt(int64(lockDuration(r.Header.Get("Timeout"))/time.Second), 10))
}

// lockDuration is the duration a Timeout header asks for, capped to MaxLock; Infinite, a missing
// or unreadable header and anything longer get MaxLock.
func lockDuration(h string) time.Duration {
	for _, t := range strings.Split(h, ",") {
		t = strings.TrimSpace(t)
		if s, ok := strings.CutPrefix(t, "Second-"); ok {
			if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 && n < int64(MaxLock/time.Second) {
				return time.Duration(n) * time.Second
			}
		}
	}
	return MaxLock
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (s *statusWriter) WriteHeader(code int) {
	if !s.wrote {
		s.status, s.wrote = code, true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	s.wrote = true
	return s.ResponseWriter.Write(b)
}

func newRequestID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// errBody records a broken upload, so the file being written is dropped instead of put in place.
type errBody struct {
	io.ReadCloser
	b *bodyState
}

func (e errBody) Read(p []byte) (int, error) {
	n, err := e.ReadCloser.Read(p)
	if err != nil && err != io.EOF {
		e.b.err = err
	}
	return n, err
}
