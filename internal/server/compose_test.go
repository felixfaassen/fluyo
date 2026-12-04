package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// TestUpload: a file within the mail server's limit (10 bytes in the fake) is passed on with its
// name and type; one over it is refused with 413 by its Content-Length, or while it is read when
// it comes without one, and never reaches the mail server.
func TestUpload(t *testing.T) {
	f := &fake{}
	c := config(t, f)
	rec := call(c, "POST", "/api/v1/mail/attachments?name=ns.pdf", "tok", "0123456789", map[string]string{"Content-Type": "application/pdf"})
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"size":10`) || strings.Join(f.calls, "; ") != "Upload ns.pdf application/pdf" {
		t.Fatalf("upload: %d %s %q", rec.Code, rec.Body, f.calls)
	}
	f.calls = nil
	rec = call(c, "POST", "/api/v1/mail/attachments?name=big.pdf", "tok", "0123456789x", map[string]string{"Content-Type": "application/pdf"})
	if rec.Code != 413 || !strings.Contains(rec.Body.String(), "larger than") || len(f.calls) != 0 {
		t.Errorf("over the limit by Content-Length: %d %s %q", rec.Code, rec.Body, f.calls)
	}

	mux, _ := New(c)
	req := httptest.NewRequest("POST", "/api/v1/mail/attachments?name=big.pdf", strings.NewReader("0123456789x"))
	req.ContentLength = -1 // sent in chunks: the size is known only once read
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Content-Type", "application/pdf")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 413 || len(f.calls) != 0 {
		t.Errorf("over the limit without Content-Length: %d %s %q", rec.Code, rec.Body, f.calls)
	}
}
