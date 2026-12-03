package mail

import (
	"context"
	"errors"
	"fmt"
	"maps"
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

// Remind takes the message out of its stream into Remind me until at. A second call changes the time.
func (m *Mail) Remind(ctx context.Context, id string, at time.Time) error {
	if at.IsZero() {
		return fmt.Errorf("%w: a reminder needs a time", ErrInvalid)
	}
	if err := m.ensure(ctx); err != nil {
		return err
	}
	e, err := m.get(ctx, id, []string{"mailboxIds", "keywords"})
	if err != nil {
		return err
	}
	p := map[string]any{"mailboxIds/" + m.boxes[mailboxOf[Remind]]: true}
	for _, k := range streamBoxes {
		if e.MailboxIDs[m.boxes[k]] {
			p["mailboxIds/"+m.boxes[k]] = nil
		}
	}
	dropRemind(p, e.Keywords)
	p["keywords/"+remindPrefix+strconv.FormatInt(at.Unix(), 10)] = true
	return m.update(ctx, map[string]map[string]any{id: p})
}

// Unremind cancels a reminder: the message goes back to the Inbox right away, in its old place.
func (m *Mail) Unremind(ctx context.Context, id string) error {
	if err := m.ensure(ctx); err != nil {
		return err
	}
	e, err := m.get(ctx, id, []string{"mailboxIds", "keywords"})
	if err != nil {
		return err
	}
	box := m.boxes[mailboxOf[Remind]]
	if !e.MailboxIDs[box] {
		return fmt.Errorf("%w: the message is not in Remind me", ErrInvalid)
	}
	p := map[string]any{"mailboxIds/" + box: nil, "mailboxIds/" + m.boxes[roleInbox]: true}
	dropRemind(p, e.Keywords)
	return m.update(ctx, map[string]map[string]any{id: p})
}

// Returned is a message the scheduler brought back: Old is its id before, New its id now.
type Returned struct{ Old, New string }

// ReturnDue brings every reminder due at now back to the top of the Inbox, unread. JMAP keeps
// receivedAt fixed, so the message is imported again with receivedAt now and the original is
// destroyed only after the import worked: a failure between the two leaves a duplicate, never a
// loss. It also repairs the Sieve script, which makes it the periodic triage check.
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
				"accountId": m.acct, "properties": []string{"blobId", "mailboxIds", "keywords"},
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
	out := []Returned{}
	var failed []error // a message that fails to import waits for the next run; the others still return
	for _, e := range due {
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
