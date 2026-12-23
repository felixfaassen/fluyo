package web

import (
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	_, err := fs.Stat(dist, "dist/index.html")
	built := err == nil
	h := Handler(func() []string { return []string{"cdn.example.com"} }, nil)
	get := func(path string) (int, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Code, rec.Body.String()
	}
	// Routes of the app get index.html (or, before `make web`, a hint).
	for _, p := range []string{"/", "/stream/keep", "/message/m1"} {
		code, body := get(p)
		if built && (code != 200 || !strings.Contains(body, `<div id="app">`)) || !built && (code != 404 || !strings.Contains(body, "make web")) {
			t.Errorf("%s: %d %.60q (built %v)", p, code, body, built)
		}
	}
	// The server's own paths never fall back to the app.
	for _, p := range []string{"/api/v1/nope", "/auth/nope", "/mcp", "/healthz", "/assets/missing.js"} {
		if code, _ := get(p); code != 404 {
			t.Errorf("%s: %d, want 404", p, code)
		}
	}
}

// TestPublicCSP: the public booking and offer pages get a strict policy with the admin's domains
// for pictures and fonts and no inline styles; the app keeps its own; the preview may be framed by
// the app and takes the sheet inline.
func TestPublicCSP(t *testing.T) {
	h := Handler(func() []string { return []string{"cdn.example.com"} }, nil)
	csp := func(path string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Header().Get("Content-Security-Policy")
	}
	for _, p := range []string{"/book/abcdefgh", "/t/abcdefgh/2"} {
		got := csp(p)
		for _, want := range []string{"default-src 'none'", "script-src 'self';", "style-src 'self';", "img-src 'self' data: https://cdn.example.com https://*.cdn.example.com;",
			"font-src 'self' data: https://cdn.example.com https://*.cdn.example.com;", "frame-ancestors 'none'"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: %q lacks %q", p, got, want)
			}
		}
		if strings.Contains(got, "unsafe-inline") || strings.Contains(got, "https:;") {
			t.Errorf("%s: %q allows inline styles or any https", p, got)
		}
	}
	if got := csp("/book-preview"); !strings.Contains(got, "style-src 'self' 'unsafe-inline'") || !strings.Contains(got, "frame-ancestors 'self'") || !strings.Contains(got, "img-src 'self' data: https://cdn.example.com") {
		t.Errorf("preview: %q", got)
	}
	if got := csp("/settings/booking"); got != appCSP {
		t.Errorf("the app: %q", got)
	}
	// With browser editing on, the app frames the editor on its own host.
	ed := Handler(nil, func() string { return "http://127.0.0.1:31980" })
	rec := httptest.NewRecorder()
	ed.ServeHTTP(rec, httptest.NewRequest("GET", "/document/People/a/offer.docx", nil))
	if got := rec.Header().Get("Content-Security-Policy"); got != appCSP+"; frame-src 'self' http://127.0.0.1:31980" {
		t.Errorf("the app with the editor: %q", got)
	}
	if got := AppCSP(func() string { return "" }); got != appCSP {
		t.Errorf("the editor unread: %q", got)
	}
	if got := PublicCSP(nil, false); !strings.Contains(got, "img-src 'self' data:;") {
		t.Errorf("no domains: %q", got)
	}
}
