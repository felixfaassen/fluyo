package mail

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

func TestHTMLText(t *testing.T) {
	in := `<html><head><title>Week 49</title><style>p{color:red}</style></head><body>
<!-- tracking --><script>alert("x")</script>
<table><tr><td><h1>Week&nbsp;49: low water</h1></td></tr>
<tr><td><p>Barges held at   half load.<br>Better next week.</p>
<ul><li>Terneuzen &amp; locks</li><li>Ports report</li></ul>
<p><a href="https://example.nl/issue?a=1&amp;b=2">Read the whole issue</a>
<a href="https://example.nl/x">https://example.nl/x</a> <a href="javascript:evil()">bad</a></p>
<img src="https://example.nl/pixel.gif" alt="pixel"></td></tr></table></body></html>`
	want := "Week 49: low water\n\nBarges held at half load.\nBetter next week.\n\n- Terneuzen & locks\n- Ports report\n\n" +
		"Read the whole issue (https://example.nl/issue?a=1&b=2) https://example.nl/x bad"
	if got := htmlText(in); got != want {
		t.Errorf("htmlText:\n%q\nwant\n%q", got, want)
	}
	if got := htmlText("<p>unclosed <b>bold"); got != "unclosed bold" {
		t.Errorf("unclosed tags: %q", got)
	}
}

// updates fills a store with three updates from two senders, newest first: u3 (HTML only), u2, u1.
func updates() *fakeStore {
	at := func(h int) time.Time { return time.Date(2026, 12, 4, h, 0, 0, 0, time.UTC) }
	mk := func(id, from string, h int, typ, body string) *email {
		e := &email{ID: id, ReceivedAt: at(h), Subject: "Subject " + id, From: []jmap.Address{{Email: from}},
			MailboxIDs: map[string]bool{"up": true}, Keywords: map[string]bool{}}
		e.TextBody = append(e.TextBody, struct {
			PartID string `json:"partId"`
			Type   string `json:"type"`
		}{"1", typ})
		e.BodyValues = map[string]struct {
			Value string `json:"value"`
		}{"1": {body}}
		return e
	}
	u3 := mk("u3", "news@pakhuis.example", 9, "text/html", "<p>Winter market</p><p>Soup is free</p>")
	u3.Attachments = []mailPart{{Attachment: Attachment{Name: "a.png", Type: "image/png"}}, {Attachment: Attachment{Name: "b.pdf", Type: "application/pdf"}}}
	return &fakeStore{emails: map[string]*email{
		"u1": mk("u1", "lab@stadslab.example", 7, "text/plain", "Five experiments"),
		"u2": mk("u2", "lab@stadslab.example", 8, "text/plain", "Open evening"),
		"u3": u3,
		"i1": {ID: "i1", ReceivedAt: at(10), MailboxIDs: map[string]bool{"in": true}, Keywords: map[string]bool{}},
	}}
}

func readingIDs(l []Reading) []string {
	out := []string{}
	for _, r := range l {
		out = append(out, r.ID)
	}
	return out
}

func TestReadUpdatesPagesAsText(t *testing.T) {
	ctx := context.Background()
	m := updates().serve(t)
	first, err := m.ReadUpdates(ctx, Page{Limit: 2})
	if err != nil || !slices.Equal(readingIDs(first), []string{"u3", "u2"}) {
		t.Fatalf("first page: %v %v", err, readingIDs(first))
	}
	if first[0].Text != "Winter market\n\nSoup is free" || first[0].Pictures != 1 || !first[0].Unread {
		t.Errorf("the HTML-only update: %+v", first[0])
	}
	next, err := m.ReadUpdates(ctx, Page{Offset: 2, Limit: 2})
	if err != nil || !slices.Equal(readingIDs(next), []string{"u1"}) || next[0].Text != "Five experiments" {
		t.Errorf("second page: %v %+v", err, next)
	}
	if _, err := m.ReadUpdates(ctx, Page{}); err == nil {
		t.Error("a page without a limit is refused")
	}
}

func TestHideSenderAndShowAgain(t *testing.T) {
	ctx := context.Background()
	f := updates()
	m := f.serve(t)
	if err := m.Hide(ctx, "Lab@Stadslab.example", true); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.ReadUpdates(ctx, Page{Limit: 10}); !slices.Equal(readingIDs(got), []string{"u3"}) {
		t.Errorf("with the sender hidden: %v", readingIDs(got))
	}
	if h, _ := m.Hidden(ctx); !slices.Equal(h, []string{"lab@stadslab.example"}) {
		t.Errorf("hidden: %v", h)
	}
	if !strings.Contains(f.script, `"hidden":["lab@stadslab.example"]`) {
		t.Errorf("the hidden list is kept in the Sieve state: %s", f.script)
	}
	if got, _ := m.ListMessages(ctx, Updates, Page{Limit: 10}); len(got) != 3 {
		t.Errorf("a hidden sender's mail stays in Updates: %d messages", len(got))
	}
	if err := m.Hide(ctx, "@pakhuis.example", true); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.ReadUpdates(ctx, Page{Limit: 10}); len(got) != 0 {
		t.Errorf("a hidden domain: %v", readingIDs(got))
	}
	if err := m.Hide(ctx, "lab@stadslab.example", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.ReadUpdates(ctx, Page{Limit: 10}); !slices.Equal(readingIDs(got), []string{"u2", "u1"}) {
		t.Errorf("shown again: %v", readingIDs(got))
	}
	if err := m.Hide(ctx, "not an address", true); err == nil {
		t.Error("a sender that is no address is refused")
	}
}

func TestMarkReadOneBatchAndUndo(t *testing.T) {
	ctx := context.Background()
	f := updates()
	f.emails["u1"].Keywords["$seen"] = true
	m := f.serve(t)
	if _, err := m.ReadUpdates(ctx, Page{Limit: 1}); err != nil { // ensure ran: the calls below are the batch
		t.Fatal(err)
	}
	f.calls = nil
	before, err := m.MarkRead(ctx, []string{"u3", "u2", "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if !f.emails["u3"].Keywords["$seen"] || !f.emails["u2"].Keywords["$seen"] {
		t.Error("both unread updates are read")
	}
	if n := strings.Count(strings.Join(f.calls, " "), "Email/set"); n != 1 {
		t.Errorf("%d Email/set calls, want one for the batch", n)
	}
	changed := []string{}
	for _, b := range before {
		changed = append(changed, b.ID)
	}
	if slices.Sort(changed); !slices.Equal(changed, []string{"u2", "u3"}) {
		t.Fatalf("undo list: %+v, want u2 and u3, the read u1 left out", before)
	}
	if err := m.Undo(ctx, before); err != nil {
		t.Fatal(err)
	}
	if f.emails["u3"].Keywords["$seen"] || f.emails["u2"].Keywords["$seen"] || !f.emails["u1"].Keywords["$seen"] {
		t.Error("undo makes the batch unread again and leaves u1 read")
	}
	if _, err := m.MarkRead(ctx, []string{"nope"}); err == nil {
		t.Error("an unknown id fails")
	}
	if _, err := m.MarkRead(ctx, nil); err == nil {
		t.Error("no ids is refused")
	}
}
