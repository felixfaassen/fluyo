// Package jmap is a minimal JMAP client: the session, the inbox listing and raw method calls.
package jmap

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrUnauthorized means the server refused the access token.
var ErrUnauthorized = errors.New("jmap: unauthorized")

// ErrServer is any other failed JMAP exchange; it carries a method error type at most, never a body.
var ErrServer = errors.New("jmap: request failed")

// RateLimited is the server refusing for now (HTTP 429); it is an ErrServer too. After is its
// Retry-After in seconds, zero when it gave none.
type RateLimited struct{ After time.Duration }

func (e *RateLimited) Error() string { return "jmap: rate limited" }
func (e *RateLimited) Unwrap() error { return ErrServer }

// ErrNotFound means the server has no blob by that id for this account (HTTP 404).
var ErrNotFound = errors.New("jmap: not found")

// ErrTooLarge means the server refused an upload as larger than its limit (HTTP 413).
var ErrTooLarge = errors.New("jmap: upload too large")

var using = []string{
	"urn:ietf:params:jmap:core", "urn:ietf:params:jmap:mail", "urn:ietf:params:jmap:submission",
	"urn:ietf:params:jmap:sieve", "urn:ietf:params:jmap:blob",
	"urn:ietf:params:jmap:calendars", "urn:ietf:params:jmap:contacts", // internal/calendar
	"urn:ietf:params:jmap:principals", "urn:ietf:params:jmap:principals:availability",
	"urn:stalwart:jmap", // x:ApiKey, for the scheduler's key (mail.SchedulerKey)
}

// Invocation is one JMAP method call: name, arguments and call id.
type Invocation [3]any

// Call sends calls in one request and returns the arguments of every response, in order.
// A method-level error fails the whole call; set errors (notCreated, …) are the caller's to read.
func (c *Client) Call(ctx context.Context, calls ...Invocation) ([]json.RawMessage, error) {
	if c.apiURL == "" {
		if err := c.Session(ctx); err != nil {
			return nil, err
		}
	}
	list := make([]any, len(calls))
	for i, v := range calls {
		list[i] = v[:]
	}
	return c.send(ctx, list)
}

// AccountID is the primary mail account of the session; empty before the first call.
func (c *Client) AccountID() string { return c.accountID }

// Client calls one JMAP server with a bearer token.
type Client struct {
	HTTP   *http.Client
	Server string // base URL, e.g. https://mail.example.com
	Token  string

	apiURL      string
	uploadURL   string // with {accountId} still in it
	downloadURL string // with {accountId}, {blobId}, {name} and {type} still in it
	maxUpload   int64
	accountID   string
	accounts    map[string]Account
}

// Account is one account of the session: the user's own, or one shared with them.
type Account struct {
	Name       string `json:"name"`
	IsPersonal bool   `json:"isPersonal"`
	IsReadOnly bool   `json:"isReadOnly"`
	// Capabilities names the account's capabilities; their values are not kept.
	Capabilities map[string]json.RawMessage `json:"accountCapabilities"`
}

// Accounts are the session's accounts by id: the user's own and those shared with them.
func (c *Client) Accounts(ctx context.Context) (map[string]Account, error) {
	if c.apiURL == "" {
		if err := c.Session(ctx); err != nil {
			return nil, err
		}
	}
	return c.accounts, nil
}

// OwnAddress is the address of the session's primary account, lowercased. Stalwart names an
// account by its primary address (the account's name at the first name of its domain), so this
// is the address the user's own identity carries, whatever other addresses Identity/get lists.
func (c *Client) OwnAddress(ctx context.Context) (string, error) {
	all, err := c.Accounts(ctx)
	if err != nil {
		return "", err
	}
	name := strings.ToLower(all[c.accountID].Name)
	if !strings.Contains(name, "@") {
		return "", fmt.Errorf("%w: the session names no address for the account", ErrServer)
	}
	return name, nil
}

// CallsPerRequest is Stalwart's default maxCallsInRequest: a request with more method calls fails
// as a whole.
const CallsPerRequest = 16

