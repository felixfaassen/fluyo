package drive

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
	"golang.org/x/net/webdav"
)

var locksBucket = []byte("locks")

// lock is one WebDAV lock.
type lock struct {
	Details webdav.LockDetails `json:"details"`
	User    string             `json:"user"`
	Expiry  time.Time          `json:"expiry"`         // zero: the lock of one request in flight, held in memory
	Since   time.Time          `json:"since,omitzero"` // when the client took it; a refresh keeps it
	// WOPI is the lock id of the editor in the browser (Collabora) when it holds this lock; empty
	// for a WebDAV client's lock. The editor's people share it: whoever presents the id holds it.
	WOPI string `json:"wopi,omitempty"`
}

// Locks is the lock table, on the wall clock as x/net/webdav hands it. A client's LOCK lives in the index database, so it outlives a restart
// of `fluyo serve`, and lasts at most MaxLock. The lock x/net/webdav takes for the length of one
// PUT, DELETE, MOVE or COPY lives in memory beside it: its request ends with the process.
// It follows the semantics of x/net/webdav's in-memory lock system, and adds an owner: only the
// person who took a lock can claim, refresh or release it; an admin can break it (Break).
type Locks struct {
	db   *bolt.DB
	mu   sync.Mutex
	mem  map[string]lock // the locks of requests in flight, by token
	held map[string]bool // tokens claimed by a request in flight
}

// NewLocks keeps the lock table in db. A stored lock without an expiry is none the drive takes,
// so it is dropped.
func NewLocks(db *bolt.DB) (*Locks, error) {
	err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(locksBucket)
		if err != nil {
			return err
		}
		var stale [][]byte
		err = b.ForEach(func(k, v []byte) error {
			var x lock
			if json.Unmarshal(v, &x) != nil || x.Expiry.IsZero() {
				stale = append(stale, k)
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, k := range stale {
			if err := b.Delete(k); err != nil {
				return err
			}
		}
		return nil
	})
	return &Locks{db: db, mem: map[string]lock{}, held: map[string]bool{}}, err
}

// For returns the lock system as user sees it in one request; client is true for a LOCK request,
// whose lock is stored, and false for the request's own lock, which stays in memory.
func (l *Locks) For(user string, client bool) webdav.LockSystem {
	return userLocks{l: l, user: user, client: client}
}

// forWOPI is the lock system of the WOPI host's own write (PutFile): only it may name the editor's
// lock token.
func (l *Locks) forWOPI(user string) webdav.LockSystem {
	return userLocks{l: l, user: user, wopi: true}
}

// ForDelete is the lock system of a DELETE. x/net/webdav takes the request's own lock on the target
// alone (depth 0); here it takes the whole tree, so a folder goes only while nothing in it is locked,
// and a LOCK below waits until the delete is done. Checking and locking happen under one mutex, so
// no LOCK slips in between.
func (l *Locks) ForDelete(user string) webdav.LockSystem {
	return userLocks{l: l, user: user, tree: true}
}

type userLocks struct {
	l      *Locks
	user   string
	client bool
	wopi   bool // the request is the WOPI host's own write
	tree   bool // the request's own lock covers everything under its root (ForDelete)
}

// all returns the unexpired locks by token and deletes the expired ones. The caller holds mu.
func (l *Locks) all(now time.Time) (map[string]lock, error) {
	out := map[string]lock{}
	for t, x := range l.mem {
		out[t] = x
	}
	err := l.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(locksBucket)
		var expired [][]byte
		err := b.ForEach(func(k, v []byte) error {
			var x lock
			if err := json.Unmarshal(v, &x); err != nil {
				return err
			}
			if !now.Before(x.Expiry) {
				expired = append(expired, k)
				return nil
			}
			out[string(k)] = x
			return nil
		})
		if err != nil {
			return err
		}
		for _, k := range expired {
			if err := b.Delete(k); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

func (l *Locks) put(token string, x lock) error {
	if x.Expiry.IsZero() {
		l.mem[token] = x
		return nil
	}
	v, err := json.Marshal(x)
	if err != nil {
		return err
	}
	return l.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(locksBucket).Put([]byte(token), v) })
}

func (l *Locks) remove(token string) error {
	if _, ok := l.mem[token]; ok {
		delete(l.mem, token)
		return nil
	}
	return l.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(locksBucket).Delete([]byte(token)) })
}

