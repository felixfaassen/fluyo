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
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// ErrNotFound means the message does not exist for this user.
var ErrNotFound = errors.New("not found")

// ErrInvalid is a mistake in the caller's input; its message is safe to show.
var ErrInvalid = errors.New("invalid input")

// ErrForbidden means the mail server refused the call for this token's permissions.
var ErrForbidden = errors.New("forbidden")

// Stream is a triage view, each backed by one mailbox.
type Stream string

// The streams.
const (
	Inbox      Stream = "inbox"
	NewSenders Stream = "newsenders"
	Updates    Stream = "updates"
	Receipts   Stream = "receipts"
	ToReply    Stream = "toreply"
	Keep       Stream = "keep"
	Remind     Stream = "remind"
)

// Streams lists every stream, in display order.
var Streams = []Stream{Inbox, NewSenders, Updates, Receipts, ToReply, Keep, Remind}

// Mailbox keys: a role for the standard mailboxes, the folder name for Fluyo's own.
const (
	roleInbox  = "inbox"
	roleTrash  = "trash"
	roleSent   = "sent"
	roleDrafts = "drafts"
)

// mailboxOf maps a stream to its mailbox key.
var mailboxOf = map[Stream]string{
	Inbox: roleInbox, NewSenders: "New senders", Updates: "Updates", Receipts: "Receipts",
	ToReply: "To reply", Keep: "Keep", Remind: "Remind me",
}

// Page selects a slice of a newest-first list.
type Page struct {
	Offset int
	Limit  int
}

// Summary is one message in a list.
type Summary struct {
	ID            string         `json:"id" doc:"Message id"`
	ThreadID      string         `json:"threadId" doc:"Id of the conversation the message belongs to"`
	ReceivedAt    time.Time      `json:"receivedAt" doc:"When the message arrived"`
	From          []jmap.Address `json:"from" doc:"Sender"`
	Subject       string         `json:"subject" doc:"Subject line"`
	Preview       string         `json:"preview" doc:"Start of the text body, at most 256 characters"`
	Unread        bool           `json:"unread" doc:"True until the message is read; in a list by conversation, while any message of the conversation is unread"`
	HasAttachment bool           `json:"hasAttachment" doc:"True when the message has an attachment; in a list by conversation, when any message of the conversation has one"`
	RemindAt      *time.Time     `json:"remindAt,omitempty" doc:"When a message in Remind me comes back to the Inbox"`
	Back          bool           `json:"back,omitempty" doc:"True for a message Remind me brought back to the Inbox, until it is marked seen"`
	// Count and Participants are set in a list by conversation only.
	Count        int            `json:"count,omitempty" doc:"List by conversation: the number of messages in the conversation, the user's own replies included"`
	Participants []jmap.Address `json:"participants,omitempty" doc:"List by conversation: the senders in the conversation, oldest first, the user's own replies left out"`
	// In, Folder, Piles and Matches are set in search results only.
	In      string   `json:"in,omitempty" doc:"Search: where the message is: a stream (inbox, newsenders, updates, receipts, remind, or toreply or keep when it is in no stream), archive, trash, spam, sent or folder"`
	Folder  string   `json:"folder,omitempty" doc:"Search: the folder's name when in is folder"`
	Piles   []Stream `json:"piles,omitempty" doc:"Search: the piles it is on, toreply and keep; in the Archive or the trash the piles Restore puts it back on"`
	Matches []string `json:"matches,omitempty" doc:"Search: the names of the message's attachments that hold a searched word"`
}

// Attachment is the metadata of one attachment.
type Attachment struct {
	BlobID string `json:"blobId" doc:"Id of the attachment's content"`
	Name   string `json:"name" doc:"File name"`
	Type   string `json:"type" doc:"Media type, e.g. application/pdf"`
	Size   int64  `json:"size" doc:"Size in bytes"`
}

// Message is one message with its headers, text body and attachment metadata.
type Message struct {
	Summary
	To          []jmap.Address `json:"to" doc:"Recipients"`
	Cc          []jmap.Address `json:"cc" doc:"Recipients in copy"`
	ReplyTo     []jmap.Address `json:"replyTo" doc:"Where the sender wants replies to go; empty means to the sender"`
	MessageID   []string       `json:"messageId" doc:"Message-ID header"`
	InReplyTo   []string       `json:"inReplyTo" doc:"Message-ID of the message this one answers"`
	References  []string       `json:"references" doc:"Message-IDs of the conversation so far"`
	Text        string         `json:"text" doc:"Text body"`
	Attachments []Attachment   `json:"attachments" doc:"Attachment metadata; the content is not included"`
	Streams     []Stream       `json:"streams" doc:"Streams the message is in: inbox, newsenders, updates, receipts, toreply, keep or remind"`
}

