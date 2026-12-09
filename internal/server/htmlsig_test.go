package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/mail"
)

var png = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 100)...)

func TestHTMLSignature(t *testing.T) {
	f := &fake{}
	c := config(t, f)
	var err error
	if c.Settings, err = audit.OpenSettings(filepath.Join(t.TempDir(), "settings.json")); err != nil {
		t.Fatal(err)
	}
	c.Admins = []string{"Bob@x.test"}
	type out struct {
		SignatureHTML string
		HTML          mail.HTMLSignature
		Logo          *logoInfo
		Removed       []string
		People        []string
	}
	decode := func(b *bytes.Buffer) (o out) {
		_ = json.Unmarshal(b.Bytes(), &o)
		return o
	}
	blocks := `{"mode":"blocks","colour":"#1f5f5b","lines":[{"text":"{name}","bold":true},{"text":"{phone} · {email}"}],"links":[{"text":"Site","url":"https://bakker-advies.nl"}]}`

	// Only an admin sets it; a bad link is refused.
	if rec := call(c, "PUT", "/api/v1/settings/signature/html", "alice", blocks, nil); rec.Code != 403 {
		t.Fatalf("non-admin: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "PUT", "/api/v1/settings/signature/html", "tok", `{"mode":"blocks","links":[{"text":"x","url":"javascript:x"}]}`, nil); rec.Code != 400 {
		t.Errorf("bad link: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "PUT", "/api/v1/settings/signature/html", "tok", blocks, nil); rec.Code != 200 {
		t.Fatalf("admin: %d %s", rec.Code, rec.Body)
	}

	// The logo: by content, at most 200 KB, SVG refused.
	logo := func(body []byte) *httptest.ResponseRecorder {
		mux, _ := New(c)
		req := httptest.NewRequest("PUT", "/api/v1/settings/signature/logo", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer tok")
		req.Header.Set("Content-Type", "application/octet-stream")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	if rec := logo([]byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`)); rec.Code != 415 || !strings.Contains(rec.Body.String(), "SVG") {
		t.Errorf("svg: %d %s", rec.Code, rec.Body)
	}
	if rec := logo(append(append([]byte{}, png...), make([]byte, mail.MaxLogo)...)); rec.Code != 413 {
		t.Errorf("too large: %d %s", rec.Code, rec.Body)
	}
	if rec := logo([]byte("GIF89a but named logo.png? no: a gif")); rec.Code != 200 || decode(rec.Body).Logo.Type != "image/gif" {
		t.Errorf("gif: %d %s", rec.Code, rec.Body)
	}
	rec := logo(png)
	o := decode(rec.Body)
	if rec.Code != 200 || o.Logo == nil || o.Logo.Type != "image/png" || !strings.Contains(o.SignatureHTML, `src="http://example.com/signature/logo?v=`) {
		t.Fatalf("png: %d %s", rec.Code, rec.Body)
	}

	// Anyone loads the logo, without signing in, and it stays the logo after later requests: the
	// request body it came in is a buffer huma hands to the next request.
	call(c, "POST", "/api/v1/settings/signature/html/preview", "tok", `{"html":{"mode":"code","code":"`+strings.Repeat("x", 2*len(png))+`"}}`, nil)
	if r := call(c, "GET", "/signature/logo", "", "", nil); r.Code != 200 || r.Header().Get("Content-Type") != "image/png" || !bytes.Equal(r.Body.Bytes(), png) {
		t.Errorf("served logo: %d %v", r.Code, r.Header())
	}

	// Alice's mail carries it, the logo as cid:, her empty phone taking its dot with it.
	call(c, "PUT", "/api/v1/settings/signature", "alice", `{"name":"","role":"","phone":""}`, nil)
	if rec := call(c, "POST", "/api/v1/mail/messages", "alice", `{"to":[{"email":"femke@x.test"}],"text":"Hi"}`, nil); rec.Code != 201 {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	h := f.html[len(f.html)-1]
	if !strings.Contains(h, `src="cid:logo@fluyo"`) || !f.logos[len(f.logos)-1] || strings.Contains(h, "·") || !strings.Contains(h, "noor@example.nl") {
		t.Errorf("sent: %s", h)
	}

	// The preview cleans code without saving it, and says what it took out.
	rec = call(c, "POST", "/api/v1/settings/signature/html/preview", "tok", `{"html":{"mode":"code","code":"<b>{name}</b><script>x</script>"}}`, nil)
	var p struct {
		SignatureHTML string
		Removed       []string
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if rec.Code != 200 || p.SignatureHTML != "<b>Noor Bakker</b>" || len(p.Removed) != 1 {
		t.Errorf("preview: %d %s", rec.Code, rec.Body)
	}
	if rec := call(c, "POST", "/api/v1/settings/signature/html/preview", "tok", `{"html":{"mode":"blocks"},"person":"nobody"}`, nil); rec.Code != 404 {
		t.Errorf("unknown person: %d", rec.Code)
	}
	if got := decode(call(c, "GET", "/api/v1/settings/signature", "tok", "", nil).Body); got.HTML.Mode != "blocks" {
		t.Errorf("preview saved: %+v", got.HTML)
	}

	// Removing the logo and the HTML signature leaves plain mail.
	call(c, "DELETE", "/api/v1/settings/signature/logo", "tok", "", nil)
	if rec := call(c, "PUT", "/api/v1/settings/signature/html", "tok", `{"mode":"code","code":"<p>{name}<style>@import url(https://fonts.googleapis.com/x);</style></p>"}`, nil); rec.Code != 200 || len(decode(rec.Body).Removed) != 1 {
		t.Errorf("code: %d %s", rec.Code, rec.Body)
	}
	call(c, "PUT", "/api/v1/settings/signature/html", "tok", `{"mode":""}`, nil)
	call(c, "POST", "/api/v1/mail/messages", "alice", `{"to":[{"email":"femke@x.test"}],"text":"Hi"}`, nil)
	if f.html[len(f.html)-1] != "" || f.logos[len(f.logos)-1] {
		t.Errorf("still HTML: %q", f.html[len(f.html)-1])
	}
	all, _ := c.Log.Entries(func(e audit.Entry) bool {
		return e.Operation == "set-signature-html" || e.Operation == "set-signature-logo"
	})
	if len(all) != 9 {
		t.Errorf("audited %d changes", len(all))
	}
}
