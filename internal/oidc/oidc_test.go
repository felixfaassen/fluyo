package oidc

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPollDevice(t *testing.T) {
	for _, tc := range []struct {
		name    string
		answers []string // successive token endpoint error codes; "" issues a token
		wantErr string
		waits   []time.Duration
	}{
		{"pending then ok", []string{"authorization_pending", ""}, "", []time.Duration{5 * time.Second, 5 * time.Second}},
		{"slow down", []string{"slow_down", ""}, "", []time.Duration{5 * time.Second, 10 * time.Second}},
		{"denied", []string{"access_denied"}, "access_denied", []time.Duration{5 * time.Second}},
		{"expired", []string{"expired_token"}, "expired_token", []time.Duration{5 * time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				code := tc.answers[n]
				n++
				if code != "" {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, `{"error":"`+code+`"}`)
					return
				}
				_, _ = io.WriteString(w, `{"access_token":"a","token_type":"bearer","expires_in":3600,"refresh_token":"r"}`)
			}))
			defer srv.Close()
			var waits []time.Duration
			c := &Client{
				HTTP: srv.Client(), Provider: Provider{TokenEndpoint: srv.URL}, ClientID: "c",
				Sleep: func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil },
				Now:   time.Now,
			}
			tok, err := c.PollDevice(context.Background(), DeviceAuth{DeviceCode: "d", Interval: 5})
			var oe *Error
			switch {
			case tc.wantErr == "" && (err != nil || tok.RefreshToken != "r"):
				t.Errorf("got %+v, %v", tok, err)
			case tc.wantErr != "" && (!errors.As(err, &oe) || oe.Code != tc.wantErr):
				t.Errorf("err = %v, want %s", err, tc.wantErr)
			}
			if len(waits) != len(tc.waits) || (len(waits) > 1 && waits[1] != tc.waits[1]) {
				t.Errorf("waits = %v, want %v", waits, tc.waits)
			}
		})
	}
}

func TestNonOAuthErrorHidesBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "secret-ish upstream detail")
	}))
	defer srv.Close()
	_, err := Discover(context.Background(), srv.Client(), srv.URL)
	if !errors.Is(err, ErrHTTP) || err.Error() == "" || strings.Contains(err.Error(), "secret-ish") {
		t.Errorf("err = %v", err)
	}
}
