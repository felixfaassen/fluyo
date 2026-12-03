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

// Decision is the answer to a first-time sender waiting in New senders.
type Decision string

// The decisions.
const (
	DecideIn       Decision = "in"       // to the Inbox
	DecideBlock    Decision = "block"    // to the trash, now and on every next delivery
	DecideUpdates  Decision = "updates"  // to Updates
	DecideReceipts Decision = "receipts" // to Receipts
)

// Decisions lists every decision.
var Decisions = []Decision{DecideIn, DecideBlock, DecideUpdates, DecideReceipts}

// scriptName is the Sieve script holding the sender lists; managedScript is Stalwart's own,
// which it creates and activates the first time a user turns on a vacation response.
const (
	scriptName    = "fluyo"
	managedScript = "managed"
	stateMarker   = "# fluyo-state: "
)

// senders is the sender decisions kept in the Sieve script; each list holds lower-case addresses
// and, for a decision on a whole domain, "@" and the domain.
type senders struct {
	In       []string `json:"in"`
	Block    []string `json:"block"`
	Updates  []string `json:"updates"`
	Receipts []string `json:"receipts"`
}

// list returns the list a decision writes to.
func (s *senders) list(d Decision) *[]string {
	switch d {
	case DecideIn:
		return &s.In
	case DecideBlock:
		return &s.Block
	case DecideUpdates:
		return &s.Updates
	case DecideReceipts:
		return &s.Receipts
	}
	return nil
}

// put moves addr into the list of d and out of every other list; an empty d forgets addr.
func (s *senders) put(addr string, d Decision) {
	for _, o := range Decisions {
		l := s.list(o)
		*l = slices.DeleteFunc(*l, func(a string) bool { return a == addr })
	}
	if l := s.list(d); l != nil {
		*l = append(*l, addr)
		slices.Sort(*l)
	}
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
	// The scheduler of fluyo serve runs this check every minute for each account with a
	// scheduler key (ReturnDue).
	// shortcut: for an account without a key (no reminder set yet), mail delivered between a
	// vacation response being turned on elsewhere (which activates Stalwart's script) and the next
	// Fluyo call skips triage; create the key at sign-in if that gap matters in practice.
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
// which Sieve's mailboxid extension uses when the id no longer exists (RFC 9042). Address rules
// come before domain rules, so a decision on an address wins over one on its domain.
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
	var domainRules []string
	for _, r := range []struct {
		list []string
		box  string
	}{{st.Block, roleTrash}, {st.Updates, mailboxOf[Updates]}, {st.Receipts, mailboxOf[Receipts]}} {
		addrs, domains := split(r.list)
		if len(addrs) > 0 {
			fmt.Fprintf(&b, "if address :all :is \"from\" %s { %s }\r\n", quoteList(addrs), into(r.box))
		}
		if len(domains) > 0 {
			domainRules = append(domainRules, fmt.Sprintf("if address :domain :is \"from\" %s { %s }", quoteList(domains), into(r.box)))
		}
	}
	in, inDomains := split(st.In)
	waits := into(mailboxOf[NewSenders])
	if len(inDomains) > 0 {
		waits = fmt.Sprintf("if not address :domain :is \"from\" %s { %s }", quoteList(inDomains), waits)
	}
	rest := strings.Join(append(domainRules, waits), " ")
	if len(in) > 0 {
		fmt.Fprintf(&b, "if not address :all :is \"from\" %s { %s }\r\n", quoteList(in), rest)
	} else {
		b.WriteString(rest + "\r\n")
	}
	// Stalwart keeps the vacation response in its own script; only one script can be active.
	b.WriteString(`include :personal :optional "` + managedScript + `";` + "\r\n")
	return b.String()
}