// Draft is a message to send. Reply fills To and Subject from the original when they are empty.
type Draft struct {
	To      []jmap.Address `json:"to,omitempty" doc:"Recipients; required for a new message, a reply defaults to the original's Reply-To or From"`
	Cc      []jmap.Address `json:"cc,omitempty" doc:"Recipients in copy, visible to every recipient"`
	Bcc     []jmap.Address `json:"bcc,omitempty" doc:"Blind copy: they get the message, and no recipient sees their address"`
	Subject string         `json:"subject,omitempty" doc:"Subject line; a reply defaults to Re: and the original subject"`
	Text    string         `json:"text,omitempty" doc:"Message text, plain; may be empty, for a draft just started or a message that only carries files"`
	All     bool           `json:"all,omitempty" doc:"Reply only: answer everyone in the conversation. An empty To becomes the original's Reply-To or From and its To, an empty Cc its Cc, your own addresses left out"`
	// Attachments and DraftID are what New message adds to a message (#67).
	Attachments []Attachment `json:"attachments,omitempty" maxItems:"100" doc:"Files to send, each by blobId: one upload-attachment returned, or an attachment of a message you can read (read-message lists them)"`
	DraftID     string       `json:"draft,omitempty" maxLength:"255" doc:"The saved draft this comes from: save-draft replaces it with this version, sending removes it from Drafts once the message is sent"`
	// Sign is the person's choice for this one message; nil follows their setting.
	Sign *bool `json:"signature,omitempty" doc:"false: send this message without the signature; true: with it; absent: as you set it (add to new messages, add to replies and forwards). A saved draft keeps the choice"`
	// Signature is the rendered signature the server adds when it sends; a client cannot set it.
	Signature string `json:"-"`
	// SignatureHTML is the rendered HTML signature (#80), its pictures as cid:; with it the
	// message goes out as HTML and plain text. Pictures are those the HTML points at.
	SignatureHTML string    `json:"-"`
	Pictures      []Picture `json:"-"`
	// Blocks are parts of Text the HTML part shows as HTML of their own, such as offered times as
	// buttons; with one the message goes out as HTML and plain text. The server sets them.
	Blocks []Block `json:"-"`

	html  string   // the HTML part, set while sending
	blobs []string // the uploaded Pictures, in order
}

// Block is a part of a message's text, as written, and the HTML the HTML part shows in its place.
type Block struct {
	Text, HTML string
}

// Picture is a picture of the signature, sent inside the message as cid:CID: a PNG, JPEG or GIF of
// at most MaxLogo bytes.
type Picture struct {
	CID  string
	Data []byte
	Type string
}

// Mail is one user's mail. Create it per caller with New; it is not safe for concurrent use.
type Mail struct {
	c     *jmap.Client
	acct  string
	boxes map[string]string // mailbox key → id
	names map[string]string // mailbox id → name, the fallback Sieve files into when an id is gone
	sieve sieveScript
	// stories keeps the splits of newsletters; nil splits every time and keeps none.
	stories *StoryStore
}

// New wraps a JMAP client bound to one user's access token.
func New(c *jmap.Client) *Mail { return &Mail{c: c} }

var summaryProps = []string{"id", "threadId", "receivedAt", "from", "subject", "preview", "keywords", "hasAttachment"}

type email struct {
	ID            string          `json:"id"`
	BlobID        string          `json:"blobId"`
	ThreadID      string          `json:"threadId"`
	ReceivedAt    time.Time       `json:"receivedAt"`
	From          []jmap.Address  `json:"from"`
	To            []jmap.Address  `json:"to"`
	Cc            []jmap.Address  `json:"cc"`
	Bcc           []jmap.Address  `json:"bcc"`
	ReplyTo       []jmap.Address  `json:"replyTo"`
	Subject       string          `json:"subject"`
	Preview       string          `json:"preview"`
	Keywords      map[string]bool `json:"keywords"`
	HasAttachment bool            `json:"hasAttachment"`
	MailboxIDs    map[string]bool `json:"mailboxIds"`
	MessageID     []string        `json:"messageId"`
	InReplyTo     []string        `json:"inReplyTo"`
	References    []string        `json:"references"`
	TextBody      []struct {
		PartID string `json:"partId"`
		Type   string `json:"type"`
	} `json:"textBody"`
	BodyValues map[string]struct {
		Value string `json:"value"`
	} `json:"bodyValues"`
	Attachments []mailPart `json:"attachments"`
}

