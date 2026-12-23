package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
	"github.com/felixfaassen/fluyo/internal/server"
)

// fake answers every call with err, or with a little data.
type fake struct{ err error }

func (f *fake) List(context.Context, mail.Stream, mail.Page) ([]mail.Summary, error) {
	return []mail.Summary{{ID: "m1", Subject: "hi"}}, f.err
}
func (f *fake) Read(_ context.Context, id string) (mail.Message, error) {
	if id == "gone" {
		return mail.Message{}, mail.ErrNotFound
	}
	return mail.Message{Summary: mail.Summary{ID: id}}, f.err
}
func (f *fake) Manage(_ context.Context, _ mail.Action, ids []string, _ string) ([]mail.Outcome, []mail.Before, error) {
	return []mail.Outcome{{ID: ids[0]}}, []mail.Before{{ID: ids[0], MailboxIDs: []string{"in"}}}, f.err
}
func (f *fake) Undo(context.Context, []mail.Before) error                    { return f.err }
func (f *fake) DeleteMessage(context.Context, string) ([]mail.Before, error) { return nil, f.err }
func (f *fake) UnreadFrom(context.Context, string) ([]mail.Before, error)    { return nil, f.err }
func (f *fake) Forward(context.Context, string, mail.Draft) (string, error)  { return "new", f.err }
func (f *fake) Folders(context.Context) ([]mail.Folder, error)               { return nil, f.err }
func (f *fake) ListFolder(context.Context, string, mail.Page) ([]mail.Summary, error) {
	return nil, f.err
}
func (f *fake) EmptyTrash(context.Context) (int, error) { return 0, f.err }
func (f *fake) Thread(_ context.Context, id string, _ bool) ([]mail.Message, error) {
	return []mail.Message{{Summary: mail.Summary{ID: "m1", ThreadID: id}}}, f.err
}
func (f *fake) Seen(context.Context, string, bool) error { return f.err }
func (f *fake) Search(context.Context, mail.Query, mail.Page) ([]mail.Summary, error) {
	return nil, f.err
}
func (f *fake) SearchMessages(context.Context, mail.Query, mail.Page) ([]mail.Summary, error) {
	return nil, f.err
}
func (f *fake) Send(context.Context, mail.Draft) (string, error)                 { return "new", f.err }
func (f *fake) Reply(context.Context, string, mail.Draft) (string, error)        { return "new", f.err }
func (f *fake) Decide(context.Context, string, mail.Decision) error              { return f.err }
func (f *fake) MoveToStream(context.Context, string, mail.Stream) error          { return f.err }
func (f *fake) Undecide(context.Context, string) error                           { return f.err }
func (f *fake) Clear(context.Context, mail.Stream) ([]string, error)             { return []string{"m1"}, f.err }
func (f *fake) Restore(context.Context, mail.Stream, []string) ([]string, error) { return nil, f.err }
func (f *fake) Pile(context.Context, mail.Stream, bool, time.Time, []string) ([]mail.Outcome, []mail.Before, error) {
	return nil, nil, f.err
}
func (f *fake) SchedulerKey(context.Context) (string, error)             { return "k", f.err }
func (f *fake) AppPasswords(context.Context) ([]mail.AppPassword, error) { return nil, f.err }
func (f *fake) CreateAppPassword(context.Context, string) (mail.AppPassword, string, error) {
	return mail.AppPassword{}, "", f.err
}
func (f *fake) DeleteAppPassword(context.Context, string) error       { return f.err }
func (f *fake) SaveDraft(context.Context, mail.Draft) (string, error) { return "d", f.err }
func (f *fake) ReadDraft(context.Context, string) (mail.SavedDraft, error) {
	return mail.SavedDraft{}, f.err
}
func (f *fake) Drafts(context.Context, mail.Page) ([]mail.DraftSummary, error) { return nil, f.err }
func (f *fake) DeleteDraft(context.Context, string) error                      { return f.err }
func (f *fake) People(context.Context) ([]jmap.Address, error)                 { return nil, f.err }
func (f *fake) Upload(context.Context, string, string, io.Reader) (mail.Attachment, error) {
	return mail.Attachment{}, f.err
}
func (f *fake) MaxUpload(context.Context) (int64, error) { return 1, f.err }

func (f *fake) Files(context.Context, mail.FileQuery, string, int) (mail.Files, error) {
	return mail.Files{Files: []mail.File{{BlobID: "b1", Name: "plan.pdf", Kind: mail.PDF}}}, f.err
}

