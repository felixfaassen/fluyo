package mail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// Story is one story of a newsletter in Updates, as the magazine shows it.
type Story struct {
	ID         string       `json:"id" doc:"Story id: the message id, a dot and the story's place in it, from 0"`
	MessageID  string       `json:"messageId" doc:"Id of the message the story is in"`
	Sender     jmap.Address `json:"sender" doc:"Sender of the message"`
	ReceivedAt time.Time    `json:"receivedAt" doc:"When the message arrived"`
	Unread     bool         `json:"unread" doc:"True until the message is read"`
	Subject    string       `json:"subject" doc:"Subject of the message"`
	Title      string       `json:"title" doc:"The story's heading as the sender wrote it; a story without one takes its first sentence, a message that did not split its subject"`
	Lead       string       `json:"lead" doc:"The first paragraph, as plain text; may be empty"`
	LeadByAlma bool         `json:"leadByAlma" doc:"Alma, the instance's model, wrote the lead for a story that had none; the sender's own text has no such lead"`
	Picture    *string      `json:"picture" doc:"URL of the story's picture; null when it has none or its picture is on the web and the sender's pictures are blocked"`
	Link       string       `json:"link" doc:"The first web link in the story, empty when it has none"`
	Site       string       `json:"site" doc:"The host of link, for Read on <site>"`
	Images     string       `json:"images" enum:"none,blocked,allowed" doc:"The message's pictures on the web, as read-article gives them"`
	Whole      bool         `json:"whole" doc:"The message did not split: show it in its own layout with read-article"`
	Plain      bool         `json:"plain" doc:"A plain-text message"`
	Text       string       `json:"text,omitempty" doc:"The whole story as safe HTML (p, h3, ul, ol, li, table, strong, em, br and links): only when one message's stories are read"`
}

// PlainText is the story's text as text, for a terminal.
func (s Story) PlainText() string { return htmlText(s.Text) }

// StoryStore keeps each message's split on disk, one file per message under a folder per account,
// so the magazine reads stories without parsing every newsletter again.
type StoryStore struct {
	Dir string
}

// shortcut: a stored split stays when its message is deleted; prune files of messages that are
// gone if the folder grows.

