package server

import (
	"errors"
	"mime"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/mail"
)

func TestListFiles(t *testing.T) {
	f := &fake{}
	rec := serve(t, f, "GET", "/api/v1/mail/files?q=floor&kind=pdf&cursor=50&limit=20", "tok", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"next":"50"`) || !strings.Contains(rec.Body.String(), `"kind":"pdf"`) ||
		strings.Join(f.calls, "; ") != `Files "floor" pdf "50" 20` {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, f.calls)
	}
	if rec := serve(t, &fake{}, "GET", "/api/v1/mail/files?kind=video", "tok", ""); rec.Code != 422 {
		t.Errorf("unknown kind: %d", rec.Code)
	}
}

// TestDownloadFile: the file comes as a download under its own name, whatever the name holds.
func TestDownloadFile(t *testing.T) {
	f := &fake{}
	name := "rapport \"q4\"\r\nX-Evil: 1.pdf"
	rec := serve(t, f, "GET", "/api/v1/mail/files/b1?type=application/pdf&name="+strings.NewReplacer(" ", "%20", "\"", "%22", "\r", "%0D", "\n", "%0A").Replace(name), "tok", "")
	if rec.Code != 200 || rec.Body.String() != "%PDF-1.4" || rec.Header().Get("Content-Type") != "application/pdf" || rec.Header().Get("X-Evil") != "" {
		t.Fatalf("%d %q %v", rec.Code, rec.Body, rec.Header())
	}
	disp, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if err != nil || disp != "attachment" || params["filename"] != name {
		t.Errorf("Content-Disposition %q: %s %v %v", rec.Header().Get("Content-Disposition"), disp, params, err)
	}
	if rec := serve(t, &fake{err: mail.ErrNotFound}, "GET", "/api/v1/mail/files/gone", "tok", ""); rec.Code != 404 {
		t.Errorf("missing file: %d", rec.Code)
	}
	if rec := serve(t, &fake{err: errors.New("boom")}, "GET", "/api/v1/mail/files/b1?type=text/html%0D%0Ax", "tok", ""); rec.Code != 502 {
		t.Errorf("failure: %d", rec.Code)
	}
}
