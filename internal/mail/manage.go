package mail

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// Action is a change to whole conversations, as a mail client's toolbar makes it.
type Action string

// The actions.
const (
	Archive Action = "archive" // to the Archive folder, out of every stream and pile
	Delete  Action = "delete"  // to the trash
	Spam    Action = "spam"    // to the Junk folder; the decision on the sender stays as it is
	Unread  Action = "unread"  // every received message unread
	Move    Action = "move"    // to a folder, out of every stream and pile
	Restore Action = "restore" // from the Archive, the trash or Junk back to the sender's stream
)

// Actions lists every action.
var Actions = []Action{Archive, Delete, Spam, Unread, Move, Restore}

// The lists outside the streams: list-stream reads them too.
const (
	ArchiveBox Stream = "archive"
	TrashBox   Stream = "trash"
)

// Pile keywords remember the piles a conversation was on while it is out of every stream, so
// Restore puts it back on them.
var pileMarks = map[string]string{mailboxOf[ToReply]: "$fluyo-toreply", mailboxOf[Keep]: "$fluyo-keep"}

// Before is a message as it was before an action: Undo with it puts the message back.
type Before struct {
	ID         string     `json:"id" doc:"Message id"`
	MailboxIDs []string   `json:"mailboxIds" doc:"The mailboxes the message was in"`
	Seen       bool       `json:"seen" doc:"Whether the message was read"`
	Marks      []string   `json:"marks,omitempty" doc:"The pile keywords the message had ($fluyo-toreply, $fluyo-keep): the piles Restore puts it back on"`
	Remind     *time.Time `json:"remind,omitempty" doc:"When the message was due back from Remind me, if it had a reminder"`
}

// Outcome is what an action did to one conversation of a selection.
type Outcome struct {
	ID    string `json:"id" doc:"The message id as given"`
	Error string `json:"error,omitempty" doc:"Empty when the conversation changed; else why not: not found, why restore refused it, the mail server could not change it, or not tried (after a server failure)"`
}

// Folder is a mailbox a person can see and move mail to.
type Folder struct {
	ID   string `json:"id" doc:"Mailbox id; list-folder lists it, move takes it as folder"`
	Name string `json:"name" doc:"Name, as every mail client shows it"`
	Role string `json:"role,omitempty" doc:"archive, trash, junk or inbox for those; empty for a folder a person made"`
}

// Manage applies action a to the conversation of each message id; folder is the target of Move.
// Each conversation succeeds or fails on its own, reported per id; Before holds what Undo needs
// for every message that changed.
func (m *Mail) Manage(ctx context.Context, a Action, ids []string, folder string) ([]Outcome, []Before, error) {
	if !slices.Contains(Actions, a) {
		return nil, nil, fmt.Errorf("%w: unknown action %q", ErrInvalid, a)
	}
	if err := m.ensure(ctx); err != nil {
		return nil, nil, err
	}
	var target string
	var err error
	switch a {
	case Archive:
		target, err = m.special(ctx, "archive", archiveName)
	case Spam:
		target, err = m.special(ctx, "junk", "Junk")
	case Delete:
		target = m.boxes[roleTrash]
	case Move:
		if _, ok := m.names[folder]; !ok || m.own()[folder] {
			return nil, nil, fmt.Errorf("%w: folder must be the id of a mailbox from list-folders", ErrInvalid)
		}
		target = folder
	}
	if err != nil {
		return nil, nil, err
	}
	var st senders
	if a == Restore {
		st = parseState(m.sieve.text)
	}
	outcomes, befores := m.each(ctx, ids, func(id string) (map[string]map[string]any, []Before, error) {
		return m.plan(ctx, a, id, target, st)
	})
	return outcomes, befores, nil
}

// each plans and applies the change to the conversation of each id on its own, reported per id;
// the Before list holds every message that changed.
func (m *Mail) each(ctx context.Context, ids []string, plan func(id string) (map[string]map[string]any, []Before, error)) ([]Outcome, []Before) {
	outcomes := make([]Outcome, 0, len(ids))
	befores := []Before{}
	stop := false
	for _, id := range ids {
		o := Outcome{ID: id}
		if stop {
			o.Error = "not tried"
			outcomes = append(outcomes, o)
			continue
		}
		patches, before, err := plan(id)
		if err == nil {
			err = m.update(ctx, patches)
			befores = append(befores, before...) // Email/set changes each message on its own: some may have moved
		}
		// Every error stays on its own id, so the undo list of what already changed always reaches the caller.
		switch {
		case errors.Is(err, ErrNotFound):
			o.Error = "not found"
		case errors.Is(err, ErrInvalid):
			o.Error = strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")
		case err != nil:
			o.Error = "the mail server could not change it"
			stop = true // the server failed: the rest waits for a retry
		}
		outcomes = append(outcomes, o)
	}
	return outcomes, befores
}

