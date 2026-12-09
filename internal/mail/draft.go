package mail

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// SavedDraft is a draft in the Drafts mailbox, as New message opens it again.
type SavedDraft struct {
	ID          string         `json:"id" doc:"Draft id; save-draft replaces it, send-message sends from it"`
	SavedAt     time.Time      `json:"savedAt" doc:"When this version was saved"`
	To          []jmap.Address `json:"to" doc:"Recipients"`
	Cc          []jmap.Address `json:"cc" doc:"Recipients in copy"`
	Bcc         []jmap.Address `json:"bcc" doc:"Blind copy recipients"`
	Subject     string         `json:"subject" doc:"Subject line"`
	Text        string         `json:"text" doc:"Message text, plain"`
	Attachments []Attachment   `json:"attachments" doc:"Files attached so far"`
	Signature   *bool          `json:"signature,omitempty" doc:"The choice made for this message: false without the signature, true with it; absent: as set"`
}

// Keywords that keep a draft's signature choice, so it opens again as it was left.
const (
	kwSigned   = "$fluyo-signed"
	kwUnsigned = "$fluyo-unsigned"
)

// DraftSummary is one draft in the Drafts list.
type DraftSummary struct {
	ID      string         `json:"id" doc:"Draft id"`
	SavedAt time.Time      `json:"savedAt" doc:"When it was last saved"`
	To      []jmap.Address `json:"to" doc:"Recipients so far"`
	Subject string         `json:"subject" doc:"Subject line; may be empty"`
	Preview string         `json:"preview" doc:"Start of the text, at most 256 characters"`
}

// maxAttachments bounds the files of one message.
const maxAttachments = 100

// SaveDraft stores d in Drafts as a draft every mail app sees, and returns its id. With
// d.DraftID set, that draft goes in the same call, so Drafts holds the newest version only; a
// draft of a reply keeps its In-Reply-To and References.
func (m *Mail) SaveDraft(ctx context.Context, d Draft) (string, error) {
	if err := m.ensure(ctx); err != nil {
		return "", err
	}
	if err := validSave(d); err != nil {
		return "", err
	}
	var old email
	if d.DraftID != "" {
		var err error
		if old, err = m.draft(ctx, d.DraftID, []string{"inReplyTo", "references"}); err != nil {
			return "", err
		}
	}
	ids, err := m.identities(ctx)
	if err != nil {
		return "", err
	}
	e := m.compose(d, ids[0], old.InReplyTo, old.References)
	if d.Sign != nil {
		kw := map[bool]string{true: kwSigned, false: kwUnsigned}[*d.Sign]
		e["keywords"] = map[string]bool{"$draft": true, "$seen": true, kw: true}
	}
	if len(d.Bcc) > 0 {
		e["bcc"] = addrs(d.Bcc) // a draft keeps Bcc so it opens again whole; sending leaves it out
	}
	set := map[string]any{"accountId": m.acct, "create": map[string]any{"d": e}}
	if d.DraftID != "" {
		set["destroy"] = []string{d.DraftID}
	}
	res, err := m.c.Call(ctx, jmap.Invocation{"Email/set", set, "0"})
	if err != nil {
		return "", err
	}
	var s setResult
	if err := decode(res[0], &s); err != nil {
		return "", err
	}
	if err := s.err(); err != nil {
		return "", err
	}
	return s.Created["d"].ID, nil
}

var draftProps = []string{"id", "receivedAt", "to", "cc", "bcc", "subject", "preview", "keywords", "mailboxIds",
	"textBody", "bodyValues", "attachments"}

// ReadDraft returns the draft id to open it again.
func (m *Mail) ReadDraft(ctx context.Context, id string) (SavedDraft, error) {
	if err := m.ensure(ctx); err != nil {
		return SavedDraft{}, err
	}
	e, err := m.draft(ctx, id, draftProps)
	if err != nil {
		return SavedDraft{}, err
	}
	msg := m.message(e)
	var sign *bool
	if e.Keywords[kwSigned] || e.Keywords[kwUnsigned] {
		on := e.Keywords[kwSigned]
		sign = &on
	}
	return SavedDraft{ID: e.ID, SavedAt: e.ReceivedAt, To: msg.To, Cc: msg.Cc, Bcc: list(e.Bcc), Subject: e.Subject,
		Text: msg.Text, Attachments: msg.Attachments, Signature: sign}, nil
}

