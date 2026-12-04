package mail

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// Query is a search: words, and the filters a person picks or types as from:, has:attachment and in:.
type Query struct {
	Text          string // words in the subject, text, attachment names and senders; a trailing space marks the last word as finished
	From          string // a sender: a name or an address, or part of one
	HasAttachment bool
	In            string // a stream, a pile, archive, trash, spam, sent, or a folder's name or id; empty is everywhere but Junk
}

// ParseQuery reads the operators from:, has:attachment and in: out of typed text; every other
// token, an unknown operator included, stays a word. A value with spaces takes quotes: from:"ruben de wit".
func ParseQuery(s string) Query {
	var q Query
	var words []string
	for _, t := range tokens(s) {
		k, v, ok := strings.Cut(t, ":")
		v = strings.Trim(v, `"`)
		switch k = strings.ToLower(k); {
		case ok && k == "from" && v != "":
			q.From = v
		case ok && k == "has" && strings.EqualFold(v, "attachment"):
			q.HasAttachment = true
		case ok && k == "in" && v != "":
			q.In = v
		default:
			words = append(words, t)
		}
	}
	q.Text = strings.Join(words, " ")
	if q.Text != "" && strings.TrimRightFunc(s, unicode.IsSpace) != s {
		q.Text += " " // the person typed past the last word: search it whole
	}
	return q
}

// textFilter is the text condition of a search: the words as typed, or also with the last word as
// a prefix (see prefix). Stalwart loses a word's stems behind a * ("rooms*" misses "room", which
// "rooms" finds), so both go in one OR, in the same query.
func textFilter(text string) map[string]any {
	typed := strings.TrimSpace(text)
	p := prefix(strings.TrimLeftFunc(text, unicode.IsSpace))
	if p == typed {
		return map[string]any{"text": typed}
	}
	return map[string]any{"operator": "OR", "conditions": []any{map[string]any{"text": typed}, map[string]any{"text": p}}}
}

// prefix makes the last word of text match the start of a word, so search finds mail while that
// word is being typed: Stalwart matches whole words and their stems, and a word ending in * as a
// prefix. Text that ends in a space, a quoted last word and one that already ends in * stay as typed.
func prefix(text string) string {
	t := tokens(text)
	if len(t) == 0 || strings.TrimRightFunc(text, unicode.IsSpace) != text {
		return strings.TrimSpace(text)
	}
	if last := t[len(t)-1]; strings.HasPrefix(last, `"`) || strings.HasSuffix(last, "*") {
		return text
	}
	return text + "*"
}

// tokens splits s on spaces outside double quotes; a token keeps its quotes.
func tokens(s string) []string {
	var out []string
	var b strings.Builder
	quoted := false
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
			b.WriteRune(r)
		case !quoted && (r == ' ' || r == '\t' || r == '\n'):
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
		default:
			b.WriteRune(r)
		}
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

// Search returns a page of the conversations that match q, newest first, like List: each its
// newest matching message with the count, participants and unread state of the conversation,
// plus where it is (In, Folder), its piles and the attachment names that hold a searched word.
func (m *Mail) Search(ctx context.Context, q Query, p Page) ([]Summary, error) {
	found, err := m.search(ctx, q, p, true)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(found))
	for _, e := range found {
		ids = append(ids, e.ThreadID)
	}
	byThread, err := m.threads(ctx, ids, slices.Concat(threadProps, []string{"attachments"}))
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(found))
	for _, e := range found {
		trashed := e.MailboxIDs[m.boxes[roleTrash]]
		s := m.conversation(e.summary(), byThread[e.ThreadID], trashed)
		// The attachment names of the whole conversation, as the list counts it.
		msgs := slices.DeleteFunc(slices.Clone(byThread[e.ThreadID]), func(x email) bool { return x.Keywords["$draft"] || x.MailboxIDs[m.boxes[roleTrash]] != trashed })
		out = append(out, m.place(s, e, append(msgs, e), q))
	}
	return out, nil
}

