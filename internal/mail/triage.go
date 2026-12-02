package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// Decision is the answer to a first-time sender waiting in the Screener.
type Decision string

// The decisions.
const (
	ScreenIn         Decision = "in"         // to the Imbox
	ScreenOut        Decision = "out"        // to the trash, now and on every next delivery
	ScreenFeed       Decision = "feed"       // to the Feed
	ScreenPaperTrail Decision = "papertrail" // to the Paper Trail
)

// Decisions lists every decision.
var Decisions = []Decision{ScreenIn, ScreenOut, ScreenFeed, ScreenPaperTrail}

// scriptName is the Sieve script holding the sender lists; managedScript is Stalwart's own,
// which it creates and activates the first time a user turns on a vacation response.
const (
	scriptName    = "fluyo"
	managedScript = "managed"
	stateMarker   = "# fluyo-state: "
)

// senders is the screening state kept in the Sieve script; each list holds lower-case addresses.
type senders struct {
	In         []string `json:"in"`
	Out        []string `json:"out"`
	Feed       []string `json:"feed"`
	PaperTrail []string `json:"papertrail"`
}

// list returns the list a decision writes to.
func (s *senders) list(d Decision) *[]string {
	switch d {
	case ScreenIn:
		return &s.In
	case ScreenOut:
		return &s.Out
	case ScreenFeed:
		return &s.Feed
	case ScreenPaperTrail:
		return &s.PaperTrail
	}
	return nil
}

// put moves addr into the list of d and out of every other list.
func (s *senders) put(addr string, d Decision) {
	for _, o := range Decisions {
		l := s.list(o)
		*l = slices.DeleteFunc(*l, func(a string) bool { return a == addr })
	}
	l := s.list(d)
	*l = append(*l, addr)
	slices.Sort(*l)
}

type sieveScript struct {
	id, text, state string
	active          bool
}

// ensure loads the mailbox ids and makes the mailboxes and the Sieve script exist and current.
// It runs at the start of every call, so triage repairs itself whenever the user uses Fluyo.
func (m *Mail) ensure(ctx context.Context) error {
	if m.acct == "" {
		if err := m.c.Session(ctx); err != nil {
			return err
		}
		m.acct = m.c.AccountID()
	}
	res, err := m.c.Call(ctx,
		jmap.Invocation{"Mailbox/get", map[string]any{"accountId": m.acct, "properties": []string{"name", "role", "parentId"}}, "0"},
		jmap.Invocation{"SieveScript/get", map[string]any{"accountId": m.acct}, "1"},
		jmap.Invocation{"Blob/get", map[string]any{
			"accountId": m.acct, "properties": []string{"data:asText"},
			"#ids": map[string]any{"resultOf": "1", "name": "SieveScript/get", "path": "/list/*/blobId"},
		}, "2"})
	if err != nil {
		return err
	}
	var mb struct {
		List []struct {
			ID, Name, Role string
			ParentID       *string `json:"parentId"`
		} `json:"list"`
	}
	var ss struct {
		State string `json:"state"`
		List  []struct {
			ID, Name, BlobID string
			IsActive         bool `json:"isActive"`
		} `json:"list"`
	}
	var bl struct {
		List []struct {
			ID   string `json:"id"`
			Text string `json:"data:asText"`
		} `json:"list"`
	}
	if err := errors.Join(decode(res[0], &mb), decode(res[1], &ss), decode(res[2], &bl)); err != nil {
		return err
	}
	m.boxes, m.names = map[string]string{}, map[string]string{}
	for _, b := range mb.List {
		m.names[b.ID] = b.Name
		if b.Role != "" && m.boxes[b.Role] == "" {
			m.boxes[b.Role] = b.ID
		}
		if b.ParentID == nil && m.boxes[b.Name] == "" {
			m.boxes[b.Name] = b.ID
		}
	}
	for _, r := range []string{roleInbox, roleTrash, roleSent, roleDrafts} {
		if m.boxes[r] == "" {
			return fmt.Errorf("%w: no %s mailbox", jmap.ErrServer, r)
		}
	}
	if err := m.createMailboxes(ctx); err != nil {
		return err
	}

	m.sieve = sieveScript{state: ss.State}
	for _, s := range ss.List {
		if s.Name != scriptName {
			continue
		}
		m.sieve.id, m.sieve.active = s.ID, s.IsActive
		for _, b := range bl.List {
			if b.ID == s.BlobID {
				m.sieve.text = b.Text
			}
		}
	}
	st := parseState(m.sieve.text)
	want := render(st, m.boxes, m.names)
	// shortcut: mail delivered between a vacation response being turned on elsewhere (which
	// activates Stalwart's script) and the next Fluyo call skips triage; the scheduler of
	// issue #16 will run this check periodically.
	if m.sieve.id != "" && m.sieve.active && m.sieve.text == want {
		return nil
	}
	// A mismatch means a concurrent call wrote the script in the meantime, which is this repair.
	if err := m.writeScript(ctx, want); err != nil && !stateMismatch(err) {
		return err
	}
	return nil
}