// mailPart is a part JMAP lists under attachments. An inline picture with a Content-ID belongs to
// the HTML layout, such as a signature's logo: it is no file of the message.
type mailPart struct {
	Attachment
	Disposition string `json:"disposition"`
	CID         string `json:"cid"`
}

// list turns JMAP's null for an absent header into an empty list, as the API schema promises.
func list[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

func (e email) summary() Summary {
	s := Summary{ID: e.ID, ThreadID: e.ThreadID, ReceivedAt: e.ReceivedAt, From: list(e.From),
		Subject: e.Subject, Preview: e.Preview, Unread: !e.Keywords["$seen"], HasAttachment: e.HasAttachment, Back: e.Keywords[back] && !e.Keywords["$seen"]}
	if at, ok := remindAt(e.Keywords); ok {
		s.RemindAt = &at
	}
	return s
}

// List returns a page of the stream by conversation, newest first: one item per conversation,
// the newest of its messages in the stream, with the count, the participants and the unread
// state of the whole conversation. A new message in a conversation puts it on top.
func (m *Mail) List(ctx context.Context, s Stream, p Page) ([]Summary, error) {
	box, err := m.streamBox(ctx, s)
	if err != nil {
		return nil, err
	}
	return m.listBox(ctx, box, p)
}

// listBox lists mailbox box by conversation. In the trash a conversation counts its messages
// there; elsewhere its visible ones.
func (m *Mail) listBox(ctx context.Context, box string, p Page) ([]Summary, error) {
	if err := valid(p); err != nil {
		return nil, err
	}
	if box == "" { // an Archive that does not exist yet
		return []Summary{}, nil
	}
	res, err := m.c.Call(ctx,
		jmap.Invocation{"Email/query", map[string]any{
			"accountId": m.acct, "filter": map[string]any{"inMailbox": box}, "collapseThreads": true,
			"position": p.Offset, "limit": p.Limit,
			"sort": []any{map[string]any{"property": "receivedAt", "isAscending": false}},
		}, "0"},
		jmap.Invocation{"Email/get", map[string]any{
			"accountId": m.acct, "properties": summaryProps,
			"#ids": map[string]any{"resultOf": "0", "name": "Email/query", "path": "/ids"},
		}, "1"})
	if err != nil {
		return nil, err
	}
	var top struct {
		List []email `json:"list"`
	}
	if err := decode(res[1], &top); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(top.List))
	for _, e := range top.List {
		ids = append(ids, e.ThreadID)
	}
	byThread, err := m.threads(ctx, ids, threadProps)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(top.List))
	for _, e := range top.List {
		out = append(out, m.conversation(e.summary(), byThread[e.ThreadID], box == m.boxes[roleTrash]))
	}
	return out, nil
}

// ListMessages returns a page of the stream message by message, newest first.
func (m *Mail) ListMessages(ctx context.Context, s Stream, p Page) ([]Summary, error) {
	box, err := m.streamBox(ctx, s)
	if err != nil {
		return nil, err
	}
	if box == "" {
		return []Summary{}, valid(p)
	}
	return m.query(ctx, map[string]any{"inMailbox": box}, p)
}

func (m *Mail) streamBox(ctx context.Context, s Stream) (string, error) {
	key, ok := mailboxOf[s]
	if !ok && s != ArchiveBox && s != TrashBox {
		return "", fmt.Errorf("%w: unknown stream %q", ErrInvalid, s)
	}
	if err := m.ensure(ctx); err != nil {
		return "", err
	}
	switch s {
	case TrashBox:
		return m.boxes[roleTrash], nil
	case ArchiveBox:
		if id := m.boxes["archive"]; id != "" {
			return id, nil
		}
		return m.boxes[archiveName], nil
	}
	return m.boxes[key], nil
}

func valid(p Page) error {
	if p.Limit < 1 || p.Offset < 0 {
		return fmt.Errorf("%w: page needs limit ≥ 1 and offset ≥ 0", ErrInvalid)
	}
	return nil
}

