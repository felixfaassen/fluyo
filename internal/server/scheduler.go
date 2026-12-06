package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// Returner is what the scheduler needs of one account's mail; *mail.Mail implements it.
type Returner interface {
	ReturnDue(ctx context.Context, now time.Time) ([]mail.Returned, error)
	Follow(ctx context.Context, now time.Time) ([]mail.Followed, error)
	SplitNew(ctx context.Context, since time.Time) (int, error)
}

// splitWindow is how far back each tick looks for newsletters to split; what is stored is skipped.
const splitWindow = 24 * time.Hour

// Scheduler brings Remind me messages back to the Inbox when they are due, also while the person
// is not signed in. It acts with a Stalwart API key per account, which the person's first
// reminder in the web app creates with the web session's token and which can only read and move mail and keep the Sieve
// script current. The keys live in one file on the data volume, so a restart keeps them.
type Scheduler struct {
	Path string                    // keys file, mode 0600
	Open func(key string) Returner // the account's mail with its key as the bearer token
	Log  *audit.Log                // every return is an audit entry
	Now  func() time.Time

	mu       sync.Mutex
	keys     map[string]string // account → key; never logged
	refused  map[string]bool   // accounts whose key Stalwart refused (403), in memory only
	creating sync.Mutex        // one key creation at a time, so two first reminders make one key
}

// refuse remembers that Stalwart refused account's key, so a visit to Updates stops asking.
// shortcut: held until a restart, also after the person signs in again; clear it on sign-in
// if people wait a restart for the split on arrival.
func (s *Scheduler) refuse(account string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refused == nil {
		s.refused = map[string]bool{}
	}
	s.refused[account] = true
}

// Refused reports whether Stalwart refused account's key since the process started.
func (s *Scheduler) Refused(account string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refused[account]
}

// OpenScheduler reads the keys file; a missing file holds no keys.
func OpenScheduler(path string, open func(string) Returner, log *audit.Log, now func() time.Time) (*Scheduler, error) {
	s := &Scheduler{Path: path, Open: open, Log: log, Now: now, keys: map[string]string{}}
	b, err := os.ReadFile(path) //nolint:gosec // G304: the operator's own data path
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.keys); err != nil {
		return nil, errors.New("scheduler keys file is not valid JSON") // the error would echo the content
	}
	return s, nil
}

// Ensure makes the scheduler hold a key for account, calling create when it has none. created
// reports whether it made one.
func (s *Scheduler) Ensure(account string, create func() (string, error)) (created bool, err error) {
	s.creating.Lock()
	defer s.creating.Unlock()
	s.mu.Lock()
	has := s.keys[account] != ""
	s.mu.Unlock()
	if has {
		return false, nil
	}
	key, err := create()
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[account] = key
	if err := s.save(); err != nil {
		delete(s.keys, account)
		return false, err
	}
	return true, nil
}

// Has reports whether the scheduler holds a key for account.
func (s *Scheduler) Has(account string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keys[account] != ""
}

func (s *Scheduler) drop(account string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.keys, account)
	if err := s.save(); err != nil {
		slog.Error("scheduler: dropping a key", "account", account, "err", err)
	}
}

// save writes the keys to a temporary file and renames it over Path, so a crash keeps one whole version.
func (s *Scheduler) save() error {
	b, _ := json.Marshal(s.keys)
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	tmp := s.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path)
}

// Run ticks every interval until ctx ends.
func (s *Scheduler) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// appendScheduler writes one scheduler entry with the person as actor.
func appendScheduler(log *audit.Log, now func() time.Time, account, op string, targets []string) {
	e := audit.Entry{Time: now().UTC(), Actor: account, Client: "scheduler", Operation: op, Targets: targets, Status: 200}
	if err := log.Append(e); err != nil {
		b, _ := json.Marshal(e)
		slog.Error("AUDIT ENTRY NOT WRITTEN", "err", err, "entry", string(b))
	}
}

// followed runs Follow for account and writes an audit entry per change.
func followed(ctx context.Context, log *audit.Log, now func() time.Time, account string, x interface {
	Follow(context.Context, time.Time) ([]mail.Followed, error)
}) error {
	got, err := x.Follow(ctx, now())
	for _, f := range got {
		appendScheduler(log, now, account, f.Rule, f.IDs)
	}
	return err
}

// Tick returns the due reminders of every account with a key, one account after another, and
// writes an audit entry per returned message. Then it applies Follow: a new message ends a
// conversation's reminder and joins To reply and Keep, each change its own audit entry, and new
// newsletters in Updates are split into their stories and stored. A key
// Stalwart refuses is dropped.
func (s *Scheduler) Tick(ctx context.Context) {
	s.mu.Lock()
	keys := make(map[string]string, len(s.keys))
	for a, k := range s.keys {
		keys[a] = k
	}
	s.mu.Unlock()
	for account, key := range keys {
		x := s.Open(key)
		got, err := x.ReturnDue(ctx, s.Now())
		for _, r := range got {
			appendScheduler(s.Log, s.Now, account, "return-remind", []string{r.Old, r.New})
		}
		// A reminder that fails to return waits for the next tick; it does not hold up Follow.
		if !errors.Is(err, jmap.ErrUnauthorized) {
			err = errors.Join(err, followed(ctx, s.Log, s.Now, account, x))
			_, serr := x.SplitNew(ctx, s.Now().Add(-splitWindow)) // the magazine then opens without splitting
			err = errors.Join(err, serr)
		}
		switch {
		case errors.Is(err, jmap.ErrUnauthorized):
			slog.Warn("scheduler: Stalwart refused the key; reminders of this account wait until the next one is set", "account", account)
			s.drop(account)
		case err != nil:
			slog.Error("scheduler: returning reminders", "account", account, "err", err)
		}
	}
}