func (f *fake) Download(context.Context, string, string, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("")), f.err
}

func (f *fake) Me(context.Context) (jmap.Address, error) {
	return jmap.Address{Name: "Noor Bakker", Email: "noor@example.nl"}, f.err
}
func (f *fake) ReadUpdates(context.Context, mail.Page) ([]mail.Reading, error) {
	return []mail.Reading{{ID: "u1", Text: "Winter market"}}, f.err
}
func (f *fake) MarkRead(context.Context, []string) ([]mail.Before, error) { return nil, f.err }
func (f *fake) Hide(context.Context, string, bool) error                  { return f.err }
func (f *fake) Hidden(context.Context) ([]string, error)                  { return nil, f.err }
func (f *fake) Article(context.Context, string, string) (mail.Article, error) {
	return mail.Article{}, f.err
}
func (f *fake) Picture(context.Context, string, string) ([]byte, string, error) {
	return nil, "", f.err
}
func (f *fake) ShowImages(context.Context, string, bool) error { return f.err }
func (f *fake) ImageSenders(context.Context) ([]string, error) { return nil, f.err }
func (f *fake) UpdateStories(context.Context, mail.Page, string) ([]mail.Story, error) {
	return []mail.Story{{ID: "u1.0", MessageID: "u1", Title: "The school street stays"}}, f.err
}
func (f *fake) Stories(context.Context, string, string) ([]mail.Story, error) { return nil, f.err }
func (f *fake) ListMessages(context.Context, mail.Stream, mail.Page) ([]mail.Summary, error) {
	return []mail.Summary{{ID: "m1", Subject: "hi"}}, f.err
}
func (f *fake) Follow(context.Context, time.Time) ([]mail.Followed, error) { return nil, nil }
func (f *fake) Everyone(context.Context, string) ([]jmap.Address, []jmap.Address, error) {
	return nil, nil, f.err
}

type env struct {
	url    string
	log    *audit.Log
	grants *audit.Grants
	set    *audit.Settings
}

