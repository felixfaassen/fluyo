// Package client is a small typed client for the Fluyo API (`fluyo serve`, /api/v1).
// Every method also returns the response body as sent, so callers can pass the API's JSON through.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// ErrUnauthorized means the API rejected the access token: the user has to log in again.
var ErrUnauthorized = errors.New("access token rejected")

// Error is an API error other than 401, with a message for people.
type Error struct {
	Status    int
	RequestID string // from the Fluyo-Request-Id header; finds the request in the server and audit logs
	msg       string
}

func (e *Error) Error() string {
	if e.RequestID == "" {
		return e.msg
	}
	return e.msg + " (request " + e.RequestID + ")"
}

// Client calls one Fluyo API.
type Client struct {
	HTTP  *http.Client
	API   string // origin of `fluyo serve`, e.g. http://127.0.0.1:8080
	Token string // Stalwart OIDC access token
	// Name sent as Fluyo-Client; Agent and Instruction go out as Fluyo-Agent and Fluyo-Instruction when set.
	Name, Agent, Instruction string
}

// New returns a client that takes Agent and Instruction from FLUYO_AGENT and FLUYO_INSTRUCTION.
func New(hc *http.Client, api, token, name string) *Client {
	return &Client{HTTP: hc, API: strings.TrimRight(api, "/"), Token: token, Name: name,
		Agent: os.Getenv("FLUYO_AGENT"), Instruction: os.Getenv("FLUYO_INSTRUCTION")}
}

// List returns a page of a stream.
func (c *Client) List(ctx context.Context, s mail.Stream, p mail.Page) ([]mail.Summary, []byte, error) {
	var out struct{ Items []mail.Summary }
	raw, err := c.do(ctx, "list-stream", "", http.MethodGet, "/mail/streams/"+url.PathEscape(string(s))+page(p, nil), nil, &out)
	return out.Items, raw, err
}

// Search returns a page of the conversations matching q; q.Text may carry typed operators.
func (c *Client) Search(ctx context.Context, q mail.Query, p mail.Page) ([]mail.Summary, []byte, error) {
	v := url.Values{"q": {q.Text}}
	if q.From != "" {
		v.Set("from", q.From)
	}
	if q.HasAttachment {
		v.Set("hasAttachment", "true")
	}
	if q.In != "" {
		v.Set("in", q.In)
	}
	var out struct{ Items []mail.Summary }
	raw, err := c.do(ctx, "search", "", http.MethodGet, "/mail/search"+page(p, v), nil, &out)
	return out.Items, raw, err
}

// Read returns one message.
func (c *Client) Read(ctx context.Context, id string) (mail.Message, []byte, error) {
	var out mail.Message
	raw, err := c.do(ctx, "read-message", id, http.MethodGet, "/mail/messages/"+url.PathEscape(id), nil, &out)
	return out, raw, err
}

// Thread returns every message of conversation id, oldest first.
func (c *Client) Thread(ctx context.Context, id string) ([]mail.Message, []byte, error) {
	var out struct{ Items []mail.Message }
	raw, err := c.do(ctx, "read-thread", id, http.MethodGet, "/mail/threads/"+url.PathEscape(id), nil, &out)
	return out.Items, raw, err
}

// Send sends a new message and returns its id.
func (c *Client) Send(ctx context.Context, d mail.Draft) (string, []byte, error) {
	var out struct{ ID string }
	raw, err := c.do(ctx, "send-message", "", http.MethodPost, "/mail/messages", d, &out)
	return out.ID, raw, err
}

// Reply replies to message id and returns the id of the reply.
func (c *Client) Reply(ctx context.Context, id string, d mail.Draft) (string, []byte, error) {
	var out struct{ ID string }
	raw, err := c.do(ctx, "reply", id, http.MethodPost, "/mail/messages/"+url.PathEscape(id)+"/reply", d, &out)
	return out.ID, raw, err
}