// threadProps are what conversation and the triage of a conversation read of each message.
var threadProps = []string{"id", "blobId", "threadId", "receivedAt", "from", "keywords", "mailboxIds", "hasAttachment"}

// conversation fills in what s, the newest message of a conversation in a list, says about the
// whole conversation in msgs: the count, the participants, whether any of it is unread and whether
// any of it, the user's own replies included, has an attachment. In
// the trash (trashed) the conversation is its messages there.
func (m *Mail) conversation(s Summary, msgs []email, trashed bool) Summary {
	slices.SortStableFunc(msgs, func(a, b email) int { return a.ReceivedAt.Compare(b.ReceivedAt) })
	seen := map[string]bool{}
	for _, e := range msgs {
		if trashed != e.MailboxIDs[m.boxes[roleTrash]] || e.Keywords["$draft"] {
			continue
		}
		s.Count++
		s.HasAttachment = s.HasAttachment || e.HasAttachment
		if m.sentOnly(e) {
			continue
		}
		s.Unread = s.Unread || !e.Keywords["$seen"]
		for _, a := range e.From {
			if k := strings.ToLower(a.Email); !seen[k] {
				seen[k] = true
				s.Participants = append(s.Participants, a)
			}
		}
	}
	if s.Count == 0 { // the thread could not be read: the message alone
		s.Count = 1
	}
	if len(s.Participants) == 0 {
		s.Participants = list(s.From)
	}
	return s
}

// visible is a message the conversation shows: no draft, not in the trash.
func (m *Mail) visible(e email) bool {
	return !e.Keywords["$draft"] && !e.MailboxIDs[m.boxes[roleTrash]]
}

// sentOnly is the user's own sent message, in the Sent folder and nowhere else.
func (m *Mail) sentOnly(e email) bool {
	return len(e.MailboxIDs) == 1 && e.MailboxIDs[m.boxes[roleSent]]
}

// received is a message of the conversation that triage acts on: visible and not the user's own.
func (m *Mail) received(e email) bool { return m.visible(e) && !m.sentOnly(e) }

// threadOf returns every message of the conversation message id belongs to.
func (m *Mail) threadOf(ctx context.Context, id string) ([]email, error) {
	res, err := m.c.Call(ctx,
		jmap.Invocation{"Email/get", map[string]any{"accountId": m.acct, "ids": []string{id}, "properties": []string{"threadId"}}, "0"})
	if err != nil {
		return nil, err
	}
	var g struct {
		List []email `json:"list"`
	}
	if err := decode(res[0], &g); err != nil {
		return nil, err
	}
	if len(g.List) == 0 {
		return nil, ErrNotFound
	}
	t := g.List[0].ThreadID
	byThread, err := m.threads(ctx, []string{t}, threadProps)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(byThread[t], func(e email) bool { return e.ID == id }) {
		return nil, ErrNotFound
	}
	return byThread[t], nil
}

// threads returns every message of the conversations ids, by thread id. A conversation can hold
// more messages than a server takes ids in one get call (maxObjectsInGet), so the ids go in batches.
func (m *Mail) threads(ctx context.Context, ids, props []string) (map[string][]email, error) {
	var emailIDs []string
	for chunk := range slices.Chunk(ids, batch) {
		res, err := m.c.Call(ctx, jmap.Invocation{"Thread/get", map[string]any{"accountId": m.acct, "ids": chunk}, "0"})
		if err != nil {
			return nil, err
		}
		var g struct {
			List []struct {
				EmailIDs []string `json:"emailIds"`
			} `json:"list"`
		}
		if err := decode(res[0], &g); err != nil {
			return nil, err
		}
		for _, t := range g.List {
			emailIDs = append(emailIDs, t.EmailIDs...)
		}
	}
	msgs, err := m.emails(ctx, emailIDs, props)
	if err != nil {
		return nil, err
	}
	out := map[string][]email{}
	for _, e := range msgs {
		out[e.ThreadID] = append(out[e.ThreadID], e)
	}
	return out, nil
}

// callsPerRequest is Stalwart's default maxCallsInRequest.
const callsPerRequest = 16