// setup serves /mcp over f. Token "agent" belongs to bob@x.test through client agent-client,
// token "alice" to alice@x.test, who has MCP off; every other token to bob@x.test, who has it on.
func setup(t *testing.T, f *fake) env {
	t.Helper()
	dir := t.TempDir()
	log, err := audit.Open(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	grants, _ := audit.OpenGrants(filepath.Join(dir, "grants.json"))
	set, _ := audit.OpenSettings(filepath.Join(dir, "settings.json"))
	if err := set.Put("bob@x.test", audit.Setting{MCP: true}); err != nil {
		t.Fatal(err)
	}
	c := server.Config{
		Open: func(string) server.Mailer { return f },
		Who: func(_ context.Context, tok string) (server.Identity, error) {
			switch tok {
			case "agent":
				return server.Identity{User: "bob@x.test", ClientID: "agent-client"}, nil
			case "alice":
				return server.Identity{User: "alice@x.test", ClientID: "cli-client"}, nil
			case "bad":
				return server.Identity{}, jmap.ErrUnauthorized
			}
			return server.Identity{User: "bob@x.test", ClientID: "cli-client"}, nil
		},
		Log: log, Grants: grants, Settings: set,
	}
	mux, api := server.New(c)
	h, err := Handler(Config{API: api, Handler: mux, Who: c.Who, Enabled: c.MCPEnabled, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle("/mcp", h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return env{url: srv.URL + "/mcp", log: log, grants: grants, set: set}
}

type bearer struct{ tok string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.tok)
	return http.DefaultTransport.RoundTrip(r)
}

func connect(t *testing.T, e env, tok string) (*sdk.ClientSession, error) {
	t.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "test"}, nil)
	return c.Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: e.url,
		HTTPClient: &http.Client{Transport: bearer{tok}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
}

func session(t *testing.T, e env, tok string) *sdk.ClientSession {
	t.Helper()
	s, err := connect(t, e, tok)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func text(r *sdk.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if t, ok := c.(*sdk.TextContent); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String()
}

// TestToolsCoverAPI fails when an operation tagged Mail or Triage has no tool.
func TestToolsCoverAPI(t *testing.T) {
	_, api := server.New(server.Config{})
	b, _ := json.Marshal(api.OpenAPI())
	var doc struct {
		Paths map[string]map[string]operation
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	var covered []string
	for _, x := range tools {
		covered = append(covered, x.ops...)
	}
	n := 0
	for _, methods := range doc.Paths {
		for _, o := range methods {
			// Which senders' pictures load is a choice for the web app; agents read text.
			if slices.Contains([]string{"show-images", "block-images", "list-image-senders"}, o.OperationID) {
				continue
			}
			// The public booking page and offers are for visitors and outside agents, who use the API without a Fluyo sign-in;
			// their style sheets are for the visitor's browser.
			if slices.Contains([]string{"get-booking-page", "book-slot", "get-offer", "book-offer", "get-style-org", "get-booking-style", "get-offer-style"}, o.OperationID) {
				continue
			}
			// A new booking link breaks the link in every mail already sent: the person's own choice, in the web app or the CLI.
			if o.OperationID == "new-booking-link" {
				continue
			}
			// App passwords need Stalwart's security scope, which an agent's token never holds, and a password made
			// through a tool would pass through the model: the web app and fluyo app-password only.
			if strings.HasSuffix(o.OperationID, "app-password") || o.OperationID == "list-app-passwords" {
				continue
			}
			// A version's content is a file, for the CLI and the web app; agents read the listing.
			if o.OperationID == "read-drive-version" {
				continue
			}
			// An upload in parts carries a file's bytes, for the web app and the CLI.
			if o.OperationID == "get-drive-upload" || o.OperationID == "put-drive-upload" {
				continue
			}
			// The editor in the browser is for people: an agent gets no WOPI token.
			if o.OperationID == "open-drive-document" {
				continue
			}
			if slices.Contains(o.Tags, "Mail") || slices.Contains(o.Tags, "Triage") || slices.Contains(o.Tags, "Manage") ||
				slices.Contains(o.Tags, "Calendar") || slices.Contains(o.Tags, "Contacts") || slices.Contains(o.Tags, "Booking") || slices.Contains(o.Tags, "Admin") ||
				slices.Contains(o.Tags, "Drive") {
				n++
				if !slices.Contains(covered, o.OperationID) {
					t.Errorf("operation %s has no MCP tool", o.OperationID)
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("no Mail or Triage operations found")
	}
}

var calls = []struct {
	tool string
	args map[string]any
	op   string
}{
	{"list_stream", map[string]any{"stream": "newsenders", "limit": 5}, "list-stream"},
	{"search", map[string]any{"q": "invoice"}, "search"},
	{"read_message", map[string]any{"id": "m1"}, "read-message"},
	{"list_files", map[string]any{"q": "plan", "kind": "pdf"}, "list-files"},
	{"send_message", map[string]any{"to": []any{map[string]any{"email": "a@x.test"}}, "subject": "hi", "text": "x"}, "send-message"},
	{"reply", map[string]any{"id": "m1", "text": "ok"}, "reply"},
	{"decide_sender", map[string]any{"sender": "a@x.test", "decision": "updates"}, "decide-sender"},
	{"move_sender", map[string]any{"sender": "a@x.test", "stream": "receipts"}, "move-sender"},
	{"undecide_sender", map[string]any{"sender": "a@x.test"}, "undecide-sender"},
	{"clear_stream", map[string]any{"stream": "updates"}, "clear-stream"},
	{"restore_stream", map[string]any{"stream": "updates", "ids": []string{"m1"}}, "restore-stream"},
	{"to_reply", map[string]any{"ids": []string{"m1", "m2"}}, "put-to-reply"},
	{"to_reply", map[string]any{"ids": []string{"m1"}, "on": false}, "delete-to-reply"},
	{"keep", map[string]any{"ids": []string{"m1"}, "on": true}, "put-keep"},
	{"keep", map[string]any{"ids": []string{"m1"}, "on": false}, "delete-keep"},
}

func TestEveryToolWritesOneEntry(t *testing.T) {
	e := setup(t, &fake{})
	s := session(t, e, "tok")
	list, err := s.ListTools(context.Background(), nil)
	if err != nil || len(list.Tools) != len(tools) {
		t.Fatalf("tools: %v %d", err, len(list.Tools))
	}
	for i, c := range calls {
		r, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: c.tool, Arguments: c.args})
		if err != nil || r.IsError {
			t.Fatalf("%s: %v %s", c.tool, err, text(r))
		}
		all, _ := e.log.Entries(func(audit.Entry) bool { return true })
		if len(all) != i+1 {
			t.Fatalf("%s: %d entries after %d calls", c.tool, len(all), i+1)
		}
		got := all[0] // newest first
		if got.Operation != c.op || got.Client != "mcp" || got.Actor != "bob@x.test" || got.Status >= 300 {
			t.Fatalf("%s: entry %+v", c.tool, got)
		}
	}
}

func TestGrantRefusalIsAnInstruction(t *testing.T) {
	e := setup(t, &fake{})
	if err := e.grants.Put("bob@x.test", audit.Grant{Name: "alma", Allow: []string{"list-stream"}, Client: "agent-client"}); err != nil {
		t.Fatal(err)
	}
	s := session(t, e, "agent")
	if r, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: "list_stream", Arguments: map[string]any{"stream": "inbox"}}); err != nil || r.IsError {
		t.Fatalf("granted call: %v %s", err, text(r))
	}
	r, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: "send_message",
		Arguments: map[string]any{"to": []any{map[string]any{"email": "a@x.test"}}, "text": "x"}})
	if err != nil || !r.IsError || !strings.Contains(text(r), "not allowed to call send_message") || strings.Contains(text(r), "alma") {
		t.Fatalf("refusal: %v %s", err, text(r))
	}
	all, _ := e.log.Entries(func(audit.Entry) bool { return true })
	if len(all) != 2 || all[0].Status != 403 || all[0].Agent != "alma" || all[0].Client != "mcp" {
		t.Fatalf("entries: %+v", all)
	}
}

// TestFailureIsAnInstruction injects a failing mailer: the model gets an instruction with a
// request id and none of the detail, and the log has the detail under that id.
func TestFailureIsAnInstruction(t *testing.T) {
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	e := setup(t, &fake{err: fmt.Errorf("%w: serverFail secret-detail", jmap.ErrServer)})
	s := session(t, e, "tok")
	r, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: "list_stream", Arguments: map[string]any{"stream": "inbox"}})
	if err != nil || !r.IsError {
		t.Fatalf("want an error result: %v %+v", err, r)
	}
	msg := text(r)
	for _, leak := range []string{"secret-detail", "serverFail", "502", "mail server error", "HTTP"} {
		if strings.Contains(msg, leak) {
			t.Errorf("instruction leaks %q: %s", leak, msg)
		}
	}
	_, rid, ok := strings.Cut(msg, "request id ")
	rid, _, _ = strings.Cut(rid, ")")
	if !ok || len(rid) != 12 || !strings.Contains(msg, "Tell the user") {
		t.Fatalf("instruction: %s", msg)
	}
	var detail bool
	for _, l := range strings.Split(logged.String(), "\n") {
		detail = detail || (strings.Contains(l, "secret-detail") && strings.Contains(l, "request_id="+rid))
	}
	if !detail {
		t.Fatalf("log has no detail under request id %s:\n%s", rid, logged.String())
	}
}