// Decide decides on a sender waiting in New senders.
func (c *Client) Decide(ctx context.Context, sender string, d mail.Decision) error {
	_, err := c.do(ctx, "decide-sender", "", http.MethodPost, "/mail/senders/decide", map[string]string{"sender": sender, "decision": string(d)}, nil)
	return err
}

// MoveToStream changes the stream a sender's mail goes to.
func (c *Client) MoveToStream(ctx context.Context, sender string, s mail.Stream) error {
	_, err := c.do(ctx, "move-sender", "", http.MethodPost, "/mail/senders/stream", map[string]string{"sender": sender, "stream": string(s)}, nil)
	return err
}

// Undecide undoes the decision on a sender.
func (c *Client) Undecide(ctx context.Context, sender string) error {
	_, err := c.do(ctx, "undecide-sender", "", http.MethodPost, "/mail/senders/undecide", map[string]string{"sender": sender}, nil)
	return err
}

// Clear moves every message of Updates or Receipts to the Archive folder and returns their ids.
func (c *Client) Clear(ctx context.Context, s mail.Stream) ([]string, []byte, error) {
	var out struct{ IDs []string }
	raw, err := c.do(ctx, "clear-stream", "", http.MethodPost, "/mail/streams/"+url.PathEscape(string(s))+"/clear", nil, &out)
	return out.IDs, raw, err
}

// Restore moves cleared messages back into the stream and returns the ids it skipped.
func (c *Client) Restore(ctx context.Context, s mail.Stream, ids []string) ([]string, []byte, error) {
	var out struct{ IDs []string }
	raw, err := c.do(ctx, "restore-stream", "", http.MethodPost, "/mail/streams/"+url.PathEscape(string(s))+"/restore", map[string][]string{"ids": ids}, &out)
	return out.IDs, raw, err
}

// Managed is the answer of an action on conversations: per id what happened, and the undo list.
type Managed struct {
	Results []mail.Outcome
	Undo    []mail.Before
}

// Manage applies action a to the conversations of ids; folder is the target of mail.Move.
func (c *Client) Manage(ctx context.Context, a mail.Action, ids []string, folder string) (Managed, []byte, error) {
	var out Managed
	op, body := string(a), map[string]any{"ids": ids}
	if a == mail.Unread {
		op = "mark-unread"
	}
	if a == mail.Move {
		body["folder"] = folder
	}
	raw, err := c.do(ctx, op, "", http.MethodPost, "/mail/conversations/"+string(a), body, &out)
	return out, raw, err
}

// Undo puts messages back as an action's undo list says they were.
func (c *Client) Undo(ctx context.Context, before []mail.Before) error {
	_, err := c.do(ctx, "undo", "", http.MethodPost, "/mail/undo", map[string]any{"undo": before}, nil)
	return err
}

// DeleteMessage moves message id alone to the trash and returns the undo list.
func (c *Client) DeleteMessage(ctx context.Context, id string) ([]mail.Before, []byte, error) {
	var out struct{ Undo []mail.Before }
	raw, err := c.do(ctx, "delete-message", id, http.MethodDelete, "/mail/messages/"+url.PathEscape(id), nil, &out)
	return out.Undo, raw, err
}

// UnreadFrom marks message id and every later message of its conversation unread.
func (c *Client) UnreadFrom(ctx context.Context, id string) ([]mail.Before, []byte, error) {
	var out struct{ Undo []mail.Before }
	raw, err := c.do(ctx, "unread-from", id, http.MethodPost, "/mail/messages/"+url.PathEscape(id)+"/unread-from", nil, &out)
	return out.Undo, raw, err
}

// Forward forwards message id and returns the id of the new message.
func (c *Client) Forward(ctx context.Context, id string, d mail.Draft) (string, []byte, error) {
	var out struct{ ID string }
	raw, err := c.do(ctx, "forward", id, http.MethodPost, "/mail/messages/"+url.PathEscape(id)+"/forward", d, &out)
	return out.ID, raw, err
}

