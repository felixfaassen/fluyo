package mail

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

var receipt = Attachment{BlobID: "b2", Name: "ns-november.pdf", Type: "application/pdf", Size: 10}

// TestSaveDraft: a draft is created in Drafts with $draft and its Bcc; a new version replaces the
// old one in the same call and keeps the reply headers; only a draft can be replaced.
func TestSaveDraft(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	f.emails["dr"].InReplyTo, f.emails["dr"].References = []string{"<r1@x>"}, []string{"<r1@x>"}
	m := f.serve(t)
	id, err := m.SaveDraft(ctx, Draft{To: addr("femke@example.nl"), Bcc: addr("daan@example.nl"), Subject: "Travel", Text: "Hi", Attachments: []Attachment{receipt}})
	if err != nil || id != "sent-d" {
		t.Fatalf("SaveDraft = %q, %v", id, err)
	}
	e := f.sent[0]
	if e["mailboxIds"].(map[string]any)["dr"] != true || e["keywords"].(map[string]any)["$draft"] != true || e["bcc"] == nil {
		t.Errorf("draft %+v", e)
	}
	if a := e["attachments"].([]any); len(a) != 1 || a[0].(map[string]any)["blobId"] != "b2" {
		t.Errorf("attachments %+v", e["attachments"])
	}
	if _, err := m.SaveDraft(ctx, Draft{Subject: "Travel", Text: "Hi again", DraftID: "dr"}); err != nil {
		t.Fatal(err)
	}
	if f.emails["dr"] != nil {
		t.Error("the replaced draft is still there")
	}
	if e := f.sent[1]; e["inReplyTo"] == nil || e["to"] == nil {
		t.Errorf("new version %+v: reply headers lost", e)
	}
	if _, err := m.SaveDraft(ctx, Draft{Text: "x", DraftID: "m1"}); !errors.Is(err, ErrNotFound) || f.emails["m1"] == nil {
		t.Errorf("replacing a received message: %v", err)
	}
	if _, err := m.SaveDraft(ctx, Draft{Subject: "two\nlines"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("two-line subject: %v", err)
	}
	// A draft keeps the choice to send without the signature.
	off := false
	if _, err := m.SaveDraft(ctx, Draft{Text: "no signature", Sign: &off}); err != nil {
		t.Fatal(err)
	}
	if kw := f.sent[len(f.sent)-1]["keywords"].(map[string]any); kw[kwUnsigned] != true || kw["$draft"] != true || kw[kwSigned] != nil {
		t.Errorf("keywords of a draft without the signature: %v", kw)
	}
}

// TestDraftReadListDelete: Drafts lists the drafts only, ReadDraft and DeleteDraft refuse any other message.
func TestDraftReadListDelete(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	f.emails["dr"].To, f.emails["dr"].Bcc, f.emails["dr"].Subject = addr("femke@example.nl"), addr("daan@example.nl"), "Travel"
	f.emails["dr"].Keywords[kwUnsigned] = true
	m := f.serve(t)
	l, err := m.Drafts(ctx, Page{Limit: 20})
	if err != nil || len(l) != 1 || l[0].ID != "dr" || l[0].To[0].Email != "femke@example.nl" {
		t.Fatalf("Drafts = %+v, %v", l, err)
	}
	d, err := m.ReadDraft(ctx, "dr")
	if err != nil || d.Subject != "Travel" || len(d.Bcc) != 1 || d.Attachments == nil || d.Signature == nil || *d.Signature {
		t.Errorf("ReadDraft = %+v, %v", d, err)
	}
	if _, err := m.ReadDraft(ctx, "m1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ReadDraft of a received message: %v", err)
	}
	if err := m.DeleteDraft(ctx, "m1"); !errors.Is(err, ErrNotFound) || f.emails["m1"] == nil {
		t.Errorf("DeleteDraft of a received message: %v", err)
	}
	if err := m.DeleteDraft(ctx, "dr"); err != nil || f.emails["dr"] != nil {
		t.Errorf("DeleteDraft: %v", err)
	}
}