func TestInputMistakesAreInstructions(t *testing.T) {
	e := setup(t, &fake{})
	s := session(t, e, "tok")
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"read_message", map[string]any{"id": "gone"}, "No message with id gone. Call list_stream or search first"},
		{"read_message", map[string]any{}, "needs an id"},
		{"list_stream", map[string]any{"stream": "junk"}, "list_stream did not accept the arguments (stream:"},
		{"search", map[string]any{"q": "x", "folder": "y"}, `search takes no argument "folder"`},
	} {
		r, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: c.tool, Arguments: c.args})
		if err != nil || !r.IsError || !strings.Contains(text(r), c.want) {
			t.Errorf("%s %v: %v %s", c.tool, c.args, err, text(r))
		}
	}
}

func TestOffAndUnauthenticated(t *testing.T) {
	e := setup(t, &fake{})
	for tok, status := range map[string]int{"alice": 403, "bad": 401, "": 401} {
		if _, err := connect(t, e, tok); err == nil {
			t.Errorf("token %q: connected, want refused", tok)
		}
		req, _ := http.NewRequest(http.MethodPost, e.url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != status {
			t.Errorf("token %q: HTTP %d, want %d", tok, resp.StatusCode, status)
		}
	}
	// Switching it off takes effect on the next request.
	if err := e.set.Put("bob@x.test", audit.Setting{}); err != nil {
		t.Fatal(err)
	}
	if _, err := connect(t, e, "tok"); err == nil {
		t.Fatal("connected after MCP was switched off")
	}
	all, _ := e.log.Entries(func(audit.Entry) bool { return true })
	if len(all) != 0 {
		t.Fatalf("refused requests wrote entries: %+v", all)
	}
}