// file is a request body sent as it is, with its media type.
type file struct {
	typ string
	r   io.Reader
}

// Upload stores a file to attach and returns it as an attachment for Send or SaveDraft.
func (c *Client) Upload(ctx context.Context, name, typ string, r io.Reader) (mail.Attachment, []byte, error) {
	var out mail.Attachment
	raw, err := c.do(ctx, "upload-attachment", name, http.MethodPost, "/mail/attachments?name="+url.QueryEscape(name), file{typ, r}, &out)
	return out, raw, err
}

// Drafts returns a page of the Drafts mailbox, newest first.
func (c *Client) Drafts(ctx context.Context, p mail.Page) ([]mail.DraftSummary, []byte, error) {
	var out struct{ Items []mail.DraftSummary }
	raw, err := c.do(ctx, "list-drafts", "", http.MethodGet, "/mail/drafts"+page(p, nil), nil, &out)
	return out.Items, raw, err
}

// ReadUpdates returns a page of Updates, each message with its body as text.
func (c *Client) ReadUpdates(ctx context.Context, p mail.Page) ([]mail.Reading, []byte, error) {
	var out struct{ Items []mail.Reading }
	raw, err := c.do(ctx, "read-updates", "", http.MethodGet, "/mail/updates"+page(p, nil), nil, &out)
	return out.Items, raw, err
}

// UpdateStories returns a page of the stories in Updates, without their text.
func (c *Client) UpdateStories(ctx context.Context, p mail.Page) ([]mail.Story, []byte, error) {
	var out struct{ Items []mail.Story }
	raw, err := c.do(ctx, "list-stories", "", http.MethodGet, "/mail/updates/stories"+page(p, nil), nil, &out)
	return out.Items, raw, err
}

// Stories returns every story of message id, with its text.
func (c *Client) Stories(ctx context.Context, id string) ([]mail.Story, []byte, error) {
	var out struct{ Items []mail.Story }
	raw, err := c.do(ctx, "read-stories", id, http.MethodGet, "/mail/messages/"+url.PathEscape(id)+"/stories", nil, &out)
	return out.Items, raw, err
}

// MarkRead marks each message read and returns the undo list.
func (c *Client) MarkRead(ctx context.Context, ids []string) ([]mail.Before, []byte, error) {
	var out struct{ Undo []mail.Before }
	raw, err := c.do(ctx, "mark-read", "", http.MethodPost, "/mail/updates/read", map[string][]string{"ids": ids}, &out)
	return out.Undo, raw, err
}

// Hidden lists the senders hidden from the reading view.
func (c *Client) Hidden(ctx context.Context) ([]string, []byte, error) {
	var out struct{ Senders []string }
	raw, err := c.do(ctx, "list-hidden", "", http.MethodGet, "/mail/updates/hidden", nil, &out)
	return out.Senders, raw, err
}

// Hide hides a sender from the reading view, or shows them again.
func (c *Client) Hide(ctx context.Context, sender string, hidden bool) error {
	op, method := "hide-sender", http.MethodPut
	if !hidden {
		op, method = "show-sender", http.MethodDelete
	}
	_, err := c.do(ctx, op, "", method, "/mail/updates/hidden", map[string]string{"sender": sender}, nil)
	return err
}

// ImageSenders lists the senders whose pictures on the web load.
func (c *Client) ImageSenders(ctx context.Context) ([]string, []byte, error) {
	var out struct{ Senders []string }
	raw, err := c.do(ctx, "list-image-senders", "", http.MethodGet, "/mail/senders/images", nil, &out)
	return out.Senders, raw, err
}

// ShowImages lets a sender's pictures on the web load, or blocks them again.
func (c *Client) ShowImages(ctx context.Context, sender string, show bool) error {
	op, method := "show-images", http.MethodPut
	if !show {
		op, method = "block-images", http.MethodDelete
	}
	_, err := c.do(ctx, op, "", method, "/mail/senders/images", map[string]string{"sender": sender}, nil)
	return err
}

