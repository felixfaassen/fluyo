//go:build contract

package contract

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// TestAPIFiles proves, against the deployed `fluyo serve`, that a file sent by mail lists in Files,
// is found by a part of its name, and downloads with its bytes and its name; the download is
// audited as a read without the file's name. It creates a throwaway account, removed at the end.
func TestAPIFiles(t *testing.T) {
	hc := httpClient(t, instanceTLS(t))
	tag := randHex(4)
	user := "filesct-" + tag
	tok, _ := login(t, hc, user, createAccount(t, hc, adminAuth(t), user), "")
	addr := user + "@" + domain

	name := `offerte "pakhuis" ` + tag + `.pdf` // quotes, so the name has to be encoded in the header
	content := []byte("%PDF-1.4 offerte " + tag)
	a := upload(t, tok, name, "application/pdf", content)
	call(t, tok, nil, "POST", "/api/v1/mail/messages", map[string]any{
		"to": []any{map[string]string{"email": addr}}, "subject": "Offerte " + tag, "text": "See the file.", "attachments": []any{a},
	}, 201, nil)

	type file struct{ BlobID, Name, Type, Kind, MessageID, ThreadID string }
	var f file
	err := retry(func() error {
		var page struct{ Files []file }
		call(t, tok, nil, "GET", "/api/v1/mail/files?q=pakhuis&kind=pdf", nil, 200, &page)
		for _, p := range page.Files {
			if p.Name == name {
				f = p
				return nil
			}
		}
		return fmt.Errorf("not listed: %+v", page.Files)
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.Kind != "pdf" || f.MessageID == "" || f.ThreadID == "" || f.BlobID == "" {
		t.Fatalf("file: %+v", f)
	}
	t.Log("OK the sent PDF lists in Files and is found by a part of its name")

	q := url.Values{"name": {f.Name}, "type": {f.Type}}
	req, _ := http.NewRequest("GET", apiBase+"/api/v1/mail/files/"+url.PathEscape(f.BlobID)+"?"+q.Encode(), nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	_, params, perr := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	if resp.StatusCode != 200 || !bytes.Equal(b, content) || perr != nil || params["filename"] != name ||
		!strings.HasPrefix(resp.Header.Get("Content-Type"), "application/pdf") {
		t.Fatalf("download: HTTP %d %q, Content-Disposition %q (%v)", resp.StatusCode, b, resp.Header.Get("Content-Disposition"), perr)
	}
	t.Log("OK the download returns the bytes under the file's own name")

	e := newest(t, tok, "operation=download-file")
	if e.Actor != addr || e.Status != 200 || !slices.Contains(e.Targets, f.BlobID) || strings.Contains(fmt.Sprint(e), "pakhuis") {
		t.Fatalf("download entry: %+v", e)
	}
	t.Log("OK the download is in the audit log, by blobId, without the name")
}
