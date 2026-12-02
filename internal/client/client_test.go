package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
