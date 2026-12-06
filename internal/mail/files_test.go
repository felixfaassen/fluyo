package mail

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestKindOf(t *testing.T) {
	for _, c := range []struct {
		typ, name string
		want      Kind
	}{
		{"image/png", "a.png", Image},
		{"IMAGE/JPEG; name=x", "x", Image},
		{"application/pdf", "a.pdf", PDF},
		{"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "a.xlsx", Sheet},
		{"application/vnd.oasis.opendocument.spreadsheet", "a.ods", Sheet},
		{"text/csv", "a.csv", Sheet},
		{"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "a.docx", Document},
		{"application/vnd.openxmlformats-officedocument.presentationml.presentation", "a.pptx", Document},
		{"application/vnd.oasis.opendocument.text", "a.odt", Document},
		{"text/plain", "notes.txt", Document},
		{"application/zip", "a.zip", Other},
		{"application/octet-stream", "Report.PDF", PDF},
		{"", "plan.xlsx", Sheet},
		{"application/octet-stream", "blob", Other},
	} {
		if got := KindOf(c.typ, c.name); got != c.want {
			t.Errorf("KindOf(%q, %q) = %q, want %q", c.typ, c.name, got, c.want)
		}
	}
}

// TestFilesOfMessage: an inline image with a Content-ID is part of the layout and stays out; a
// search keeps files by name, by sender, or marked as found inside.
func TestFilesOfMessage(t *testing.T) {
	var e fileEmail
	e.ID = "m1"
	for _, a := range []struct{ name, typ, disp, cid string }{
		{"floorplan.pdf", "application/pdf", "attachment", ""},
		{"logo.png", "image/png", "inline", "logo1"},
		{"photo.jpg", "image/jpeg", "inline", ""}, // inline without a Content-ID is a file the sender put in the text
		{"agenda.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "attachment", ""},
	} {
		e.Attachments = append(e.Attachments, struct {
			BlobID      string `json:"blobId"`
			Name        string `json:"name"`
			Type        string `json:"type"`
			Size        int64  `json:"size"`
			Disposition string `json:"disposition"`
			CID         string `json:"cid"`
		}{BlobID: "b-" + a.name, Name: a.name, Type: a.typ, Disposition: a.disp, CID: a.cid})
	}
	names := func(fs []File) (out []string) {
		for _, f := range fs {
			out = append(out, fmt.Sprintf("%s:%v", f.Name, f.Inside))
		}
		return out
	}
	for _, c := range []struct {
		kind         Kind
		words        []string
		from, inside bool
		want         []string
	}{
		{"", nil, false, false, []string{"floorplan.pdf:false", "photo.jpg:false", "agenda.docx:false"}},
		{Image, nil, false, false, []string{"photo.jpg:false"}},
		{"", []string{"floor"}, false, false, []string{"floorplan.pdf:false"}},
		{"", []string{"floor"}, false, true, []string{"floorplan.pdf:false", "photo.jpg:true", "agenda.docx:true"}},
		{"", []string{"ruben"}, true, true, []string{"floorplan.pdf:false", "photo.jpg:false", "agenda.docx:false"}},
		{PDF, []string{"agenda"}, false, false, nil},
	} {
		if got := names(e.files(c.kind, c.words, c.from, c.inside)); !slices.Equal(got, c.want) {
			t.Errorf("files(%q, %v, %v, %v) = %v, want %v", c.kind, c.words, c.from, c.inside, got, c.want)
		}
	}
}

// files is a store of n messages with one PDF each, newest first m0, m1, …, and one with a
// spreadsheet from Ruben as the oldest; plus one in the trash.
func files(n int) *fakeStore {
	f := &fakeStore{emails: map[string]*email{}}
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for i := range n {
		id := fmt.Sprintf("m%d", i)
		f.emails[id] = &email{ID: id, ReceivedAt: at.Add(-time.Duration(i) * time.Hour), From: addr("lotte@example.nl"),
			Subject: "report " + id, MailboxIDs: map[string]bool{"in": true},
			Attachments: []mailPart{{Attachment: Attachment{BlobID: "b" + id, Name: "report-" + id + ".pdf", Type: "application/pdf"}}}}
	}
	f.emails["old"] = &email{ID: "old", ReceivedAt: at.Add(-time.Duration(n) * time.Hour), From: addr("ruben@example.nl"),
		MailboxIDs: map[string]bool{"in": true}, Attachments: []mailPart{{Attachment: Attachment{BlobID: "bold", Name: "costs.xlsx", Type: "text/csv"}}}}
	f.emails["gone"] = &email{ID: "gone", ReceivedAt: at, MailboxIDs: map[string]bool{"tr": true},
		Attachments: []mailPart{{Attachment: Attachment{BlobID: "bgone", Name: "gone.pdf", Type: "application/pdf"}}}}
	return f
}

// TestFilesPaging: the pages follow on through the cursor without a gap or a repeat, the trash left
// out; a rare kind beyond one scan takes a page with no files and a cursor, then is found.
func TestFilesPaging(t *testing.T) {
	ctx := context.Background()
	m := files(7).serve(t)
	var seen []string
	cursor := ""
	for range 10 {
		p, err := m.Files(ctx, FileQuery{}, cursor, 3)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range p.Files {
			seen = append(seen, f.MessageID)
		}
		if cursor = p.Next; cursor == "" {
			break
		}
	}
	if want := []string{"m0", "m1", "m2", "m3", "m4", "m5", "m6", "old"}; !slices.Equal(seen, want) {
		t.Fatalf("pages = %v, want %v", seen, want)
	}

	m = files(fileScan).serve(t)
	p, err := m.Files(ctx, FileQuery{Kind: Sheet}, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Files) != 0 || p.Next != fmt.Sprint(fileScan) {
		t.Fatalf("first scan: %d files, next %q; want none and %d", len(p.Files), p.Next, fileScan)
	}
	if p, err = m.Files(ctx, FileQuery{Kind: Sheet}, p.Next, 50); err != nil || len(p.Files) != 1 || p.Files[0].Name != "costs.xlsx" || p.Next != "" {
		t.Fatalf("second scan: %+v, %v", p, err)
	}

	if _, err := m.Files(ctx, FileQuery{}, "x", 5); !errors.Is(err, ErrInvalid) {
		t.Errorf("a bad cursor: %v, want ErrInvalid", err)
	}
	if _, err := m.Files(ctx, FileQuery{Kind: "video"}, "", 5); !errors.Is(err, ErrInvalid) {
		t.Errorf("an unknown kind: %v, want ErrInvalid", err)
	}
}

// TestFilesSearch: a name is found by a part of it, a sender's files by the sender.
func TestFilesSearch(t *testing.T) {
	ctx := context.Background()
	m := files(4).serve(t)
	for _, c := range []struct {
		q    string
		want []string
	}{
		{"report-m2", []string{"report-m2.pdf"}},
		{"cost", []string{"costs.xlsx"}},
		{"rub", []string{"costs.xlsx"}},
		{"nothing", nil},
	} {
		p, err := m.Files(ctx, FileQuery{Text: c.q}, "", 20)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range p.Files {
			got = append(got, f.Name)
		}
		if !slices.Equal(got, c.want) || p.Next != "" {
			t.Errorf("search %q = %v next %q, want %v", c.q, got, p.Next, c.want)
		}
	}
}
