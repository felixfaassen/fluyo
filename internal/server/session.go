package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/felixfaassen/fluyo/internal/oidc"
)

// Cookies of the web login. The session cookie is SameSite=Strict; the login cookie is Lax,
// because Stalwart sends the browser back to the callback with a cross-site redirect.
const (
	sessionCookie = "fluyo_session"
	loginCookie   = "fluyo_login"
	loginTimeout  = 10 * time.Minute
)

// Web is the browser login of fluyo serve: the OIDC authorization code flow with PKCE against
// Stalwart, done server side. The tokens stay in the server; the browser holds an opaque session
// cookie, which the API accepts in place of a bearer token.
type Web struct {
	HTTP      *http.Client
	Server    string // Stalwart URL
	PublicURL string // origin the browser reaches fluyo serve on; the callback is <PublicURL>/auth/callback
	// ClientFile keeps the id of the web client registered with Stalwart, so a restart reuses it.
	ClientFile string
	Who        Who
	Now        func() time.Time

	mu       sync.Mutex
	oc       *oidc.Client
	pending  map[string]pendingLogin // by state
	sessions map[string]*session     // by session id
}

type pendingLogin struct {
	verifier string
	expires  time.Time
}

// sessionIdle ends a session nobody used for this long: Stalwart's refresh tokens live 30 days by default,
// so the session could not refresh after it anyway.
// shortcut: a fixed 30 days, read Stalwart's oauth.expiry.refresh-token when an instance changes it
const sessionIdle = 30 * 24 * time.Hour

// shortcut: sessions are lost on restart and do not span replicas, move to the audit volume or Stalwart when fluyo serve runs more than one replica
type session struct {
	user string
	used time.Time // last request, guarded by Web.mu

	mu    sync.Mutex // serializes the refresh: with rotating refresh tokens a second refresh would fail
	tok   oidc.Token
	ended bool // the refresh failed and the session is gone
}

func (w *Web) redirect() string { return strings.TrimRight(w.PublicURL, "/") + "/auth/callback" }

// client discovers Stalwart and registers the web client once; a failure is retried on the next login.
func (w *Web) client(ctx context.Context) (*oidc.Client, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.oc != nil {
		return w.oc, nil
	}
	p, err := oidc.Discover(ctx, w.HTTP, w.Server)
	if err != nil {
		return nil, err
	}
	oc := &oidc.Client{HTTP: w.HTTP, Provider: p, Now: w.Now, Scope: oidc.WebScopes}
	// The file maps the redirect URI and scope to its client, so a changed --public-url or scope
	// registers anew: Stalwart refuses a scope the client did not list at registration.
	key := w.redirect() + " " + oidc.WebScopes
	saved := map[string]string{}
	if b, err := os.ReadFile(w.ClientFile); err == nil {
		_ = json.Unmarshal(b, &saved)
	}
	if oc.ClientID = saved[key]; oc.ClientID == "" {
		if oc.ClientID, err = oc.RegisterWeb(ctx, w.redirect()); err != nil {
			return nil, err
		}
		saved[key] = oc.ClientID
		b, _ := json.Marshal(saved)
		if err := os.WriteFile(w.ClientFile, b, 0o600); err != nil {
			slog.Warn("web client id not saved; it is registered again after a restart", "err", err)
		}
	}
	w.oc = oc
	return oc, nil
}

func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (w *Web) setCookie(rw http.ResponseWriter, name, value, path string, maxAge int, same http.SameSite) {
	// Secure only on an https public URL: a browser drops a Secure cookie that arrives over plain http (Safari on 127.0.0.1 does).
	http.SetCookie(rw, &http.Cookie{ //nolint:gosec // G124: Secure whenever the public URL is https; HttpOnly always; SameSite is Strict or, for the login state, Lax
		Name: name, Value: value, Path: path, MaxAge: maxAge,
		HttpOnly: true, Secure: strings.HasPrefix(w.PublicURL, "https://"), SameSite: same,
	})
}

// Register adds the /auth routes to mux; admin says whether a person is a Fluyo admin and documents
// whether browser editing is on, for /auth/me; signedIn, when set, runs after each sign-in with
// the new token, off the request.
func (w *Web) Register(mux *http.ServeMux, admin func(user string) bool, documents bool, signedIn func(ctx context.Context, token, user string)) {
	if w.sessions == nil {
		w.pending, w.sessions = map[string]pendingLogin{}, map[string]*session{}
	}
	mux.HandleFunc("GET /auth/login", w.login)
	mux.HandleFunc("GET /auth/callback", func(rw http.ResponseWriter, r *http.Request) { w.callback(rw, r, signedIn) })
	mux.HandleFunc("POST /auth/logout", w.logout)
	mux.HandleFunc("GET /auth/me", func(rw http.ResponseWriter, r *http.Request) { w.me(rw, r, admin, documents) })
}

func (w *Web) login(rw http.ResponseWriter, r *http.Request) {
	oc, err := w.client(r.Context())
	if err != nil {
		slog.Error("web login: Stalwart unreachable", "err", err)
		http.Redirect(rw, r, "/login?error=unavailable", http.StatusFound)
		return
	}
	state, verifier := random(), random()
	sum := sha256.Sum256([]byte(verifier))
	now := w.Now()
	w.mu.Lock()
	for k, p := range w.pending {
		if now.After(p.expires) {
			delete(w.pending, k)
		}
	}
	w.pending[state] = pendingLogin{verifier: verifier, expires: now.Add(loginTimeout)}
	w.mu.Unlock()
	// The cookie binds the state to this browser, so a callback link sent to someone else fails.
	w.setCookie(rw, loginCookie, state, "/auth/callback", int(loginTimeout.Seconds()), http.SameSiteLaxMode)
	http.Redirect(rw, r, oc.AuthURL(w.redirect(), state, base64.RawURLEncoding.EncodeToString(sum[:])), http.StatusFound)
}

