//go:build contract

package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/mail"
)

// TestComposeContract proves New message against the deployed API and Stalwart: a file uploaded,
// a draft saved and replaced shows once in the Drafts mailbox over IMAP, sending it delivers the file
// to the recipient without a Bcc header, the Bcc recipient gets it too, and the draft is gone after.
// It creates three throwaway accounts and removes them at the end.
func TestComposeContract(t *testing.T) {
	tc := instanceTLS(t)
	hc := httpClient(t, tc)
	tag := randHex(4)
	admin := adminAuth(t)
	noor, femke, daan := "composect-"+tag+"-noor", "composect-"+tag+"-femke", "composect-"+tag+"-daan"
	noorPW, femkePW, daanPW := createAccount(t, hc, admin, noor), createAccount(t, hc, admin, femke), createAccount(t, hc, admin, daan)
	tok, _ := login(t, hc, noor, noorPW, "")
	cli := map[string]string{"Fluyo-Client": "cli"}

	var info struct{ MaxUpload int64 }
	call(t, tok, cli, "GET", "/api/v1/mail/compose", nil, 200, &info)
	if info.MaxUpload <= 0 {
		t.Fatalf("compose-info: maxUpload %d", info.MaxUpload)
	}
	t.Logf("OK the mail server takes files up to %d bytes", info.MaxUpload)

	file := "ns-november-" + tag + ".pdf"
	att := upload(t, tok, file, "application/pdf", []byte("%PDF-1.4 travel costs "+tag))
	if att.BlobID == "" || att.Size == 0 || att.Type != "application/pdf" {
		t.Fatalf("upload: %+v", att)
	}

	subject := "travel costs " + tag
	to := []any{map[string]string{"name": "Femke", "email": femke + "@" + domain}}
	bcc := []any{map[string]string{"email": daan + "@" + domain}}
	var d1, d2 struct{ ID string }
	call(t, tok, cli, "POST", "/api/v1/mail/drafts", map[string]any{"to": to, "subject": subject, "text": "Hi Femke,"}, 201, &d1)
	call(t, tok, cli, "POST", "/api/v1/mail/drafts", map[string]any{"to": to, "bcc": bcc, "subject": subject,
		"text": "Hi Femke,\n\nThe receipts are attached.", "attachments": []mail.Attachment{att}, "draft": d1.ID}, 201, &d2)
	var saved mail.SavedDraft
	call(t, tok, cli, "GET", "/api/v1/mail/drafts/"+d2.ID, nil, 200, &saved)
	if len(saved.Bcc) != 1 || len(saved.Attachments) != 1 || saved.Attachments[0].Name != file || !strings.Contains(saved.Text, "attached") {
		t.Fatalf("read-draft: %+v", saved)
	}
	call(t, tok, cli, "GET", "/api/v1/mail/drafts/"+d1.ID, nil, 404, nil)
	draftsOverIMAP(t, noor, noorPW, subject, 1)
	t.Log("OK the draft shows once in Drafts over IMAP, its earlier version replaced")

	var sent struct{ ID string }
	call(t, tok, cli, "POST", "/api/v1/mail/messages", map[string]any{"to": to, "bcc": bcc, "subject": subject,
		"text": saved.Text, "attachments": saved.Attachments, "draft": d2.ID}, 201, &sent)

	var head, structure string
	if err := retry(func() error {
		out, err := imapRun(tc, femke, femkePW, "SELECT INBOX", fmt.Sprintf("SEARCH SUBJECT %q", subject))
		if err != nil {
			return err
		}
		hits := imapHits(out[1])
		if len(hits) == 0 {
			return errors.New("not in Femke's INBOX yet")
		}
		out, err = imapRun(tc, femke, femkePW, "SELECT INBOX", "FETCH "+hits[0]+" BODY.PEEK[HEADER]", "FETCH "+hits[0]+" BODYSTRUCTURE")
		if err != nil {
			return err
		}
		head, structure = strings.Join(out[1], "\n"), strings.Join(out[2], "\n")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(head), "subject: "+subject) {
		t.Fatalf("Femke's copy: header not read:\n%s", head)
	}
	for _, l := range strings.Split(strings.ToLower(head), "\n") {
		if strings.HasPrefix(l, "bcc:") || strings.Contains(l, daan) {
			t.Errorf("Femke's copy names the Bcc recipient: %s", l)
		}
	}
	if !strings.Contains(structure, file) {
		t.Errorf("Femke's copy lacks the attachment %s: %s", file, structure)
	}
	t.Log("OK Femke gets the message with the file and without a Bcc header")
	if err := retry(func() error { return imapFind(tc, daan, daanPW, subject) }); err != nil {
		t.Fatalf("Bcc recipient: %v", err)
	}
	t.Log("OK the Bcc recipient gets it too")

	draftsOverIMAP(t, noor, noorPW, subject, 0)
	var list struct{ Items []mail.DraftSummary }
	call(t, tok, cli, "GET", "/api/v1/mail/drafts", nil, 200, &list)
	if slices.ContainsFunc(list.Items, func(d mail.DraftSummary) bool { return d.ID == d2.ID }) {
		t.Fatalf("list-drafts still holds the sent draft: %+v", list.Items)
	}
	t.Log("OK the draft left Drafts once it was sent")
}

// upload posts a file to attach as the raw request body.
func upload(t *testing.T, tok, name, typ string, body []byte) mail.Attachment {
	t.Helper()
	req, _ := http.NewRequest("POST", apiBase+"/api/v1/mail/attachments?name="+url.QueryEscape(name), bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", typ)
	req.Header.Set("Fluyo-Client", "cli")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 201 {
		t.Fatalf("upload: HTTP %d: %s", resp.StatusCode, b)
	}
	var a mail.Attachment
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// draftsOverIMAP waits until the Drafts mailbox holds want messages with the subject, as another
// mail app sees them; the search index follows a change after a moment.
func draftsOverIMAP(t *testing.T, user, pw, subject string, want int) {
	t.Helper()
	tc := instanceTLS(t)
	if err := retry(func() error {
		out, err := imapRun(tc, user, pw, "LIST \"\" \"*\"", "SELECT Drafts", fmt.Sprintf("SEARCH SUBJECT %q", subject))
		if err != nil {
			return err
		}
		if n := len(imapHits(out[2])); n != want {
			return fmt.Errorf("IMAP: %d messages with the subject in Drafts, want %d; mailboxes %q", n, want, out[0])
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