// plan returns the patches action a makes to the conversation of message id, and the messages
// as they were.
func (m *Mail) plan(ctx context.Context, a Action, id, target string, st senders) (map[string]map[string]any, []Before, error) {
	msgs, err := m.threadOf(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	trash := m.boxes[roleTrash]
	from := ""
	if a == Restore {
		// The mailbox the named message sits in is the list it is restored from.
		for _, e := range msgs {
			if e.ID == id {
				from = m.outOf(e)
			}
		}
		if from == "" {
			return nil, nil, fmt.Errorf("%w: restore takes a message in the Archive, the trash or Junk", ErrInvalid)
		}
	}
	patches := map[string]map[string]any{}
	var before []Before
	for _, e := range msgs {
		if e.Keywords["$draft"] || m.sentOnly(e) {
			continue // the user's own replies stay in Sent
		}
		var p map[string]any
		switch a {
		case Unread:
			if !e.MailboxIDs[trash] && e.Keywords["$seen"] {
				p = map[string]any{"keywords/$seen": nil}
			}
		case Restore:
			if e.MailboxIDs[from] {
				p = m.back(e, st)
			}
		default:
			if q := m.out(e, target); !e.MailboxIDs[trash] && !maps.Equal(q["mailboxIds"].(map[string]bool), e.MailboxIDs) {
				p = q
			}
		}
		if p != nil {
			patches[e.ID] = p
			before = append(before, m.before(e))
		}
	}
	return patches, before, nil
}

// outOf returns the mailbox of e that Restore takes it from: the trash, the Archive or Junk.
func (m *Mail) outOf(e email) string {
	for _, k := range []string{roleTrash, "archive", archiveName, "junk", "Junk"} {
		if id := m.boxes[k]; id != "" && e.MailboxIDs[id] {
			return id
		}
	}
	return ""
}

// out moves e into target alone, its Sent copy kept, and marks the piles it leaves.
func (m *Mail) out(e email, target string) map[string]any {
	boxes := map[string]bool{target: true}
	if e.MailboxIDs[m.boxes[roleSent]] {
		boxes[m.boxes[roleSent]] = true
	}
	p := map[string]any{"mailboxIds": boxes}
	for key, kw := range pileMarks {
		if e.MailboxIDs[m.boxes[key]] {
			p["keywords/"+kw] = true
		}
	}
	return p
}

// back moves e to its sender's stream and onto the piles it left.
func (m *Mail) back(e email, st senders) map[string]any {
	boxes := map[string]bool{m.boxes[m.streamOf(e, st)]: true}
	if e.MailboxIDs[m.boxes[roleSent]] {
		boxes[m.boxes[roleSent]] = true
	}
	p := map[string]any{"mailboxIds": boxes, "keywords/" + blocked: nil}
	for key, kw := range pileMarks {
		if e.Keywords[kw] {
			boxes[m.boxes[key]] = true
			p["keywords/"+kw] = nil
		}
	}
	return p
}

// streamOf is the mailbox key of the stream the decision on e's sender files it into: Updates,
// Receipts, or the Inbox for in, block and no decision (restoring is a decision to see it).
func (m *Mail) streamOf(e email, st senders) string {
	for _, a := range e.From {
		addr := strings.ToLower(a.Email)
		d := st.decision(addr)
		if d == "" {
			d = st.decision("@" + addr[strings.LastIndexByte(addr, '@')+1:])
		}
		switch d {
		case DecideUpdates:
			return mailboxOf[Updates]
		case DecideReceipts:
			return mailboxOf[Receipts]
		}
	}
	return roleInbox
}

func (m *Mail) before(e email) Before {
	b := Before{ID: e.ID, MailboxIDs: slices.Sorted(maps.Keys(e.MailboxIDs)), Seen: e.Keywords["$seen"]}
	for _, kw := range slices.Sorted(maps.Values(pileMarks)) {
		if e.Keywords[kw] {
			b.Marks = append(b.Marks, kw)
		}
	}
	if at, ok := remindAt(e.Keywords); ok {
		b.Remind = &at
	}
	return b
}

// maxUndo bounds the messages one Undo puts back.
const maxUndo = 10000

// Undo puts messages back as Before says they were: in those mailboxes, read or unread, with
// those pile marks and that reminder. A message that is gone fails the undo; the batches before
// its batch stay applied.
func (m *Mail) Undo(ctx context.Context, before []Before) error {
	if len(before) > maxUndo {
		return fmt.Errorf("%w: at most %d messages per undo", ErrInvalid, maxUndo)
	}
	if err := m.ensure(ctx); err != nil {
		return err
	}
	// The reminder a message has now is a keyword with its time in it: read it to take it away.
	ids := make([]string, len(before))
	for i, b := range before {
		ids[i] = b.ID
	}
	now, err := m.emails(ctx, ids, []string{"id", "keywords"})
	if err != nil {
		return err
	}
	keywords := map[string]map[string]bool{}
	for _, e := range now {
		keywords[e.ID] = e.Keywords
	}
	patches := map[string]map[string]any{}
	for _, b := range before {
		if _, ok := patches[b.ID]; ok {
			continue // the first entry is the oldest state: a later one was taken after the first change
		}
		if len(b.MailboxIDs) == 0 {
			return fmt.Errorf("%w: %s has no mailboxes", ErrInvalid, b.ID)
		}
		boxes := map[string]bool{}
		for _, id := range b.MailboxIDs {
			if _, ok := m.names[id]; !ok {
				return fmt.Errorf("%w: no mailbox %q", ErrInvalid, id)
			}
			boxes[id] = true
		}
		p := map[string]any{"mailboxIds": boxes, "keywords/$seen": nil}
		if b.Seen {
			p["keywords/$seen"] = true
		}
		for _, kw := range pileMarks {
			p["keywords/"+kw] = nil
		}
		for _, kw := range b.Marks {
			if !slices.Contains(slices.Collect(maps.Values(pileMarks)), kw) {
				return fmt.Errorf("%w: %q is no pile mark", ErrInvalid, kw)
			}
			p["keywords/"+kw] = true
		}
		dropRemind(p, keywords[b.ID])
		if b.Remind != nil {
			p["keywords/"+remindPrefix+strconv.FormatInt(b.Remind.Unix(), 10)] = true
		}
		patches[b.ID] = p
	}
	err = m.update(ctx, patches)
	if errors.Is(err, ErrNotFound) {
		// shortcut: one message gone (emptied from the trash) fails its batch; undo per message if that shows up.
		return fmt.Errorf("%w: a message is gone, emptied from the trash", ErrNotFound)
	}
	return err
}

// DeleteMessage moves message id alone to the trash, the user's own reply too.
func (m *Mail) DeleteMessage(ctx context.Context, id string) ([]Before, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	e, err := m.get(ctx, id, []string{"id", "mailboxIds", "keywords"})
	if err != nil {
		return nil, err
	}
	trash := m.boxes[roleTrash]
	if e.MailboxIDs[trash] {
		return []Before{}, nil
	}
	p := m.out(e, trash)
	p["mailboxIds"] = map[string]bool{trash: true}
	if err := m.update(ctx, map[string]map[string]any{id: p}); err != nil {
		return nil, err
	}
	return []Before{m.before(e)}, nil
}

// UnreadFrom marks message id and every later message of its conversation unread; the user's
// own replies stay read.
func (m *Mail) UnreadFrom(ctx context.Context, id string) ([]Before, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	msgs, err := m.threadOf(ctx, id)
	if err != nil {
		return nil, err
	}
	var from time.Time
	for _, e := range msgs {
		if e.ID == id {
			from = e.ReceivedAt
		}
	}
	patches := map[string]map[string]any{}
	before := []Before{}
	for _, e := range msgs {
		if e.ReceivedAt.Before(from) || !e.Keywords["$seen"] || !m.received(e) && e.ID != id {
			continue
		}
		patches[e.ID] = map[string]any{"keywords/$seen": nil}
		before = append(before, m.before(e))
	}
	return before, m.update(ctx, patches)
}

// Forward sends message id on: To, Cc and Bcc as given, Subject "Fwd: …" by default, the text
// followed by the original quoted under its headers, and the original's attachments attached.
func (m *Mail) Forward(ctx context.Context, id string, d Draft) (string, error) {
	if err := m.ensure(ctx); err != nil {
		return "", err
	}
	o, err := m.get(ctx, id, messageProps)
	if err != nil {
		return "", err
	}
	msg := m.message(o)
	if d.Subject == "" {
		d.Subject = o.Subject
		if !strings.HasPrefix(strings.ToLower(d.Subject), "fwd:") {
			d.Subject = "Fwd: " + d.Subject
		}
	}
	d.html = signHTML(d, forwardText("", msg))
	d.Text = forwardText(sign(d.Text, d.Signature), msg) // the signature closes the person's own text
	return m.submit(ctx, d, nil, nil, msg.Attachments)
}

// forwardText is text, then the forwarded message under a header block, as mail clients write it.
func forwardText(text string, o Message) string {
	var b strings.Builder
	if text != "" {
		b.WriteString(strings.TrimRight(text, "\n") + "\n\n")
	}
	b.WriteString("---------- Forwarded message ----------\n")
	fmt.Fprintf(&b, "From: %s\nDate: %s\nSubject: %s\nTo: %s\n", people(o.From), o.ReceivedAt.Format(time.RFC1123Z), o.Subject, people(o.To))
	if len(o.Cc) > 0 {
		fmt.Fprintf(&b, "Cc: %s\n", people(o.Cc))
	}
	b.WriteString("\n" + o.Text)
	return b.String()
}

func people(l []jmap.Address) string {
	out := make([]string, len(l))
	for i, a := range l {
		out[i] = a.Email
		if a.Name != "" {
			out[i] = a.Name + " <" + a.Email + ">"
		}
	}
	return strings.Join(out, ", ")
}

// Folders returns every mailbox a person can open and move mail to, Fluyo's streams, Drafts and
// Sent left out: the Inbox, the Archive, the trash, Junk and the folders made in any client.
func (m *Mail) Folders(ctx context.Context) ([]Folder, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	res, err := m.c.Call(ctx, jmap.Invocation{"Mailbox/get", map[string]any{"accountId": m.acct, "properties": []string{"name", "role"}}, "0"})
	if err != nil {
		return nil, err
	}
	var g struct {
		List []Folder `json:"list"`
	}
	if err := decode(res[0], &g); err != nil {
		return nil, err
	}
	own := m.own()
	out := []Folder{}
	for _, f := range g.List {
		if !own[f.ID] {
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(a, b Folder) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// own is the set of mailboxes that are no folder to move mail to: Drafts, Sent, and Fluyo's
// streams and piles past the Inbox, which carry their own logic (Remind me's due time, for one).
func (m *Mail) own() map[string]bool {
	own := map[string]bool{m.boxes[roleDrafts]: true, m.boxes[roleSent]: true}
	for _, s := range Streams[1:] {
		own[m.boxes[mailboxOf[s]]] = true
	}
	return own
}

// ListFolder lists the mailbox id by conversation, newest first, like List.
func (m *Mail) ListFolder(ctx context.Context, id string, p Page) ([]Summary, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	if _, ok := m.names[id]; !ok {
		return nil, ErrNotFound
	}
	return m.listBox(ctx, id, p)
}

// EmptyTrash deletes every message in the trash for good and returns how many. A message that is
// in another mailbox too only leaves the trash.
func (m *Mail) EmptyTrash(ctx context.Context) (int, error) {
	if err := m.ensure(ctx); err != nil {
		return 0, err
	}
	trash, n := m.boxes[roleTrash], 0
	// Every pass takes what it found out of the trash, so the next query starts at 0 again.
	for {
		res, err := m.c.Call(ctx,
			jmap.Invocation{"Email/query", map[string]any{"accountId": m.acct, "filter": map[string]any{"inMailbox": trash}, "limit": batch}, "0"},
			jmap.Invocation{"Email/get", map[string]any{"accountId": m.acct, "properties": []string{"mailboxIds"},
				"#ids": map[string]any{"resultOf": "0", "name": "Email/query", "path": "/ids"}}, "1"})
		if err != nil {
			return n, err
		}
		var g struct {
			List []email `json:"list"`
		}
		if err := decode(res[1], &g); err != nil {
			return n, err
		}
		if len(g.List) == 0 {
			return n, nil
		}
		var destroy []string
		patches := map[string]map[string]any{}
		for _, e := range g.List {
			if len(e.MailboxIDs) == 1 {
				destroy = append(destroy, e.ID)
			} else {
				patches[e.ID] = map[string]any{"mailboxIds/" + trash: nil}
			}
		}
		if err := m.update(ctx, patches); err != nil {
			return n, err
		}
		if len(destroy) > 0 {
			res, err := m.c.Call(ctx, jmap.Invocation{"Email/set", map[string]any{"accountId": m.acct, "destroy": destroy}, "0"})
			if err != nil {
				return n, err
			}
			var s setResult
			if err := decode(res[0], &s); err != nil {
				return n, err
			}
			if err := s.err(); err != nil {
				return n, err
			}
			n += len(destroy)
		}
	}
}

// special returns the id of the account's mailbox with role, or a top-level one named name, and
// creates it with that role when there is none.
func (m *Mail) special(ctx context.Context, role, name string) (string, error) {
	if id := m.boxes[role]; id != "" {
		return id, nil
	}
	if id := m.boxes[name]; id != "" {
		return id, nil
	}
	res, err := m.c.Call(ctx, jmap.Invocation{"Mailbox/set", map[string]any{"accountId": m.acct, "create": map[string]any{
		"a": map[string]any{"name": name, "role": role, "isSubscribed": true},
	}}, "0"})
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
	id := s.Created["a"].ID
	m.boxes[role], m.names[id] = id, name
	return id, nil
}
