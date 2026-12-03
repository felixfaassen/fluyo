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
	h := Handler()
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