// ReadDraft returns draft id whole.
func (c *Client) ReadDraft(ctx context.Context, id string) (mail.SavedDraft, []byte, error) {
	var out mail.SavedDraft
	raw, err := c.do(ctx, "read-draft", id, http.MethodGet, "/mail/drafts/"+url.PathEscape(id), nil, &out)
	return out, raw, err
}

// DeleteDraft discards draft id for good.
func (c *Client) DeleteDraft(ctx context.Context, id string) error {
	_, err := c.do(ctx, "delete-draft", id, http.MethodDelete, "/mail/drafts/"+url.PathEscape(id), nil, nil)
	return err
}

// Folders returns the folders a person can open and move mail to.
func (c *Client) Folders(ctx context.Context) ([]mail.Folder, []byte, error) {
	var out struct{ Items []mail.Folder }
	raw, err := c.do(ctx, "list-folders", "", http.MethodGet, "/mail/folders", nil, &out)
	return out.Items, raw, err
}

// ListFolder returns a page of folder id by conversation.
func (c *Client) ListFolder(ctx context.Context, id string, p mail.Page) ([]mail.Summary, []byte, error) {
	var out struct{ Items []mail.Summary }
	raw, err := c.do(ctx, "list-folder", "", http.MethodGet, "/mail/folders/"+url.PathEscape(id)+page(p, nil), nil, &out)
	return out.Items, raw, err
}

// EmptyTrash deletes every message in the trash for good and returns how many.
func (c *Client) EmptyTrash(ctx context.Context) (int, []byte, error) {
	var out struct{ Deleted int }
	raw, err := c.do(ctx, "empty-trash", "", http.MethodPost, "/mail/trash/empty", nil, &out)
	return out.Deleted, raw, err
}

// Pile puts the conversations of ids on pile p (mail.ToReply, mail.Keep, or mail.Remind until
// at) when on, or takes them off.
func (c *Client) Pile(ctx context.Context, p mail.Stream, on bool, at time.Time, ids []string) (Managed, []byte, error) {
	name := map[mail.Stream]string{mail.ToReply: "to-reply", mail.Keep: "keep", mail.Remind: "remind"}[p]
	method, body := http.MethodPut, map[string]any{"ids": ids}
	if !on {
		method = http.MethodDelete
	} else if p == mail.Remind {
		body["at"] = at.UTC().Format(time.RFC3339)
	}
	var out Managed
	raw, err := c.do(ctx, strings.ToLower(method)+"-"+name, "", method, "/mail/conversations/"+name, body, &out)
	return out, raw, err
}

// Seen marks message id as seen, or as unseen when on is false.
func (c *Client) Seen(ctx context.Context, id string, on bool) error {
	return c.mark(ctx, "seen", id, on)
}

func (c *Client) mark(ctx context.Context, name, id string, on bool) error {
	method := http.MethodPut
	if !on {
		method = http.MethodDelete
	}
	_, err := c.do(ctx, strings.ToLower(method)+"-"+name, id, method, "/mail/messages/"+url.PathEscape(id)+"/"+name, nil, nil)
	return err
}

// Audit returns the caller's audit entries, newest first, filtered by q (since, until, agent,
// operation, limit, offset).
func (c *Client) Audit(ctx context.Context, q url.Values) ([]audit.Entry, []byte, error) {
	var out struct{ Items []audit.Entry }
	path := "/audit"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	raw, err := c.do(ctx, "list-audit", "", http.MethodGet, path, nil, &out)
	return out.Items, raw, err
}

// Agents returns the caller's agent grants.
func (c *Client) Agents(ctx context.Context) ([]audit.Grant, []byte, error) {
	var out struct{ Items []audit.Grant }
	raw, err := c.do(ctx, "list-agents", "", http.MethodGet, "/agents", nil, &out)
	return out.Items, raw, err
}

