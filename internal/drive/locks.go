package drive

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
	"golang.org/x/net/webdav"
)

var locksBucket = []byte("locks")

// lock is one WebDAV lock as stored in the index database.
type lock struct {
	Details webdav.LockDetails `json:"details"`
	User    string             `json:"user"`
	Expiry  time.Time          `json:"expiry"` // zero: no expiry
}

// Locks is the lock table in the index database, so a lock outlives a restart of `fluyo serve`.
// It follows the semantics of x/net/webdav's in-memory lock system, and adds an owner: only the
// user who took a lock can claim, refresh or release it.
type Locks struct {
	db   *bolt.DB
	mu   sync.Mutex
	held map[string]bool // tokens claimed by a request in flight
}

// NewLocks keeps the lock table in db. It drops the temporary locks a crash left behind: their
// request is gone, nobody holds their token, and they never expire.
func NewLocks(db *bolt.DB) (*Locks, error) {
	err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(locksBucket)
		if err != nil {
			return err
		}
		var stale [][]byte
		err = b.ForEach(func(k, v []byte) error {
			var x lock
			if json.Unmarshal(v, &x) == nil && temporary(x.Details) {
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
	return &Locks{db: db, held: map[string]bool{}}, err
}

// temporary reports whether d is the lock x/net/webdav takes for the length of one PUT, DELETE,
// MOVE or COPY without an If header: depth 0, no timeout and no owner. The handler releases it when
// the request ends.
// shortcut: a LOCK request with Depth 0, no Timeout and no owner looks the same and is dropped at a
// restart too; clients send an owner and a timeout, and the drive feature keeps temporary locks in memory.
func temporary(d webdav.LockDetails) bool {
	return d.ZeroDepth && d.Duration < 0 && strings.TrimSpace(d.OwnerXML) == ""
}

// For returns the lock system as user sees it.
func (l *Locks) For(user string) webdav.LockSystem { return userLocks{l, user} }

type userLocks struct {
	l    *Locks
	user string
}

// all returns the unexpired locks by token and deletes the expired ones. The caller holds mu.
func (l *Locks) all(now time.Time) (map[string]lock, error) {
	out := map[string]lock{}
	err := l.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(locksBucket)
		var expired [][]byte
		err := b.ForEach(func(k, v []byte) error {
			var x lock
			if err := json.Unmarshal(v, &x); err != nil {
				return err
			}
			if !x.Expiry.IsZero() && !now.Before(x.Expiry) {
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
	v, err := json.Marshal(x)
	if err != nil {
		return err
	}
	return l.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(locksBucket).Put([]byte(token), v) })
}

func (l *Locks) remove(token string) error {
	return l.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(locksBucket).Delete([]byte(token)) })
}

// covers reports whether x locks the named resource.
func covers(x lock, name string) bool {
	root := x.Details.Root
	return name == root || !x.Details.ZeroDepth && (root == "/" || strings.HasPrefix(name, root+"/"))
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
	for _, x := range locks {
		if covers(x, d.Root) || !d.ZeroDepth && covers(lock{Details: webdav.LockDetails{Root: d.Root}}, x.Details.Root) {
			return "", webdav.ErrLocked
		}
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	token := "urn:uuid:" + hex.EncodeToString(b)
	x := lock{Details: d, User: u.user}
	if d.Duration >= 0 {
		x.Expiry = now.Add(d.Duration)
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
	case !ok || x.User != u.user:
		return webdav.LockDetails{}, webdav.ErrNoSuchLock
	case u.l.held[token]:
		return webdav.LockDetails{}, webdav.ErrLocked
	}
	x.Details.Duration, x.Expiry = duration, time.Time{}
	if duration >= 0 {
		x.Expiry = now.Add(duration)
	}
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
