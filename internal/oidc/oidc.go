// Package oidc implements the OIDC calls Fluyo needs against Stalwart's built-in provider:
// discovery, dynamic client registration, the device flow (CLI), the authorization code flow
// with PKCE (web login in fluyo serve), refresh and revocation.
package oidc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Scopes requested at registration and at device authorization; Stalwart refuses a scope at
// /auth/device that the client did not list at registration.
const Scopes = "openid offline_access urn:ietf:params:oauth:scope:mail urn:ietf:params:oauth:scope:calendars urn:ietf:params:oauth:scope:contacts"

// WebScopes adds Stalwart's security scope, which manages credentials: the server-held web session
// creates the person's scheduler key (Remind me) with it, and `fluyo app-password` asks for it in a
// sign-in of its own that it uses for one command. The stored CLI token and agent tokens keep Scopes.
const WebScopes = Scopes + " urn:stalwart:oauth:scope:security"

// Provider holds the endpoints from the discovery document.
type Provider struct {
	Issuer               string `json:"issuer"`
	AuthEndpoint         string `json:"authorization_endpoint"`
	TokenEndpoint        string `json:"token_endpoint"`
	RegistrationEndpoint string `json:"registration_endpoint"`
	DeviceEndpoint       string `json:"device_authorization_endpoint"`
	RevocationEndpoint   string `json:"revocation_endpoint"`
}

// DeviceAuth is the device authorization response.
type DeviceAuth struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// Token is what the CLI keeps in the keychain.
type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	Expiry       time.Time `json:"expiry"`
}

// Expired reports whether the access token is expired or about to expire.
func (t Token) Expired(now time.Time) bool { return !now.Before(t.Expiry.Add(-30 * time.Second)) }

// Error is an OAuth error response ("invalid_grant", "access_denied", …).
type Error struct {
	Code string
}

func (e *Error) Error() string { return "oauth: " + e.Code }

// ErrHTTP is returned for a non-OAuth failure status.
var ErrHTTP = errors.New("unexpected response from the server")

// Client talks to one provider.
type Client struct {
	HTTP     *http.Client
	Provider Provider
	ClientID string
	// Scope is what the client registers and asks for; empty means Scopes.
	Scope string
	// Name is the client_name Register registers, which the consent page shows; empty means "fluyo CLI".
	Name string
	// Sleep waits between device-flow polls; tests replace it.
	Sleep func(context.Context, time.Duration) error
	Now   func() time.Time
}

// Discover reads <server>/.well-known/openid-configuration.
func Discover(ctx context.Context, hc *http.Client, server string) (Provider, error) {
	var p Provider
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server+"/.well-known/openid-configuration", nil)
	if err != nil {
		return p, err
	}
	if err := do(hc, req, &p); err != nil {
		return p, err
	}
	if p.TokenEndpoint == "" || p.DeviceEndpoint == "" {
		return p, fmt.Errorf("discovery: %w: no token or device endpoint", ErrHTTP)
	}
	return p, nil
}

// Register creates the CLI's public client. Stalwart requires authorization_code among
// grant_types and a redirect URI even for a device-flow client.
func (c *Client) Register(ctx context.Context) (string, error) {
	name := c.Name
	if name == "" {
		name = "fluyo CLI"
	}
	return c.register(ctx, name, "http://127.0.0.1/callback",
		"authorization_code", "refresh_token", "urn:ietf:params:oauth:grant-type:device_code")
}

// RegisterWeb creates the public client of the web login, which Stalwart sends back to redirect.
func (c *Client) RegisterWeb(ctx context.Context, redirect string) (string, error) {
	return c.register(ctx, "fluyo web", redirect, "authorization_code", "refresh_token")
}

func (c *Client) register(ctx context.Context, name, redirect string, grants ...string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"client_name":                name,
		"redirect_uris":              []string{redirect},
		"grant_types":                grants,
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"scope":                      c.scope(),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Provider.RegistrationEndpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := do(c.HTTP, req, &out); err != nil {
		return "", err
	}
	if out.ClientID == "" {
		return "", fmt.Errorf("register: %w: no client_id", ErrHTTP)
	}
	return out.ClientID, nil
}

