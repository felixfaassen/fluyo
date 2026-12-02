package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// Identity is who an access token belongs to and which OIDC client it was issued to.
type Identity struct {
	User     string
	ClientID string
	Expires  time.Time
}

// Who resolves an access token; jmap.ErrUnauthorized means the token is rejected.
type Who func(ctx context.Context, token string) (Identity, error)

// Introspect asks Stalwart who a token belongs to, and caches the answer for the token's lifetime.
// Stalwart answers at /auth/introspect (not in its discovery document) when the token itself is the bearer.
// shortcut: a revoked token keeps its cached identity until it expires (at most its lifetime, an hour on Stalwart); mail calls still fail at Stalwart.
func Introspect(hc *http.Client, server string, now func() time.Time) Who {
	var mu sync.Mutex
	cache := map[[32]byte]Identity{}
	return func(ctx context.Context, token string) (Identity, error) {
		key := sha256.Sum256([]byte(token))
		mu.Lock()
		id, ok := cache[key]
		mu.Unlock()
		if ok && now().Before(id.Expires) {
			return id, nil
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(server, "/")+"/auth/introspect",
			strings.NewReader(url.Values{"token": {token}}.Encode()))
		if err != nil {
			return Identity{}, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := hc.Do(req)
		if err != nil {
			return Identity{}, err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode == http.StatusUnauthorized {
			return Identity{}, jmap.ErrUnauthorized
		}
		var r struct {
			Active   bool   `json:"active"`
			Username string `json:"username"`
			ClientID string `json:"client_id"`
			Exp      int64  `json:"exp"`
		}
		if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&r) != nil {
			return Identity{}, fmt.Errorf("%w: introspection HTTP %d", jmap.ErrServer, resp.StatusCode)
		}
		if !r.Active || r.Username == "" {
			return Identity{}, jmap.ErrUnauthorized
		}
		id = Identity{User: r.Username, ClientID: r.ClientID, Expires: time.Unix(r.Exp, 0)}
		mu.Lock()
		for k, v := range cache {
			if !now().Before(v.Expires) {
				delete(cache, k)
			}
		}
		cache[key] = id
		mu.Unlock()
		return id, nil
	}
}