// covers reports whether x locks the named resource.
func covers(x lock, name string) bool {
	root := x.Details.Root
	return name == root || !x.Details.ZeroDepth && (root == "/" || strings.HasPrefix(name, root+"/"))
}

// Locked reports whether a lock covers name.
func (l *Locks) Locked(name string) (bool, error) {
	_, ok, err := l.holder(name)
	return ok, err
}

// holder is a lock that covers name, the stored one first: a client's lock tells who has the file
// open, where the lock of a request in flight lasts only that request.
func (l *Locks) holder(name string) (lock, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, x, ok, err := l.covering(time.Now(), clean(name))
	return x, ok, err
}

// below returns the path of a lock taken on something inside the folder name, by a client or by a
// request in flight, and "" when there is none. A lock on the folder itself or above it is the
// lock system's to judge.
func (l *Locks) below(name string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	locks, err := l.all(time.Now())
	if err != nil {
		return "", err
	}
	pre := strings.TrimSuffix(clean(name), "/") + "/"
	out := ""
	for _, x := range locks {
		if r := x.Details.Root; strings.HasPrefix(r, pre) && (out == "" || r < out) {
			out = r
		}
	}
	return out, nil
}

// FileLock is a client's lock as the admin sees it.
type FileLock struct {
	Path    string    `json:"path" doc:"The locked file or folder"`
	Depth   string    `json:"depth" enum:"0,infinity" doc:"0: only this file or folder; infinity: a folder and everything in it"`
	User    string    `json:"user" doc:"Account that holds the lock"`
	Owner   string    `json:"owner" doc:"What the client sent as the lock's owner, often the program and the person's name"`
	Expires time.Time `json:"expires" doc:"When the lock ends unless the client refreshes it"`
	Since   time.Time `json:"since,omitzero" doc:"When the client took the lock; a refresh keeps it"`
	Browser bool      `json:"browser,omitempty" doc:"true when the editor in the browser holds the lock, for the people editing the document there"`
}

