// Package jmap is a minimal JMAP Core and Mail client: the session and the inbox listing.
package jmap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ErrUnauthorized means the server refused the access token.
var ErrUnauthorized = errors.New("jmap: unauthorized")

// ErrServer is any other failed JMAP exchange; it carries a method error type at most, never a body.
var ErrServer = errors.New("jmap: request failed")

var using = []string{"urn:ietf:params:jmap:core", "urn:ietf:params:jmap:mail"}

// Client calls one JMAP server with a bearer token.
type Client struct {
	HTTP   *http.Client
	Server string // base URL, e.g. https://mail.example.com
	Token  string

	apiURL    string
	accountID string
}

// Address is a JMAP EmailAddress.
type Address struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Email holds the properties `mail list` shows.
type Email struct {
	ID         string          `json:"id"`
	ReceivedAt time.Time       `json:"receivedAt"`
	From       []Address       `json:"from"`
	Subject    string          `json:"subject"`
	Keywords   map[string]bool `json:"keywords"`
}

// Session fetches the JMAP session and remembers the API URL and the primary mail account.
func (c *Client) Session(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Server+"/.well-known/jmap", nil)
	if err != nil {
		return err
	}
	var s struct {
		APIURL          string            `json:"apiUrl"`
		PrimaryAccounts map[string]string `json:"primaryAccounts"`
	}
	if err := c.do(req, &s); err != nil {
		return err
	}
	c.apiURL, c.accountID = s.APIURL, s.PrimaryAccounts["urn:ietf:params:jmap:mail"]
	if c.apiURL == "" || c.accountID == "" {
		return fmt.Errorf("%w: session has no mail account", ErrServer)
	}
	return nil
}

// Inbox returns the newest limit messages in the mailbox with role inbox.
func (c *Client) Inbox(ctx context.Context, limit int) ([]Email, error) {
	if c.apiURL == "" {
		if err := c.Session(ctx); err != nil {
			return nil, err
		}
	}
	// A filter cannot hold a result reference, so the inbox id costs its own round trip.
	var mq struct {
		IDs []string `json:"ids"`
	}
	if err := c.call(ctx, []any{
		[]any{"Mailbox/query", map[string]any{"accountId": c.accountID, "filter": map[string]any{"role": "inbox"}}, "0"},
	}, &mq); err != nil {
		return nil, err
	}
	if len(mq.IDs) == 0 {
		return nil, fmt.Errorf("%w: no inbox", ErrServer)
	}
	var eg struct {
		List []Email `json:"list"`
	}
	err := c.call(ctx, []any{
		[]any{"Email/query", map[string]any{
			"accountId": c.accountID,
			"filter":    map[string]any{"inMailbox": mq.IDs[0]},
			"sort":      []any{map[string]any{"property": "receivedAt", "isAscending": false}},
			"limit":     limit,
		}, "0"},
		[]any{"Email/get", map[string]any{
			"accountId":  c.accountID,
			"#ids":       map[string]any{"resultOf": "0", "name": "Email/query", "path": "/ids"},
			"properties": []string{"id", "receivedAt", "from", "subject", "keywords"},
		}, "1"},
	}, &eg)
	return eg.List, err
}

// call sends methodCalls and decodes the arguments of the last response into out.
func (c *Client) call(ctx context.Context, calls []any, out any) error {
	body, _ := json.Marshal(map[string]any{"using": using, "methodCalls": calls})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	var resp struct {
		MethodResponses [][3]json.RawMessage `json:"methodResponses"`
	}
	if err := c.do(req, &resp); err != nil {
		return err
	}
	for _, r := range resp.MethodResponses {
		var name string
		_ = json.Unmarshal(r[0], &name)
		if name == "error" {
			var e struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal(r[1], &e)
			return fmt.Errorf("%w: %s", ErrServer, e.Type)
		}
	}
	if len(resp.MethodResponses) == 0 {
		return fmt.Errorf("%w: empty response", ErrServer)
	}
	if err := json.Unmarshal(resp.MethodResponses[len(resp.MethodResponses)-1][1], out); err != nil {
		return fmt.Errorf("%w: invalid JSON", ErrServer)
	}
	return nil
}

func (c *Client) do(req *http.Request, out any) error {
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%w: HTTP %d", ErrServer, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out); err != nil {
		return fmt.Errorf("%w: invalid JSON", ErrServer)
	}
	return nil
}
