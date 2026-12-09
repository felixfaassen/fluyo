package mail

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
)

// TestPrefix: the last word matches as the start of a word while it is typed; a trailing space,
// quotes or a * the person typed leave the text as it is.
func TestPrefix(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"p", "p*"},
		{"pak", "pak*"},
		{"workshop pak", "workshop pak*"},
		{"pakhuis ", "pakhuis"},
		{`"pakhuis roadmap"`, `"pakhuis roadmap"`},
		{`roadmap "pak`, `roadmap "pak`},
		{"pak*", "pak*"},
		{"", ""},
		{"  ", ""},
	} {
		if got := prefix(c.in); got != c.want {
			t.Errorf("prefix(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestTextFilter: a prefixed last word goes out both ways in one OR, so it keeps its stems.
func TestTextFilter(t *testing.T) {
	or := func(typed, pre string) map[string]any {
		return map[string]any{"operator": "OR", "conditions": []any{map[string]any{"text": typed}, map[string]any{"text": pre}}}
	}
	for _, c := range []struct {
		in   string
		want map[string]any
	}{
		{"rooms", or("rooms", "rooms*")},
		{"workshop pak", or("workshop pak", "workshop pak*")},
		{"rooms ", map[string]any{"text": "rooms"}},
		{`"upper room"`, map[string]any{"text": `"upper room"`}},
	} {
		if got := textFilter(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("textFilter(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestParseQuery(t *testing.T) {
	for _, c := range []struct {
		in   string
		want Query
	}{
		{"pakhuis roadmap", Query{Text: "pakhuis roadmap"}},
		{"from:ruben pakhuis", Query{Text: "pakhuis", From: "ruben"}},
		{`From:"Ruben de Wit"`, Query{From: "Ruben de Wit"}},
		{"has:attachment invoice", Query{Text: "invoice", HasAttachment: true}},
		{"has:photo", Query{Text: "has:photo"}},
		{"in:archive", Query{In: "archive"}},
		{`in:"Belastingen 2026" aangifte`, Query{Text: "aangifte", In: "Belastingen 2026"}},
		{"subject:pakhuis from:", Query{Text: "subject:pakhuis from:"}},
		{`"pakhuis roadmap"  from:sanne`, Query{Text: `"pakhuis roadmap"`, From: "sanne"}},
		{"  ", Query{}},
		{"pakhuis ", Query{Text: "pakhuis "}},
		{"pak from:ruben ", Query{Text: "pak ", From: "ruben"}},
		{"from:ruben ", Query{From: "ruben"}},
	} {
		if got := ParseQuery(c.in); got != c.want {
			t.Errorf("ParseQuery(%q) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

// pakhuis is the workshop conversation about the Pakhuis, with a floor plan, plus mail about the
// Pakhuis in the Archive (on To reply before), the trash, Junk, a folder and a draft.
func pakhuis() *fakeStore {
	f := workshop()
	f.extraBoxes = []map[string]any{{"id": "ar", "name": "Archive", "role": "archive"}, {"id": "jk", "name": "Junk", "role": "junk"}, {"id": "hk", "name": "Havenkwartier"}}
	f.emails["m1"].Subject = "Workshop at the Pakhuis"
	f.emails["m1"].MailboxIDs["rp"] = true
	f.emails["m1"].Attachments = []mailPart{{Attachment: Attachment{"bp", "pakhuis-floorplan.pdf", "application/pdf", 10}}, {Attachment: Attachment{"ba", "agenda.pdf", "application/pdf", 10}}}
	f.emails["r1"].Attachments = []mailPart{{Attachment: Attachment{"bn", "pakhuis-notes.txt", "text/plain", 10}}}
	at := func(h int) time.Time { return t0.Add(-time.Duration(h) * time.Hour) }
	f.emails["a1"] = &email{ID: "a1", ThreadID: "a", ReceivedAt: at(1), From: addr("sanne@example.nl"), Subject: "Photos from the Pakhuis", MailboxIDs: map[string]bool{"ar": true}, Keywords: map[string]bool{"$fluyo-toreply": true}}
	f.emails["t1"] = &email{ID: "t1", ThreadID: "t", ReceivedAt: at(2), From: addr("jeroen@example.nl"), Subject: "Open evening at the Pakhuis", MailboxIDs: map[string]bool{"tr": true}, Keywords: map[string]bool{}}
	f.emails["j1"] = &email{ID: "j1", ThreadID: "j", ReceivedAt: at(3), From: addr("win@spam.test"), Subject: "Pakhuis prize", MailboxIDs: map[string]bool{"jk": true}, Keywords: map[string]bool{}}
	f.emails["h1"] = &email{ID: "h1", ThreadID: "h", ReceivedAt: at(4), From: addr("gemeente@example.nl"), Subject: "Pakhuis permit", MailboxIDs: map[string]bool{"hk": true}, Keywords: map[string]bool{}}
	f.emails["d1"] = &email{ID: "d1", ThreadID: "d", ReceivedAt: at(5), From: addr("noor@example.nl"), Subject: "Pakhuis draft", MailboxIDs: map[string]bool{"dr": true}, Keywords: map[string]bool{"$draft": true}}
	return f
}

func ids(l []Summary) []string {
	out := []string{}
	for _, s := range l {
		out = append(out, s.ID)
	}
	return out
}

func TestSearchByConversation(t *testing.T) {
	ctx := context.Background()
	m := pakhuis().serve(t)
	got, err := m.Search(ctx, ParseQuery("pakhuis"), Page{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids(got), []string{"m1", "a1", "t1", "h1"}) {
		t.Fatalf("found %v, want the workshop, the Archive, the trash and the folder, newest first: Junk and drafts left out", ids(got))
	}
	w := got[0]
	if w.Count != 3 || len(w.Participants) != 2 || !w.Unread {
		t.Errorf("the workshop as a conversation: %+v", w)
	}
	if w.In != "inbox" || !slices.Equal(w.Piles, []Stream{ToReply}) || !slices.Equal(w.Matches, []string{"pakhuis-notes.txt", "pakhuis-floorplan.pdf"}) {
		t.Errorf("the workshop's pills: in %q piles %v matches %v", w.In, w.Piles, w.Matches)
	}
	if a := got[1]; a.In != "archive" || !slices.Equal(a.Piles, []Stream{ToReply}) {
		t.Errorf("archived: in %q piles %v, want archive and the To reply it had", a.In, a.Piles)
	}
	if got[2].In != "trash" || got[3].In != "folder" || got[3].Folder != "Havenkwartier" {
		t.Errorf("trash and folder: %+v %+v", got[2], got[3])
	}

	if p, err := m.Search(ctx, Query{Text: "pakhuis"}, Page{Offset: 1, Limit: 2}); err != nil || !slices.Equal(ids(p), []string{"a1", "t1"}) {
		t.Errorf("the second page: %v %v", err, ids(p))
	}

	msgs, err := m.SearchMessages(ctx, Query{Text: "pakhuis"}, Page{Limit: 10})
	if err != nil || len(msgs) != 5 || msgs[1].ID != "r1" || msgs[0].Count != 0 || msgs[0].In != "inbox" {
		t.Errorf("by message: %v %+v", err, msgs)
	}
}

func TestSearchFilters(t *testing.T) {
	ctx := context.Background()
	m := pakhuis().serve(t)
	for _, c := range []struct {
		q    string
		want []string
	}{
		{"pakhuis from:sanne", []string{"a1"}},
		{"pakhuis has:attachment", []string{"m1"}},
		{"floorplan", []string{"m1"}},
		{"in:archive", []string{"a1"}},
		{"pakhuis in:trash", []string{"t1"}},
		{"pakhuis in:spam", []string{"j1"}},
		{"pakhuis in:toreply", []string{"m1", "a1"}},
		{"in:inbox pakhuis", []string{"m1"}},
		{"in:havenkwartier", []string{"h1"}},
		{"pakhuis roadmap", []string{}},
		{"pakh in:archive", []string{"a1"}},
		{"floorpl", []string{"m1"}},
	} {
		got, err := m.Search(ctx, ParseQuery(c.q), Page{Limit: 10})
		if err != nil || !slices.Equal(ids(got), c.want) {
			t.Errorf("%q: %v %v, want %v", c.q, err, ids(got), c.want)
		}
	}
}

func TestSearchRefuses(t *testing.T) {
	ctx := context.Background()
	m := pakhuis().serve(t)
	for _, q := range []Query{{}, {Text: "  "}, {In: "nowhere"}} {
		if _, err := m.Search(ctx, q, Page{Limit: 10}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v, want ErrInvalid", q, err)
		}
	}
	if got, err := workshop().serve(t).Search(ctx, Query{In: "archive"}, Page{Limit: 10}); err != nil || len(got) != 0 {
		t.Errorf("in:archive without an Archive: %v %v", err, got)
	}
}
