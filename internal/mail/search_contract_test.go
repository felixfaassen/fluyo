//go:build contract

package mail_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// TestSearchContract: Stalwart finds a word in an attachment name and in a body, finds mail in the
// Archive and the trash, and from: and has:attachment narrow the result.
func TestSearchContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	b := newUser(t, hc, adminAuth(t), "searchct-"+randHex(4))
	if _, err := b.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil {
		t.Fatal(err)
	}
	word, file, gone, old := "pakhuis"+randHex(3), "plattegrond"+randHex(3), "kade"+randHex(3), "veem"+randHex(3)
	plain := func(from, subject, body string) string {
		return fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMessage-ID: <%s@search.test>\r\nContent-Type: text/plain\r\n\r\n%s\r\n",
			from, b.addr, subject, randHex(8), body)
	}
	body := importRaw(t, hc, b, plain("Ruben de Wit <ruben@example.nl>", "Workshop on the 14th", "The upper room at the "+word+" is ours."), time.Hour)
	attached := importRaw(t, hc, b, fmt.Sprintf("From: Pakhuis Utrecht <info@example.nl>\r\nTo: %s\r\nSubject: Your booking\r\n"+
		"Message-ID: <%s@search.test>\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n"+
		"--b\r\nContent-Type: text/plain\r\n\r\nBooking confirmed at the %s.\r\n"+
		"--b\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=\"%s-room.pdf\"\r\n\r\n%%PDF-1.4\r\n--b--\r\n",
		b.addr, randHex(8), word, file), 2*time.Hour)
	archived := importRaw(t, hc, b, plain("Sanne Vos <sanne@example.nl>", "Photos from the "+gone, "The last batch."), 3*time.Hour)
	trashed := importRaw(t, hc, b, plain("Jeroen Kramer <jeroen@example.nl>", "Open evening at the "+old, "Doors at 19:00."), 4*time.Hour)
	for _, c := range []struct {
		a  mail.Action
		id string
	}{{mail.Archive, archived}, {mail.Delete, trashed}} {
		if res, _, err := b.m.Manage(ctx, c.a, []string{c.id}, ""); err != nil || res[0].Error != "" {
			t.Fatalf("%s: %v %+v", c.a, err, res)
		}
	}

	find := func(q string, want ...string) []mail.Summary {
		t.Helper()
		var got []mail.Summary
		retry(t, "search "+q, func() error { // the full-text index catches up in the background
			var err error
			if got, err = b.m.Search(ctx, mail.ParseQuery(q), mail.Page{Limit: 10}); err != nil {
				return err
			}
			var ids []string
			for _, s := range got {
				ids = append(ids, s.ID)
			}
			if !slices.Equal(ids, want) {
				return fmt.Errorf("found %v, want %v", ids, want)
			}
			return nil
		})
		return got
	}
	if got := find(word, body, attached); got[1].In != "inbox" && got[1].In != "newsenders" {
		t.Errorf("the booking is in %q", got[1].In)
	}
	// The last word is a prefix while it is typed; a space after it searches the whole word.
	find(word[:len(word)-2], body, attached)
	find(word[:len(word)-2] + " ")
	// A whole last word without a space after it, as the CLI, MCP and API send it, keeps its stems:
	// "rooms" finds "room", which "rooms*" alone misses.
	find("rooms", body)
	if got := find(file, attached); !slices.Equal(got[0].Matches, []string{file + "-room.pdf"}) {
		t.Errorf("matches %v, want the attachment's name", got[0].Matches)
	}
	if got := find(gone, archived); got[0].In != "archive" {
		t.Errorf("archived message in %q", got[0].In)
	}
	if got := find(old, trashed); got[0].In != "trash" {
		t.Errorf("trashed message in %q", got[0].In)
	}
	find(word+" from:ruben", body)
	find(word+" has:attachment", attached)
	find("in:archive", archived)
}

// importRaw imports a raw message into the Inbox, received age ago, and returns its id.
func importRaw(t *testing.T, hc *http.Client, u user, raw string, age time.Duration) string {
	t.Helper()
	acct := u.jc.AccountID()
	req, _ := http.NewRequest(http.MethodPost, base+"/jmap/upload/"+acct+"/", strings.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+u.jc.Token)
	req.Header.Set("Content-Type", "message/rfc822")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var up struct {
		BlobID string `json:"blobId"`
	}
	err = json.NewDecoder(resp.Body).Decode(&up)
	_ = resp.Body.Close()
	if err != nil || up.BlobID == "" {
		t.Fatalf("upload: HTTP %d %v", resp.StatusCode, err)
	}
	res, err := u.jc.Call(context.Background(),
		jmap.Invocation{"Mailbox/query", map[string]any{"accountId": acct, "filter": map[string]any{"role": "inbox"}}, "0"},
		jmap.Invocation{"Email/import", map[string]any{"accountId": acct, "emails": map[string]any{"e": map[string]any{
			"blobId": up.BlobID, "#mailboxIds": map[string]any{"resultOf": "0", "name": "Mailbox/query", "path": "/ids"},
			"keywords": map[string]bool{"$seen": true}, "receivedAt": time.Now().Add(-age).UTC().Format(time.RFC3339),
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
