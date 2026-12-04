//go:build contract

package mail_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

var errNot = errors.New("not yet")

// docx is a minimal Word file holding text, enough for Stalwart to index what's inside.
func docx(text string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":         `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Agenda ` + text + `</w:t></w:r></w:p></w:body></w:document>`,
	} {
		w, _ := z.Create(name)
		_, _ = w.Write([]byte(body))
	}
	_ = z.Close()
	return b.Bytes()
}

// importWithFile imports a message from sender with one attachment into the Inbox; age sets its date.
func importWithFile(t *testing.T, hc *http.Client, u user, from, subject, name, typ string, content []byte, age time.Duration) string {
	t.Helper()
	ctx := context.Background()
	if err := u.jc.Session(ctx); err != nil {
		t.Fatal(err)
	}
	acct := u.jc.AccountID()
	raw := "From: " + from + "\r\nTo: " + u.addr + "\r\nSubject: " + subject + "\r\nMessage-ID: <" + randHex(8) + "@files.test>\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=XX\r\n\r\n" +
		"--XX\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>See the file.</p><img src=\"cid:logo1\">\r\n" +
		"--XX\r\nContent-Type: " + typ + "; name=\"" + name + "\"\r\nContent-Disposition: attachment; filename=\"" + name + "\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" + base64.StdEncoding.EncodeToString(content) + "\r\n" +
		"--XX\r\nContent-Type: image/png; name=\"logo.png\"\r\nContent-Disposition: inline; filename=\"logo.png\"\r\nContent-ID: <logo1>\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\niVBORw0KGgo=\r\n--XX--\r\n"
	req, _ := http.NewRequest(http.MethodPost, base+"/jmap/upload/"+acct+"/", strings.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+u.jc.Token)
	req.Header.Set("Content-Type", "message/rfc822")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var up struct{ BlobID string }
	_ = json.NewDecoder(resp.Body).Decode(&up)
	_ = resp.Body.Close()
	res, err := u.jc.Call(ctx,
		jmap.Invocation{"Mailbox/query", map[string]any{"accountId": acct, "filter": map[string]any{"role": "inbox"}}, "0"},
		jmap.Invocation{"Email/import", map[string]any{"accountId": acct, "emails": map[string]any{"e": map[string]any{
			"blobId": up.BlobID, "#mailboxIds": map[string]any{"resultOf": "0", "name": "Mailbox/query", "path": "/ids"},
			"receivedAt": time.Now().Add(-age).UTC().Format(time.RFC3339),
		}}}, "1"})
	if err != nil {
		t.Fatal(err)
	}
	var im struct {
		Created map[string]struct{ ID string } `json:"created"`
	}
	if err := json.Unmarshal(res[1], &im); err != nil || im.Created["e"].ID == "" {
		t.Fatalf("Email/import: %v %s", err, res[1])
	}
	return im.Created["e"].ID
}

// TestFilesContract: three messages with a PDF, an image and a .docx list as three files of the
// right kind and conversation, the logo of the HTML left out; a name, a sender and a word inside
// a file find theirs; a download returns the bytes.
func TestFilesContract(t *testing.T) {
	hc := httpClient(t)
	u := newUser(t, hc, adminAuth(t), "filesct-"+randHex(4))
	ctx := context.Background()
	pdf := []byte("%PDF-1.4 floorplan")
	ids := map[string]string{
		"pakhuis-floorplan.pdf": importWithFile(t, hc, u, "Ruben de Wit <ruben@example.test>", "Workshop room", "pakhuis-floorplan.pdf", "application/pdf", pdf, 3*time.Hour),
		"zone-map.jpg":          importWithFile(t, hc, u, "Marloes Visser <marloes@example.test>", "Zones", "zone-map.jpg", "image/jpeg", []byte{0xff, 0xd8, 0xff}, 2*time.Hour),
		"agenda.docx": importWithFile(t, hc, u, "Noor Bakker <noor@example.test>", "Agenda", "agenda.docx",
			"application/vnd.openxmlformats-officedocument.wordprocessingml.document", docx("lepelaarvlucht"), time.Hour),
	}

	var got mail.Files
	retry(t, "files listed", func() error {
		var err error
		got, err = u.m.Files(ctx, mail.FileQuery{}, "", 20)
		if err == nil && len(got.Files) != 3 {
			return errNot
		}
		return err
	})
	want := []struct {
		name string
		kind mail.Kind
	}{{"agenda.docx", mail.Document}, {"zone-map.jpg", mail.Image}, {"pakhuis-floorplan.pdf", mail.PDF}}
	for i, w := range want {
		f := got.Files[i]
		if f.Name != w.name || f.Kind != w.kind || f.MessageID != ids[w.name] || f.ThreadID == "" || f.BlobID == "" {
			t.Errorf("file %d = %+v, want %s (%s) of %s", i, f, w.name, w.kind, ids[w.name])
		}
	}
	if got.Next != "" {
		t.Errorf("next = %q at the end", got.Next)
	}

	for _, c := range []struct {
		q, want string
		inside  bool
	}{{"floorpl", "pakhuis-floorplan.pdf", false}, {"marloes", "zone-map.jpg", false}, {"lepelaarvlucht", "agenda.docx", true}} {
		retry(t, "search "+c.q, func() error {
			p, err := u.m.Files(ctx, mail.FileQuery{Text: c.q}, "", 20)
			if err != nil {
				return err
			}
			if len(p.Files) != 1 || p.Files[0].Name != c.want || p.Files[0].Inside != c.inside {
				return errNot
			}
			return nil
		})
	}
	if p, err := u.m.Files(ctx, mail.FileQuery{Kind: mail.PDF}, "", 20); err != nil || len(p.Files) != 1 || p.Files[0].Name != "pakhuis-floorplan.pdf" {
		t.Errorf("PDFs: %+v %v", p, err)
	}

	f := got.Files[2]
	r, err := u.m.Download(ctx, f.BlobID, f.Name, f.Type)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	_ = r.Close()
	if !slices.Equal(b, pdf) {
		t.Errorf("download = %q, want %q", b, pdf)
	}
}