func stateMismatch(err error) bool {
	return errors.Is(err, jmap.ErrServer) && strings.HasSuffix(err.Error(), "stateMismatch")
}

// createMailboxes creates Fluyo's folders that are missing, subscribed so IMAP clients show them.
func (m *Mail) createMailboxes(ctx context.Context) error {
	create := map[string]any{}
	for _, s := range Streams {
		if k := mailboxOf[s]; m.boxes[k] == "" {
			create[k] = map[string]any{"name": k, "isSubscribed": true}
		}
	}
	if len(create) == 0 {
		return nil
	}
	res, err := m.c.Call(ctx, jmap.Invocation{"Mailbox/set", map[string]any{"accountId": m.acct, "create": create}, "0"})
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
	for k, c := range s.Created {
		m.boxes[k], m.names[c.ID] = c.ID, k
	}
	return nil
}

// writeScript stores text as the fluyo script and makes it the active one. The state check makes
// a concurrent writer fail with stateMismatch instead of losing its update.
func (m *Mail) writeScript(ctx context.Context, text string) error {
	set := map[string]any{"accountId": m.acct, "ifInState": m.sieve.state}
	id := m.sieve.id
	if id == "" {
		set["create"] = map[string]any{"s": map[string]any{"name": scriptName, "blobId": "#b"}}
		id = "#s"
	} else {
		set["update"] = map[string]any{id: map[string]any{"blobId": "#b"}}
	}
	set["onSuccessActivateScript"] = id
	res, err := m.c.Call(ctx,
		jmap.Invocation{"Blob/upload", map[string]any{"accountId": m.acct, "create": map[string]any{
			"b": map[string]any{"data": []any{map[string]any{"data:asText": text}}, "type": "application/sieve"},
		}}, "0"},
		jmap.Invocation{"SieveScript/set", set, "1"})
	if err != nil {
		return err
	}
	var s struct {
		setResult
		NewState string `json:"newState"`
	}
	if err := decode(res[1], &s); err != nil {
		return err
	}
	if err := s.err(); err != nil {
		return err
	}
	if c, ok := s.Created["s"]; ok {
		m.sieve.id = c.ID
	}
	m.sieve.text, m.sieve.state, m.sieve.active = text, s.NewState, true
	return nil
}

// parseState reads the sender lists from the script; a missing or broken line is an empty state.
func parseState(script string) senders {
	var st senders
	for line := range strings.Lines(script) {
		if rest, ok := strings.CutPrefix(line, stateMarker); ok {
			_ = json.Unmarshal([]byte(rest), &st)
		}
	}
	return st
}