// emails gets the messages ids, a batch per get call and up to callsPerRequest calls per request:
// Stalwart rate-limits requests per account, so fewer requests keep a search typed fast within it.
func (m *Mail) emails(ctx context.Context, ids, props []string) ([]email, error) {
	var out []email
	for group := range slices.Chunk(slices.Collect(slices.Chunk(ids, batch)), callsPerRequest) {
		calls := make([]jmap.Invocation, len(group))
		for i, chunk := range group {
			calls[i] = jmap.Invocation{"Email/get", map[string]any{"accountId": m.acct, "ids": chunk, "properties": props}, fmt.Sprint(i)}
		}
		res, err := m.c.Call(ctx, calls...)
		if err != nil {
			return nil, err
		}
		for _, r := range res {
			var g struct {
				List []email `json:"list"`
			}
			if err := decode(r, &g); err != nil {
				return nil, err
			}
			out = append(out, g.List...)
		}
	}
	return out, nil
}

func (m *Mail) query(ctx context.Context, filter map[string]any, p Page) ([]Summary, error) {
	if err := valid(p); err != nil {
		return nil, err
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

var messageProps = slices.Concat(summaryProps, []string{"to", "cc", "replyTo", "mailboxIds", "messageId",
	"inReplyTo", "references", "textBody", "bodyValues", "attachments"})

// Read returns one message with its text body and attachment metadata.
func (m *Mail) Read(ctx context.Context, id string) (Message, error) {
	if err := m.ensure(ctx); err != nil {
		return Message{}, err
	}
	e, err := m.get(ctx, id, messageProps)
	if err != nil {
		return Message{}, err
	}
	return m.message(e), nil
}

// Thread returns every message of a conversation, oldest first, the user's own sent replies
// included. Drafts and messages in the trash are left out; with trashed, only those in the trash.
func (m *Mail) Thread(ctx context.Context, id string, trashed bool) ([]Message, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	res, err := m.c.Call(ctx,
		jmap.Invocation{"Thread/get", map[string]any{"accountId": m.acct, "ids": []string{id}}, "0"},
		jmap.Invocation{"Email/get", map[string]any{
			"accountId": m.acct, "properties": messageProps, "fetchTextBodyValues": true,
			"#ids": map[string]any{"resultOf": "0", "name": "Thread/get", "path": "/list/*/emailIds"},
		}, "1"})
	if err != nil {
		return nil, err
	}
	var th struct {
		List []struct{} `json:"list"`
	}
	if err := decode(res[0], &th); err != nil {
		return nil, err
	}
	if len(th.List) == 0 {
		return nil, ErrNotFound
	}
	var g struct {
		List []email `json:"list"`
	}
	if err := decode(res[1], &g); err != nil {
		return nil, err
	}
	out := []Message{}
	for _, e := range g.List {
		if !e.Keywords["$draft"] && e.MailboxIDs[m.boxes[roleTrash]] == trashed {
			out = append(out, m.message(e))
		}
	}
	slices.SortStableFunc(out, func(a, b Message) int { return a.ReceivedAt.Compare(b.ReceivedAt) })
	return out, nil
}

// Seen marks the whole conversation of message id as seen (on), or message id alone as unseen.
// Seeing a message Remind me brought back ends its place at the top of the Inbox.
func (m *Mail) Seen(ctx context.Context, id string, on bool) error {
	if err := m.ensure(ctx); err != nil {
		return err
	}
	if !on {
		return m.update(ctx, map[string]map[string]any{id: {"keywords/$seen": nil}}) // null removes the keyword
	}
	msgs, err := m.threadOf(ctx, id)
	if err != nil {
		return err
	}
	patches := map[string]map[string]any{}
	for _, e := range msgs {
		if !e.Keywords["$seen"] || e.Keywords[back] {
			patches[e.ID] = map[string]any{"keywords/$seen": true, "keywords/" + back: nil}
		}
	}
	return m.update(ctx, patches)
}

func (m *Mail) message(e email) Message {
	msg := Message{Summary: e.summary(), To: list(e.To), Cc: list(e.Cc), ReplyTo: list(e.ReplyTo),
		MessageID: list(e.MessageID), InReplyTo: list(e.InReplyTo), References: list(e.References),
		Attachments: []Attachment{}, Streams: []Stream{}}
	msg.Text = bodyText(e)
	for _, a := range e.Attachments {
		if a.Disposition != "inline" || a.CID == "" {
			msg.Attachments = append(msg.Attachments, a.Attachment)
		}
	}
	for _, s := range Streams {
		if e.MailboxIDs[m.boxes[mailboxOf[s]]] {
			msg.Streams = append(msg.Streams, s)
		}
	}
	return msg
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

// ToReply adds the conversation of message id to To reply (on) or takes it out; it stays in its stream.
func (m *Mail) ToReply(ctx context.Context, id string, on bool) error {
	return m.pileOne(ctx, ToReply, on, time.Time{}, id)
}

// Keep adds the conversation of message id to Keep (on) or takes it out; it stays in its stream.
func (m *Mail) Keep(ctx context.Context, id string, on bool) error {
	return m.pileOne(ctx, Keep, on, time.Time{}, id)
}

func (m *Mail) pileOne(ctx context.Context, s Stream, on bool, at time.Time, id string) error {
	if err := m.ensure(ctx); err != nil {
		return err
	}
	patches, _, err := m.pilePlan(ctx, s, on, at, id)
	if err != nil {
		return err
	}
	return m.update(ctx, patches)
}

// Piles are the streams Pile puts conversations on and takes them off.
var Piles = []Stream{ToReply, Keep, Remind}

// Pile puts the conversation of each message id on pile s (on) or takes it off: To reply and
// Keep as ToReply and Keep do, Remind me as Remind (until at) and Unremind do. Each conversation
// succeeds or fails on its own, reported per id; Before holds what Undo needs for every message
// that changed.
func (m *Mail) Pile(ctx context.Context, s Stream, on bool, at time.Time, ids []string) ([]Outcome, []Before, error) {
	if !slices.Contains(Piles, s) {
		return nil, nil, fmt.Errorf("%w: %q is no pile", ErrInvalid, s)
	}
	if s == Remind && on && at.IsZero() {
		return nil, nil, fmt.Errorf("%w: a reminder needs a time", ErrInvalid)
	}
	if err := m.ensure(ctx); err != nil {
		return nil, nil, err
	}
	out, before := m.each(ctx, ids, func(id string) (map[string]map[string]any, []Before, error) {
		return m.pilePlan(ctx, s, on, at, id)
	})
	return out, before, nil
}

// pilePlan returns the patches that put the conversation of message id on pile s or take it off,
// and its messages as they were.
func (m *Mail) pilePlan(ctx context.Context, s Stream, on bool, at time.Time, id string) (map[string]map[string]any, []Before, error) {
	msgs, err := m.threadOf(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	var patches map[string]map[string]any
	switch {
	case s == Remind && on:
		patches = m.remind(msgs, id, at)
	case s == Remind:
		if patches = m.unremind(msgs); len(patches) == 0 {
			return nil, nil, fmt.Errorf("%w: the conversation is not in Remind me", ErrInvalid)
		}
	default:
		patches = m.mark(msgs, id, m.boxes[mailboxOf[s]], on)
	}
	var before []Before
	for _, e := range msgs {
		if patches[e.ID] != nil {
			before = append(before, m.before(e))
		}
	}
	return patches, before, nil
}

// mark puts every received message of the conversation in the mailbox, or takes every message
// of it out. The user's own replies stay in Sent only.
func (m *Mail) mark(msgs []email, id, box string, on bool) map[string]map[string]any {
	patches := map[string]map[string]any{}
	for _, e := range msgs {
		switch {
		case on && !e.MailboxIDs[box] && (m.received(e) || e.ID == id):
			patches[e.ID] = map[string]any{"mailboxIds/" + box: true}
		case !on && e.MailboxIDs[box]:
			patches[e.ID] = map[string]any{"mailboxIds/" + box: nil} // JMAP removes a patched key whose value is null
		}
	}
	return patches
}

// update applies Email/set patches and maps the first failure.
func (m *Mail) update(ctx context.Context, patches map[string]map[string]any) error {
	// A server caps the objects of one set call (maxObjectsInSet), so the patches go in batches.
	for ids := range slices.Chunk(slices.Sorted(maps.Keys(patches)), batch) {
		chunk := make(map[string]map[string]any, len(ids))
		for _, id := range ids {
			chunk[id] = patches[id]
		}
		res, err := m.c.Call(ctx, jmap.Invocation{"Email/set", map[string]any{"accountId": m.acct, "update": chunk}, "0"})
		if err != nil {
			return err
		}
		var s setResult
		if err := decode(res[0], &s); err != nil {
			return err
		}
		if err := s.err(); err != nil {
			return err
		}
	}
	return nil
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
