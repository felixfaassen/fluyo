package drive

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
)

// The WOPI host: the editor in the browser (Collabora Online) reads, locks and saves a file of the
// drive at /wopi/files/<file id>, with an access token Fluyo gave one signed-in person for that one
// file (Person.Edit). Every call resolves the person's credential anew and asks Stalwart for their
// groups without the drive's session cache, so a person removed from a group loses the file on
// the next call. A save goes through the WebDAV handler as a PUT does: its version, its audit entry
// (client documents, operation wopi-put-file) and the lock rules are the same. The editor's lock is
// a record in the drive's one lock table, beside Word's: while Word holds the file the editor opens
// it to read, and while the editor holds it a WebDAV LOCK or write answers 423.

// EditorTTL is how long an access token for the editor lasts: a working day. The person's access is
// checked on every call, so the token only bounds how long a leaked one could be used.
const EditorTTL = 10 * time.Hour

// maxLockID bounds the lock id the editor sends; WOPI's own limit is 1024 characters.
const maxLockID = 1024

// Credential returns the Authorization header of the person who opened a file in the editor, as it
// stands now (the web session refreshes its token); ok is false once that sign-in has ended.
type Credential func(ctx context.Context) (authorization string, ok bool)

// grant is one access token for the editor.
type grant struct {
	file    string // the file's id
	user    string // Session.Name of the person
	cred    Credential
	expires time.Time
}

// Editing is what opening a file in the editor gives the person.
type Editing struct {
	// FileID names the file at /wopi/files/<id>; it stays the same through a rename or a move.
	FileID string
	// Token is the access token for that one file, for this person.
	Token   string
	Expires time.Time
	// ReadOnly is true when the person may only read the file, or a desktop program holds its lock.
	ReadOnly bool
	// LockedBy is the account whose desktop program (Word) holds the lock; empty without one.
	LockedBy string
}

// Edit gives the person an access token for the editor on the file at name. cred is how each WOPI
// call gets the person's credential.
func (p *Person) Edit(name string, cred Credential) (Editing, error) {
	if err := checkPath(name); err != nil {
		return Editing{}, err
	}
	name = clean(name)
	if root(name) == "" || name == root(name) || !p.v.readable(name) {
		return Editing{}, ErrForbidden
	}
	fi, err := os.Stat(filepath.Join(p.d.files, filepath.FromSlash(name)))
	if errors.Is(err, fs.ErrNotExist) {
		return Editing{}, ErrNotFound
	}
	if err != nil {
		return Editing{}, err
	}
	if fi.IsDir() {
		return Editing{}, fmt.Errorf("%w: a folder does not open in the editor", ErrInvalid)
	}
	id, err := p.d.index.fileID(name)
	if err != nil {
		return Editing{}, err
	}
	e := Editing{FileID: id, ReadOnly: !p.v.may(http.MethodPut, name)}
	x, locked, err := p.d.locks.holder(name)
	if err != nil {
		return Editing{}, err
	}
	if locked && x.WOPI == "" && !x.Expiry.IsZero() {
		e.ReadOnly, e.LockedBy = true, x.User
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	e.Token = base64.RawURLEncoding.EncodeToString(b)
	now := p.d.now()
	e.Expires = now.Add(EditorTTL)
	p.d.grantMu.Lock()
	for k, g := range p.d.grants {
		if !now.Before(g.expires) {
			delete(p.d.grants, k)
		}
	}
	p.d.grants[sha256.Sum256([]byte(e.Token))] = grant{file: id, user: p.v.s.Name, cred: cred, expires: e.Expires}
	p.d.grantMu.Unlock()
	return e, nil
}

// wopiCall is one WOPI request with its person and file resolved.
type wopiCall struct {
	auth string
	s    Session
	v    view
	id   string
	name string
	fi   os.FileInfo
	rid  string
}

// WOPI serves the WOPI host at /wopi/files/. origin is the web app's origin, which may talk to the
// editor's frame (PostMessageOrigin).
func (d *Drive) WOPI(origin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := newRequestID()
		w.Header().Set("Fluyo-Request-Id", rid)
		rest := strings.TrimPrefix(r.URL.Path, "/wopi/files/")
		id, sub, _ := strings.Cut(rest, "/")
		if id == "" || (sub != "" && sub != "contents") {
			http.NotFound(w, r)
			return
		}
		c, status := d.wopiCall(r, id)
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		c.rid = rid
		override := r.Header.Get("X-WOPI-Override")
		switch {
		case r.Method == http.MethodGet && sub == "":
			d.checkFileInfo(w, c, origin)
		case r.Method == http.MethodGet:
			d.getFile(w, r, c)
		case r.Method == http.MethodPost && sub == "contents" && override == "PUT":
			d.putFile(w, r, c)
		case r.Method == http.MethodPost && sub == "" && override == "GET_LOCK":
			d.getLock(w, c)
		case r.Method == http.MethodPost && sub == "" && (override == "LOCK" || override == "REFRESH_LOCK" || override == "UNLOCK"):
			d.lockOp(w, r, c, override)
		default:
			w.WriteHeader(http.StatusNotImplemented) // PutRelativeFile, RenameFile, DeleteFile and the rest
		}
	})
}