// OwnAddresses says whose each of addrs is, all lowercased: own holds the account's own addresses,
// the own address (OwnAddress) included; others holds those of another principal, such as a group
// the user is in. An address in neither is nobody's, such as an old address after a rename.
// Stalwart lets a person send from, and organise from, every address of each group they are in,
// the group's aliases and its names on the domain's other names included, none of which the
// session shows. Principal/query by address answers whose address it is, aliases and other domain
// names resolved, so an address is the account's own when the answer is the account alone, sent
// CallsPerRequest queries per request. A token that may not query the directory, such as a
// booking key, falls back to the session: then an address is another's when another account of
// the session is named by it, and the account's own otherwise, which counts a group's aliases as
// own.
func (c *Client) OwnAddresses(ctx context.Context, addrs []string) (own, others map[string]bool, err error) {
	me, err := c.OwnAddress(ctx)
	if err != nil {
		return nil, nil, err
	}
	own, others = map[string]bool{me: true}, map[string]bool{}
	var ask []string
	for _, a := range addrs {
		if a = strings.ToLower(a); strings.Contains(a, "@") && !slices.Contains(ask, a) && a != me {
			ask = append(ask, a)
		}
	}
	for i, chunk := range slices.Collect(slices.Chunk(ask, CallsPerRequest)) {
		calls := make([]Invocation, len(chunk))
		for j, a := range chunk {
			calls[j] = Invocation{"Principal/query", map[string]any{"accountId": c.accountID, "filter": map[string]any{"email": a}}, strconv.Itoa(j)}
		}
		res, err := c.Call(ctx, calls...)
		if err != nil && i == 0 && strings.HasSuffix(err.Error(), ": forbidden") {
			for _, a := range ask {
				if c.otherAccount(a) {
					others[a] = true
				} else {
					own[a] = true
				}
			}
			return own, others, nil
		}
		if err != nil {
			return nil, nil, err
		}
		for j, r := range res {
			var q struct {
				IDs []string `json:"ids"`
			}
			if json.Unmarshal(r, &q) != nil {
				return nil, nil, fmt.Errorf("%w: invalid JSON", ErrServer)
			}
			switch {
			case len(q.IDs) == 1 && q.IDs[0] == c.accountID:
				own[chunk[j]] = true
			case len(q.IDs) > 0:
				others[chunk[j]] = true
			}
		}
	}
	return own, others, nil
}

// otherAccount says whether another account of the session is named by addr: a group the user is
// in, or a colleague who shares with them.
func (c *Client) otherAccount(addr string) bool {
	for id, a := range c.accounts {
		if id != c.accountID && strings.EqualFold(a.Name, addr) {
			return true
		}
	}
	return false
}

// Address is a JMAP EmailAddress.
type Address struct {
	Name  string `json:"name" required:"false" doc:"Display name; may be empty"` // the required tag is for the API schema
	Email string `json:"email" doc:"Mail address"`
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
		APIURL          string             `json:"apiUrl"`
		UploadURL       string             `json:"uploadUrl"`
		DownloadURL     string             `json:"downloadUrl"`
		PrimaryAccounts map[string]string  `json:"primaryAccounts"`
		Accounts        map[string]Account `json:"accounts"`
		Capabilities    struct {
			Core struct {
				MaxSizeUpload int64 `json:"maxSizeUpload"`
			} `json:"urn:ietf:params:jmap:core"`
		} `json:"capabilities"`
	}
	if err := c.do(req, &s); err != nil {
		return err
	}
	// A key without mail permissions, such as a booking page's, has no primary mail account; its
	// primary calendar account is the same account.
	c.apiURL = s.APIURL
	c.accountID = cmp.Or(s.PrimaryAccounts["urn:ietf:params:jmap:mail"], s.PrimaryAccounts["urn:ietf:params:jmap:calendars"])
	c.uploadURL, c.maxUpload = s.UploadURL, s.Capabilities.Core.MaxSizeUpload
	c.downloadURL, c.accounts = s.DownloadURL, s.Accounts
	if c.apiURL == "" || c.accountID == "" {
		return fmt.Errorf("%w: session has no mail or calendar account", ErrServer)
	}
	return nil
}

