package jmap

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

// TestUpload: the blob goes to the session's uploadUrl for the account, with its type, and the
// session's maxSizeUpload is the limit; a 413 is ErrTooLarge.
func TestUpload(t *testing.T) {
	var got struct{ path, typ, body string }
	tooLarge := false
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = w.Write([]byte(`{"apiUrl":"` + srv.URL + `/api","uploadUrl":"` + srv.URL + `/upload/{accountId}/",` +
				`"primaryAccounts":{"urn:ietf:params:jmap:mail":"a b"},"capabilities":{"urn:ietf:params:jmap:core":{"maxSizeUpload":50000000}}}`))
			return
		}
		if tooLarge {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		b, _ := io.ReadAll(r.Body)
		got.path, got.typ, got.body = r.URL.EscapedPath(), r.Header.Get("Content-Type"), string(b)
		_, _ = w.Write([]byte(`{"accountId":"a b","blobId":"G1","type":"text/plain","size":5}`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), Server: srv.URL, Token: "tok"}
	ctx := context.Background()
	if n, err := c.MaxUpload(ctx); err != nil || n != 50000000 {
		t.Fatalf("MaxUpload = %d, %v", n, err)
	}
	id, size, err := c.Upload(ctx, "text/plain", strings.NewReader("hello"))
	if err != nil || id != "G1" || size != 5 {
		t.Fatalf("Upload = %q %d %v", id, size, err)
	}
	if got.path != "/upload/a%20b/" || got.typ != "text/plain" || got.body != "hello" {
		t.Errorf("request %+v", got)
	}
	tooLarge = true
	if _, _, err := c.Upload(ctx, "text/plain", strings.NewReader("x")); !errors.Is(err, ErrTooLarge) {
		t.Errorf("413: %v, want ErrTooLarge", err)
	}
}

// TestDownload: the blob comes from the session's downloadUrl for the account, with the token; a 401 is ErrUnauthorized.
func TestDownload(t *testing.T) {
	var got string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = w.Write([]byte(`{"apiUrl":"` + srv.URL + `/api","downloadUrl":"` + srv.URL + `/download/{accountId}/{blobId}/{name}?accept={type}",` +
				`"primaryAccounts":{"urn:ietf:params:jmap:mail":"a b"}}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		got = r.URL.EscapedPath() + "?" + r.URL.RawQuery
		_, _ = w.Write([]byte("png"))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), Server: srv.URL, Token: "tok"}
	b, err := c.Download(context.Background(), "G1", "image/png")
	if err != nil || string(b) != "png" || got != "/download/a%20b/G1/part?accept=image%2Fpng" {
		t.Fatalf("Download = %q %v, request %s", b, err, got)
	}
	c.Token = "old"
	if _, err := c.Download(context.Background(), "G1", "image/png"); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("401: %v", err)
	}
}