// Grant lets agent g.Name call g.Allow with tokens issued to OIDC client g.Client.
func (c *Client) Grant(ctx context.Context, g audit.Grant) (audit.Grant, []byte, error) {
	var out audit.Grant
	raw, err := c.do(ctx, "put-agent", "", http.MethodPut, "/agents/"+url.PathEscape(g.Name),
		map[string]any{"allow": g.Allow, "client": g.Client}, &out)
	return out, raw, err
}

// Revoke removes the grant of agent name.
func (c *Client) Revoke(ctx context.Context, name string) error {
	_, err := c.do(ctx, "delete-agent", "", http.MethodDelete, "/agents/"+url.PathEscape(name), nil, nil)
	return err
}

// MCP reports whether AI tools may use the caller's mail through /mcp.
func (c *Client) MCP(ctx context.Context) (bool, error) {
	var out struct{ Enabled bool }
	_, err := c.do(ctx, "get-settings-mcp", "", http.MethodGet, "/settings/mcp", nil, &out)
	return out.Enabled, err
}

// SetMCP switches MCP on or off for the caller.
func (c *Client) SetMCP(ctx context.Context, on bool) error {
	_, err := c.do(ctx, "put-settings-mcp", "", http.MethodPut, "/settings/mcp", map[string]bool{"enabled": on}, nil)
	return err
}

// Files returns a page of the files people sent; cursor is empty or the Next of the page before.
func (c *Client) Files(ctx context.Context, q mail.FileQuery, cursor string, limit int) (mail.Files, []byte, error) {
	v := url.Values{}
	for k, s := range map[string]string{"q": q.Text, "kind": string(q.Kind), "cursor": cursor} {
		if s != "" {
			v.Set(k, s)
		}
	}
	if limit > 0 {
		v.Set("limit", strconv.Itoa(limit))
	}
	var out mail.Files
	raw, err := c.do(ctx, "list-files", "", http.MethodGet, "/mail/files?"+v.Encode(), nil, &out)
	return out, raw, err
}

// Download writes the file blobID to w; name and typ are the file's, as Files lists them.
func (c *Client) Download(ctx context.Context, blobID, name, typ string, w io.Writer) error {
	v := url.Values{}
	if name != "" {
		v.Set("name", name)
	}
	if typ != "" {
		v.Set("type", typ)
	}
	_, err := c.do(ctx, "download-file", "", http.MethodGet, "/mail/files/"+url.PathEscape(blobID)+"?"+v.Encode(), nil, w)
	return err
}

