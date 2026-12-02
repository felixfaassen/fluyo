// Package mail holds the mail functions every Fluyo surface calls: list, read, search, send,
// reply and triage. It works on one user's JMAP client and keeps no state of its own: triage
// lives in the mail store as mailboxes plus one Sieve script, so every IMAP and JMAP client
// sees it as folders.
package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// ErrNotFound means the message does not exist for this user.
var ErrNotFound = errors.New("not found")

// ErrInvalid is a mistake in the caller's input; its message is safe to show.
var ErrInvalid = errors.New("invalid input")

// Stream is a triage view, each backed by one mailbox.
type Stream string

// The streams.
const (
	Imbox      Stream = "imbox"
	Screener   Stream = "screener"
	Feed       Stream = "feed"
	PaperTrail Stream = "papertrail"
	ReplyLater Stream = "replylater"
	SetAside   Stream = "setaside"
)

// Streams lists every stream, in display order.
var Streams = []Stream{Imbox, Screener, Feed, PaperTrail, ReplyLater, SetAside}

// Mailbox keys: a role for the standard mailboxes, the folder name for Fluyo's own.
const (
	roleInbox  = "inbox"
	roleTrash  = "trash"
	roleSent   = "sent"
	roleDrafts = "drafts"
)

// mailboxOf maps a stream to its mailbox key.
var mailboxOf = map[Stream]string{
	Imbox: roleInbox, Screener: "Screener", Feed: "Feed", PaperTrail: "Paper Trail",
	ReplyLater: "Reply Later", SetAside: "Set Aside",
}

// Page selects a slice of a newest-first list.
type Page struct {
	Offset int
	Limit  int
}

// Summary is one message in a list.
type Summary struct {
	ID         string         `json:"id"`
	ThreadID   string         `json:"threadId"`
	ReceivedAt time.Time      `json:"receivedAt"`
	From       []jmap.Address `json:"from"`
	Subject    string         `json:"subject"`
	Preview    string         `json:"preview"`
	Unread     bool           `json:"unread"`
}

