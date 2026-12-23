package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/documents"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

// stalwart fakes the OIDC endpoints the web login uses and records what it was sent.
type stalwart struct {
	*httptest.Server
	mu        sync.Mutex
	registers int
	forms     []url.Values // token and revoke requests, in order
	// rotate makes every refresh issue a new refresh token and refuse the old one, as Stalwart may.
	rotate    bool
	live      string // the one refresh token rotate accepts
	refreshes int
}

func newStalwart(t *testing.T) *stalwart {
	s := &stalwart{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": s.URL + "/login", "token_endpoint": s.URL + "/auth/token",
				"registration_endpoint": s.URL + "/auth/register", "device_authorization_endpoint": s.URL + "/auth/device",
				"revocation_endpoint": s.URL + "/auth/revoke",
			})
		case "/auth/register":
			s.registers++
			_, _ = io.WriteString(w, `{"client_id":"web-client"}`)
		case "/auth/token", "/auth/revoke":
			_ = r.ParseForm()
			s.forms = append(s.forms, r.PostForm)
			if r.PostForm.Get("grant_type") == "authorization_code" && r.PostForm.Get("code") != "good" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
				return
			}
			ref := "ref"
			if r.PostForm.Get("grant_type") == "refresh_token" {
				s.refreshes++
				if s.rotate {
					if r.PostForm.Get("refresh_token") != s.live {
						w.WriteHeader(http.StatusBadRequest)
						_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
						return
					}
					ref = fmt.Sprintf("ref-%d", s.refreshes)
					s.live = ref
				}
			}
			_, _ = io.WriteString(w, `{"access_token":"tok-`+r.PostForm.Get("grant_type")+`","refresh_token":"`+ref+`","expires_in":3600}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// browser keeps cookies per name, as a browser on one origin would.
type browser struct {
	h       http.Handler
	cookies map[string]*http.Cookie
}

// do sends one request with the browser's cookies; a body is sent as JSON.
func (b *browser) do(method, target string, hdr map[string]string, body ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(strings.Join(body, "")))
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range b.cookies {
		req.AddCookie(c)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	b.h.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c
		}
	}
	return rec
}

func webSetup(t *testing.T) (*browser, *stalwart, Config, *time.Time) {
	s := newStalwart(t)
	now := time.Unix(1_800_000_000, 0)
	c := config(t, &fake{})
	c.Web = &Web{
		HTTP: s.Client(), Server: s.URL, PublicURL: "https://fluyo.test", ClientFile: filepath.Join(t.TempDir(), "web-client.json"),
		Who: c.Who, Now: func() time.Time { return now },
	}
	mux, _ := New(c)
	return &browser{h: mux, cookies: map[string]*http.Cookie{}}, s, c, &now
}

// signIn runs the login and returns Stalwart's redirect target with the code.
func signIn(t *testing.T, b *browser, code string) *httptest.ResponseRecorder {
	t.Helper()
	rec := b.do("GET", "/auth/login", nil)
	loc, _ := url.Parse(rec.Header().Get("Location"))
	q := loc.Query()
	if rec.Code != 302 || loc.Path != "/login" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" ||
		q.Get("redirect_uri") != "https://fluyo.test/auth/callback" || q.Get("client_id") != "web-client" || q.Get("scope") != oidc.WebScopes {
		t.Fatalf("login redirect %d %s", rec.Code, loc)
	}
	return b.do("GET", "/auth/callback?code="+code+"&state="+url.QueryEscape(q.Get("state")), nil)
}

func TestWebLogin(t *testing.T) {
	b, s, c, _ := webSetup(t)
	if rec := b.do("GET", "/auth/me", nil); rec.Code != 401 {
		t.Fatalf("me before login: %d", rec.Code)
	}
	rec := signIn(t, b, "good")
	sc := b.cookies[sessionCookie]
	if rec.Code != 302 || rec.Header().Get("Location") != "/" || sc == nil || !sc.HttpOnly || !sc.Secure || sc.SameSite != http.SameSiteStrictMode {
		t.Fatalf("callback %d %s cookie %+v", rec.Code, rec.Header().Get("Location"), sc)
	}
	// The token request carried the PKCE verifier; the browser never sees a token.
	tokReq := s.forms[0]
	if tokReq.Get("code_verifier") == "" || tokReq.Get("redirect_uri") != "https://fluyo.test/auth/callback" {
		t.Fatalf("token request %v", tokReq)
	}
	if rec := b.do("GET", "/auth/me", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"user":"bob@x.test"`) ||
		!strings.Contains(rec.Body.String(), `"admin":false`) || !strings.Contains(rec.Body.String(), `"documents":"off"`) ||
		strings.Contains(rec.Body.String(), "tok-") {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
	// The cookie authenticates the API, and the entry names the client web.
	if rec := b.do("GET", "/api/v1/mail/streams/inbox", map[string]string{HeaderClient: "cli"}); rec.Code != 200 {
		t.Fatalf("list with cookie: %d %s", rec.Code, rec.Body)
	}
	if e := entries(t, c); len(e) != 1 || e[0].Client != "web" || e[0].Actor != "bob@x.test" {
		t.Fatalf("audit %+v", e)
	}
	// A second login reuses the registered client.
	signIn(t, b, "good")
	if s.registers != 1 {
		t.Fatalf("registered %d clients", s.registers)
	}
}