// SearchMessages returns a page of the messages that match q, newest first, each with where it is.
func (m *Mail) SearchMessages(ctx context.Context, q Query, p Page) ([]Summary, error) {
	found, err := m.search(ctx, q, p, false)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(found))
	for _, e := range found {
		out = append(out, m.place(e.summary(), e, []email{e}, q))
	}
	return out, nil
}

var searchProps = slices.Concat(summaryProps, []string{"mailboxIds", "attachments"})

// nameScan bounds the messages with an attachment whose names search reads itself.
// shortcut: Stalwart's full-text index leaves attachment names out, so a word found only in an attachment's name is
// found among the newest nameScan messages with an attachment; drop the scan once Stalwart indexes names.
const nameScan = 1024

func (m *Mail) search(ctx context.Context, q Query, p Page, collapse bool) ([]email, error) {
	text := textFilter(q.Text)
	q.Text, q.From, q.In = strings.TrimSpace(q.Text), strings.TrimSpace(q.From), strings.TrimSpace(q.In)
	if q == (Query{}) {
		return nil, fmt.Errorf("%w: empty search query", ErrInvalid)
	}
	if err := valid(p); err != nil {
		return nil, err
	}
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	in, ok, err := m.inFilter(q.In)
	if err != nil || !ok {
		return []email{}, err
	}
	base := []any{in}
	if q.From != "" {
		base = append(base, map[string]any{"from": q.From})
	}
	if q.HasAttachment {
		base = append(base, map[string]any{"hasAttachment": true})
	}
	query := func(conds []any, pos, limit int, collapse bool, id string) jmap.Invocation {
		return jmap.Invocation{"Email/query", map[string]any{
			"accountId": m.acct, "filter": map[string]any{"operator": "AND", "conditions": conds}, "collapseThreads": collapse,
			"position": pos, "limit": limit, "sort": []any{map[string]any{"property": "receivedAt", "isAscending": false}},
		}, id}
	}
	var ids struct {
		IDs []string `json:"ids"`
	}
	if q.Text == "" {
		res, err := m.c.Call(ctx, query(base, p.Offset, p.Limit, collapse, "0"))
		if err != nil {
			return nil, err
		}
		if err := decode(res[0], &ids); err != nil {
			return nil, err
		}
		return m.emails(ctx, ids.IDs, searchProps)
	}

	// Stalwart's matches up to the end of the page, merged with the names matched in the scan.
	res, err := m.c.Call(ctx,
		query(slices.Concat(base, []any{text}), 0, p.Offset+p.Limit, collapse, "0"),
		query(slices.Concat(base, []any{map[string]any{"hasAttachment": true}}), 0, nameScan, false, "1"))
	if err != nil {
		return nil, err
	}
	var scan struct {
		IDs []string `json:"ids"`
	}
	if err := errors.Join(decode(res[0], &ids), decode(res[1], &scan)); err != nil {
		return nil, err
	}
	all, err := m.emails(ctx, slices.Compact(slices.Sorted(slices.Values(slices.Concat(ids.IDs, scan.IDs)))), searchProps)
	if err != nil {
		return nil, err
	}
	words := words(q.Text)
	all = slices.DeleteFunc(all, func(e email) bool { return !slices.Contains(ids.IDs, e.ID) && !namesHold(e, words) })
	slices.SortStableFunc(all, func(a, b email) int { return cmp.Or(b.ReceivedAt.Compare(a.ReceivedAt), strings.Compare(a.ID, b.ID)) })
	seen := map[string]bool{}
	all = slices.DeleteFunc(all, func(e email) bool {
		k := e.ID
		if collapse {
			k = e.ThreadID
		}
		if seen[k] {
			return true
		}
		seen[k] = true
		return false
	})
	return all[min(p.Offset, len(all)):min(p.Offset+p.Limit, len(all))], nil
}

// words are the searched words of text, lower case, without quotes or a prefix's *.
func words(text string) []string {
	return strings.Fields(strings.ToLower(strings.NewReplacer(`"`, " ", "*", " ").Replace(text)))
}

