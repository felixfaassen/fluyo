package drive

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrUnauthorized means Stalwart refused the request's credentials.
var ErrUnauthorized = errors.New("drive: not signed in")

// ErrForbidden means the person may not open the path, or may not write there.
var ErrForbidden = errors.New("drive: no access")

// Session is who a request's credentials belong to, as Stalwart's JMAP session says.
type Session struct {
	// User is the session's user name, as the audit log names the actor.
	User string
	// Name is the user name lower-cased, local part and domain: it names the person's own folder
	// and owns their locks. Stalwart tells accounts apart by both, so jan@a.example and
	// jan@b.example are two people.
	Name string
	// Groups are the lower-case addresses of the groups the person is a member of.
	Groups map[string]bool
	at     int64 // unix nanoseconds of the answer
}

// memberCapability marks the accounts the user is a member of. Stalwart shows a shared account to
// a member and to someone a member shared a calendar or mailbox of it with, both with mail and
// calendars, and gives submission (with vacation response, Sieve and quota) only to a member, who
// owns the account (jmap_account_capabilities in crates/jmap/src/api/session.rs). It falls under
// the same OAuth scope as mail.
const memberCapability = "urn:ietf:params:jmap:submission"

// Session resolves an Authorization header with Stalwart: the user and their groups, which are the
// shared accounts the user is a member of in their JMAP session, named by the group's address. Answers are
// cached for sessionTTL, which bounds how long a person removed from a group keeps access.
func (d *Drive) Session(ctx context.Context, authorization string) (Session, error) {
	return d.session(ctx, authorization, false)
}

// session is Session; fresh skips the cache, so a person removed from a group loses the folder on
// this request.
func (d *Drive) session(ctx context.Context, authorization string, fresh bool) (Session, error) {
	if authorization == "" {
		return Session{}, ErrUnauthorized
	}
	key := sha256.Sum256([]byte(authorization))
	now := d.now().UnixNano()
	d.mu.Lock()
	s, ok := d.sessions[key]
	d.mu.Unlock()
	if ok && !fresh && now-s.at < int64(sessionTTL) {
		return s, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.server+"/jmap/session", nil)
	if err != nil {
		return Session{}, err
	}
	req.Header.Set("Authorization", authorization)
	resp, err := d.http.Do(req)
	if err != nil {
		return Session{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return Session{}, ErrUnauthorized
	}
	var js struct {
		Username string `json:"username"`
		Accounts map[string]struct {
			Name         string                     `json:"name"`
			IsPersonal   bool                       `json:"isPersonal"`
			Capabilities map[string]json.RawMessage `json:"accountCapabilities"`
		} `json:"accounts"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&js) != nil || js.Username == "" {
		return Session{}, errors.New("drive: Stalwart session HTTP " + strconv.Itoa(resp.StatusCode))
	}
	s = Session{User: js.Username, Name: strings.ToLower(js.Username), Groups: map[string]bool{}, at: now}
	for _, a := range js.Accounts {
		if _, member := a.Capabilities[memberCapability]; !a.IsPersonal && member && strings.Contains(a.Name, "@") {
			s.Groups[strings.ToLower(a.Name)] = true
		}
	}
	d.mu.Lock()
	for k, v := range d.sessions {
		if now-v.at >= int64(sessionTTL) {
			delete(d.sessions, k)
		}
	}
	d.sessions[key] = s
	d.mu.Unlock()
	return s, nil
}

// view is the drive as one person may open it.
type view struct {
	s Session
	// folders are the top-level folders the person may open, true where they may write.
	folders map[string]bool
	// people are the folders under People/ the person owns: their own, and those handed over to them.
	people map[string]bool
}

// view works out what s may open, and makes the person's own folder on their first visit.
func (d *Drive) view(s Session) (view, error) {
	v := view{s: s, folders: map[string]bool{}, people: map[string]bool{}}
	fs, err := d.Folders()
	if err != nil {
		return v, err
	}
	for _, f := range fs {
		for _, l := range f.Groups {
			if s.Groups[strings.ToLower(l.Group)] {
				v.folders[f.Name] = v.folders[f.Name] || l.Access == Write
			}
		}
	}
	owners, err := d.owners()
	if err != nil {
		return v, err
	}
	for folder, owner := range owners {
		if owner == s.Name {
			v.people[folder] = true
		}
	}
	if validName(s.Name) == nil {
		v.people[s.Name] = true
		dir := filepath.Join(d.files, People, s.Name)
		if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(dir, 0o750); err != nil && !errors.Is(err, os.ErrExist) {
				return v, err
			}
			if err := d.index.add("/" + People + "/" + s.Name); err != nil {
				return v, err
			}
		}
	}
	return v, nil
}

// root is the folder that decides access to name: the top-level folder, or People/<person>;
// "" for the root and for People/ itself.
func root(name string) string {
	segs := strings.SplitN(strings.TrimPrefix(clean(name), "/"), "/", 3)
	switch {
	case segs[0] == "":
		return ""
	case segs[0] != People:
		return "/" + segs[0]
	case len(segs) == 1:
		return ""
	}
	return "/" + People + "/" + segs[1]
}

// canOpen reports whether the person may read under the folder root r.
func (v view) canOpen(r string) bool {
	if p, ok := strings.CutPrefix(r, "/"+People+"/"); ok {
		return v.people[p]
	}
	_, ok := v.folders[strings.TrimPrefix(r, "/")]
	return ok
}

// canWrite reports whether the person may change things under the folder root r.
func (v view) canWrite(r string) bool {
	if p, ok := strings.CutPrefix(r, "/"+People+"/"); ok {
		return v.people[p]
	}
	return v.folders[strings.TrimPrefix(r, "/")]
}

// lists reports whether a folder listing shows the entry at name: the root shows the folders the
// person may open and People/, People/ shows the person's own folders.
func (v view) lists(name string) bool {
	r := root(name)
	return r == "" || v.canOpen(r)
}

// may reports whether method may run on name. The root and People/ can only be read; a folder that
// decides access (a top-level folder, a person's folder) can be read, locked and have properties
// set, never moved or removed: the admin makes and removes top-level folders. A COPY reads its
// source; ServeHTTP checks its destination as a write.
func (v view) may(method, name string) bool {
	read := method == http.MethodOptions || method == "PROPFIND" || method == http.MethodGet || method == http.MethodHead ||
		method == "COPY"
	r := root(name)
	switch {
	case r == "":
		return read
	case !v.canOpen(r):
		return false
	case read:
		return true
	case !v.canWrite(r):
		return false
	case clean(name) == r:
		return method == "LOCK" || method == "UNLOCK" || method == "PROPPATCH"
	}
	return true
}

// readable reports whether the person may read the file or folder at name.
func (v view) readable(name string) bool { return v.may(http.MethodGet, name) }
