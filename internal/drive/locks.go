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
	l.mu.Lock()
	defer l.mu.Unlock()
	locks, err := l.all(time.Now())
	if err != nil {
		return false, err
	}
	for _, x := range locks {
		if covers(x, clean(name)) {
			return true, nil
		}
	}
	return false, nil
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
		out = append(out, FileLock{Path: x.Details.Root, Depth: depth, User: x.User, Owner: strings.TrimSpace(x.Details.OwnerXML), Expires: x.Expiry.UTC(), Since: x.Since.UTC()})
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
			if ok && x.User == u.user && !u.l.held[c.Token] && covers(x, clean(name)) {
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