// With Collabora configured (fluyo serve --documents-url), /auth/me says documents on, so the web
// app offers Open in browser.
func TestWebMeDocuments(t *testing.T) {
	s := newStalwart(t)
	c := config(t, &fake{})
	c.Documents = documents.New("http://collabora:9980", nil)
	c.Web = &Web{
		HTTP: s.Client(), Server: s.URL, PublicURL: "https://fluyo.test", ClientFile: filepath.Join(t.TempDir(), "web-client.json"),
		Who: c.Who, Now: time.Now,
	}
	mux, _ := New(c)
	b := &browser{h: mux, cookies: map[string]*http.Cookie{}}
	signIn(t, b, "good")
	if rec := b.do("GET", "/auth/me", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"documents":"on"`) {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
}

func TestWebCookieSecure(t *testing.T) {
	for _, c := range []struct {
		public string
		secure bool
	}{{"https://fluyo.example", true}, {"http://127.0.0.1:31880", false}} {
		rec := httptest.NewRecorder()
		(&Web{PublicURL: c.public}).setCookie(rec, sessionCookie, "v", "/", 60, http.SameSiteStrictMode)
		sc := rec.Result().Cookies()[0]
		if sc.Secure != c.secure || !sc.HttpOnly || sc.SameSite != http.SameSiteStrictMode {
			t.Errorf("%s: cookie %+v, want Secure %v, HttpOnly and SameSite=Strict", c.public, sc, c.secure)
		}
	}
}

func TestWebLoginFailures(t *testing.T) {
	b, _, _, _ := webSetup(t)
	if rec := signIn(t, b, "bad"); rec.Header().Get("Location") != "/login?error=denied" || b.cookies[sessionCookie] != nil {
		t.Fatalf("bad code: %s", rec.Header().Get("Location"))
	}
	// A callback without the login cookie of this browser fails, whatever its state.
	b.do("GET", "/auth/login", nil)
	delete(b.cookies, loginCookie)
	if rec := b.do("GET", "/auth/callback?code=good&state=x", nil); rec.Header().Get("Location") != "/login?error=expired" {
		t.Fatalf("no state cookie: %s", rec.Header().Get("Location"))
	}
	if rec := b.do("GET", "/auth/callback?error=access_denied", nil); rec.Header().Get("Location") != "/login?error=denied" {
		t.Fatalf("denied: %s", rec.Header().Get("Location"))
	}
}

func TestWebCSRFHeader(t *testing.T) {
	b, _, _, _ := webSetup(t)
	signIn(t, b, "good")
	if rec := b.do("POST", "/api/v1/mail/messages/m1/reply", nil); rec.Code != 403 {
		t.Fatalf("reply without header: %d", rec.Code)
	}
	if rec := b.do("POST", "/auth/logout", nil); rec.Code != 403 || b.cookies[sessionCookie] == nil {
		t.Fatalf("logout without header: %d", rec.Code)
	}
	// With the header the request reaches validation (no body: 400s, not 403).
	if rec := b.do("PUT", "/api/v1/mail/conversations/keep", map[string]string{HeaderClient: "web"}, `{"ids":["m1"]}`); rec.Code != 200 {
		t.Fatalf("keep with header: %d %s", rec.Code, rec.Body)
	}
}

func TestWebRefreshAndLogout(t *testing.T) {
	b, s, _, now := webSetup(t)
	signIn(t, b, "good")
	*now = now.Add(2 * time.Hour)
	if rec := b.do("GET", "/auth/me", nil); rec.Code != 200 {
		t.Fatalf("me after expiry: %d", rec.Code)
	}
	if g := s.forms[len(s.forms)-1].Get("grant_type"); g != "refresh_token" {
		t.Fatalf("expired token not refreshed: %s", g)
	}
	old := *b.cookies[sessionCookie]
	if rec := b.do("POST", "/auth/logout", map[string]string{HeaderClient: "web"}); rec.Code != 204 || b.cookies[sessionCookie] != nil {
		t.Fatalf("logout: %d", rec.Code)
	}
	if last := s.forms[len(s.forms)-1]; last.Get("token") != "ref" || last.Get("token_type_hint") != "refresh_token" {
		t.Fatalf("logout did not revoke: %v", last)
	}
	// The old cookie is dead on the server too.
	b.cookies[sessionCookie] = &old
	if rec := b.do("GET", "/api/v1/mail/streams/inbox", nil); rec.Code != 401 {
		t.Fatalf("old cookie after logout: %d", rec.Code)
	}
}

// Two requests on an expired session (two tabs, or read-thread and put-seen) refresh once and both
// go through, even when Stalwart rotates refresh tokens.
func TestWebConcurrentRefresh(t *testing.T) {
	b, s, c, now := webSetup(t)
	s.rotate, s.live = true, "ref"
	signIn(t, b, "good")
	*now = now.Add(2 * time.Hour)
	var wg sync.WaitGroup
	got := make([]string, 2)
	for i := range got {
		wg.Go(func() {
			req := httptest.NewRequest("GET", "/auth/me", nil)
			req.AddCookie(b.cookies[sessionCookie])
			got[i], _, _ = c.Web.token(req)
		})
	}
	wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refreshes != 1 || got[0] != "tok-refresh_token" || got[1] != "tok-refresh_token" {
		t.Fatalf("refreshes %d, tokens %q", s.refreshes, got)
	}
}

// A session idle for longer than a refresh token lives is gone, and a new login prunes it from the map.
func TestWebIdleSession(t *testing.T) {
	b, _, c, now := webSetup(t)
	signIn(t, b, "good")
	old := *b.cookies[sessionCookie]
	*now = now.Add(sessionIdle + time.Hour)
	signIn(t, b, "good")
	c.Web.mu.Lock()
	n := len(c.Web.sessions)
	c.Web.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d sessions after a new login, want the idle one pruned", n)
	}
	b.cookies[sessionCookie] = &old
	if rec := b.do("GET", "/auth/me", nil); rec.Code != 401 {
		t.Fatalf("idle session: %d", rec.Code)
	}
}

func TestWebUnreachable(t *testing.T) {
	b, s, _, _ := webSetup(t)
	s.Close()
	if rec := b.do("GET", "/auth/login", nil); rec.Header().Get("Location") != "/login?error=unavailable" {
		t.Fatalf("unreachable: %s", rec.Header().Get("Location"))
	}
}