var storyID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,255}$`)

func (s *StoryStore) path(acct, id string) (string, bool) {
	if s == nil || s.Dir == "" || !storyID.MatchString(id) {
		return "", false
	}
	sum := sha256.Sum256([]byte(acct))
	return filepath.Join(s.Dir, hex.EncodeToString(sum[:12]), id+".json"), true
}

// Get returns the stored split of message id, if there is one of the current rules.
func (s *StoryStore) Get(acct, id string) (Split, bool) {
	p, ok := s.path(acct, id)
	if !ok {
		return Split{}, false
	}
	b, err := os.ReadFile(p) //nolint:gosec // G304: a name made of a hash and a checked id
	if err != nil {
		return Split{}, false
	}
	var sp Split
	if json.Unmarshal(b, &sp) != nil || sp.Version != SplitVersion {
		return Split{}, false
	}
	return sp, true
}

// Put stores the split of message id, written whole or not at all.
func (s *StoryStore) Put(acct, id string, sp Split) error {
	p, ok := s.path(acct, id)
	if !ok {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(sp)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// WithStories lets m keep the splits it makes in s.
func (m *Mail) WithStories(s *StoryStore) *Mail {
	m.stories = s
	return m
}

type storyEmail struct {
	ID         string          `json:"id"`
	ReceivedAt time.Time       `json:"receivedAt"`
	From       []jmap.Address  `json:"from"`
	Subject    string          `json:"subject"`
	Keywords   map[string]bool `json:"keywords"`
	HTMLBody   []part          `json:"htmlBody"`
	TextBody   []part          `json:"textBody"`
	Atts       []part          `json:"attachments"`
	BodyValues map[string]struct {
		Value string `json:"value"`
	} `json:"bodyValues"`
}

var storyHead = []string{"id", "receivedAt", "from", "subject", "keywords"}

// split returns the split of e, from the store or made now and stored.
func (m *Mail) split(ctx context.Context, e storyEmail) (Split, error) {
	if sp, ok := m.stories.Get(m.acct, e.ID); ok {
		return sp, nil
	}
	full, err := m.storyEmails(ctx, []string{e.ID}, true)
	if err != nil {
		return Split{}, err
	}
	if len(full) == 0 {
		return Split{}, ErrNotFound
	}
	sp := splitEmail(full[0])
	if err := m.stories.Put(m.acct, e.ID, sp); err != nil {
		slog.Warn("stories: storing a split", "err", err) // the next read splits it again
	}
	return sp, nil
}

// splits returns the split of each message in heads by id: the stored ones, and the misses fetched
// in one call, split and stored.
func (m *Mail) splits(ctx context.Context, heads []storyEmail) (map[string]Split, error) {
	out := map[string]Split{}
	var misses []string
	for _, e := range heads {
		if sp, ok := m.stories.Get(m.acct, e.ID); ok {
			out[e.ID] = sp
		} else {
			misses = append(misses, e.ID)
		}
	}
	if len(misses) == 0 {
		return out, nil
	}
	full, err := m.storyEmails(ctx, misses, true)
	if err != nil {
		return nil, err
	}
	for _, e := range full {
		sp := splitEmail(e)
		if err := m.stories.Put(m.acct, e.ID, sp); err != nil {
			slog.Warn("stories: storing a split", "err", err) // the next read splits it again
		}
		out[e.ID] = sp
	}
	return out, nil
}

func splitEmail(e storyEmail) Split {
	var src []string
	for _, p := range e.HTMLBody {
		if p.Type == "text/html" {
			src = append(src, e.BodyValues[p.PartID].Value)
		}
	}
	if len(src) == 0 { // a server that gives an HTML-only message's body as its text body
		for _, p := range e.TextBody {
			if p.Type == "text/html" {
				src = append(src, e.BodyValues[p.PartID].Value)
			}
		}
	}
	if len(src) > 0 {
		cids := map[string]bool{}
		for _, p := range slices.Concat(e.HTMLBody, e.Atts) {
			if p.CID != "" && pictureTypes[p.Type] {
				cids[p.CID] = true
			}
		}
		return splitHTML(strings.Join(src, "\n"), e.Subject, cids)
	}
	var text []string
	for _, p := range e.TextBody {
		text = append(text, e.BodyValues[p.PartID].Value)
	}
	return splitPlain(strings.Join(text, "\n"), e.Subject)
}

// storyEmails gets messages with their heads and, with bodies, what a split needs.
func (m *Mail) storyEmails(ctx context.Context, ids []string, bodies bool) ([]storyEmail, error) {
	args := map[string]any{"accountId": m.acct, "ids": ids, "properties": storyHead}
	if bodies {
		args["properties"] = slices.Concat(storyHead, []string{"htmlBody", "textBody", "attachments", "bodyValues"})
		args["fetchHTMLBodyValues"], args["fetchTextBodyValues"] = true, true
		args["bodyProperties"] = []string{"partId", "blobId", "type", "cid"}
	}
	res, err := m.c.Call(ctx, jmap.Invocation{"Email/get", args, "0"})
	if err != nil {
		return nil, err
	}
	var g struct {
		List []storyEmail `json:"list"`
	}
	return g.List, decode(res[0], &g)
}

// SplitNew splits the Updates mail that arrived since since and has no stored split yet, and
// stores it: the scheduler calls it, so the magazine opens at once. With a, Alma then tidies each
// new split. It returns how many it split.
func (m *Mail) SplitNew(ctx context.Context, since time.Time, a *Alma) (int, error) {
	if m.stories == nil {
		return 0, nil
	}
	if err := m.ensure(ctx); err != nil {
		return 0, err
	}
	ids, err := m.ids(ctx, map[string]any{"operator": "AND", "conditions": []any{
		map[string]any{"inMailbox": m.boxes[mailboxOf[Updates]]},
		map[string]any{"after": since.UTC().Format(time.RFC3339)},
	}})
	if err != nil {
		return 0, err
	}
	var split []string
	var errs []error
	for _, id := range ids {
		if _, ok := m.stories.Get(m.acct, id); ok {
			continue
		}
		if _, err := m.split(ctx, storyEmail{ID: id}); err != nil {
			errs = append(errs, err)
			continue
		}
		split = append(split, id)
	}
	if a != nil {
		_, err := m.tidyStored(ctx, a, split, len(split))
		errs = append(errs, err)
	}
	return len(split), errors.Join(errs...)
}

// maxTidyBack is how many older splits Alma tidies per scheduler tick, so a newly configured
// model works through the back catalogue without a burst.
const maxTidyBack = 10

// TidyBack lets Alma tidy up to maxTidyBack stored splits in Updates it has not seen, newest first.
// shortcut: it looks at the newest maxSplitNew messages of Updates only; page further back if
// people want older newsletters tidied.
func (m *Mail) TidyBack(ctx context.Context, a *Alma) (int, error) {
	if m.stories == nil || a == nil {
		return 0, nil
	}
	if err := m.ensure(ctx); err != nil {
		return 0, err
	}
	ids, err := m.ids(ctx, map[string]any{"inMailbox": m.boxes[mailboxOf[Updates]]})
	if err != nil {
		return 0, err
	}
	return m.tidyStored(ctx, a, ids, maxTidyBack)
}

// tidyStored lets Alma tidy the stored splits of ids it has work on, at most n, in order, and
// stores each result. It stops at the first failed model call (logged): the rest wait for a later tick.
func (m *Mail) tidyStored(ctx context.Context, a *Alma, ids []string, n int) (int, error) {
	var todo []string
	for _, id := range ids {
		if sp, ok := m.stories.Get(m.acct, id); ok && tidyable(sp) && len(todo) < n {
			todo = append(todo, id)
		}
	}
	if len(todo) == 0 {
		return 0, nil
	}
	heads, err := m.storyEmails(ctx, todo, false)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, e := range heads {
		sp, ok := m.stories.Get(m.acct, e.ID)
		if !ok {
			continue
		}
		out, err := tidy(ctx, a, e, sp)
		if err != nil {
			return done, nil // logged by tidy; not the mail server's error
		}
		if err := m.stories.Put(m.acct, e.ID, out); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

// ids returns the ids of the messages matching filter, newest first, at most maxSplitNew.
func (m *Mail) ids(ctx context.Context, filter map[string]any) ([]string, error) {
	res, err := m.c.Call(ctx, jmap.Invocation{"Email/query", map[string]any{
		"accountId": m.acct, "filter": filter, "limit": maxSplitNew,
		"sort": []any{map[string]any{"property": "receivedAt", "isAscending": false}},
	}, "0"})
	if err != nil {
		return nil, err
	}
	var q struct {
		IDs []string `json:"ids"`
	}
	return q.IDs, decode(res[0], &q)
}

const (
	maxSplitNew = 200 // newsletters split in one scheduler tick; the rest are split when read
	storyBatch  = 20  // messages read at a time for the magazine
	maxScan     = 500 // messages the magazine looks through for one page of stories
)

// UpdateStories returns a page of the stories in Updates, newest message first and each
// message's stories in their order, without their text. Senders hidden from the reading view
// are left out. pictures is the absolute URL that a message id and "/pictures/" and a content id
// are appended to for a picture of the message itself.
func (m *Mail) UpdateStories(ctx context.Context, p Page, pictures string) ([]Story, error) {
	if err := valid(p); err != nil {
		return nil, err
	}
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	allow := parseState(m.sieve.text).Images
	skip := p.Offset
	out := []Story{}
	for pos := 0; pos < maxScan && len(out) < p.Limit; pos += storyBatch {
		// from, so updates can leave out a hidden sender's mail that slipped past the query filter.
		msgs, n, err := m.updates(ctx, Page{Offset: pos, Limit: storyBatch}, []string{"id", "from"}, false)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			break
		}
		heads, err := m.storyEmails(ctx, emailIDs(msgs), false)
		if err != nil {
			return nil, err
		}
		slices.SortStableFunc(heads, func(a, b storyEmail) int { return b.ReceivedAt.Compare(a.ReceivedAt) })
		splits, err := m.splits(ctx, heads)
		if err != nil {
			return nil, err
		}
		for _, e := range heads {
			if len(out) == p.Limit {
				break
			}
			sp, ok := splits[e.ID]
			if !ok {
				continue // gone between the query and the get
			}
			if skip >= len(sp.Stories) {
				skip -= len(sp.Stories)
				continue
			}
			for i := skip; i < len(sp.Stories) && len(out) < p.Limit; i++ {
				st := story(e, sp, i, pictures, allow)
				st.Text = ""
				out = append(out, st)
			}
			skip = 0
		}
	}
	return out, nil
}

func emailIDs(l []email) []string {
	out := make([]string, len(l))
	for i, e := range l {
		out[i] = e.ID
	}
	return out
}

// Stories returns all stories of message id, each with its text.
func (m *Mail) Stories(ctx context.Context, id, pictures string) ([]Story, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	heads, err := m.storyEmails(ctx, []string{id}, false)
	if err != nil {
		return nil, err
	}
	if len(heads) == 0 {
		return nil, ErrNotFound
	}
	sp, err := m.split(ctx, heads[0])
	if err != nil {
		return nil, err
	}
	allow := parseState(m.sieve.text).Images
	out := make([]Story, len(sp.Stories))
	for i := range sp.Stories {
		out[i] = story(heads[0], sp, i, pictures, allow)
	}
	return out, nil
}

// story turns story i of a stored split into what the magazine shows, with its picture as a URL
// that may load now: one of the message itself always, one on the web only for an allowed sender.
func story(e storyEmail, sp Split, i int, pictures string, allow []string) Story {
	s := sp.Stories[i]
	st := Story{
		ID: e.ID + "." + strconv.Itoa(i), MessageID: e.ID, ReceivedAt: e.ReceivedAt, Unread: !e.Keywords["$seen"], Subject: e.Subject,
		Title: s.Title, Lead: s.Lead, LeadByAlma: s.LeadByAlma, Link: s.Link, Whole: s.Whole, Plain: s.Plain, Text: s.Text, Images: ImagesNone,
	}
	if len(e.From) > 0 {
		st.Sender = e.From[0]
	}
	allowed := slices.ContainsFunc(e.From, func(a jmap.Address) bool { return inList(a.Email, allow) })
	if sp.Remote {
		st.Images = map[bool]string{true: ImagesAllowed, false: ImagesBlocked}[allowed]
	}
	switch {
	case strings.HasPrefix(s.Picture, "cid:"):
		u := pictures + url.PathEscape(e.ID) + "/pictures/" + url.PathEscape(s.Picture[4:])
		st.Picture = &u
	case s.Picture != "" && allowed:
		u := s.Picture
		st.Picture = &u
	}
	if u, err := url.Parse(s.Link); err == nil && u.Host != "" {
		st.Site = strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	}
	return st
}
