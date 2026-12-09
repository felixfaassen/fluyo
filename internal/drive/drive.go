// Package drive is the prototype of Fluyo's drive (spike, issue #99): plain files on a volume,
// served over WebDAV at /dav/drive/ with a lock table that survives restarts, top-level folders
// opened by Stalwart groups, a name index and a version per save. A small JSON API at
// /api/v1/drive/ lists, searches and reads versions. `fluyo serve --drive-dir` switches it on.
package drive

import (
	"crypto/sha256"
	"encoding/json"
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
)

const (
	davPrefix = "/dav/drive"
	apiPrefix = "/api/v1/drive/"
	// sessionTTL bounds how long a removed group member keeps access.
	sessionTTL = 30 * time.Second
)

// Config is what the drive runs on.
type Config struct {
	// Dir holds files/, versions/, tmp/ and index.db.
	Dir string
	// Folders links each top-level folder to the Stalwart group (its login name) whose members may open it.
	Folders map[string]string
	// Server is Stalwart's URL; HTTP reaches it. A request's Authorization header (a bearer token from
	// `fluyo login`, or Basic with a password or app password) is checked against its JMAP session.
	Server string
	HTTP   *http.Client
	Now    func() time.Time
}

// Drive serves the drive; it is an http.Handler for /dav/drive/ and /api/v1/drive/.
type Drive struct {
	files, versions, tmp string
	folders              map[string]string
	server               string
	http                 *http.Client
	now                  func() time.Time
	db                   *bolt.DB
	index                index
	locks                *Locks

	mu       sync.Mutex
	sessions map[[32]byte]session
}

type session struct {
	User   string
	Groups map[string]bool
	At     time.Time
}

// Open opens the drive in c.Dir, creates the configured top-level folders and rebuilds the name index.
func Open(c Config) (*Drive, error) {
	d := &Drive{
		files: filepath.Join(c.Dir, "files"), versions: filepath.Join(c.Dir, "versions"), tmp: filepath.Join(c.Dir, "tmp"),
		folders: c.Folders, server: strings.TrimRight(c.Server, "/"), http: c.HTTP, now: c.Now,
		sessions: map[[32]byte]session{},
	}
	if d.http == nil {
		d.http = http.DefaultClient
	}
	if d.now == nil {
		d.now = time.Now
	}
	for _, dir := range []string{d.files, d.versions, d.tmp} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, err
		}
	}
	for name := range c.Folders {
		if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			return nil, errors.New("drive: a top-level folder name is one path segment: " + name)
		}
		if err := os.MkdirAll(filepath.Join(d.files, name), 0o750); err != nil {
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
	if d.locks, err = NewLocks(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := d.index.rebuild(d.files); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return d, nil
}

// Close closes the index database.
func (d *Drive) Close() error { return d.db.Close() }

var errUnauthorized = errors.New("drive: not signed in")

// session resolves the request's credentials with Stalwart: the user and the groups, which are the
// shared accounts in the user's JMAP session. Answers are cached for sessionTTL.
func (d *Drive) session(r *http.Request) (session, error) {
	auth := r.Header.Get("Authorization")
	if auth == "" {
		return session{}, errUnauthorized
	}
	key := sha256.Sum256([]byte(auth))
	now := d.now()
	d.mu.Lock()
	s, ok := d.sessions[key]
	d.mu.Unlock()
	if ok && now.Sub(s.At) < sessionTTL {
		return s, nil
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, d.server+"/jmap/session", nil)
	if err != nil {
		return session{}, err
	}
	req.Header.Set("Authorization", auth)
	resp, err := d.http.Do(req)
	if err != nil {
		return session{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return session{}, errUnauthorized
	}
	var js struct {
		Username string `json:"username"`
		Accounts map[string]struct {
			Name       string `json:"name"`
			IsPersonal bool   `json:"isPersonal"`
		} `json:"accounts"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&js) != nil || js.Username == "" {
		return session{}, errors.New("drive: Stalwart session HTTP " + strconv.Itoa(resp.StatusCode))
	}
	local := func(s string) string { l, _, _ := strings.Cut(s, "@"); return l }
	s = session{User: local(js.Username), Groups: map[string]bool{}, At: now}
	for _, a := range js.Accounts {
		if !a.IsPersonal {
			s.Groups[local(a.Name)] = true
		}
	}
	d.mu.Lock()
	for k, v := range d.sessions {
		if now.Sub(v.At) >= sessionTTL {
			delete(d.sessions, k)
		}
	}
	d.sessions[key] = s
	d.mu.Unlock()
	return s, nil
}

// allowed is the set of top-level folders s may open.
func (d *Drive) allowed(s session) map[string]bool {
	out := map[string]bool{}
	for f, g := range d.folders {
		if s.Groups[g] {
			out[f] = true
		}
	}
	return out
}

func (d *Drive) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s, err := d.session(r)
	if errors.Is(err, errUnauthorized) {
		w.Header().Set("WWW-Authenticate", `Basic realm="Fluyo drive", charset="UTF-8"`)
		http.Error(w, "sign in with your account name and an app password, or a bearer token from fluyo login", http.StatusUnauthorized)
		return
	}
	if err != nil {
		slog.Error("drive: session", "err", err)
		http.Error(w, "the mail server did not answer", http.StatusBadGateway)
		return
	}
	allowed := d.allowed(s)
	if strings.HasPrefix(r.URL.Path, apiPrefix) {
		d.api(w, r, allowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, davPrefix)
	if !d.may(r.Method, name, allowed) {
		http.Error(w, "no access to this folder", http.StatusForbidden)
		return
	}
	if dst := r.Header.Get("Destination"); dst != "" {
		u, err := url.Parse(dst)
		if err != nil || !strings.HasPrefix(u.Path, davPrefix+"/") || !d.may(r.Method, strings.TrimPrefix(u.Path, davPrefix), allowed) {
			http.Error(w, "no access to the destination", http.StatusForbidden)
			return
		}
	}
	ctx := r.Context()
	if r.Method == http.MethodPut {
		b := &bodyState{}
		r.Body = errBody{r.Body, b}
		ctx = contextWith(ctx, b)
	}
	h := &webdav.Handler{
		Prefix:     davPrefix,
		FileSystem: userFS{d, allowed},
		LockSystem: d.locks.For(s.User),
		Logger: func(r *http.Request, err error) {
			if err != nil {
				slog.Info("drive", "method", r.Method, "path", r.URL.Path, "user", s.User, "err", err)
			}
		},
	}
	h.ServeHTTP(w, r.WithContext(ctx))
}

// may reports whether method may run on name: the root can only be read, a top-level folder only
// in a folder the user may open, and top-level folders are made and removed by the admin.
func (d *Drive) may(method, name string, allowed map[string]bool) bool {
	t := top(name)
	read := method == http.MethodOptions || method == "PROPFIND" || method == http.MethodGet || method == http.MethodHead
	if t == "" {
		return read
	}
	if !allowed[t] {
		return false
	}
	if clean(name) == "/"+t {
		return read || method == "LOCK" || method == "UNLOCK" || method == "PROPPATCH"
	}
	return true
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
