package cli

import (
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// caServer is a TLS server that echoes the request body, and a caTransport whose CA file for
// that server lives in a temporary directory.
func caServer(t *testing.T) (*httptest.Server, *caTransport, string) {
	t.Helper()
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(w, r.Body)
	}))
	t.Cleanup(ts.Close)
	f := filepath.Join(t.TempDir(), "ca.pem")
	ct := newCATransport(http.DefaultTransport.(*http.Transport).Clone())
	ct.caFile = func(string) (string, error) { return f, nil }
	return ts, ct, f
}

func writeCA(t *testing.T, ts *httptest.Server, f string) {
	t.Helper()
	b := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw})
	if err := os.WriteFile(f, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCATransportTrustsStoredCA(t *testing.T) {
	ts, ct, f := caServer(t)
	hc := &http.Client{Transport: ct}
	if resp, err := hc.Get(ts.URL); err == nil {
		_ = resp.Body.Close()
		t.Fatal("unknown CA accepted")
	}
	writeCA(t, ts, f)
	resp, err := hc.Get(ts.URL)
	if err != nil {
		t.Fatalf("stored CA not trusted: %v", err)
	}
	_ = resp.Body.Close()
}

func TestCATransportRefreshesOnceOnLoopback(t *testing.T) {
	ts, ct, f := caServer(t)
	calls := 0
	ct.refresh = func(hp string) bool {
		calls++
		if u, _ := url.Parse(ts.URL); hp != u.Host {
			t.Errorf("refresh for %s, want %s", hp, u.Host)
		}
		writeCA(t, ts, f)
		return true
	}
	hc := &http.Client{Transport: ct}
	resp, err := hc.Post(ts.URL, "text/plain", strings.NewReader("body"))
	if err != nil {
		t.Fatalf("retry after refresh: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(b) != "body" || calls != 1 {
		t.Fatalf("got body %q after %d refreshes, want %q after 1", b, calls, "body")
	}
}

func TestCATransportRefreshFailsOnce(t *testing.T) {
	ts, ct, _ := caServer(t)
	calls := 0
	ct.refresh = func(string) bool { calls++; return true } // claims a change but stores nothing
	hc := &http.Client{Transport: ct}
	for range 2 {
		if resp, err := hc.Get(ts.URL); err == nil {
			_ = resp.Body.Close()
			t.Fatal("unknown CA accepted")
		}
	}
	if calls != 1 {
		t.Fatalf("refresh called %d times, want 1", calls)
	}
}

func TestMovedServer(t *testing.T) {
	ts, ct, _ := caServer(t)
	_, certErr := (&http.Client{Transport: ct}).Get(ts.URL) //nolint:bodyclose // the request fails
	dnsErr := &net.DNSError{Err: "no such host", Name: "mail.fluyo.test", IsNotFound: true}
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"certificate":  {certErr, true},
		"no such host": {fmt.Errorf("discover: %w", dnsErr), true},
		"dns timeout":  {&net.DNSError{Err: "timeout", IsTimeout: true}, false},
		"other":        {errors.New("connection refused"), false},
	} {
		if got := movedServer(c.err); got != c.want {
			t.Errorf("%s: movedServer = %v, want %v", name, got, c.want)
		}
	}
}

func TestLoopback(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "127.0.0.1": true, "::1": true, "127.0.0.2": true,
		"mail.fluyo.test": false, "example.com": false, "10.0.0.1": false,
	} {
		if got := loopback(host); got != want {
			t.Errorf("loopback(%q) = %v, want %v", host, got, want)
		}
	}
}