// List returns the clients' locks, by path.
func (l *Locks) List() ([]FileLock, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	locks, err := l.all(time.Now())
	if err != nil {
		return nil, err
	}
	out := []FileLock{}
	for _, x := range locks {
		if x.Expiry.IsZero() {
			continue
		}
		depth := "infinity"
		if x.Details.ZeroDepth {
			depth = "0"
		}
		out = append(out, FileLock{Path: x.Details.Root, Depth: depth, User: x.User, Owner: strings.TrimSpace(x.Details.OwnerXML), Expires: x.Expiry.UTC(), Since: x.Since.UTC(), Browser: x.WOPI != ""})
	}
	slices.SortFunc(out, func(a, b FileLock) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// Covers reports whether the lock l covers name.
func (l FileLock) Covers(name string) bool {
	return covers(lock{Details: webdav.LockDetails{Root: l.Path, ZeroDepth: l.Depth == "0"}}, clean(name))
}

// Break removes the clients' locks on exactly the path name, whoever holds them, and returns how
// many it removed. A request in flight keeps its own lock until it ends.
func (l *Locks) Break(name string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	locks, err := l.all(time.Now())
	if err != nil {
		return 0, err
	}
	n := 0
	for t, x := range locks {
		if x.Expiry.IsZero() || x.Details.Root != clean(name) {
			continue
		}
		if err := l.remove(t); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (u userLocks) Confirm(now time.Time, name0, name1 string, conditions ...webdav.Condition) (func(), error) {
	u.l.mu.Lock()
	defer u.l.mu.Unlock()
	locks, err := u.l.all(now)
	if err != nil {
		return nil, err
	}
	find := func(name string) (string, bool) {
		for _, c := range conditions {
			x, ok := locks[c.Token]
			// The editor's lock is confirmed only for the WOPI host's own write (PutFile), for
			// whichever person in the document saved; a WebDAV client never writes through it, even
			// one that learned its token. A client's lock is confirmed only for its owner.
			mine := x.User == u.user && x.WOPI == ""
			if x.WOPI != "" {
				mine = u.wopi
			}
			if ok && mine && !u.l.held[c.Token] && covers(x, clean(name)) {
				return c.Token, true
			}
		}
		return "", false
	}
	var tokens []string
	for _, name := range []string{name0, name1} {
		if name == "" {
			continue
		}
		t, ok := find(name)
		if !ok {
			return nil, webdav.ErrConfirmationFailed
		}
		if len(tokens) == 0 || tokens[0] != t {
			tokens = append(tokens, t)
		}
	}
	for _, t := range tokens {
		u.l.held[t] = true
	}
	return func() {
		u.l.mu.Lock()
		defer u.l.mu.Unlock()
		for _, t := range tokens {
			delete(u.l.held, t)
		}
	}, nil
}

func (u userLocks) Create(now time.Time, d webdav.LockDetails) (string, error) {
	u.l.mu.Lock()
	defer u.l.mu.Unlock()
	locks, err := u.l.all(now)
	if err != nil {
		return "", err
	}
	d.Root = clean(d.Root)
	if u.tree && !u.client {
		d.ZeroDepth = false
	}
	for _, x := range locks {
		if covers(x, d.Root) || !d.ZeroDepth && covers(lock{Details: webdav.LockDetails{Root: d.Root}}, x.Details.Root) {
			return "", webdav.ErrLocked
		}
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	token := "urn:uuid:" + hex.EncodeToString(b)
	x := lock{Details: d, User: u.user}
	if u.client {
		if d.Duration < 0 || d.Duration > MaxLock {
			x.Details.Duration = MaxLock
		}
		x.Expiry, x.Since = now.Add(x.Details.Duration), now
	}
	return token, u.l.put(token, x)
}

func (u userLocks) Refresh(now time.Time, token string, duration time.Duration) (webdav.LockDetails, error) {
	u.l.mu.Lock()
	defer u.l.mu.Unlock()
	locks, err := u.l.all(now)
	if err != nil {
		return webdav.LockDetails{}, err
	}
	x, ok := locks[token]
	switch {
	case !ok || x.User != u.user || x.Expiry.IsZero():
		return webdav.LockDetails{}, webdav.ErrNoSuchLock
	case u.l.held[token]:
		return webdav.LockDetails{}, webdav.ErrLocked
	}
	if duration < 0 || duration > MaxLock {
		duration = MaxLock
	}
	x.Details.Duration, x.Expiry = duration, now.Add(duration)
	return x.Details, u.l.put(token, x)
}

func (u userLocks) Unlock(now time.Time, token string) error {
	u.l.mu.Lock()
	defer u.l.mu.Unlock()
	locks, err := u.l.all(now)
	if err != nil {
		return err
	}
	x, ok := locks[token]
	switch {
	case !ok:
		return webdav.ErrNoSuchLock
	case x.User != u.user:
		return webdav.ErrForbidden
	case u.l.held[token]:
		return webdav.ErrLocked
	}
	return u.l.remove(token)
}

// dropTree removes the clients' locks on the folder name and on everything under it, whoever holds
// them: the folder moved, and its locks would otherwise hold its old paths. A request in flight
// keeps its own lock until it ends.
func (l *Locks) dropTree(name string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	locks, err := l.all(time.Now())
	if err != nil {
		return err
	}
	name = clean(name)
	for t, x := range locks {
		if r := x.Details.Root; x.Expiry.IsZero() || r != name && !strings.HasPrefix(r, name+"/") {
			continue
		}
		if err := l.remove(t); err != nil {
			return err
		}
	}
	return nil
}

// WOPILock is how long the editor's lock lasts unless it refreshes it, as WOPI prescribes.
const WOPILock = 30 * time.Minute

// LockConflict is a WOPI lock operation that does not match the lock on the file. Current is the
// lock id the editor holds on it; empty when the file is not locked, or when a WebDAV client (Word)
// holds the lock.
type LockConflict struct{ Current string }

func (c *LockConflict) Error() string { return "drive: the file's lock does not match" }

// covering finds a lock that covers name, the stored one first; token is its key. The caller holds mu.
func (l *Locks) covering(now time.Time, name string) (token string, x lock, ok bool, err error) {
	locks, err := l.all(now)
	if err != nil {
		return "", lock{}, false, err
	}
	for t, y := range locks {
		if covers(y, name) && (!ok || x.Expiry.IsZero()) {
			token, x, ok = t, y, true
		}
	}
	return token, x, ok, nil
}

// LockWOPI takes the editor's lock with id on the file name for user, or refreshes it when the
// editor holds it with id already. With old set it is WOPI's UnlockAndRelock: the lock with id old
// becomes the lock with id. Any other lock answers a *LockConflict.
func (l *Locks) LockWOPI(name, user, id, old string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	name = clean(name)
	token, x, ok, err := l.covering(now, name)
	switch {
	case err != nil:
		return err
	case !ok && old != "":
		return &LockConflict{}
	case !ok:
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		token = "urn:uuid:" + hex.EncodeToString(b)
		x = lock{Details: webdav.LockDetails{Root: name, ZeroDepth: true, OwnerXML: "Documents in the browser"}, User: user, Since: now}
	case x.WOPI == "" || x.Details.Root != name:
		return &LockConflict{}
	case old == "" && x.WOPI != id, old != "" && x.WOPI != old:
		return &LockConflict{Current: x.WOPI}
	}
	x.WOPI, x.Details.Duration, x.Expiry = id, WOPILock, now.Add(WOPILock)
	return l.put(token, x)
}

// RefreshWOPI extends the editor's lock with id on name by WOPILock.
func (l *Locks) RefreshWOPI(name, id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	token, x, err := l.matchWOPI(now, clean(name), id)
	if err != nil {
		return err
	}
	x.Expiry = now.Add(WOPILock)
	return l.put(token, x)
}

// UnlockWOPI releases the editor's lock with id on name.
func (l *Locks) UnlockWOPI(name, id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	token, _, err := l.matchWOPI(time.Now(), clean(name), id)
	if err != nil {
		return err
	}
	return l.remove(token)
}

// WOPIToken is the key of the editor's lock with id on name, which the WOPI host's own write
// names in its If header; any other lock, or none, answers a *LockConflict.
func (l *Locks) WOPIToken(name, id string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	token, _, err := l.matchWOPI(time.Now(), clean(name), id)
	return token, err
}

// GetWOPI is the id of the editor's lock on name: empty when the file is not locked, or locked by
// a WebDAV client. locked tells those two apart.
func (l *Locks) GetWOPI(name string) (id string, locked bool, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, x, ok, err := l.covering(time.Now(), clean(name))
	if err != nil || !ok {
		return "", false, err
	}
	return x.WOPI, true, nil
}

// matchWOPI is the editor's lock on name when its id is id. The caller holds mu.
func (l *Locks) matchWOPI(now time.Time, name, id string) (string, lock, error) {
	token, x, ok, err := l.covering(now, name)
	switch {
	case err != nil:
		return "", lock{}, err
	case !ok:
		return "", lock{}, &LockConflict{}
	case x.WOPI == "" || x.Details.Root != name:
		return "", lock{}, &LockConflict{}
	case x.WOPI != id:
		return "", lock{}, &LockConflict{Current: x.WOPI}
	}
	return token, x, nil
}