// Drafts returns a page of the Drafts mailbox, newest first.
func (m *Mail) Drafts(ctx context.Context, p Page) ([]DraftSummary, error) {
	if err := valid(p); err != nil {
		return nil, err
	}
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	out := []DraftSummary{}
	box := m.boxes[roleDrafts]
	if box == "" {
		return out, nil
	}
	res, err := m.c.Call(ctx,
		jmap.Invocation{"Email/query", map[string]any{
			"accountId": m.acct, "filter": map[string]any{"inMailbox": box, "hasKeyword": "$draft"},
			"position": p.Offset, "limit": p.Limit,
			"sort": []any{map[string]any{"property": "receivedAt", "isAscending": false}},
		}, "0"},
		jmap.Invocation{"Email/get", map[string]any{
			"accountId": m.acct, "properties": []string{"id", "receivedAt", "to", "subject", "preview"},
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
	for _, e := range g.List {
		out = append(out, DraftSummary{ID: e.ID, SavedAt: e.ReceivedAt, To: list(e.To), Subject: e.Subject, Preview: e.Preview})
	}
	return out, nil
}

// DeleteDraft removes the draft id for good: it was never sent, so there is nothing to keep.
func (m *Mail) DeleteDraft(ctx context.Context, id string) error {
	if err := m.ensure(ctx); err != nil {
		return err
	}
	if _, err := m.draft(ctx, id, nil); err != nil {
		return err
	}
	return m.destroy(ctx, id)
}

func (m *Mail) destroy(ctx context.Context, id string) error {
	res, err := m.c.Call(ctx, jmap.Invocation{"Email/set", map[string]any{"accountId": m.acct, "destroy": []string{id}}, "0"})
	if err != nil {
		return err
	}
	var s setResult
	if err := decode(res[0], &s); err != nil {
		return err
	}
	return s.err()
}

// draft gets message id with props, and only when it is a draft in Drafts: the draft calls
// destroy what they replace, so an id of any other message is not found.
func (m *Mail) draft(ctx context.Context, id string, props []string) (email, error) {
	e, err := m.get(ctx, id, append([]string{"keywords", "mailboxIds"}, props...))
	if err != nil {
		return email{}, err
	}
	if !e.Keywords["$draft"] || !e.MailboxIDs[m.boxes[roleDrafts]] {
		return email{}, ErrNotFound
	}
	return e, nil
}

// peopleScan is how many of the newest messages People reads.
const peopleScan = 500

// People returns who the user mailed with, most recent first: the senders, recipients and copies
// of their newest mail outside Junk, the trash and New senders, without their own addresses, each address once.
// shortcut: a scan of the newest 500 messages on every call, no address book; read JMAP contacts once Fluyo has them.
func (m *Mail) People(ctx context.Context) ([]jmap.Address, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	// Junk, the trash (where blocked senders' mail goes) and New senders hold no one the person chose to mail with.
	var skip []string
	for _, b := range []string{m.junkBox(), m.boxes[roleTrash], m.boxes[mailboxOf[NewSenders]]} {
		if b != "" {
			skip = append(skip, b)
		}
	}
	res, err := m.c.Call(ctx, jmap.Invocation{"Email/query", map[string]any{
		"accountId": m.acct, "limit": peopleScan, "filter": map[string]any{"inMailboxOtherThan": skip},
		"sort": []any{map[string]any{"property": "receivedAt", "isAscending": false}},
	}, "0"})
	if err != nil {
		return nil, err
	}
	var q struct {
		IDs []string `json:"ids"`
	}
	if err := decode(res[0], &q); err != nil {
		return nil, err
	}
	msgs, err := m.emails(ctx, q.IDs, []string{"id", "receivedAt", "from", "to", "cc", "keywords"})
	if err != nil {
		return nil, err
	}
	ids, err := m.identities(ctx)
	if err != nil {
		return nil, err
	}
	return correspondents(msgs, ids), nil
}

// correspondents is the addresses of msgs, newest message first, without ids' addresses and drafts.
// An address keeps the first name it shows with.
func correspondents(msgs []email, ids []identity) []jmap.Address {
	slices.SortStableFunc(msgs, func(a, b email) int { return b.ReceivedAt.Compare(a.ReceivedAt) })
	seen := map[string]int{}
	for _, i := range ids {
		seen[strings.ToLower(i.Email)] = -1
	}
	out := []jmap.Address{}
	for _, e := range msgs {
		if e.Keywords["$draft"] {
			continue
		}
		for _, a := range slices.Concat(e.From, e.To, e.Cc) {
			k := strings.ToLower(a.Email)
			switch n, ok := seen[k]; {
			case k == "":
			case !ok:
				seen[k] = len(out)
				out = append(out, a)
			case n >= 0 && out[n].Name == "":
				out[n].Name = a.Name
			}
		}
	}
	return out
}

// Upload stores a file the user attaches, up to the mail server's upload limit, and returns it as
// an attachment for a draft or a message.
func (m *Mail) Upload(ctx context.Context, name, typ string, body io.Reader) (Attachment, error) {
	if typ == "" {
		typ = "application/octet-stream" // the browser names no type for a file it does not know
	}
	a := Attachment{Name: name, Type: typ}
	if err := validAttachment(a); err != nil {
		return Attachment{}, err
	}
	id, size, err := m.c.Upload(ctx, a.Type, body)
	if err != nil {
		return Attachment{}, err
	}
	a.BlobID, a.Size = id, size
	return a, nil
}

// MaxUpload is the largest file Upload takes, in bytes.
func (m *Mail) MaxUpload(ctx context.Context) (int64, error) { return m.c.MaxUpload(ctx) }

// validSave checks what a draft may not hold even unfinished; recipients may be missing.
func validSave(d Draft) error {
	if n := len(recipients(d)); n > maxRecipients {
		return fmt.Errorf("%w: a message has at most %d recipients", ErrInvalid, maxRecipients)
	}
	if strings.ContainsAny(d.Subject, "\r\n") {
		return fmt.Errorf("%w: subject must be one line", ErrInvalid)
	}
	return validAttachments(d.Attachments)
}

func validAttachments(l []Attachment) error {
	if len(l) > maxAttachments {
		return fmt.Errorf("%w: a message has at most %d attachments", ErrInvalid, maxAttachments)
	}
	for _, a := range l {
		if a.BlobID == "" {
			return fmt.Errorf("%w: attachment %q has no blobId", ErrInvalid, a.Name)
		}
		if err := validAttachment(a); err != nil {
			return err
		}
	}
	return nil
}

func validAttachment(a Attachment) error {
	if a.Name == "" || len(a.Name) > 255 || strings.ContainsAny(a.Name, "\r\n/\\") {
		return fmt.Errorf("%w: an attachment needs a file name of one line, without slashes, at most 255 bytes", ErrInvalid)
	}
	if a.Type == "" || strings.ContainsAny(a.Type, "\r\n") || !strings.Contains(a.Type, "/") {
		return fmt.Errorf("%w: attachment %q needs a media type such as application/pdf", ErrInvalid, a.Name)
	}
	return nil
}