// split separates a list into its addresses and its domains, the latter without the "@".
func split(l []string) (addrs, domains []string) {
	for _, s := range l {
		if d, ok := strings.CutPrefix(s, "@"); ok {
			domains = append(domains, d)
		} else {
			addrs = append(addrs, s)
		}
	}
	return addrs, domains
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

// sender validates and normalises a sender address, or "@" and a domain for anyone at it.
func sender(s string) (string, error) {
	if d, ok := strings.CutPrefix(s, "@"); ok {
		d = strings.ToLower(d)
		if !validDomain(d) {
			return "", fmt.Errorf("%w: a domain looks like @example.com", ErrInvalid)
		}
		return "@" + d, nil
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || strings.ContainsAny(a.Address, "\r\n") {
		return "", fmt.Errorf("%w: sender must be a plain mail address or @domain", ErrInvalid)
	}
	return strings.ToLower(a.Address), nil
}

// validDomain checks a lower-case host name of two or more labels (RFC 1035; IDNs as xn--).
func validDomain(d string) bool {
	labels := strings.Split(d, ".")
	if len(d) > 253 || len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for _, c := range l {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	return true
}

// targets is the mailbox each decision files into.
var targets = map[Decision]string{DecideIn: roleInbox, DecideBlock: roleTrash,
	DecideUpdates: mailboxOf[Updates], DecideReceipts: mailboxOf[Receipts]}

// Decide records the decision for a sender, or for anyone at a domain ("@example.com"), and moves
// their mail out of New senders. Addresses with a decision of their own keep it.
func (m *Mail) Decide(ctx context.Context, from string, d Decision) error {
	target := targets[d]
	if target == "" {
		return fmt.Errorf("%w: unknown decision %q", ErrInvalid, d)
	}
	return m.refile(ctx, from, d, target, []string{mailboxOf[NewSenders]})
}

// MoveToStream sends a sender's mail to the Inbox, Updates or Receipts from now on, and moves the
// mail already filed in a stream or New senders there too.
func (m *Mail) MoveToStream(ctx context.Context, from string, s Stream) error {
	d := map[Stream]Decision{Inbox: DecideIn, Updates: DecideUpdates, Receipts: DecideReceipts}[s]
	if d == "" {
		return fmt.Errorf("%w: a sender moves to inbox, updates or receipts", ErrInvalid)
	}
	return m.refile(ctx, from, d, mailboxOf[s],
		[]string{roleInbox, mailboxOf[NewSenders], mailboxOf[Updates], mailboxOf[Receipts]})
}

// Undecide forgets the decision on a sender: their next mail waits in New senders again, and so
// does their mail in the Inbox, Updates and Receipts. From the trash only the mail a block
// decision moved there comes back, never a message the person deleted. An address whose domain
// has a decision follows that decision instead.
func (m *Mail) Undecide(ctx context.Context, from string) error {
	return m.refile(ctx, from, "", mailboxOf[NewSenders],
		[]string{roleInbox, mailboxOf[Updates], mailboxOf[Receipts], roleTrash})
}

// blocked marks mail a block decision moved to the trash, so Undecide can tell it from the
// person's own deletes.
// shortcut: mail Sieve files into the trash after a block carries no mark and stays there on
// Undecide; add imap4flags to the script if undoing an old block must bring that mail back too.
const blocked = "$fluyo-blocked"

func (m *Mail) refile(ctx context.Context, from string, d Decision, target string, sources []string) error {
	who, err := sender(from)
	if err != nil {
		return err
	}
	var st senders
	// Two writers at once: the loser re-reads the script and tries again.
	for attempt := 0; ; attempt++ {
		if err := m.ensure(ctx); err != nil {
			return err
		}
		st = parseState(m.sieve.text)
		st.put(who, d)
		err = m.writeScript(ctx, render(st, m.boxes, m.names))
		if err == nil || attempt == 2 || !stateMismatch(err) {
			break
		}
	}
	if err != nil {
		return err
	}
	domain := who[strings.LastIndexByte(who, '@')+1:]
	if d == "" && who[0] != '@' {
		if dd := st.decision("@" + domain); dd != "" {
			target = targets[dd]
		}
	}
	// A domain decision leaves the mail of addresses with their own decision where it is.
	own := map[string]bool{}
	if who[0] == '@' {
		for _, o := range Decisions {
			for _, a := range *st.list(o) {
				if a[0] != '@' && strings.HasSuffix(a, who) {
					own[a] = true
				}
			}
		}
	}
	return m.move(ctx, who, own, target, sources)
}

// decision returns the decision recorded for who, or "".
func (s *senders) decision(who string) Decision {
	for _, d := range Decisions {
		if slices.Contains(*s.list(d), who) {
			return d
		}
	}
	return ""
}

// matches reports whether addr falls under who: that address, or an address at the domain "@…"
// without a decision of its own.
func matches(addr, who string, own map[string]bool) bool {
	addr = strings.ToLower(addr)
	if who[0] != '@' {
		return addr == who
	}
	return strings.HasSuffix(addr, who) && !own[addr]
}

// batch bounds the ids per query, get and set call.
const batch = 256

// move puts every message from who (an address or "@" and a domain) that sits in one of sources
// into target instead, except mail from the addresses in own. To reply and Keep memberships stay.
func (m *Mail) move(ctx context.Context, who string, own map[string]bool, target string, sources []string) error {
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
	byFrom := map[string]any{"operator": "AND", "conditions": []any{map[string]any{"from": strings.TrimPrefix(who, "@")}, inSources}}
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
			"accountId": m.acct, "ids": chunk, "properties": []string{"from", "mailboxIds", "keywords"},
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
			if !slices.ContainsFunc(e.From, func(a jmap.Address) bool { return matches(a.Email, who, own) }) {
				continue
			}
			inTrash := e.MailboxIDs[m.boxes[roleTrash]]
			if target != roleTrash && inTrash && !e.Keywords[blocked] || target == roleTrash && inTrash {
				continue // the person deleted it, or it is in the trash already: it stays as it is
			}
			p := map[string]any{"mailboxIds/" + m.boxes[target]: true}
			switch {
			case target == roleTrash:
				p["keywords/"+blocked] = true
			case inTrash:
				p["keywords/"+blocked] = nil
			}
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

// archiveName is the folder cleared mail goes to when the account has no archive mailbox yet.
const archiveName = "Archive"

// archive returns the id of the account's archive mailbox and creates it when it is missing.
func (m *Mail) archive(ctx context.Context) (string, error) {
	if id := m.boxes["archive"]; id != "" {
		return id, nil
	}
	if id := m.boxes[archiveName]; id != "" {
		return id, nil
	}
	res, err := m.c.Call(ctx, jmap.Invocation{"Mailbox/set", map[string]any{"accountId": m.acct, "create": map[string]any{
		"a": map[string]any{"name": archiveName, "role": "archive", "isSubscribed": true},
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
	m.boxes["archive"], m.names[id] = id, archiveName
	return id, nil
}

// clearable checks that s is a stream Clear empties and returns its mailbox key.
func clearable(s Stream) (string, error) {
	if s != Updates && s != Receipts {
		return "", fmt.Errorf("%w: clear works on updates and receipts", ErrInvalid)
	}
	return mailboxOf[s], nil
}

// Clear moves every message of Updates or Receipts to the archive, where search still finds it,
// and returns their ids: Restore with those ids undoes it.
func (m *Mail) Clear(ctx context.Context, s Stream) ([]string, error) {
	key, err := clearable(s)
	if err != nil {
		return nil, err
	}
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	arch, err := m.archive(ctx)
	if err != nil {
		return nil, err
	}
	box := m.boxes[key]
	var ids []string
	// Every pass moves what it found out of the stream, so the next query starts at 0 again.
	for {
		res, err := m.c.Call(ctx, jmap.Invocation{"Email/query", map[string]any{
			"accountId": m.acct, "filter": map[string]any{"inMailbox": box}, "limit": batch,
		}, "0"})
		if err != nil {
			return ids, err
		}
		var q struct {
			IDs []string `json:"ids"`
		}
		if err := decode(res[0], &q); err != nil {
			return ids, err
		}
		if len(q.IDs) == 0 {
			break
		}
		patches := map[string]map[string]any{}
		for _, id := range q.IDs {
			patches[id] = map[string]any{"mailboxIds/" + box: nil, "mailboxIds/" + arch: true}
		}
		if err := m.update(ctx, patches); err != nil {
			return ids, err
		}
		ids = append(ids, q.IDs...)
	}
	if ids == nil {
		ids = []string{}
	}
	return ids, nil
}

// Restore puts messages Clear archived back into Updates or Receipts. It moves only ids that are
// in the archive now and returns the ids it skipped.
func (m *Mail) Restore(ctx context.Context, s Stream, ids []string) ([]string, error) {
	key, err := clearable(s)
	if err != nil {
		return nil, err
	}
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	arch := m.boxes["archive"]
	if arch == "" {
		arch = m.boxes[archiveName]
	}
	skipped := []string{}
	for chunk := range slices.Chunk(ids, batch) {
		res, err := m.c.Call(ctx, jmap.Invocation{"Email/get", map[string]any{
			"accountId": m.acct, "ids": chunk, "properties": []string{"mailboxIds"},
		}, "0"})
		if err != nil {
			return skipped, err
		}
		var g struct {
			List []email `json:"list"`
		}
		if err := decode(res[0], &g); err != nil {
			return skipped, err
		}
		archived := map[string]bool{}
		for _, e := range g.List {
			archived[e.ID] = arch != "" && e.MailboxIDs[arch]
		}
		patches := map[string]map[string]any{}
		for _, id := range chunk {
			if !archived[id] {
				skipped = append(skipped, id)
				continue
			}
			patches[id] = map[string]any{"mailboxIds/" + arch: nil, "mailboxIds/" + m.boxes[key]: true}
		}
		if err := m.update(ctx, patches); err != nil {
			return skipped, err
		}
	}
	return skipped, nil
}