// render writes the Sieve script that files new mail by sender. A mailbox id comes with its name,
// which Sieve's mailboxid extension uses when the id no longer exists (RFC 9042).
func render(st senders, boxes, names map[string]string) string {
	state, _ := json.Marshal(st)
	var b strings.Builder
	b.WriteString("# Managed by Fluyo: changes made here are overwritten.\r\n")
	b.WriteString(stateMarker + string(state) + "\r\n")
	b.WriteString(`require ["fileinto", "mailboxid", "include"];` + "\r\n")
	into := func(key string) string {
		id := boxes[key]
		return fmt.Sprintf("fileinto :mailboxid %s %s; stop;", quote(id), quote(names[id]))
	}
	for _, r := range []struct {
		list []string
		box  string
	}{{st.Out, roleTrash}, {st.Feed, mailboxOf[Feed]}, {st.PaperTrail, mailboxOf[PaperTrail]}} {
		if len(r.list) > 0 {
			fmt.Fprintf(&b, "if address :all :is \"from\" %s { %s }\r\n", quoteList(r.list), into(r.box))
		}
	}
	if len(st.In) > 0 {
		fmt.Fprintf(&b, "if not address :all :is \"from\" %s { %s }\r\n", quoteList(st.In), into(mailboxOf[Screener]))
	} else {
		b.WriteString(into(mailboxOf[Screener]) + "\r\n")
	}
	// Stalwart keeps the vacation response in its own script; only one script can be active.
	b.WriteString(`include :personal :optional "` + managedScript + `";` + "\r\n")
	return b.String()
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func quoteList(l []string) string {
	q := make([]string, len(l))
	for i, s := range l {
		q[i] = quote(s)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// sender validates and normalises a sender address.
func sender(s string) (string, error) {
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || strings.ContainsAny(a.Address, "\r\n") {
		return "", fmt.Errorf("%w: sender must be a plain mail address", ErrInvalid)
	}
	return strings.ToLower(a.Address), nil
}

// Screen records the decision for a sender and moves that sender's mail out of the Screener.
func (m *Mail) Screen(ctx context.Context, from string, d Decision) error {
	target := map[Decision]string{ScreenIn: roleInbox, ScreenOut: roleTrash,
		ScreenFeed: mailboxOf[Feed], ScreenPaperTrail: mailboxOf[PaperTrail]}[d]
	if target == "" {
		return fmt.Errorf("%w: unknown decision %q", ErrInvalid, d)
	}
	return m.refile(ctx, from, d, target, []string{mailboxOf[Screener]})
}

// MoveToStream sends a sender's mail to the Imbox, Feed or Paper Trail from now on, and moves the
// mail already filed in a stream or the Screener there too.
func (m *Mail) MoveToStream(ctx context.Context, from string, s Stream) error {
	d := map[Stream]Decision{Imbox: ScreenIn, Feed: ScreenFeed, PaperTrail: ScreenPaperTrail}[s]
	if d == "" {
		return fmt.Errorf("%w: a sender moves to imbox, feed or papertrail", ErrInvalid)
	}
	return m.refile(ctx, from, d, mailboxOf[s],
		[]string{roleInbox, mailboxOf[Screener], mailboxOf[Feed], mailboxOf[PaperTrail]})
}

func (m *Mail) refile(ctx context.Context, from string, d Decision, target string, sources []string) error {
	addr, err := sender(from)
	if err != nil {
		return err
	}
	// Two writers at once: the loser re-reads the script and tries again.
	for attempt := 0; ; attempt++ {
		if err := m.ensure(ctx); err != nil {
			return err
		}
		st := parseState(m.sieve.text)
		st.put(addr, d)
		err = m.writeScript(ctx, render(st, m.boxes, m.names))
		if err == nil || attempt == 2 || !stateMismatch(err) {
			break
		}
	}
	if err != nil {
		return err
	}
	return m.move(ctx, addr, target, sources)
}

// batch bounds the ids per query, get and set call.
const batch = 256

// move puts every message from addr that sits in one of sources into target instead. Reply Later
// and Set Aside memberships stay.
func (m *Mail) move(ctx context.Context, addr, target string, sources []string) error {
	in := make([]any, len(sources))
	for i, k := range sources {
		in[i] = map[string]any{"inMailbox": m.boxes[k]}
	}
	inSources := map[string]any{"operator": "OR", "conditions": in}
	// The JMAP from filter matches text, so it finds candidates and the exact check follows. It
	// reads the full-text index, which lags delivery by seconds, so the newest mail of the sources
	// is added unfiltered.
	newest := map[string]any{
		"accountId": m.acct, "filter": inSources, "limit": batch,
		"sort": []any{map[string]any{"property": "receivedAt", "isAscending": false}},
	}
	byFrom := map[string]any{"operator": "AND", "conditions": []any{map[string]any{"from": addr}, inSources}}
	var ids []string
	seen := map[string]bool{}
	for pos := 0; ; pos += batch {
		calls := []jmap.Invocation{{"Email/query", map[string]any{
			"accountId": m.acct, "filter": byFrom, "position": pos, "limit": batch,
		}, "0"}}
		if pos == 0 {
			calls = append(calls, jmap.Invocation{"Email/query", newest, "1"})
		}
		res, err := m.c.Call(ctx, calls...)
		if err != nil {
			return err
		}
		n := 0
		for i, r := range res {
			var q struct {
				IDs []string `json:"ids"`
			}
			if err := decode(r, &q); err != nil {
				return err
			}
			if i == 0 {
				n = len(q.IDs)
			}
			for _, id := range q.IDs {
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
		if n < batch {
			break
		}
	}
	for chunk := range slices.Chunk(ids, batch) {
		res, err := m.c.Call(ctx, jmap.Invocation{"Email/get", map[string]any{
			"accountId": m.acct, "ids": chunk, "properties": []string{"from", "mailboxIds"},
		}, "0"})
		if err != nil {
			return err
		}
		var g struct {
			List []email `json:"list"`
		}
		if err := decode(res[0], &g); err != nil {
			return err
		}
		patches := map[string]map[string]any{}
		for _, e := range g.List {
			if !slices.ContainsFunc(e.From, func(a jmap.Address) bool { return strings.EqualFold(a.Email, addr) }) {
				continue
			}
			p := map[string]any{"mailboxIds/" + m.boxes[target]: true}
			for _, k := range sources {
				if id := m.boxes[k]; id != m.boxes[target] && e.MailboxIDs[id] {
					p["mailboxIds/"+id] = nil
				}
			}
			patches[e.ID] = p
		}
		if err := m.update(ctx, patches); err != nil {
			return err
		}
	}
	return nil
}
