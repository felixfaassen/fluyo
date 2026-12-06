package mail

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// Reading is one update as readable text: what the reading view shows and what an agent reads.
type Reading struct {
	ID         string         `json:"id" doc:"Message id"`
	ThreadID   string         `json:"threadId" doc:"Id of the conversation the message belongs to"`
	ReceivedAt time.Time      `json:"receivedAt" doc:"When the message arrived"`
	From       []jmap.Address `json:"from" doc:"Sender"`
	Subject    string         `json:"subject" doc:"Subject line"`
	Unread     bool           `json:"unread" doc:"True until the message is read"`
	Text       string         `json:"text" doc:"The whole body as text; an HTML-only message is turned into text, paragraphs, headings and links kept, pictures left out"`
	Pictures   int            `json:"pictures" doc:"Number of pictures the message carries; text is empty for one sent as pictures only"`
}

// ReadUpdates returns a page of Updates message by message, newest first, each with its whole
// body as text. Senders hidden from the reading view are left out; their mail stays in Updates.
func (m *Mail) ReadUpdates(ctx context.Context, p Page) ([]Reading, error) {
	if err := valid(p); err != nil {
		return nil, err
	}
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	msgs, _, err := m.updates(ctx, p, slices.Concat(summaryProps, []string{"textBody", "bodyValues", "attachments"}), true)
	if err != nil {
		return nil, err
	}
	out := make([]Reading, 0, len(msgs))
	for _, e := range msgs {
		r := Reading{ID: e.ID, ThreadID: e.ThreadID, ReceivedAt: e.ReceivedAt, From: list(e.From),
			Subject: e.Subject, Unread: !e.Keywords["$seen"], Text: bodyText(e)}
		for _, a := range e.Attachments {
			if strings.HasPrefix(a.Type, "image/") {
				r.Pictures++
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// updates returns a page of the Updates stream, newest first, with the given properties and, with
// text, the text bodies. Senders hidden from the reading view are left out. n is the number of
// messages the page held before that, so 0 means the end.
func (m *Mail) updates(ctx context.Context, p Page, props []string, text bool) (msgs []email, n int, err error) {
	hidden := parseState(m.sieve.text).Hidden
	filter := map[string]any{"inMailbox": m.boxes[mailboxOf[Updates]]}
	if len(hidden) > 0 {
		// shortcut: JMAP's from filter matches words, so hiding ann@x.nl can also leave out
		// joann@x.nl; filter by exact address in Go with a cursor if that shows up.
		not := make([]any, len(hidden))
		for i, h := range hidden {
			not[i] = map[string]any{"from": strings.TrimPrefix(h, "@")}
		}
		filter = map[string]any{"operator": "AND", "conditions": []any{filter, map[string]any{"operator": "NOT", "conditions": not}}}
	}
	res, err := m.c.Call(ctx,
		jmap.Invocation{"Email/query", map[string]any{
			"accountId": m.acct, "filter": filter, "position": p.Offset, "limit": p.Limit,
			"sort": []any{map[string]any{"property": "receivedAt", "isAscending": false}},
		}, "0"},
		jmap.Invocation{"Email/get", map[string]any{
			"accountId": m.acct, "fetchTextBodyValues": text, "properties": props,
			"#ids": map[string]any{"resultOf": "0", "name": "Email/query", "path": "/ids"},
		}, "1"})
	if err != nil {
		return nil, 0, err
	}
	var g struct {
		List []email `json:"list"`
	}
	if err := decode(res[1], &g); err != nil {
		return nil, 0, err
	}
	// The full-text index lags delivery, so the newest mail of a hidden sender can slip past the filter.
	msgs = slices.DeleteFunc(g.List, func(e email) bool {
		return slices.ContainsFunc(e.From, func(a jmap.Address) bool { return inList(a.Email, hidden) })
	})
	return msgs, len(g.List), nil
}

// maxMarkRead bounds the messages one MarkRead takes: a reading view sends a few at a time.
const maxMarkRead = 100

// MarkRead marks each message read, one message at a time and not its whole conversation: the
// reading view reads updates one by one. Before lists the messages that changed, for Undo.
func (m *Mail) MarkRead(ctx context.Context, ids []string) ([]Before, error) {
	if len(ids) == 0 || len(ids) > maxMarkRead {
		return nil, fmt.Errorf("%w: give 1 to %d message ids", ErrInvalid, maxMarkRead)
	}
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	msgs, err := m.emails(ctx, ids, []string{"id", "mailboxIds", "keywords"})
	if err != nil {
		return nil, err
	}
	if len(msgs) < len(slices.Compact(slices.Sorted(slices.Values(ids)))) {
		return nil, ErrNotFound
	}
	patches := map[string]map[string]any{}
	before := []Before{}
	for _, e := range msgs {
		if e.Keywords["$seen"] {
			continue
		}
		patches[e.ID] = map[string]any{"keywords/$seen": true, "keywords/" + back: nil}
		before = append(before, m.before(e))
	}
	return before, m.update(ctx, patches)
}

// Hide hides a sender, or anyone at a domain ("@example.com"), from the reading view of
// Updates, or shows them again. Their mail stays in Updates and in its list.
func (m *Mail) Hide(ctx context.Context, from string, hidden bool) error {
	return m.listSender(ctx, from, func(s *senders) *[]string { return &s.Hidden }, hidden, false)
}

// listSender puts a sender into the list of the Sieve state that pick gives, or takes them out.
// With cover, taking an address out also takes out the "@" domain entry that covers it, so the
// address is out of the list after all.
func (m *Mail) listSender(ctx context.Context, from string, pick func(*senders) *[]string, on, cover bool) error {
	who, err := sender(from)
	if err != nil {
		return err
	}
	// Two writers at once: the loser re-reads the script and tries again, as refile does.
	for attempt := 0; ; attempt++ {
		if err := m.ensure(ctx); err != nil {
			return err
		}
		st := parseState(m.sieve.text)
		l := pick(&st)
		*l = slices.DeleteFunc(*l, func(a string) bool {
			return a == who || cover && !on && who[0] != '@' && a[0] == '@' && strings.HasSuffix(who, a)
		})
		if on {
			*l = append(*l, who)
			slices.Sort(*l)
		}
		err = m.writeScript(ctx, render(st, m.boxes, m.names))
		if err == nil || attempt == 2 || !stateMismatch(err) {
			return err
		}
	}
}

// Hidden returns the senders hidden from the reading view, addresses and "@" domains, sorted.
func (m *Mail) Hidden(ctx context.Context) ([]string, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	return list(parseState(m.sieve.text).Hidden), nil
}

// inList reports whether addr is in a sender list, as an address or at a domain.
func inList(addr string, l []string) bool {
	addr = strings.ToLower(addr)
	for _, h := range l {
		if h == addr || h[0] == '@' && strings.HasSuffix(addr, h) {
			return true
		}
	}
	return false
}

// bodyText joins the text parts of e; an HTML part, which JMAP gives when a message has no
// plain text, becomes text.
func bodyText(e email) string {
	var text []string
	for _, p := range e.TextBody {
		v := e.BodyValues[p.PartID].Value
		if p.Type == "text/html" {
			v = htmlText(v)
		}
		text = append(text, v)
	}
	return strings.Join(text, "\n")
}

var (
	htmlTag   = regexp.MustCompile(`(?s)<!--.*?-->|<(/?)([a-zA-Z][a-zA-Z0-9]*)([^>]*)>`)
	htmlHref  = regexp.MustCompile(`(?i)\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	htmlSpace = regexp.MustCompile(`[ \t\r\n\f\x{a0}]+`)
	htmlBreak = regexp.MustCompile(`\n{3,}`)
)

// htmlText turns an HTML body into readable text: blocks become lines and paragraphs, list items
// "- " lines, a link keeps its address after its words; scripts, styles and pictures are left out.
// The result is text and is shown as text, never as HTML.
func htmlText(src string) string {
	var b strings.Builder
	skip := "" // inside script, style, head or title: everything up to its end tag is left out
	var href string
	var linkText strings.Builder
	write := func(s string) {
		b.WriteString(s)
		if href != "" {
			linkText.WriteString(s)
		}
	}
	text := func(s string) {
		if skip != "" {
			return
		}
		if s = htmlSpace.ReplaceAllString(html.UnescapeString(s), " "); s != "" {
			write(s)
		}
	}
	pos := 0
	for _, loc := range htmlTag.FindAllStringSubmatchIndex(src, -1) {
		text(src[pos:loc[0]])
		pos = loc[1]
		if loc[4] < 0 { // a comment
			continue
		}
		end := loc[3] > loc[2]
		tag := strings.ToLower(src[loc[4]:loc[5]])
		if skip != "" {
			if end && tag == skip {
				skip = ""
			}
			continue
		}
		switch tag {
		case "script", "style", "head", "title":
			if !end {
				skip = tag
			}
		case "br":
			write("\n")
		case "p", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "table", "ul", "ol", "hr":
			write("\n\n")
		case "div", "tr", "section", "article", "header", "footer":
			write("\n")
		case "li":
			if !end {
				write("\n- ")
			}
		case "td", "th":
			write(" ")
		case "a":
			if !end {
				href, linkText = "", strings.Builder{}
				if m := htmlHref.FindStringSubmatch(src[loc[6]:loc[7]]); m != nil {
					href = strings.TrimSpace(html.UnescapeString(m[1] + m[2] + m[3]))
				}
				if !strings.HasPrefix(href, "http://") && !strings.HasPrefix(href, "https://") {
					href = ""
				}
				continue
			}
			if href != "" && !strings.Contains(linkText.String(), href) {
				b.WriteString(" (" + href + ")")
			}
			href = ""
		}
	}
	text(src[pos:])
	lines := strings.Split(b.String(), "\n")
	for i, l := range lines {
		lines[i] = strings.Join(strings.Fields(l), " ")
	}
	return strings.TrimSpace(htmlBreak.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}