// wopiCall resolves the access token, the person and the file; a status other than 0 answers the
// request: 401 for a token that is wrong, expired or whose sign-in ended, 404 for a file the person
// may no longer open (WOPI's answer for "unknown file or user not authorised").
func (d *Drive) wopiCall(r *http.Request, id string) (wopiCall, int) {
	tok := r.URL.Query().Get("access_token")
	if tok == "" {
		tok, _ = strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	d.grantMu.Lock()
	g, ok := d.grants[sha256.Sum256([]byte(tok))]
	d.grantMu.Unlock()
	if tok == "" || !ok || g.file != id || !d.now().Before(g.expires) {
		return wopiCall{}, http.StatusUnauthorized
	}
	auth, ok := g.cred(r.Context())
	if !ok {
		return wopiCall{}, http.StatusUnauthorized
	}
	s, err := d.session(r.Context(), auth, true)
	if errors.Is(err, ErrUnauthorized) {
		return wopiCall{}, http.StatusUnauthorized
	}
	if err != nil {
		slog.Error("wopi: session", "err", err)
		return wopiCall{}, http.StatusBadGateway
	}
	if s.Name != g.user {
		return wopiCall{}, http.StatusUnauthorized
	}
	v, err := d.view(s)
	if err != nil {
		slog.Error("wopi: access", "err", err)
		return wopiCall{}, http.StatusInternalServerError
	}
	name, ok, err := d.index.pathOf(id)
	if err != nil {
		slog.Error("wopi: file id", "err", err)
		return wopiCall{}, http.StatusInternalServerError
	}
	if !ok || !v.readable(name) {
		return wopiCall{}, http.StatusNotFound
	}
	fi, err := os.Stat(filepath.Join(d.files, filepath.FromSlash(name)))
	if err != nil || fi.IsDir() {
		return wopiCall{}, http.StatusNotFound
	}
	return wopiCall{auth: auth, s: s, v: v, id: id, name: name, fi: fi}, 0
}

// version is the file's version for WOPI: its modification time in nanoseconds, new on every save.
func version(fi os.FileInfo) string { return strconv.FormatInt(fi.ModTime().UnixNano(), 10) }

func modified(fi os.FileInfo) string { return fi.ModTime().UTC().Format(time.RFC3339Nano) }

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// checkFileInfo answers WOPI's CheckFileInfo. The person may write when their folder access allows
// it and no desktop program holds the file's lock; otherwise the editor opens it to read.
func (d *Drive) checkFileInfo(w http.ResponseWriter, c wopiCall, origin string) {
	write := c.v.may(http.MethodPut, c.name)
	x, locked, err := d.locks.holder(c.name)
	if err != nil {
		slog.Error("wopi: locks", "err", err, "request_id", c.rid)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if locked && x.WOPI == "" && !x.Expiry.IsZero() {
		write = false
	}
	w.Header().Set("X-WOPI-ItemVersion", version(c.fi))
	writeJSON(w, map[string]any{
		"BaseFileName":            path.Base(c.name),
		"OwnerId":                 root(c.name),
		"Size":                    c.fi.Size(),
		"UserId":                  c.s.Name,
		"UserFriendlyName":        c.s.User,
		"Version":                 version(c.fi),
		"LastModifiedTime":        modified(c.fi),
		"UserCanWrite":            write,
		"ReadOnly":                !write,
		"SupportsLocks":           true,
		"SupportsGetLock":         true,
		"SupportsUpdate":          true,
		"SupportsRename":          false,
		"UserCanRename":           false,
		"UserCanNotWriteRelative": true,
		"PostMessageOrigin":       origin,
	})
}

// getFile answers WOPI's GetFile with the file's content.
func (d *Drive) getFile(w http.ResponseWriter, r *http.Request, c wopiCall) {
	if m := r.Header.Get("X-WOPI-MaxExpectedSize"); m != "" {
		if n, err := strconv.ParseInt(m, 10, 64); err == nil && c.fi.Size() > n {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
	}
	f, err := os.Open(filepath.Join(d.files, filepath.FromSlash(c.name))) //nolint:gosec // G304: the path comes from the index, under files/
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
	w.Header().Set("X-WOPI-ItemVersion", version(fi))
	if _, err := io.Copy(w, f); err != nil {
		slog.Warn("wopi: GetFile cut short", "err", err, "request_id", c.rid)
	}
}

// conflict answers 409 with the lock the file has: the editor's lock id, or empty for none or a
// desktop program's.
func conflict(w http.ResponseWriter, err error, reason string) bool {
	var lc *LockConflict
	if !errors.As(err, &lc) {
		return false
	}
	w.Header().Set("X-WOPI-Lock", lc.Current)
	if reason != "" {
		w.Header().Set("X-WOPI-LockFailureReason", reason)
	}
	w.WriteHeader(http.StatusConflict)
	return true
}

// lockReason says why a lock operation failed when no editor lock explains it.
func (d *Drive) lockReason(name string) string {
	if x, ok, err := d.locks.holder(name); err == nil && ok && x.WOPI == "" {
		return "open in a desktop program by " + x.User
	}
	return ""
}

func (d *Drive) getLock(w http.ResponseWriter, c wopiCall) {
	id, _, err := d.locks.GetWOPI(c.name)
	if err != nil {
		slog.Error("wopi: locks", "err", err, "request_id", c.rid)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("X-WOPI-Lock", id)
	w.WriteHeader(http.StatusOK)
}

// lockOp answers Lock, UnlockAndRelock (Lock with X-WOPI-OldLock), RefreshLock and Unlock. Taking
// and releasing the lock are writes: they need write access and get an audit entry.
func (d *Drive) lockOp(w http.ResponseWriter, r *http.Request, c wopiCall, override string) {
	id, old := r.Header.Get("X-WOPI-Lock"), r.Header.Get("X-WOPI-OldLock")
	if id == "" || len(id) > maxLockID || len(old) > maxLockID {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if !c.v.may(http.MethodPut, c.name) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	var err error
	op := ""
	switch override {
	case "LOCK":
		op = "wopi-lock"
		if d.log != nil && d.log.Err() != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		err = d.locks.LockWOPI(c.name, c.s.Name, id, old)
	case "REFRESH_LOCK":
		err = d.locks.RefreshWOPI(c.name, id)
	case "UNLOCK":
		op = "wopi-unlock"
		if d.log != nil && d.log.Err() != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		err = d.locks.UnlockWOPI(c.name, id)
	}
	status := http.StatusOK
	switch {
	case conflict(w, err, d.lockReason(c.name)):
		status = http.StatusConflict
	case err != nil:
		slog.Error("wopi: locks", "err", err, "request_id", c.rid)
		status = http.StatusInternalServerError
		w.WriteHeader(status)
	default:
		w.Header().Set("X-WOPI-ItemVersion", version(c.fi))
		w.WriteHeader(status)
	}
	if op != "" {
		d.audit(audit.Entry{Actor: c.s.User, Client: "documents", Operation: op, Targets: []string{c.name}, Status: status, RequestID: c.rid})
	}
}

// putFile answers WOPI's PutFile: the new content goes in place through the WebDAV handler, as a
// PUT with the editor's lock does, so it keeps a version and gets an audit entry. The editor must
// hold the file's lock; an unlocked file takes a save only while it is empty, as WOPI prescribes.
// A save based on content someone else replaced since (Collabora's X-COOL-WOPI-Timestamp) is
// refused with Collabora's status 1010, so the editor asks the person instead of overwriting.
func (d *Drive) putFile(w http.ResponseWriter, r *http.Request, c wopiCall) {
	id := r.Header.Get("X-WOPI-Lock")
	if len(id) > maxLockID {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if !c.v.may(http.MethodPut, c.name) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	for _, h := range []string{"X-COOL-WOPI-Timestamp", "X-LOOL-WOPI-Timestamp"} {
		ts := r.Header.Get(h)
		if ts == "" {
			continue
		}
		if t, err := time.Parse(time.RFC3339Nano, ts); err != nil || !t.Equal(c.fi.ModTime()) {
			w.WriteHeader(http.StatusConflict)
			writeJSON(w, map[string]int{"COOLStatusCode": 1010, "LOOLStatusCode": 1010})
			return
		}
		break
	}
	_, locked, err := d.locks.GetWOPI(c.name)
	if err != nil {
		slog.Error("wopi: locks", "err", err, "request_id", c.rid)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	token := ""
	switch {
	case !locked && c.fi.Size() == 0:
	case !locked:
		conflict(w, &LockConflict{}, "")
		return
	default:
		if token, err = d.locks.WOPIToken(c.name, id); err != nil {
			if !conflict(w, err, d.lockReason(c.name)) {
				w.WriteHeader(http.StatusInternalServerError)
			}
			return
		}
	}
	ctx := context.WithValue(WithClient(r.Context(), "documents"), operationKey{}, "wopi-put-file")
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, davPrefix+(&url.URL{Path: c.name}).EscapedPath(), r.Body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	req.ContentLength = r.ContentLength
	req.Header.Set("Authorization", c.auth)
	if token != "" {
		req.Header.Set("If", "(<"+token+">)")
	}
	cw := &captured{header: http.Header{}}
	d.ServeHTTP(cw, req)
	switch cw.status {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
	case http.StatusLocked:
		id, _, _ := d.locks.GetWOPI(c.name)
		conflict(w, &LockConflict{Current: id}, d.lockReason(c.name))
		return
	case http.StatusForbidden:
		w.WriteHeader(http.StatusNotFound)
		return
	case http.StatusServiceUnavailable:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	default:
		slog.Error("wopi: PutFile", "status", cw.status, "request_id", c.rid)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	fi, err := os.Stat(filepath.Join(d.files, filepath.FromSlash(c.name)))
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("X-WOPI-ItemVersion", version(fi))
	writeJSON(w, map[string]string{"LastModifiedTime": modified(fi)})
}