// MaxUpload is the largest blob the server takes in one upload, in bytes (its maxSizeUpload).
func (c *Client) MaxUpload(ctx context.Context) (int64, error) {
	if c.apiURL == "" {
		if err := c.Session(ctx); err != nil {
			return 0, err
		}
	}
	return c.maxUpload, nil
}

// Upload stores body as a blob in the primary mail account and returns its id and size in bytes.
func (c *Client) Upload(ctx context.Context, contentType string, body io.Reader) (blobID string, size int64, err error) {
	if c.apiURL == "" {
		if err := c.Session(ctx); err != nil {
			return "", 0, err
		}
	}
	if c.uploadURL == "" {
		return "", 0, fmt.Errorf("%w: session has no upload URL", ErrServer)
	}
	u := strings.ReplaceAll(c.uploadURL, "{accountId}", url.PathEscape(c.accountID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, body)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", contentType)
	var out struct {
		BlobID string `json:"blobId"`
		Size   int64  `json:"size"`
	}
	if err := c.do(req, &out); err != nil {
		return "", 0, err
	}
	if out.BlobID == "" {
		return "", 0, fmt.Errorf("%w: upload returned no blob id", ErrServer)
	}
	return out.BlobID, out.Size, nil
}

// Download streams the blob blobID of the primary mail account; the caller closes it. name and
// typ fill the download URL's template, as the server may use them for its own headers.
func (c *Client) Download(ctx context.Context, blobID, name, typ string) (io.ReadCloser, error) {
	if c.apiURL == "" {
		if err := c.Session(ctx); err != nil {
			return nil, err
		}
	}
	if c.downloadURL == "" {
		return nil, fmt.Errorf("%w: session has no download URL", ErrServer)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL(c.downloadURL, c.accountID, blobID, name, typ), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	hc := *c.HTTP
	hc.Timeout = 0 // a large file on a slow link outlasts the client's timeout; ctx ends the download
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp.Body, nil
	}
	_ = resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return nil, ErrUnauthorized
	case http.StatusNotFound:
		return nil, ErrNotFound
	case http.StatusTooManyRequests:
		secs, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		return nil, &RateLimited{After: time.Duration(max(secs, 0)) * time.Second}
	}
	return nil, fmt.Errorf("%w: HTTP %d", ErrServer, resp.StatusCode)
}

// downloadURL expands the session's download template (RFC 8620, section 2): each variable escaped.
func downloadURL(tmpl, account, blobID, name, typ string) string {
	return strings.NewReplacer(
		"{accountId}", url.PathEscape(account), "{blobId}", url.PathEscape(blobID),
		"{name}", url.PathEscape(name), "{type}", url.QueryEscape(typ),
	).Replace(tmpl)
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
	all, err := c.send(ctx, calls)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(all[len(all)-1], out); err != nil {
		return fmt.Errorf("%w: invalid JSON", ErrServer)
	}
	return nil
}

// send posts methodCalls and returns the arguments of every response; never empty on success.
func (c *Client) send(ctx context.Context, calls []any) ([]json.RawMessage, error) {
	body, _ := json.Marshal(map[string]any{"using": using, "methodCalls": calls})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	var resp struct {
		MethodResponses [][3]json.RawMessage `json:"methodResponses"`
	}
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	all := make([]json.RawMessage, 0, len(resp.MethodResponses))
	for _, r := range resp.MethodResponses {
		var name string
		_ = json.Unmarshal(r[0], &name)
		if name == "error" {
			var e struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal(r[1], &e)
			return nil, fmt.Errorf("%w: %s", ErrServer, e.Type)
		}
		all = append(all, r[1])
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("%w: empty response", ErrServer)
	}
	return all, nil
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
	if resp.StatusCode == http.StatusTooManyRequests {
		secs, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		return &RateLimited{After: time.Duration(max(secs, 0)) * time.Second}
	}
	if resp.StatusCode == http.StatusRequestEntityTooLarge {
		return ErrTooLarge
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%w: HTTP %d", ErrServer, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out); err != nil {
		return fmt.Errorf("%w: invalid JSON", ErrServer)
	}
	return nil
}