// Signature is the caller's signature: the template for everyone, their own fields and the result.
type Signature struct {
	Template string `json:"template"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Phone    string `json:"phone"`
	// AccountName is the identity's name, which the signature uses while Name is empty.
	AccountName string `json:"accountName"`
	Email       string `json:"email"`
	Signature   string `json:"signature"`
	Admin       bool   `json:"admin"`
	// HTML is the HTML signature for everyone; SignatureHTML the caller's, its logo by URL (#80).
	HTML          mail.HTMLSignature `json:"html"`
	SignatureHTML string             `json:"signatureHtml"`
	Removed       []string           `json:"removed"`
}

// Signature returns the caller's signature.
func (c *Client) Signature(ctx context.Context) (Signature, []byte, error) {
	var out Signature
	raw, err := c.do(ctx, "get-signature", "", http.MethodGet, "/settings/signature", nil, &out)
	return out, raw, err
}

// SetSignatureFields stores the caller's own fields of the signature.
func (c *Client) SetSignatureFields(ctx context.Context, name, role, phone string) (Signature, []byte, error) {
	var out Signature
	raw, err := c.do(ctx, "put-signature-fields", "", http.MethodPut, "/settings/signature",
		map[string]string{"name": name, "role": role, "phone": phone}, &out)
	return out, raw, err
}

// SetSignatureTemplate sets the signature for everyone; only an admin may.
func (c *Client) SetSignatureTemplate(ctx context.Context, template string) (Signature, []byte, error) {
	var out Signature
	raw, err := c.do(ctx, "set-signature-template", "", http.MethodPut, "/settings/signature/template",
		map[string]string{"template": template}, &out)
	return out, raw, err
}

// SetSignatureHTML sets the HTML signature for everyone; only an admin may. Removed says what
// Fluyo took out of HTML code.
func (c *Client) SetSignatureHTML(ctx context.Context, h mail.HTMLSignature) (Signature, []byte, error) {
	var out Signature
	raw, err := c.do(ctx, "set-signature-html", "", http.MethodPut, "/settings/signature/html", h, &out)
	return out, raw, err
}

func page(p mail.Page, q url.Values) string {
	if q == nil {
		q = url.Values{}
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Offset > 0 {
		q.Set("offset", strconv.Itoa(p.Offset))
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

// do sends one request to path under /api/v1; op names the operation and id the message in error messages.
func (c *Client) do(ctx context.Context, op, id, method, path string, in, out any) ([]byte, error) {
	var body io.Reader
	typ := "application/json"
	switch f := in.(type) {
	case nil:
	case file:
		body, typ = f.r, f.typ
	default:
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.API+"/api/v1"+path, body)
	if err != nil {
		return nil, err
	}
	if in != nil {
		req.Header.Set("Content-Type", typ)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Fluyo-Client", c.Name)
	if c.Agent != "" {
		req.Header.Set("Fluyo-Agent", oneLine(c.Agent))
	}
	if c.Instruction != "" {
		req.Header.Set("Fluyo-Instruction", oneLine(c.Instruction))
	}
	hc := *c.HTTP
	if _, ok := out.(io.Writer); ok {
		hc.Timeout = 0 // a file on a slow link outlasts the client's timeout; ctx ends the download
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach the Fluyo API at %s (is `fluyo serve` running?): %w", c.API, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if w, ok := out.(io.Writer); ok && resp.StatusCode < 300 { // a file: streamed, never held
		_, err := io.Copy(w, resp.Body)
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, c.apiError(resp.StatusCode, resp.Header.Get("Fluyo-Request-Id"), raw, op, id)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, fmt.Errorf("unexpected answer from the Fluyo API at %s: %w", c.API, err)
		}
	}
	return raw, nil
}

func (c *Client) apiError(status int, rid string, raw []byte, op, id string) error {
	var p struct {
		Detail string
		Errors []struct{ Message, Location string }
	}
	_ = json.Unmarshal(raw, &p)
	switch {
	case status == http.StatusUnauthorized:
		return ErrUnauthorized
	case status == http.StatusForbidden && c.Agent == "" && p.Detail != "":
		return &Error{status, rid, p.Detail} // a person refused, not an agent: say why
	case status == http.StatusForbidden:
		agent := c.Agent
		if agent == "" {
			agent = c.Name
		}
		return &Error{status, rid, fmt.Sprintf("agent %s may not %s", agent, op)}
	case status == http.StatusNotFound && id != "" && strings.HasSuffix(op, "-event"):
		return &Error{status, rid, "no event " + id}
	case status == http.StatusNotFound && id != "" && strings.HasSuffix(op, "-contact"):
		return &Error{status, rid, "no contact " + id}
	case status == http.StatusNotFound && id != "":
		return &Error{status, rid, "no message " + id}
	}
	msg := p.Detail
	if msg == "" {
		msg = http.StatusText(status)
	}
	for _, e := range p.Errors {
		msg += "; " + strings.TrimPrefix(e.Location+": ", ": ") + e.Message
	}
	return &Error{status, rid, fmt.Sprintf("%s (HTTP %d)", msg, status)}
}

// oneLine folds whitespace, so a multi-line instruction stays a valid header value.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