// Attachment is the metadata of one attachment.
type Attachment struct {
	BlobID string `json:"blobId"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
}

// Message is one message with its headers, text body and attachment metadata.
type Message struct {
	Summary
	To          []jmap.Address `json:"to"`
	Cc          []jmap.Address `json:"cc"`
	ReplyTo     []jmap.Address `json:"replyTo"`
	MessageID   []string       `json:"messageId"`
	InReplyTo   []string       `json:"inReplyTo"`
	References  []string       `json:"references"`
	Text        string         `json:"text"`
	Attachments []Attachment   `json:"attachments"`
	Streams     []Stream       `json:"streams"`
}

// Draft is a message to send. Reply fills To and Subject from the original when they are empty.
type Draft struct {
	To      []jmap.Address `json:"to,omitempty"`
	Cc      []jmap.Address `json:"cc,omitempty"`
	Subject string         `json:"subject,omitempty"`
	Text    string         `json:"text"`
}

// Mail is one user's mail. Create it per caller with New; it is not safe for concurrent use.
type Mail struct {
	c     *jmap.Client
	acct  string
	boxes map[string]string // mailbox key → id
	names map[string]string // mailbox id → name, the fallback Sieve files into when an id is gone
	sieve sieveScript
}

// New wraps a JMAP client bound to one user's access token.
func New(c *jmap.Client) *Mail { return &Mail{c: c} }

var summaryProps = []string{"id", "threadId", "receivedAt", "from", "subject", "preview", "keywords"}

type email struct {
	ID         string          `json:"id"`
	ThreadID   string          `json:"threadId"`
	ReceivedAt time.Time       `json:"receivedAt"`
	From       []jmap.Address  `json:"from"`
	To         []jmap.Address  `json:"to"`
	Cc         []jmap.Address  `json:"cc"`
	ReplyTo    []jmap.Address  `json:"replyTo"`
	Subject    string          `json:"subject"`
	Preview    string          `json:"preview"`
	Keywords   map[string]bool `json:"keywords"`
	MailboxIDs map[string]bool `json:"mailboxIds"`
	MessageID  []string        `json:"messageId"`
	InReplyTo  []string        `json:"inReplyTo"`
	References []string        `json:"references"`
	TextBody   []struct {
		PartID string `json:"partId"`
	} `json:"textBody"`
	BodyValues map[string]struct {
		Value string `json:"value"`
	} `json:"bodyValues"`
	Attachments []struct {
		BlobID string `json:"blobId"`
		Name   string `json:"name"`
		Type   string `json:"type"`
		Size   int64  `json:"size"`
	} `json:"attachments"`
}

// list turns JMAP's null for an absent header into an empty list, as the API schema promises.
func list[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

func (e email) summary() Summary {
	return Summary{ID: e.ID, ThreadID: e.ThreadID, ReceivedAt: e.ReceivedAt, From: list(e.From),
		Subject: e.Subject, Preview: e.Preview, Unread: !e.Keywords["$seen"]}
}

// List returns a page of the stream, newest first.
func (m *Mail) List(ctx context.Context, s Stream, p Page) ([]Summary, error) {
	key, ok := mailboxOf[s]
	if !ok {
		return nil, fmt.Errorf("%w: unknown stream %q", ErrInvalid, s)
	}
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	return m.query(ctx, map[string]any{"inMailbox": m.boxes[key]}, p)
}

// Search runs a full-text search over all mail, newest first.
func (m *Mail) Search(ctx context.Context, q string, p Page) ([]Summary, error) {
	if strings.TrimSpace(q) == "" {
		return nil, fmt.Errorf("%w: empty search query", ErrInvalid)
	}
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	return m.query(ctx, map[string]any{"text": q}, p)
}

func (m *Mail) query(ctx context.Context, filter map[string]any, p Page) ([]Summary, error) {
	if p.Limit < 1 || p.Offset < 0 {
		return nil, fmt.Errorf("%w: page needs limit ≥ 1 and offset ≥ 0", ErrInvalid)
	}
	res, err := m.c.Call(ctx,
		jmap.Invocation{"Email/query", map[string]any{
			"accountId": m.acct, "filter": filter, "position": p.Offset, "limit": p.Limit,
			"sort": []any{map[string]any{"property": "receivedAt", "isAscending": false}},
		}, "0"},
		jmap.Invocation{"Email/get", map[string]any{
			"accountId": m.acct, "properties": summaryProps,
			"#ids": map[string]any{"resultOf": "0", "name": "Email/query", "path": "/ids"},
		}, "1"})
	if err != nil {
		return nil, err
	}
	var g struct {
		List []email `json:"list"`
	}
	if err := decode(res[1], &g); err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(g.List))
	for _, e := range g.List {
		out = append(out, e.summary())
	}
	return out, nil
}

// Read returns one message with its text body and attachment metadata.
func (m *Mail) Read(ctx context.Context, id string) (Message, error) {
	if err := m.ensure(ctx); err != nil {
		return Message{}, err
	}
	e, err := m.get(ctx, id, slices.Concat(summaryProps, []string{"to", "cc", "replyTo", "mailboxIds", "messageId",
		"inReplyTo", "references", "textBody", "bodyValues", "attachments"}))
	if err != nil {
		return Message{}, err
	}
	msg := Message{Summary: e.summary(), To: list(e.To), Cc: list(e.Cc), ReplyTo: list(e.ReplyTo),
		MessageID: list(e.MessageID), InReplyTo: list(e.InReplyTo), References: list(e.References),
		Attachments: []Attachment{}, Streams: []Stream{}}
	var text []string
	for _, p := range e.TextBody {
		text = append(text, e.BodyValues[p.PartID].Value)
	}
	msg.Text = strings.Join(text, "\n")
	for _, a := range e.Attachments {
		msg.Attachments = append(msg.Attachments, Attachment(a))
	}
	for _, s := range Streams {
		if e.MailboxIDs[m.boxes[mailboxOf[s]]] {
			msg.Streams = append(msg.Streams, s)
		}
	}
	return msg, nil
}

func (m *Mail) get(ctx context.Context, id string, props []string) (email, error) {
	res, err := m.c.Call(ctx, jmap.Invocation{"Email/get", map[string]any{
		"accountId": m.acct, "ids": []string{id}, "properties": props, "fetchTextBodyValues": true,
	}, "0"})
	if err != nil {
		return email{}, err
	}
	var g struct {
		List []email `json:"list"`
	}
	if err := decode(res[0], &g); err != nil {
		return email{}, err
	}
	if len(g.List) == 0 {
		return email{}, ErrNotFound
	}
	return g.List[0], nil
}

// ReplyLater adds the message to Reply Later (on) or takes it out; it stays in its stream.
func (m *Mail) ReplyLater(ctx context.Context, id string, on bool) error {
	return m.mark(ctx, id, mailboxOf[ReplyLater], on)
}

// SetAside adds the message to Set Aside (on) or takes it out; it stays in its stream.
func (m *Mail) SetAside(ctx context.Context, id string, on bool) error {
	return m.mark(ctx, id, mailboxOf[SetAside], on)
}

func (m *Mail) mark(ctx context.Context, id, key string, on bool) error {
	if err := m.ensure(ctx); err != nil {
		return err
	}
	var v any // JMAP removes a patched key whose value is null
	if on {
		v = true
	}
	return m.update(ctx, map[string]map[string]any{id: {"mailboxIds/" + m.boxes[key]: v}})
}

// update applies Email/set patches and maps the first failure.
func (m *Mail) update(ctx context.Context, patches map[string]map[string]any) error {
	if len(patches) == 0 {
		return nil
	}
	res, err := m.c.Call(ctx, jmap.Invocation{"Email/set", map[string]any{"accountId": m.acct, "update": patches}, "0"})
	if err != nil {
		return err
	}
	var s setResult
	if err := decode(res[0], &s); err != nil {
		return err
	}
	return s.err()
}

type setError struct {
	Type string `json:"type"`
}

type setResult struct {
	Created      map[string]struct{ ID string } `json:"created"`
	NotCreated   map[string]setError            `json:"notCreated"`
	NotUpdated   map[string]setError            `json:"notUpdated"`
	NotDestroyed map[string]setError            `json:"notDestroyed"`
}

// err turns the first set failure into an error; it carries the type only, never a description.
func (s setResult) err() error {
	for _, m := range []map[string]setError{s.NotCreated, s.NotUpdated, s.NotDestroyed} {
		for _, e := range m {
			if e.Type == "notFound" {
				return ErrNotFound
			}
			return fmt.Errorf("%w: %s", jmap.ErrServer, e.Type)
		}
	}
	return nil
}

func decode(raw json.RawMessage, out any) error {
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%w: invalid JSON", jmap.ErrServer)
	}
	return nil
}
