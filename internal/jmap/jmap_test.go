package jmap

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestRateLimited: a 429 is a RateLimited with the server's Retry-After, and still an ErrServer.
func TestRateLimited(t *testing.T) {
	for _, c := range []struct {
		header string
		want   time.Duration
	}{{"7", 7 * time.Second}, {"", 0}, {"soon", 0}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if c.header != "" {
				w.Header().Set("Retry-After", c.header)
			}
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		err := (&Client{HTTP: srv.Client(), Server: srv.URL, Token: "tok"}).Session(context.Background())
		srv.Close()
		var rl *RateLimited
		if !errors.As(err, &rl) || rl.After != c.want || !errors.Is(err, ErrServer) {
			t.Errorf("Retry-After %q: %v, want RateLimited after %s", c.header, err, c.want)
		}
	}
}
