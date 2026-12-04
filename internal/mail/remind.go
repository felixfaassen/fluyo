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

// The due time of a reminder is a keyword on the message, so it lives in the mail store with the
// Remind me mailbox: remindPrefix and the Unix time in seconds. back marks a message the
// scheduler returned, until the person opens it.
const (
	remindPrefix = "$fluyo-remind-"
	back         = "$fluyo-back"
)

// streamBoxes are the mailboxes a reminder takes a message out of; To reply and Keep stay.
var streamBoxes = []string{roleInbox, mailboxOf[NewSenders], mailboxOf[Updates], mailboxOf[Receipts]}

// remindAt reads the due time from a message's keywords; false when it has none.
func remindAt(kw map[string]bool) (time.Time, bool) {
	for k := range kw {
		if s, ok := strings.CutPrefix(k, remindPrefix); ok {
			if n, err := strconv.ParseInt(s, 10, 64); err == nil {
				return time.Unix(n, 0).UTC(), true
			}
		}
	}
	return time.Time{}, false
}

// dropRemind patches away every remind keyword of kw.
func dropRemind(p map[string]any, kw map[string]bool) {
	for k := range kw {
		if strings.HasPrefix(k, remindPrefix) {
			p["keywords/"+k] = nil
		}
	}
}

// Remind takes the conversation of message id out of its stream into Remind me until at: every
// message of it in the Inbox, New senders, Updates, Receipts or Remind me, and message id itself.
// A second call changes the time.
func (m *Mail) Remind(ctx context.Context, id string, at time.Time) error {
	if at.IsZero() {
		return fmt.Errorf("%w: a reminder needs a time", ErrInvalid)
	}
	if err := m.ensure(ctx); err != nil {
		return err
	}
	msgs, err := m.threadOf(ctx, id)
	if err != nil {
		return err
	}
	box := m.boxes[mailboxOf[Remind]]
	patches := map[string]map[string]any{}
	for _, e := range msgs {
		if !m.visible(e) || !e.MailboxIDs[box] && !m.inStream(e) && e.ID != id {
			continue
		}
		p := map[string]any{"mailboxIds/" + box: true}
		for _, k := range streamBoxes {
			if e.MailboxIDs[m.boxes[k]] {
				p["mailboxIds/"+m.boxes[k]] = nil
			}
		}
		dropRemind(p, e.Keywords)
		p["keywords/"+remindPrefix+strconv.FormatInt(at.Unix(), 10)] = true
		patches[e.ID] = p
	}
	return m.update(ctx, patches)
}

// inStream is a message in the Inbox, New senders, Updates or Receipts.
func (m *Mail) inStream(e email) bool {
	return slices.ContainsFunc(streamBoxes, func(k string) bool { return e.MailboxIDs[m.boxes[k]] })
}

// Unremind cancels the reminder of the conversation of message id: its messages in Remind me go
// back to the Inbox right away, in their old place.
func (m *Mail) Unremind(ctx context.Context, id string) error {
	if err := m.ensure(ctx); err != nil {
		return err
	}
	msgs, err := m.threadOf(ctx, id)
	if err != nil {
		return err
	}
	patches := m.unremind(msgs)
	if len(patches) == 0 {
		return fmt.Errorf("%w: the conversation is not in Remind me", ErrInvalid)
	}
	return m.update(ctx, patches)
}

// unremind moves the messages in Remind me to the Inbox and drops their due time.
func (m *Mail) unremind(msgs []email) map[string]map[string]any {
	box := m.boxes[mailboxOf[Remind]]
	patches := map[string]map[string]any{}
	for _, e := range msgs {
		if e.MailboxIDs[box] {
			p := map[string]any{"mailboxIds/" + box: nil, "mailboxIds/" + m.boxes[roleInbox]: true}
			dropRemind(p, e.Keywords)
			patches[e.ID] = p
		}
	}
	return patches
}

// Returned is a message the scheduler brought back: Old is its id before, New its id now.
type Returned struct{ Old, New string }

