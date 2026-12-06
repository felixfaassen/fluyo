//go:build contract

package mail_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/mail"
)

// A 2×2 PNG, made for this test.
var picture, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAFklEQVR4nGNk+M/AwMDAxMDAwMDAAAAhtwMBe9xRkgAAAABJRU5ErkJggg==")

// TestArticleContract: an HTML newsletter with a picture of its own (cid:) and one on the web comes
// back sanitised, its own picture is served from the message through JMAP Download, and the
// sender's pictures on the web load once allowed and are blocked again after.
func TestArticleContract(t *testing.T) {
	ctx := context.Background()
	hc := httpClient(t)
	u := newUser(t, hc, adminAuth(t), "artct-"+randHex(4))
	const from = "news@stadslab.test"
	raw := "From: Stadslab <" + from + ">\r\nTo: " + u.addr + "\r\nSubject: Five street experiments\r\n" +
		"Message-ID: <" + randHex(8) + "@stadslab.test>\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/related; boundary=b1\r\n\r\n" +
		"--b1\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" +
		`<html><body><img src="cid:logo@stadslab.test" width="120" height="40" alt="Stadslab">` +
		`<script>alert(1)</script><img src="https://pics.example.test/street.png" width="300" height="200" onerror="alert(2)">` +
		`<p>Five experiments. <a href="/api/v1/mail/trash/empty">x</a></p></body></html>` + "\r\n" +
		"--b1\r\nContent-Type: image/png\r\nContent-ID: <logo@stadslab.test>\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		base64.StdEncoding.EncodeToString(picture) + "\r\n--b1--\r\n"
	if _, err := u.m.List(ctx, mail.Inbox, mail.Page{Limit: 1}); err != nil {
		t.Fatal(err)
	}
	id := importRaw(t, hc, u, raw, 0)
	cidBase := "https://fluyo.test/api/v1/mail/messages/" + id + "/pictures/"

	a, err := u.m.Article(ctx, id, cidBase)
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"<script", "alert", "onerror", "pics.example.test", "/api/v1/mail/trash"} {
		if strings.Contains(a.HTML, gone) {
			t.Errorf("article still has %q: %s", gone, a.HTML)
		}
	}
	if a.Images != mail.ImagesBlocked || !strings.Contains(a.HTML, `src="`+cidBase+`logo@stadslab.test"`) {
		t.Errorf("images %q, html %s", a.Images, a.HTML)
	}

	b, typ, err := u.m.Picture(ctx, id, "logo@stadslab.test")
	if err != nil || typ != "image/png" || !bytes.Equal(b, picture) {
		t.Fatalf("Picture: %q %d bytes %v", typ, len(b), err)
	}
	if _, _, err := u.m.Picture(ctx, id, "other@stadslab.test"); !errors.Is(err, mail.ErrNotFound) {
		t.Errorf("unknown cid: %v", err)
	}

	if err := u.m.ShowImages(ctx, from, true); err != nil {
		t.Fatal(err)
	}
	if a, err := u.m.Article(ctx, id, cidBase); err != nil || a.Images != mail.ImagesAllowed || !strings.Contains(a.HTML, "https://pics.example.test/street.png") {
		t.Fatalf("allowed: %v %q %s", err, a.Images, a.HTML)
	}
	if err := u.m.ShowImages(ctx, from, false); err != nil {
		t.Fatal(err)
	}
	if a, err := u.m.Article(ctx, id, cidBase); err != nil || a.Images != mail.ImagesBlocked {
		t.Fatalf("blocked again: %v %q", err, a.Images)
	}
}
