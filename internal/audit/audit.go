// Package audit is the append-only log of every action through the Fluyo API, and the grants
// that limit what an agent may do for a person. Both live as files in one directory.
package audit

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Entry is one action. It names who acted and on what, never message bodies, subjects,
// tokens or attachment content.
type Entry struct {
	Time        time.Time `json:"time" doc:"When the action happened"`
	Actor       string    `json:"actor" doc:"Account the access token belongs to"`
	Agent       string    `json:"agent,omitempty" doc:"Agent that acted; empty for a person"`
	OnBehalfOf  string    `json:"onBehalfOf,omitempty" doc:"Person the agent acted for; empty when the agent has its own account"`
	Client      string    `json:"client" doc:"cli, mcp, web or api; scheduler for a Remind me message the scheduler of fluyo serve brought back; booking for a booking through the public booking page, an offer of times or their API; webdav for a write to the drive over WebDAV"`
	ClientID    string    `json:"clientId,omitempty" doc:"OIDC client id of the access token"`
	Operation   string    `json:"operation" doc:"OpenAPI operation id; create-scheduler-key when a first reminder created the account's scheduler key, return-remind when the scheduler brought a message back (targets: the old and the new message id); create-booking-key when turning the booking page on created its key; share-calendar-org when Fluyo applied the organisation's calendar setting to the person's default calendar (targets: details or busy; status 409 when the calendar was at the share limit); book-slot for a visitor's booking on the public page (actor: the host; agent: the agent as it named itself; targets: the event id once booked, the guest's address and the start); book-offer for a booking of a time offered in a mail (targets: the event id once booked, the offer's link, the guest's address and the start); dav- and the WebDAV method for a write to the drive, such as dav-put or dav-move (targets: the path, and for MOVE and COPY the destination); dav-conflict-copy for a write without the lock token onto a locked file, kept beside it (targets: the locked file and the copy)"`
	Targets     []string  `json:"targets,omitempty" doc:"Message ids and sender addresses acted on, or paths in the drive; decide-sender adds the decision (in, updates, receipts or block)"`
	Instruction string    `json:"instruction,omitempty" doc:"The instruction the agent was given"`
	Status      int       `json:"status" doc:"HTTP status of the outcome"`
	RequestID   string    `json:"request_id,omitempty" doc:"Id of the request, as in its Fluyo-Request-Id response header and the server log; empty in entries written before it was recorded"`
	Prev        string    `json:"prev" doc:"Hash of the previous entry; empty for the first"`
	Hash        string    `json:"hash" doc:"SHA-256 of this entry with an empty hash"`
}

// sum is the hex SHA-256 of the entry's JSON with Hash empty.
func (e Entry) sum() string {
	e.Hash = ""
	b, _ := json.Marshal(e)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// ErrBroken means the chain does not hold: a line was edited, removed or reordered.
var ErrBroken = errors.New("audit: hash chain broken")

// Verify walks the chain and returns the hash of the last entry.
// shortcut: removing the newest lines leaves a valid shorter chain; anchor the head outside the volume in the Admin and compliance milestone.
func Verify(r io.Reader) error {
	_, err := verify(r)
	return err
}

func verify(r io.Reader) (string, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<20)
	last := ""
	for n := 1; sc.Scan(); n++ {
		var e Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return "", fmt.Errorf("%w: line %d is not an entry", ErrBroken, n)
		}
		if e.Prev != last || e.sum() != e.Hash {
			return "", fmt.Errorf("%w at line %d", ErrBroken, n)
		}
		last = e.Hash
	}
	return last, sc.Err()
}

// Log appends entries to one JSON Lines file. One process writes it; the mutex orders writers.
type Log struct {
	mu     sync.Mutex
	f      *os.File
	last   string
	failed error
}

// Open opens or creates the log file and verifies the chain; a broken chain refuses to open,
// so nothing is ever appended to a log that cannot be trusted.
func Open(path string) (*Log, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600) //nolint:gosec // G304: the operator's own data path
	if err != nil {
		return nil, err
	}
	last, err := verify(f)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &Log{f: f, last: last}, nil
}

// Append chains e to the last entry, writes it and syncs it to disk. After a failed write the log
// refuses every later append (Err reports why), so no entry goes missing unnoticed.
func (l *Log) Append(e Entry) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failed != nil {
		return l.failed
	}
	e.Prev, e.Hash = l.last, ""
	e.Hash = e.sum()
	b, _ := json.Marshal(e)
	st, err := l.f.Stat()
	if err == nil {
		if _, err = l.f.Write(append(b, '\n')); err == nil {
			err = l.f.Sync()
		}
		if err != nil {
			_ = l.f.Truncate(st.Size()) // drop a partial line, so the chain still verifies on restart
		}
	}
	if err != nil {
		l.failed = fmt.Errorf("audit: append failed: %w", err)
		return l.failed
	}
	l.last = e.Hash
	return nil
}

// Err is the reason the log stopped accepting entries, or nil while it works.
func (l *Log) Err() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.failed
}

// Entries returns the entries keep accepts, newest first.
// shortcut: reads the whole file per call; add an index or rotate the file when it grows past a few hundred MB.
func (l *Log) Entries(keep func(Entry) bool) ([]Entry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, err := os.ReadFile(l.f.Name())
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var e Entry
		if len(line) == 0 || json.Unmarshal(line, &e) != nil {
			continue
		}
		if keep(e) {
			out = append(out, e)
		}
	}
	slices.Reverse(out)
	return out, nil
}

// Close closes the file.
func (l *Log) Close() error { return l.f.Close() }