// StartDevice begins the device flow.
func (c *Client) StartDevice(ctx context.Context) (DeviceAuth, error) {
	var d DeviceAuth
	err := c.form(ctx, c.Provider.DeviceEndpoint, url.Values{"scope": {c.scope()}}, &d)
	return d, err
}

func (c *Client) scope() string {
	if c.Scope == "" {
		return Scopes
	}
	return c.Scope
}

// PollDevice polls the token endpoint until the user approves, denies or the code expires.
func (c *Client) PollDevice(ctx context.Context, d DeviceAuth) (Token, error) {
	interval := time.Duration(d.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	for {
		if err := c.Sleep(ctx, interval); err != nil {
			return Token{}, err
		}
		t, err := c.token(ctx, url.Values{
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
			"device_code": {d.DeviceCode},
		})
		var oe *Error
		switch {
		case errors.As(err, &oe) && oe.Code == "authorization_pending":
			continue
		case errors.As(err, &oe) && oe.Code == "slow_down":
			interval += 5 * time.Second
			continue
		}
		return t, err
	}
}

// AuthURL is where the browser signs in: the authorization endpoint with state and the S256
// challenge of a PKCE verifier.
func (c *Client) AuthURL(redirect, state, challenge string) string {
	v := url.Values{
		"response_type": {"code"}, "client_id": {c.ClientID}, "redirect_uri": {redirect},
		"scope": {c.scope()}, "state": {state}, "code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	return c.Provider.AuthEndpoint + "?" + v.Encode()
}

// Exchange trades an authorization code and its PKCE verifier for tokens.
func (c *Client) Exchange(ctx context.Context, code, verifier, redirect string) (Token, error) {
	return c.token(ctx, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {redirect},
	})
}

// Refresh exchanges a refresh token for a new access token. Stalwart may omit a new refresh
// token; the old one then stays valid.
func (c *Client) Refresh(ctx context.Context, t Token) (Token, error) {
	nt, err := c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.RefreshToken}})
	if err != nil {
		return Token{}, err
	}
	if nt.RefreshToken == "" {
		nt.RefreshToken = t.RefreshToken
	}
	return nt, nil
}

// Revoke revokes the grant behind the refresh token; Stalwart deletes the whole grant, so the
// access token dies with it.
func (c *Client) Revoke(ctx context.Context, t Token) error {
	return c.form(ctx, c.Provider.RevocationEndpoint,
		url.Values{"token": {t.RefreshToken}, "token_type_hint": {"refresh_token"}}, nil)
}

func (c *Client) token(ctx context.Context, v url.Values) (Token, error) {
	var out struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := c.form(ctx, c.Provider.TokenEndpoint, v, &out); err != nil {
		return Token{}, err
	}
	if out.AccessToken == "" {
		return Token{}, fmt.Errorf("token: %w: no access_token", ErrHTTP)
	}
	return Token{
		AccessToken:  out.AccessToken,
		RefreshToken: out.RefreshToken,
		Expiry:       c.Now().Add(time.Duration(out.ExpiresIn) * time.Second),
	}, nil
}

func (c *Client) form(ctx context.Context, endpoint string, v url.Values, out any) error {
	v.Set("client_id", c.ClientID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(v.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return do(c.HTTP, req, out)
}

// do sends req and decodes a 2xx JSON body into out (if non-nil). An OAuth error body becomes
// *Error; any other failure ErrHTTP with the status only, never the body.
func do(hc *http.Client, req *http.Request, out any) error {
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var oe struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &oe) == nil && oe.Error != "" {
			return &Error{Code: oe.Error}
		}
		return fmt.Errorf("%s %s: %w (HTTP %d)", req.Method, req.URL.Path, ErrHTTP, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%s %s: %w (invalid JSON)", req.Method, req.URL.Path, ErrHTTP)
	}
	return nil
}

// SleepCtx waits d or until ctx is done.
func SleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