// namesHold reports whether every word is in a name of e's attachments.
func namesHold(e email, words []string) bool {
	var names strings.Builder
	for _, a := range e.Attachments {
		names.WriteString(strings.ToLower(a.Name) + "\n")
	}
	return len(e.Attachments) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(names.String(), w) })
}

// archiveBox and junkBox are the ids of the Archive and Junk, empty while the account has none.
func (m *Mail) archiveBox() string { return cmp.Or(m.boxes["archive"], m.boxes[archiveName]) }
func (m *Mail) junkBox() string    { return cmp.Or(m.boxes["junk"], m.boxes["Junk"]) }

// inFilter is the filter condition for in; ok is false for a place that does not exist yet (an
// Archive never used), which has no results.
func (m *Mail) inFilter(in string) (filter map[string]any, ok bool, err error) {
	box := func(id string) (map[string]any, bool, error) { return map[string]any{"inMailbox": id}, id != "", nil }
	switch s := Stream(strings.ToLower(in)); s {
	case "":
		var not []string // drafts are no mail to find, Junk only on request
		for _, id := range []string{m.boxes[roleDrafts], m.junkBox()} {
			if id != "" {
				not = append(not, id)
			}
		}
		return map[string]any{"inMailboxOtherThan": not}, true, nil
	case Inbox, NewSenders, Updates, Receipts, Remind:
		return box(m.boxes[mailboxOf[s]])
	case ToReply, Keep: // a pile: on it in a stream, or marked for it in the Archive or the trash
		key := mailboxOf[s]
		return map[string]any{"operator": "OR", "conditions": []any{
			map[string]any{"inMailbox": m.boxes[key]}, map[string]any{"hasKeyword": pileMarks[key]},
		}}, true, nil
	case ArchiveBox:
		return box(m.archiveBox())
	case TrashBox:
		return box(m.boxes[roleTrash])
	case "spam", "junk":
		return box(m.junkBox())
	case "sent":
		return box(m.boxes[roleSent])
	}
	for id, name := range m.names {
		if id == in || strings.EqualFold(name, in) {
			return box(id)
		}
	}
	return nil, false, fmt.Errorf("%w: in: takes a stream, a pile, archive, trash, spam, sent or a folder; there is no %q", ErrInvalid, in)
}

// place fills in where search found s (e, its message): the place, the piles, and the names of
// the attachments of msgs that hold a word of q.
func (m *Mail) place(s Summary, e email, msgs []email, q Query) Summary {
	box := e.MailboxIDs
	switch {
	case box[m.boxes[roleTrash]]:
		s.In = string(TrashBox)
	case box[m.junkBox()]:
		s.In = "spam"
	case box[m.archiveBox()]:
		s.In = string(ArchiveBox)
	default:
		for _, st := range []Stream{Remind, NewSenders, Updates, Receipts, Inbox, ToReply, Keep} {
			if box[m.boxes[mailboxOf[st]]] {
				s.In = string(st)
				break
			}
		}
	}
	if s.In == "" {
		if box[m.boxes[roleSent]] {
			s.In = "sent"
		}
		for id := range box {
			if id != m.boxes[roleSent] && id != m.boxes[roleDrafts] {
				s.In, s.Folder = "folder", m.names[id]
				break
			}
		}
	}
	for _, p := range []Stream{ToReply, Keep} {
		if key := mailboxOf[p]; box[m.boxes[key]] || e.Keywords[pileMarks[key]] {
			s.Piles = append(s.Piles, p)
		}
	}
	words := words(q.Text)
	for _, x := range msgs {
		for _, a := range x.Attachments {
			name := strings.ToLower(a.Name)
			if !slices.Contains(s.Matches, a.Name) && slices.ContainsFunc(words, func(w string) bool { return strings.Contains(name, w) }) {
				s.Matches = append(s.Matches, a.Name)
			}
		}
	}
	return s
}
