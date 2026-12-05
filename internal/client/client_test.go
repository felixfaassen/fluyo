package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/mail"
)

// TestErrorRequestID: an API error carries the Fluyo-Request-Id header's id and names it last.
func TestErrorRequestID(t *testing.T) {
	status := http.StatusBadGateway
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Fluyo-Request-Id", "a1b2c3d4e5f6")
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"detail":"mail server error","request_id":"a1b2c3d4e5f6"}`))
	}))
	defer srv.Close()
	c := New(srv.Client(), srv.URL, "tok", "cli")
	for _, s := range []int{http.StatusBadGateway, http.StatusNotFound, http.StatusForbidden} {
		status = s
		_, _, err := c.Read(context.Background(), "m1")
		var e *Error
		if !errors.As(err, &e) || e.Status != s || e.RequestID != "a1b2c3d4e5f6" {
			t.Fatalf("%d: %#v", s, err)
		}
		if want := " (request a1b2c3d4e5f6)"; !strings.HasSuffix(e.Error(), want) {
			t.Errorf("%d: %q does not end with %q", s, e.Error(), want)
		}
	}
	status = http.StatusUnauthorized
	if _, _, err := c.List(context.Background(), mail.Inbox, mail.Page{}); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("401: %v", err)
	}
}

// TestDownloadOutlastsTimeout: a file slower than the client's timeout still arrives whole, while
// other calls keep the timeout.
func TestDownloadOutlastsTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("first "))
		w.(http.Flusher).Flush()
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte("second"))
	}))
	defer srv.Close()
	hc := srv.Client()
	hc.Timeout = 100 * time.Millisecond
	c := New(hc, srv.URL, "tok", "cli")
	var b strings.Builder
	if err := c.Download(context.Background(), "B1", "f.pdf", "application/pdf", &b); err != nil || b.String() != "first second" {
		t.Errorf("download %q, %v", b.String(), err)
	}
	var to interface{ Timeout() bool }
	if _, _, err := c.Read(context.Background(), "m1"); !errors.As(err, &to) || !to.Timeout() {
		t.Errorf("a slow ordinary call: %v, want a timeout", err)
	}
}