// ReturnDue brings every conversation whose reminder is due at now back to the top of the Inbox,
// unread. JMAP keeps receivedAt fixed, so the newest message of the conversation is imported
// again with receivedAt now and the original is destroyed only after the import worked: a
// failure between the two leaves a duplicate, never a loss. The older messages move back to the
// Inbox in place, so the conversation keeps its order. It also repairs the Sieve script, which
// makes it the periodic triage check.
func (m *Mail) ReturnDue(ctx context.Context, now time.Time) ([]Returned, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	box := m.boxes[mailboxOf[Remind]]
	var due []email
	for pos := 0; ; pos += batch {
		res, err := m.c.Call(ctx,
			jmap.Invocation{"Email/query", map[string]any{
				"accountId": m.acct, "filter": map[string]any{"inMailbox": box}, "position": pos, "limit": batch,
			}, "0"},
			jmap.Invocation{"Email/get", map[string]any{
				"accountId": m.acct, "properties": threadProps,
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
			if at, ok := remindAt(e.Keywords); ok && !at.After(now) {
				due = append(due, e)
			}
		}
		if len(g.List) < batch {
			break
		}
	}
	// Per conversation the newest due message is imported again; the others move in place.
	newest := map[string]email{}
	for _, e := range due {
		if n, ok := newest[e.ThreadID]; !ok || e.ReceivedAt.After(n.ReceivedAt) {
			newest[e.ThreadID] = e
		}
	}
	out := []Returned{}
	var failed []error // a message that fails to import waits for the next run; the others still return
	for _, e := range due {
		if newest[e.ThreadID].ID != e.ID {
			continue
		}
		if err := m.update(ctx, m.unremind(olderDue(due, e))); err != nil {
			failed = append(failed, fmt.Errorf("return %s: %w", e.ThreadID, err))
			continue
		}
		for _, o := range olderDue(due, e) {
			out = append(out, Returned{Old: o.ID, New: o.ID})
		}
		boxes := maps.Clone(e.MailboxIDs)
		delete(boxes, box)
		boxes[m.boxes[roleInbox]] = true
		kw := map[string]bool{back: true}
		for k, v := range e.Keywords {
			if v && k != "$seen" && !strings.HasPrefix(k, remindPrefix) {
				kw[k] = true
			}
		}
		res, err := m.c.Call(ctx, jmap.Invocation{"Email/import", map[string]any{"accountId": m.acct, "emails": map[string]any{
			"e": map[string]any{"blobId": e.BlobID, "mailboxIds": boxes, "keywords": kw, "receivedAt": now.UTC().Format(time.RFC3339)},
		}}, "0"})
		var s setResult
		if err == nil {
			if err = decode(res[0], &s); err == nil {
				err = s.err()
			}
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("import %s: %w", e.ID, err))
			continue
		}
		nid := s.Created["e"].ID
		res, err = m.c.Call(ctx, jmap.Invocation{"Email/set", map[string]any{"accountId": m.acct, "destroy": []string{e.ID}}, "0"})
		if err == nil {
			s = setResult{}
			if err = decode(res[0], &s); err == nil {
				err = s.err()
			}
		}
		if err != nil {
			// The copy is in the Inbox; the original goes to the trash so the next run does not
			// import it again (a message keeps at least one mailbox, RFC 8621).
			p := map[string]any{"mailboxIds": map[string]bool{m.boxes[roleTrash]: true}}
			dropRemind(p, e.Keywords)
			out = append(out, Returned{Old: e.ID, New: nid}) // the copy is back: it gets its audit entry
			return out, errors.Join(append(failed, err, m.update(ctx, map[string]map[string]any{e.ID: p}))...)
		}
		out = append(out, Returned{Old: e.ID, New: nid})
	}
	return out, errors.Join(failed...)
}

// olderDue is the due messages of n's conversation other than n.
func olderDue(due []email, n email) []email {
	var out []email
	for _, e := range due {
		if e.ThreadID == n.ThreadID && e.ID != n.ID {
			out = append(out, e)
		}
	}
	return out
}

// Followed is one change Follow made: the rule and the ids of the messages it moved.
type Followed struct {
	Rule string   // end-remind, follow-to-reply or follow-keep
	IDs  []string // the messages it changed
}

// followWindow is how far back Follow looks for new messages.
// shortcut: a message older than this when Follow first sees it (a server down for days) does
// not end a reminder or join To reply or Keep; widen the window or keep a JMAP state if that matters.
const followWindow = 48 * time.Hour

// Follow applies what a new message in a conversation means for its triage: it ends the
// reminder of a conversation in Remind me (the conversation is back in the Inbox with the new
// message on top), and it joins To reply and Keep when the conversation is there. A new message is
// one in the Inbox, New senders, Updates or Receipts, received in the last followWindow.
func (m *Mail) Follow(ctx context.Context, now time.Time) ([]Followed, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	// The conversations a new message can change: those in Remind me, To reply or Keep.
	piles, err := m.threadIDs(ctx, anyBox(m.boxes[mailboxOf[Remind]], m.boxes[mailboxOf[ToReply]], m.boxes[mailboxOf[Keep]]))
	if err != nil || len(piles) == 0 {
		return nil, err
	}
	watched := map[string]bool{}
	for _, t := range piles {
		watched[t] = true
	}
	var streams []string
	for _, k := range streamBoxes {
		streams = append(streams, m.boxes[k])
	}
	recent, err := m.threadIDs(ctx, map[string]any{"operator": "AND", "conditions": []any{
		anyBox(streams...), map[string]any{"after": now.Add(-followWindow).UTC().Format(time.RFC3339)},
	}})
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, t := range recent {
		if watched[t] {
			ids = append(ids, t)
		}
	}
	byThread, err := m.threads(ctx, ids, threadProps)
	if err != nil {
		return nil, err
	}
	var out []Followed
	var errs []error
	for _, t := range slices.Sorted(maps.Keys(byThread)) {
		for _, f := range m.follow(byThread[t]) {
			if err := m.update(ctx, f.patch); err != nil {
				errs = append(errs, err)
				continue
			}
			out = append(out, Followed{Rule: f.rule, IDs: f.ids})
		}
	}
	return out, errors.Join(errs...)
}

// anyBox is a filter for a message in any of the mailboxes boxes.
func anyBox(boxes ...string) map[string]any {
	in := make([]any, len(boxes))
	for i, b := range boxes {
		in[i] = map[string]any{"inMailbox": b}
	}
	return map[string]any{"operator": "OR", "conditions": in}
}

// threadIDs returns the conversations with a message matching filter, newest first, a page of
// batch at a time.
func (m *Mail) threadIDs(ctx context.Context, filter map[string]any) ([]string, error) {
	var out []string
	for pos := 0; ; pos += batch {
		res, err := m.c.Call(ctx,
			jmap.Invocation{"Email/query", map[string]any{
				"accountId": m.acct, "filter": filter, "collapseThreads": true, "position": pos, "limit": batch,
				"sort": []any{map[string]any{"property": "receivedAt", "isAscending": false}},
			}, "0"},
			jmap.Invocation{"Email/get", map[string]any{
				"accountId": m.acct, "properties": []string{"threadId"},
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
			out = append(out, e.ThreadID)
		}
		if len(g.List) < batch {
			return out, nil
		}
	}
}

type change struct {
	rule  string
	ids   []string
	patch map[string]map[string]any
}

// follow returns the changes one conversation needs, each rule on its own: end-remind when it is
// in Remind me and has a message in a stream, then follow-to-reply and follow-keep for its
// received messages outside To reply or Keep while another is in.
func (m *Mail) follow(msgs []email) []change {
	var out []change
	add := func(rule string, patches map[string]map[string]any) {
		if len(patches) == 0 {
			return
		}
		c := change{rule: rule, patch: patches}
		for id := range patches {
			c.ids = append(c.ids, id)
		}
		slices.Sort(c.ids)
		out = append(out, c)
	}
	if slices.ContainsFunc(msgs, m.inStream) {
		add("end-remind", m.unremind(msgs))
	}
	for _, r := range []struct{ rule, key string }{{"follow-to-reply", mailboxOf[ToReply]}, {"follow-keep", mailboxOf[Keep]}} {
		box := m.boxes[r.key]
		if !slices.ContainsFunc(msgs, func(e email) bool { return e.MailboxIDs[box] }) {
			continue
		}
		patches := map[string]map[string]any{}
		for _, e := range msgs {
			if m.received(e) && !e.MailboxIDs[box] {
				patches[e.ID] = map[string]any{"mailboxIds/" + box: true}
			}
		}
		add(r.rule, patches)
	}
	return out
}

// schedulerPermissions are all a scheduler key may do: read and move mail, and keep the Sieve
// script current. Sending, identities, contacts and settings stay out.
var schedulerPermissions = []string{
	"authenticate", "jmapMailboxGet", "jmapMailboxCreate", "jmapEmailGet", "jmapEmailQuery", "jmapEmailUpdate",
	"jmapEmailImport", "jmapEmailDestroy", "jmapBlobGet", "jmapBlobUpload", "jmapThreadGet",
	"jmapSieveScriptGet", "jmapSieveScriptCreate", "jmapSieveScriptUpdate", "jmapSieveScriptValidate",
}

// SchedulerKey creates a Stalwart API key for this account, limited to schedulerPermissions, and
// returns its secret. The scheduler of fluyo serve uses it to return reminders while the person
// is away. Stalwart-specific: x:ApiKey is Stalwart's own object, and a token needs the scope in
// oidc.WebScopes for it; without it SchedulerKey returns ErrForbidden.
func (m *Mail) SchedulerKey(ctx context.Context) (string, error) {
	perms := map[string]bool{}
	for _, p := range schedulerPermissions {
		perms[p] = true
	}
	res, err := m.c.Call(ctx, jmap.Invocation{"x:ApiKey/set", map[string]any{"create": map[string]any{"k": map[string]any{
		"description": "Fluyo scheduler: brings Remind me messages back",
		"permissions": map[string]any{"@type": "Replace", "permissions": perms},
	}}}, "0"})
	if err != nil && strings.HasSuffix(err.Error(), ": forbidden") {
		return "", ErrForbidden // the token lacks Stalwart's security scope
	}
	if err != nil {
		return "", err
	}
	var s struct {
		setResult
		Created map[string]struct {
			Secret string `json:"secret"`
		} `json:"created"`
	}
	if err := decode(res[0], &s); err != nil {
		return "", err
	}
	if err := s.err(); err != nil {
		return "", err
	}
	if s.Created["k"].Secret == "" {
		return "", fmt.Errorf("%w: no API key secret", jmap.ErrServer)
	}
	return s.Created["k"].Secret, nil
}