// TestSendFromDraft: the message carries the attachments, Bcc only in the envelope, and its draft
// leaves Drafts; a draft id that is no draft sends nothing.
func TestSendFromDraft(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	m := f.serve(t)
	f.emails["dr"].InReplyTo, f.emails["dr"].References = []string{"<r1@x>"}, []string{"<r0@x>", "<r1@x>"}
	if _, err := m.Send(ctx, Draft{To: addr("femke@example.nl"), Bcc: addr("daan@example.nl"), Subject: "Travel", Text: "Hi",
		Attachments: []Attachment{receipt}, DraftID: "dr"}); err != nil {
		t.Fatal(err)
	}
	e := f.sent[0]
	if fmt.Sprint(e["inReplyTo"]) != "[<r1@x>]" || fmt.Sprint(e["references"]) != "[<r0@x> <r1@x>]" {
		t.Errorf("a reply draft lost its conversation: inReplyTo %v, references %v", e["inReplyTo"], e["references"])
	}
	if e["bcc"] != nil || len(e["attachments"].([]any)) != 1 {
		t.Errorf("sent %+v", e)
	}
	if f.emails["dr"] != nil {
		t.Error("the draft is still in Drafts after sending")
	}
	if _, err := m.Send(ctx, Draft{To: addr("femke@example.nl"), Text: "x", DraftID: "m1"}); !errors.Is(err, ErrNotFound) || len(f.sent) != 1 {
		t.Errorf("send from a received message: %v, %d sent", err, len(f.sent))
	}
}

// TestSendRefuses: an address that is not valid and an attachment without a blob or a type send nothing.
func TestSendRefuses(t *testing.T) {
	ctx := context.Background()
	f := workshop()
	m := f.serve(t)
	for _, d := range []Draft{
		{To: addr("daan@"), Text: "x"},
		{To: addr("femke@example.nl"), Cc: []jmap.Address{{Name: "Daan", Email: "Daan <daan@example.nl>"}}, Text: "x"},
		{To: addr("femke@example.nl"), Text: "x", Attachments: []Attachment{{Name: "a.pdf", Type: "application/pdf"}}},
		{To: addr("femke@example.nl"), Text: "x", Attachments: []Attachment{{BlobID: "b", Name: "a.pdf"}}},
		{To: addr("femke@example.nl"), Text: "x", Attachments: []Attachment{{BlobID: "b", Name: "../a.pdf", Type: "application/pdf"}}},
	} {
		if _, err := m.Send(ctx, d); !errors.Is(err, ErrInvalid) {
			t.Errorf("Send(%+v) = %v, want ErrInvalid", d, err)
		}
	}
	if len(f.sent) != 0 {
		t.Errorf("%d sent", len(f.sent))
	}
}

// TestCorrespondents: newest first, each address once whatever its case, a name filled in from a
// later message, the user's own address and drafts left out.
func TestCorrespondents(t *testing.T) {
	a := func(name, mail string) jmap.Address { return jmap.Address{Name: name, Email: mail} }
	msgs := []email{
		{ReceivedAt: t0, From: []jmap.Address{a("Ruben de Wit", "ruben@example.nl")}, To: []jmap.Address{a("", "noor@example.nl")}},
		{ReceivedAt: t0.Add(2 * time.Hour), From: []jmap.Address{a("Noor", "Noor@example.nl")}, To: []jmap.Address{a("", "femke@example.nl")}, Cc: []jmap.Address{a("", "RUBEN@example.nl")}},
		{ReceivedAt: t0.Add(time.Hour), From: []jmap.Address{a("Femke Hoogland", "femke@example.nl")}},
		{ReceivedAt: t0.Add(3 * time.Hour), From: []jmap.Address{a("", "noor@example.nl")}, To: []jmap.Address{a("", "draft@example.nl")}, Keywords: map[string]bool{"$draft": true}},
	}
	got := correspondents(msgs, []identity{{Email: "noor@example.nl"}})
	want := []jmap.Address{a("Femke Hoogland", "femke@example.nl"), a("Ruben de Wit", "RUBEN@example.nl")}
	if !slices.Equal(got, want) {
		t.Errorf("correspondents = %+v, want %+v", got, want)
	}
}

// TestPeopleSkipsJunk: a sender in Junk, the trash or New senders is no one to suggest.
func TestPeopleSkipsJunk(t *testing.T) {
	f := workshop()
	f.extraBoxes = append(f.extraBoxes, map[string]any{"id": "jk", "name": "Junk", "role": "junk"})
	for id, b := range map[string]string{"x1": "jk", "x2": "tr", "x3": "ns"} {
		f.emails[id] = &email{ID: id, ThreadID: id, ReceivedAt: t0.Add(5 * time.Hour), From: addr(id + "@spam.example"), MailboxIDs: map[string]bool{b: true}, Keywords: map[string]bool{}}
	}
	got, err := f.serve(t).People(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range got {
		if strings.HasSuffix(a.Email, "@spam.example") {
			t.Errorf("suggests %s", a.Email)
		}
	}
	if len(got) == 0 {
		t.Error("no one to suggest at all")
	}
}
