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

// shortcut: sessions are lost on restart and do not span replicas, move to the audit volume or Stalwart when fluyo serve runs more than one replica
type session struct {
	user string
	tok  oidc.Token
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
	oc := &oidc.Client{HTTP: w.HTTP, Provider: p, Now: w.Now}
	// The file maps the redirect URI to its client, so a changed --public-url registers anew.
	saved := map[string]string{}
	if b, err := os.ReadFile(w.ClientFile); err == nil {
		_ = json.Unmarshal(b, &saved)
	}
	if oc.ClientID = saved[w.redirect()]; oc.ClientID == "" {
		if oc.ClientID, err = oc.RegisterWeb(ctx, w.redirect()); err != nil {
			return nil, err
		}
		saved[w.redirect()] = oc.ClientID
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

// Register adds the /auth routes to mux.
func (w *Web) Register(mux *http.ServeMux) {
	if w.sessions == nil {
		w.pending, w.sessions = map[string]pendingLogin{}, map[string]*session{}
	}
	mux.HandleFunc("GET /auth/login", w.login)
	mux.HandleFunc("GET /auth/callback", w.callback)
	mux.HandleFunc("POST /auth/logout", w.logout)
	mux.HandleFunc("GET /auth/me", w.me)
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

func (w *Web) callback(rw http.ResponseWriter, r *http.Request) {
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
	w.mu.Lock()
	w.sessions[sid] = &session{user: id.User, tok: tok}
	w.mu.Unlock()
	w.setCookie(rw, sessionCookie, sid, "/", 0, http.SameSiteStrictMode)
	http.Redirect(rw, r, "/", http.StatusFound)
}

// token returns a valid access token for the request's session cookie, refreshing it at Stalwart
// when it has expired. ok is false without a live session.
func (w *Web) token(r *http.Request) (string, string, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return "", "", false
	}
	w.mu.Lock()
	s, ok := w.sessions[c.Value]
	var tok oidc.Token
	if ok {
		tok = s.tok
	}
	w.mu.Unlock()
	if !ok {
		return "", "", false
	}
	if tok.Expired(w.Now()) {
		oc, err := w.client(r.Context())
		if err == nil {
			tok, err = oc.Refresh(r.Context(), tok)
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if err != nil {
			slog.Info("web session ended: refresh failed", "user", s.user, "err", err)
			delete(w.sessions, c.Value)
			return "", "", false
		}
		s.tok = tok
	}
	return tok.AccessToken, s.user, true
}

func (w *Web) me(rw http.ResponseWriter, r *http.Request) {
	_, user, ok := w.token(r)
	if !ok {
		http.Error(rw, "not signed in", http.StatusUnauthorized)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(map[string]string{"user": user})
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
			if oc, err := w.client(r.Context()); err == nil {
				err = oc.Revoke(r.Context(), s.tok)
				if err != nil {
					slog.Warn("web logout: revoke failed", "user", s.user, "err", err)
				}
			}
		}
	}
	w.setCookie(rw, sessionCookie, "", "/", -1, http.SameSiteStrictMode)
	rw.WriteHeader(http.StatusNoContent)
}