func (w *Web) callback(rw http.ResponseWriter, r *http.Request, signedIn func(ctx context.Context, token, user string)) {
	fail := func(reason string, err error) {
		slog.Warn("web login failed", "reason", reason, "err", err)
		http.Redirect(rw, r, "/login?error="+reason, http.StatusFound)
	}
	w.setCookie(rw, loginCookie, "", "/auth/callback", -1, http.SameSiteLaxMode)
	q := r.URL.Query()
	if q.Get("error") != "" {
		fail("denied", errors.New(q.Get("error")))
		return
	}
	state := q.Get("state")
	c, err := r.Cookie(loginCookie)
	if err != nil || state == "" || c.Value != state {
		fail("expired", err)
		return
	}
	w.mu.Lock()
	p, ok := w.pending[state]
	delete(w.pending, state)
	w.mu.Unlock()
	if !ok || w.Now().After(p.expires) {
		fail("expired", nil)
		return
	}
	oc, err := w.client(r.Context())
	if err != nil {
		fail("unavailable", err)
		return
	}
	tok, err := oc.Exchange(r.Context(), q.Get("code"), p.verifier, w.redirect())
	if err != nil {
		fail("denied", err)
		return
	}
	id, err := w.Who(r.Context(), tok.AccessToken)
	if err != nil {
		fail("denied", err)
		return
	}
	sid := random()
	now := w.Now()
	w.mu.Lock()
	for k, s := range w.sessions {
		if now.Sub(s.used) > sessionIdle {
			delete(w.sessions, k)
		}
	}
	w.sessions[sid] = &session{user: id.User, tok: tok, used: now}
	w.mu.Unlock()
	w.setCookie(rw, sessionCookie, sid, "/", 0, http.SameSiteStrictMode)
	if signedIn != nil {
		go signedIn(context.WithoutCancel(r.Context()), tok.AccessToken, id.User)
	}
	http.Redirect(rw, r, "/", http.StatusFound)
}

// token returns a valid access token for the request's session cookie, refreshing it at Stalwart
// when it has expired. ok is false without a live session.
func (w *Web) token(r *http.Request) (string, string, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return "", "", false
	}
	return w.sessionToken(r.Context(), c.Value)
}

// sessionID is the id of the request's web session, from its cookie; empty without one.
func (w *Web) sessionID(r *http.Request) string {
	if c, err := r.Cookie(sessionCookie); err == nil {
		return c.Value
	}
	return ""
}

// sessionToken returns a valid access token and the user of the web session sid, refreshing the
// token at Stalwart when it has expired. ok is false once the session ended.
func (w *Web) sessionToken(ctx context.Context, sid string) (string, string, bool) {
	now := w.Now()
	w.mu.Lock()
	s, ok := w.sessions[sid]
	if ok && now.Sub(s.used) > sessionIdle {
		delete(w.sessions, sid)
		ok = false
	}
	if ok {
		s.used = now
	}
	w.mu.Unlock()
	if !ok {
		return "", "", false
	}
	// A request that waited here uses the token the first one fetched.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return "", "", false
	}
	if s.tok.Expired(now) {
		oc, err := w.client(ctx)
		var tok oidc.Token
		if err == nil {
			tok, err = oc.Refresh(ctx, s.tok)
		}
		if err != nil {
			slog.Info("web session ended: refresh failed", "user", s.user, "err", err)
			s.ended = true
			w.mu.Lock()
			delete(w.sessions, sid)
			w.mu.Unlock()
			return "", "", false
		}
		s.tok = tok
	}
	return s.tok.AccessToken, s.user, true
}

func (w *Web) me(rw http.ResponseWriter, r *http.Request, admin func(string) bool, documents bool) {
	_, user, ok := w.token(r)
	if !ok {
		http.Error(rw, "not signed in", http.StatusUnauthorized)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	// admin only decides whether the web app shows the Admin page; every admin operation checks again.
	// documents decides whether it offers Open in browser (Collabora Online) beside the desktop app.
	docs := "off"
	if documents {
		docs = "on"
	}
	_ = json.NewEncoder(rw).Encode(map[string]any{"user": user, "admin": admin != nil && admin(user), "documents": docs})
}

func (w *Web) logout(rw http.ResponseWriter, r *http.Request) {
	if r.Header.Get(HeaderClient) != "web" {
		http.Error(rw, HeaderClient+": web is required", http.StatusForbidden)
		return
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		w.mu.Lock()
		s, ok := w.sessions[c.Value]
		delete(w.sessions, c.Value)
		w.mu.Unlock()
		// Stalwart's end-session endpoint revokes nothing; revoking the refresh token deletes the grant.
		if ok {
			s.mu.Lock() // a refresh in flight finishes first, so the newest refresh token is revoked
			tok := s.tok
			s.mu.Unlock()
			if oc, err := w.client(r.Context()); err == nil {
				err = oc.Revoke(r.Context(), tok)
				if err != nil {
					slog.Warn("web logout: revoke failed", "user", s.user, "err", err)
				}
			}
		}
	}
	w.setCookie(rw, sessionCookie, "", "/", -1, http.SameSiteStrictMode)
	rw.WriteHeader(http.StatusNoContent)
}
