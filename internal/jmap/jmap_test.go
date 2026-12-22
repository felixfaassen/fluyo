package jmap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// TestDownloadURL: every variable of the template is filled in and escaped, so a name cannot add a path or a query.
func TestDownloadURL(t *testing.T) {
	got := downloadURL("https://mail.test/jmap/download/{accountId}/{blobId}/{name}?accept={type}",
		"a b", "B1", `rapport "q4"/../x?y=1.pdf`, "application/pdf; charset=x")
	want := "https://mail.test/jmap/download/a%20b/B1/rapport%20%22q4%22%2F..%2Fx%3Fy=1.pdf?accept=application%2Fpdf%3B+charset%3Dx"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// slow serves the body in two halves 300 ms apart, longer than the 100 ms client timeout the tests use.
func slow(w http.ResponseWriter) {
	_, _ = w.Write([]byte("first "))
	w.(http.Flusher).Flush()
	time.Sleep(300 * time.Millisecond)
	_, _ = w.Write([]byte("second"))
}

// TestDownloadOutlastsTimeout: a download slower than the client's timeout still arrives whole.
func TestDownloadOutlastsTimeout(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = w.Write([]byte(`{"apiUrl":"` + srv.URL + `/api","downloadUrl":"` + srv.URL + `/download/{accountId}/{blobId}/{name}?accept={type}",` +
				`"primaryAccounts":{"urn:ietf:params:jmap:mail":"a"}}`))
			return
		}
		slow(w)
	}))
	defer srv.Close()
	hc := srv.Client()
	hc.Timeout = 100 * time.Millisecond
	r, err := (&Client{HTTP: hc, Server: srv.URL, Token: "tok"}).Download(context.Background(), "B1", "f.pdf", "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if b, err := io.ReadAll(r); err != nil || string(b) != "first second" {
		t.Errorf("read %q, %v", b, err)
	}
	if hc.Timeout != 100*time.Millisecond {
		t.Errorf("the shared client's timeout changed to %s", hc.Timeout)
	}
}

// TestSessionWithoutMail: a key without mail permissions, such as a booking page's, works in its
// primary calendar account; a session with neither is an error.
func TestSessionWithoutMail(t *testing.T) {
	for primary, want := range map[string]string{
		`{"urn:ietf:params:jmap:calendars":"c"}`:                                 "c",
		`{"urn:ietf:params:jmap:mail":"m","urn:ietf:params:jmap:calendars":"m"}`: "m",
		`{"urn:ietf:params:jmap:contacts":"x"}`:                                  "",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"apiUrl":"http://x/api","primaryAccounts":`+primary+`}`)
		}))
		c := &Client{HTTP: srv.Client(), Server: srv.URL, Token: "tok"}
		err := c.Session(context.Background())
		srv.Close()
		if got := c.AccountID(); got != want || (want == "") != errors.Is(err, ErrServer) {
			t.Errorf("%s: account %q, err %v; want %q", primary, got, err, want)
		}
	}
}

// TestOwnAddressesManyAddresses: a person in many groups lists more addresses than one request may
// hold queries (Stalwart refuses a request over maxCallsInRequest as a whole, HTTP 400), so the
// queries go CallsPerRequest at a time; each address is the user's own, another principal's or
// nobody's, as the directory answers.
func TestOwnAddressesManyAddresses(t *testing.T) {
	requests := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			_, _ = w.Write([]byte(`{"apiUrl":"` + srv.URL + `/api","primaryAccounts":{"urn:ietf:params:jmap:mail":"a"},` +
				`"accounts":{"a":{"name":"zoe@x.test"}}}`))
			return
		}
		requests++
		var req struct{ MethodCalls [][3]json.RawMessage }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.MethodCalls) > CallsPerRequest {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"type":"urn:ietf:params:jmap:error:limit","limit":"maxCallsInRequest"}`))
			return
		}
		var out []any
		for _, c := range req.MethodCalls {
			var args struct{ Filter struct{ Email string } }
			var id string
			_ = json.Unmarshal(c[1], &args)
			_ = json.Unmarshal(c[2], &id)
			ids := []string{}
			switch {
			case strings.HasPrefix(args.Filter.Email, "zoe"):
				ids = []string{"a"}
			case strings.HasPrefix(args.Filter.Email, "team"):
				ids = []string{"g"}
			}
			out = append(out, []any{"Principal/query", map[string]any{"ids": ids}, id})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": out})
	}))
	defer srv.Close()

	addrs := []string{"zoe@x.test", "zoe.b@x.test", "Old@x.test"}
	for i := range 20 {
		addrs = append(addrs, fmt.Sprintf("team%d@x.test", i))
	}
	own, others, err := (&Client{HTTP: srv.Client(), Server: srv.URL, Token: "tok"}).OwnAddresses(context.Background(), addrs)
	if err != nil {
		t.Fatal(err)
	}
	if requests != 2 || len(own) != 2 || !own["zoe@x.test"] || !own["zoe.b@x.test"] || len(others) != 20 || !others["team19@x.test"] || own["old@x.test"] || others["old@x.test"] {
		t.Fatalf("%d requests, own %v, others %v; want 2 requests, zoe's two addresses own, the 20 team addresses another's, old@ nobody's", requests, own, others)
	}
}
