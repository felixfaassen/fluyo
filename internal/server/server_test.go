package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

var update = flag.Bool("update", false, "rewrite docs/api/openapi.json")

const specFile = "../../docs/api/openapi.json"

// fake records the calls and answers with err, or with one summary per page slot.
type fake struct {
	signed   []string // the signature of each message sent, replied or forwarded
	html     []string // the HTML signature of each, and whether its logo came along
	logos    []bool
	blocks   [][]mail.Block // the offered times each message sent carries as HTML
	token    string
	err      error
	keyErr   error // what SchedulerKey alone reports
	calls    []string
	followed []mail.Followed // what Follow reports
	name     string          // the identity's name Me reports; empty: Noor Bakker
}

func (f *fake) ListMessages(_ context.Context, s mail.Stream, p mail.Page) ([]mail.Summary, error) {
	f.calls = append(f.calls, fmt.Sprintf("ListMessages %s %d %d", s, p.Offset, p.Limit))
	return f.page(p)
}

func (f *fake) Follow(context.Context, time.Time) ([]mail.Followed, error) {
	f.calls = append(f.calls, "Follow")
	return f.followed, nil
}

func (f *fake) Everyone(_ context.Context, id string) (to, cc []jmap.Address, err error) {
	f.calls = append(f.calls, "Everyone "+id)
	return []jmap.Address{{Email: "ruben@example.nl"}}, nil, f.err
}

func (f *fake) List(_ context.Context, s mail.Stream, p mail.Page) ([]mail.Summary, error) {
	f.calls = append(f.calls, fmt.Sprintf("List %s %d %d", s, p.Offset, p.Limit))
	return f.page(p)
}

func (f *fake) page(p mail.Page) ([]mail.Summary, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []mail.Summary
	for i := range min(p.Limit, 3) {
		out = append(out, mail.Summary{ID: fmt.Sprint(p.Offset + i)})
	}
	return out, nil
}

func (f *fake) Read(_ context.Context, id string) (mail.Message, error) {
	f.calls = append(f.calls, "Read "+id)
	return mail.Message{Summary: mail.Summary{ID: id}}, f.err
}

func (f *fake) Thread(_ context.Context, id string, trashed bool) ([]mail.Message, error) {
	f.calls = append(f.calls, fmt.Sprintf("Thread %s %v", id, trashed))
	return []mail.Message{{Summary: mail.Summary{ID: "a", ThreadID: id}}, {Summary: mail.Summary{ID: "b", ThreadID: id}}}, f.err
}

func (f *fake) Manage(_ context.Context, a mail.Action, ids []string, folder string) ([]mail.Outcome, []mail.Before, error) {
	f.calls = append(f.calls, fmt.Sprintf("Manage %s %s %s", a, strings.Join(ids, ","), folder))
	var out []mail.Outcome
	for _, id := range ids {
		out = append(out, mail.Outcome{ID: id})
	}
	return out, []mail.Before{{ID: ids[0], MailboxIDs: []string{"in"}, Seen: true}}, f.err
}

func (f *fake) Undo(_ context.Context, b []mail.Before) error {
	f.calls = append(f.calls, fmt.Sprintf("Undo %d", len(b)))
	return f.err
}

func (f *fake) DeleteMessage(_ context.Context, id string) ([]mail.Before, error) {
	f.calls = append(f.calls, "DeleteMessage "+id)
	return []mail.Before{{ID: id, MailboxIDs: []string{"in"}}}, f.err
}

func (f *fake) UnreadFrom(_ context.Context, id string) ([]mail.Before, error) {
	f.calls = append(f.calls, "UnreadFrom "+id)
	return nil, f.err
}

func (f *fake) Forward(_ context.Context, id string, d mail.Draft) (string, error) {
	if len(d.To) == 0 {
		return "", mail.ErrInvalid // as Mail.Forward answers
	}
	f.calls = append(f.calls, "Forward "+id+" "+d.To[0].Email)
	f.signed, f.html, f.logos = append(f.signed, d.Signature), append(f.html, d.SignatureHTML), append(f.logos, len(d.Pictures) > 0)
	return "new", f.err
}

func (f *fake) Folders(context.Context) ([]mail.Folder, error) {
	f.calls = append(f.calls, "Folders")
	return []mail.Folder{{ID: "fo", Name: "Havenkwartier"}}, f.err
}

func (f *fake) ListFolder(_ context.Context, id string, p mail.Page) ([]mail.Summary, error) {
	f.calls = append(f.calls, fmt.Sprintf("ListFolder %s %d %d", id, p.Offset, p.Limit))
	return f.page(p)
}

func (f *fake) EmptyTrash(context.Context) (int, error) {
	f.calls = append(f.calls, "EmptyTrash")
	return 4, f.err
}

func (f *fake) Seen(_ context.Context, id string, on bool) error {
	f.calls = append(f.calls, fmt.Sprintf("Seen %s %v", id, on))
	return f.err
}

func (f *fake) Search(_ context.Context, q mail.Query, p mail.Page) ([]mail.Summary, error) {
	f.calls = append(f.calls, fmt.Sprintf("Search %+v %d %d", q, p.Offset, p.Limit))
	return f.page(p)
}

func (f *fake) SearchMessages(_ context.Context, q mail.Query, p mail.Page) ([]mail.Summary, error) {
	f.calls = append(f.calls, fmt.Sprintf("SearchMessages %+v %d %d", q, p.Offset, p.Limit))
	return f.page(p)
}

func (f *fake) Send(_ context.Context, d mail.Draft) (string, error) {
	if len(d.To) == 0 {
		return "", mail.ErrInvalid // as Mail.Send answers
	}
	f.calls = append(f.calls, "Send "+d.To[0].Email)
	f.signed, f.html, f.logos = append(f.signed, d.Signature), append(f.html, d.SignatureHTML), append(f.logos, len(d.Pictures) > 0)
	f.blocks = append(f.blocks, d.Blocks)
	return "new", f.err
}

func (f *fake) Reply(_ context.Context, id string, d mail.Draft) (string, error) {
	f.calls = append(f.calls, "Reply "+id+" "+d.Text)
	f.signed, f.html, f.logos = append(f.signed, d.Signature), append(f.html, d.SignatureHTML), append(f.logos, len(d.Pictures) > 0)
	return "new", f.err
}

func (f *fake) Decide(_ context.Context, s string, d mail.Decision) error {
	f.calls = append(f.calls, fmt.Sprintf("Decide %s %s", s, d))
	return f.err
}

func (f *fake) MoveToStream(_ context.Context, s string, st mail.Stream) error {
	f.calls = append(f.calls, fmt.Sprintf("MoveToStream %s %s", s, st))
	return f.err
}

func (f *fake) Undecide(_ context.Context, s string) error {
	f.calls = append(f.calls, "Undecide "+s)
	return f.err
}

func (f *fake) Clear(_ context.Context, st mail.Stream) ([]string, error) {
	f.calls = append(f.calls, fmt.Sprintf("Clear %s", st))
	return []string{"m1", "m2"}, f.err
}

func (f *fake) Restore(_ context.Context, st mail.Stream, ids []string) ([]string, error) {
	f.calls = append(f.calls, fmt.Sprintf("Restore %s %s", st, strings.Join(ids, ",")))
	return nil, f.err
}

func (f *fake) Pile(_ context.Context, p mail.Stream, on bool, at time.Time, ids []string) ([]mail.Outcome, []mail.Before, error) {
	call := map[mail.Stream]string{mail.ToReply: "ToReply", mail.Keep: "Keep", mail.Remind: "Remind"}[p] + " " + strings.Join(ids, ",")
	switch {
	case p == mail.Remind && on:
		call += " " + at.UTC().Format(time.RFC3339)
	case p == mail.Remind:
		call = "Unremind " + strings.Join(ids, ",")
	default:
		call += fmt.Sprintf(" %v", on)
	}
	f.calls = append(f.calls, call)
	out := make([]mail.Outcome, len(ids))
	for i, id := range ids {
		out[i] = mail.Outcome{ID: id}
	}
	return out, []mail.Before{{ID: ids[0], MailboxIDs: []string{"in"}}}, f.err
}

func (f *fake) SchedulerKey(context.Context) (string, error) {
	f.calls = append(f.calls, "SchedulerKey")
	if f.keyErr != nil {
		return "", f.keyErr
	}
	return "key-secret", f.err
}

func (f *fake) SaveDraft(_ context.Context, d mail.Draft) (string, error) {
	f.calls = append(f.calls, "SaveDraft "+d.DraftID)
	return "d2", f.err
}

func (f *fake) ReadDraft(_ context.Context, id string) (mail.SavedDraft, error) {
	f.calls = append(f.calls, "ReadDraft "+id)
	return mail.SavedDraft{ID: id}, f.err
}

func (f *fake) Drafts(context.Context, mail.Page) ([]mail.DraftSummary, error) {
	f.calls = append(f.calls, "Drafts")
	return []mail.DraftSummary{{ID: "d1"}}, f.err
}

func (f *fake) DeleteDraft(_ context.Context, id string) error {
	f.calls = append(f.calls, "DeleteDraft "+id)
	return f.err
}

func (f *fake) People(context.Context) ([]jmap.Address, error) {
	return []jmap.Address{{Name: "Femke Hoogland", Email: "femke@example.nl"}}, f.err
}

func (f *fake) Upload(_ context.Context, name, typ string, body io.Reader) (mail.Attachment, error) {
	b, _ := io.ReadAll(body)
	f.calls = append(f.calls, "Upload "+name+" "+typ)
	return mail.Attachment{BlobID: "blob", Name: name, Type: typ, Size: int64(len(b))}, f.err
}

func (f *fake) MaxUpload(context.Context) (int64, error) { return 10, nil }
func (f *fake) Me(context.Context) (jmap.Address, error) {
	if f.name != "" {
		return jmap.Address{Name: f.name, Email: "noor@example.nl"}, nil
	}
	return jmap.Address{Name: "Noor Bakker", Email: "noor@example.nl"}, nil
}

func (f *fake) Files(_ context.Context, q mail.FileQuery, cursor string, limit int) (mail.Files, error) {
	f.calls = append(f.calls, fmt.Sprintf("Files %q %s %q %d", q.Text, q.Kind, cursor, limit))
	return mail.Files{Files: []mail.File{{BlobID: "b1", Name: "plan.pdf", Kind: mail.PDF, MessageID: "m1", ThreadID: "t1"}}, Next: "50"}, f.err
}

func (f *fake) Download(_ context.Context, blobID, name, typ string) (io.ReadCloser, error) {
	f.calls = append(f.calls, "Download "+blobID+" "+name+" "+typ)
	return io.NopCloser(strings.NewReader("%PDF-1.4")), f.err
}

func (f *fake) ReadUpdates(_ context.Context, p mail.Page) ([]mail.Reading, error) {
	f.calls = append(f.calls, fmt.Sprintf("ReadUpdates %d %d", p.Offset, p.Limit))
	return []mail.Reading{{ID: "u1", Text: "Winter market"}}, f.err
}

func (f *fake) MarkRead(_ context.Context, ids []string) ([]mail.Before, error) {
	f.calls = append(f.calls, "MarkRead "+strings.Join(ids, ","))
	return []mail.Before{{ID: ids[0], MailboxIDs: []string{"up"}}}, f.err
}

func (f *fake) Hide(_ context.Context, sender string, hidden bool) error {
	f.calls = append(f.calls, fmt.Sprintf("Hide %s %t", sender, hidden))
	return f.err
}

func (f *fake) Hidden(context.Context) ([]string, error) {
	f.calls = append(f.calls, "Hidden")
	return []string{"news@pakhuis.example"}, f.err
}

func (f *fake) Article(_ context.Context, id, cidBase string) (mail.Article, error) {
	f.calls = append(f.calls, "Article "+id+" "+cidBase)
	return mail.Article{ID: id, HTML: "<p>x</p>", Images: mail.ImagesBlocked}, f.err
}

func (f *fake) UpdateStories(_ context.Context, p mail.Page, pictures string) ([]mail.Story, error) {
	f.calls = append(f.calls, fmt.Sprintf("UpdateStories %d %d %s", p.Offset, p.Limit, pictures))
	return []mail.Story{{ID: "u1.0", MessageID: "u1", Title: "The school street stays"}}, f.err
}

func (f *fake) Stories(_ context.Context, id, pictures string) ([]mail.Story, error) {
	f.calls = append(f.calls, "Stories "+id+" "+pictures)
	return []mail.Story{{ID: id + ".0", MessageID: id, Title: "The school street stays", Text: "<p>x</p>"}}, f.err
}

func (f *fake) Picture(_ context.Context, id, cid string) ([]byte, string, error) {
	f.calls = append(f.calls, "Picture "+id+" "+cid)
	return []byte("png"), "image/png", f.err
}

func (f *fake) ShowImages(_ context.Context, sender string, show bool) error {
	f.calls = append(f.calls, fmt.Sprintf("ShowImages %s %v", sender, show))
	return f.err
}

func (f *fake) ImageSenders(context.Context) ([]string, error) {
	f.calls = append(f.calls, "ImageSenders")
	return []string{"lab@stadslab.example"}, f.err
}

// config is an API over f with a fresh audit log; token "agent" is issued to client agent-client,
// token "alice" belongs to alice@x.test, every other token to bob@x.test.
func config(t *testing.T, f *fake) Config {
	t.Helper()
	dir := t.TempDir()
	log, err := audit.Open(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	grants, err := audit.OpenGrants(filepath.Join(dir, "grants.json"))
	if err != nil {
		t.Fatal(err)
	}
	return Config{
		Open: func(tok string) Mailer { f.token = tok; return f },
		Who: func(_ context.Context, tok string) (Identity, error) {
			switch tok {
			case "agent":
				return Identity{User: "bob@x.test", ClientID: "agent-client"}, nil
			case "alice":
				return Identity{User: "alice@x.test", ClientID: "cli-client"}, nil
			}
			return Identity{User: "bob@x.test", ClientID: "cli-client"}, nil
		},
		Log: log, Grants: grants,
	}
}

func serve(t *testing.T, f *fake, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	return call(config(t, f), method, path, token, body, nil)
}

// call sends one request with the headers in hdr.
func call(c Config, method, path, token, body string, hdr map[string]string) *httptest.ResponseRecorder {
	mux, _ := New(c)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestRoutes(t *testing.T) {
	for _, c := range []struct {
		method, path, body string
		status             int
		call               string
	}{
		{"GET", "/api/v1/mail/streams/updates", "", 200, "Follow; List updates 0 20"},
		{"GET", "/api/v1/mail/streams/inbox?offset=40&limit=2", "", 200, "Follow; List inbox 40 2"},
		{"GET", "/api/v1/mail/streams/keep?by=message", "", 200, "ListMessages keep 0 20"},
		{"GET", "/api/v1/mail/search?q=invoice&limit=5", "", 200, "Search {Text:invoice From: HasAttachment:false In:} 0 5"},
		{"GET", "/api/v1/mail/search?q=from:ruben+in:archive+pakhuis&from=sanne&hasAttachment=true", "", 200, "Search {Text:pakhuis From:sanne HasAttachment:true In:archive} 0 20"},
		{"GET", "/api/v1/mail/search?in=trash&by=message", "", 200, "SearchMessages {Text: From: HasAttachment:false In:trash} 0 20"},
		{"GET", "/api/v1/mail/messages/m1", "", 200, "Read m1"},
		{"GET", "/api/v1/mail/threads/t1", "", 200, "Thread t1 false; Everyone b"},
		{"GET", "/api/v1/mail/threads/t1?trash=true", "", 200, "Thread t1 true; Everyone b"},
		{"GET", "/api/v1/mail/streams/trash", "", 200, "Follow; List trash 0 20"},
		{"POST", "/api/v1/mail/conversations/archive", `{"ids":["m1","m2"]}`, 200, "Manage archive m1,m2 "},
		{"POST", "/api/v1/mail/conversations/delete", `{"ids":["m1"]}`, 200, "Manage delete m1 "},
		{"POST", "/api/v1/mail/conversations/spam", `{"ids":["m1"]}`, 200, "Manage spam m1 "},
		{"POST", "/api/v1/mail/conversations/unread", `{"ids":["m1"]}`, 200, "Manage unread m1 "},
		{"POST", "/api/v1/mail/conversations/restore", `{"ids":["m1"]}`, 200, "Manage restore m1 "},
		{"POST", "/api/v1/mail/conversations/move", `{"ids":["m1"],"folder":"fo"}`, 200, "Manage move m1 fo"},
		{"POST", "/api/v1/mail/undo", `{"undo":[{"id":"m1","mailboxIds":["in"],"seen":true}]}`, 204, "Undo 1"},
		{"DELETE", "/api/v1/mail/messages/m1", "", 200, "DeleteMessage m1"},
		{"POST", "/api/v1/mail/messages/m1/unread-from", "", 200, "UnreadFrom m1"},
		{"POST", "/api/v1/mail/messages/m1/forward", `{"to":[{"email":"a@x.test"}],"text":"fyi"}`, 201, "Forward m1 a@x.test"},
		{"GET", "/api/v1/mail/folders", "", 200, "Folders"},
		{"GET", "/api/v1/mail/folders/fo?limit=5", "", 200, "ListFolder fo 0 5"},
		{"POST", "/api/v1/mail/trash/empty", "", 200, "EmptyTrash"},
		{"PUT", "/api/v1/mail/messages/m1/seen", "", 204, "Seen m1 true"},
		{"DELETE", "/api/v1/mail/messages/m1/seen", "", 204, "Seen m1 false"},
		{"POST", "/api/v1/mail/messages", `{"to":[{"email":"a@x.test"}],"subject":"hi","text":"x"}`, 201, "Send a@x.test"},
		{"POST", "/api/v1/mail/messages/m1/reply", `{"text":"ok"}`, 201, "Reply m1 ok"},
		{"PUT", "/api/v1/mail/conversations/to-reply", `{"ids":["m1","m2"]}`, 200, "ToReply m1,m2 true"},
		{"DELETE", "/api/v1/mail/conversations/to-reply", `{"ids":["m1"]}`, 200, "ToReply m1 false"},
		{"PUT", "/api/v1/mail/conversations/keep", `{"ids":["m1"]}`, 200, "Keep m1 true"},
		{"DELETE", "/api/v1/mail/conversations/keep", `{"ids":["m1"]}`, 200, "Keep m1 false"},
		{"PUT", "/api/v1/mail/conversations/remind", `{"ids":["m1","m2"],"at":"2099-12-14T08:00:00+01:00"}`, 200, "Remind m1,m2 2099-12-14T07:00:00Z"},
		{"DELETE", "/api/v1/mail/conversations/remind", `{"ids":["m1"]}`, 200, "Unremind m1"},
		{"POST", "/api/v1/mail/senders/decide", `{"sender":"a@x.test","decision":"updates"}`, 204, "Decide a@x.test updates"},
		{"POST", "/api/v1/mail/senders/stream", `{"sender":"a@x.test","stream":"inbox"}`, 204, "MoveToStream a@x.test inbox"},
		{"POST", "/api/v1/mail/senders/undecide", `{"sender":"a@x.test"}`, 204, "Undecide a@x.test"},
		{"POST", "/api/v1/mail/senders/decide", `{"sender":"@x.test","decision":"block"}`, 204, "Decide @x.test block"},
		{"POST", "/api/v1/mail/streams/updates/clear", "", 200, "Clear updates"},
		{"POST", "/api/v1/mail/streams/receipts/restore", `{"ids":["m1","m2"]}`, 200, "Restore receipts m1,m2"},
		{"GET", "/api/v1/mail/drafts", "", 200, "Drafts"},
		{"POST", "/api/v1/mail/drafts", `{"subject":"half","draft":"d1"}`, 201, "SaveDraft d1"},
		{"GET", "/api/v1/mail/drafts/d1", "", 200, "ReadDraft d1"},
		{"DELETE", "/api/v1/mail/drafts/d1", "", 204, "DeleteDraft d1"},
		{"GET", "/api/v1/mail/compose", "", 200, ""},
		{"GET", "/api/v1/mail/updates", "", 200, "ReadUpdates 0 10"},
		{"GET", "/api/v1/mail/updates?offset=10&limit=5", "", 200, "ReadUpdates 10 5"},
		{"POST", "/api/v1/mail/updates/read", `{"ids":["u1","u2"]}`, 200, "MarkRead u1,u2"},
		{"GET", "/api/v1/mail/updates/hidden", "", 200, "Hidden"},
		{"PUT", "/api/v1/mail/updates/hidden", `{"sender":"news@pakhuis.example"}`, 204, "Hide news@pakhuis.example true"},
		{"DELETE", "/api/v1/mail/updates/hidden", `{"sender":"@pakhuis.example"}`, 204, "Hide @pakhuis.example false"},
		{"GET", "/api/v1/mail/messages/u1/article", "", 200, "Article u1 http://example.com/api/v1/mail/messages/u1/pictures/"},
		{"GET", "/api/v1/mail/messages/u1/pictures/logo@x", "", 200, "Picture u1 logo@x"},
		{"GET", "/api/v1/mail/updates/stories", "", 200, "UpdateStories 0 30 http://example.com/api/v1/mail/messages/"},
		{"GET", "/api/v1/mail/updates/stories?offset=30&limit=12", "", 200, "UpdateStories 30 12 http://example.com/api/v1/mail/messages/"},
		{"GET", "/api/v1/mail/messages/u1/stories", "", 200, "Stories u1 http://example.com/api/v1/mail/messages/"},
		{"GET", "/api/v1/mail/senders/images", "", 200, "ImageSenders"},
		{"PUT", "/api/v1/mail/senders/images", `{"sender":"lab@stadslab.example"}`, 204, "ShowImages lab@stadslab.example true"},
		{"DELETE", "/api/v1/mail/senders/images", `{"sender":"lab@stadslab.example"}`, 204, "ShowImages lab@stadslab.example false"},
	} {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			f := &fake{}
			rec := serve(t, f, c.method, c.path, "tok", c.body)
			if rec.Code != c.status || strings.Join(f.calls, "; ") != c.call || f.token != "tok" {
				t.Fatalf("status %d calls %q token %q, want %d %q; body %s", rec.Code, f.calls, f.token, c.status, c.call, rec.Body)
			}
		})
	}
}

func TestPictureIsServedAsAPicture(t *testing.T) {
	rec := serve(t, &fake{}, "GET", "/api/v1/mail/messages/u1/pictures/logo@x", "tok", "")
	if rec.Body.String() != "png" || rec.Header().Get("Content-Type") != "image/png" ||
		rec.Header().Get("Content-Security-Policy") != "default-src 'none'; sandbox" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("picture: %v %q", rec.Header(), rec.Body)
	}
}

func TestPagination(t *testing.T) {
	rec := serve(t, &fake{}, "GET", "/api/v1/mail/streams/inbox?offset=10&limit=2", "tok", "")
	var out struct{ Items []mail.Summary }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Items) != 2 || out.Items[0].ID != "10" {
		t.Fatalf("page: %v %s", err, rec.Body)
	}
	// An empty page is an empty array, never null.
	rec = serve(t, &fake{}, "GET", "/api/v1/mail/search?q=x&limit=1&offset=0", "tok", "")
	if !strings.Contains(rec.Body.String(), `"items":[`) {
		t.Fatalf("items: %s", rec.Body)
	}
	for _, q := range []string{"limit=0", "limit=101", "offset=-1", "limit=x"} {
		f := &fake{}
		if rec := serve(t, f, "GET", "/api/v1/mail/streams/inbox?"+q, "tok", ""); rec.Code != 422 || len(f.calls) != 0 {
			t.Errorf("%s: status %d calls %v, want 422 and no call", q, rec.Code, f.calls)
		}
	}
	for _, p := range []string{"/api/v1/mail/streams/inbox/clear", "/api/v1/mail/streams/keep/clear"} {
		if rec := serve(t, &fake{}, "POST", p, "tok", ""); rec.Code != 422 {
			t.Errorf("%s: status %d, want 422", p, rec.Code)
		}
	}
	if rec := serve(t, &fake{}, "POST", "/api/v1/mail/streams/updates/restore", "tok", `{"ids":[]}`); rec.Code != 422 {
		t.Errorf("restore without ids: status %d, want 422", rec.Code)
	}
	for _, bad := range []string{"x.test", "@x test", "Bob <b@x.test>", "a@b@c"} {
		f := &fake{}
		if rec := serve(t, f, "POST", "/api/v1/mail/senders/decide", "tok", `{"sender":"`+bad+`","decision":"in"}`); rec.Code != 422 || len(f.calls) != 0 {
			t.Errorf("sender %q: status %d calls %v, want 422 and no call", bad, rec.Code, f.calls)
		}
	}
	for _, c := range [][3]string{{"GET", "/api/v1/mail/updates?limit=51", ""}, {"POST", "/api/v1/mail/updates/read", `{"ids":[]}`},
		{"PUT", "/api/v1/mail/updates/hidden", `{"sender":"Bob <b@x.test>"}`}} {
		f := &fake{}
		if rec := serve(t, f, c[0], c[1], "tok", c[2]); rec.Code != 422 || len(f.calls) != 0 {
			t.Errorf("%s %s: status %d calls %v, want 422 and no call", c[0], c[1], rec.Code, f.calls)
		}
	}
	if rec := serve(t, &fake{}, "GET", "/api/v1/mail/streams/junk", "tok", ""); rec.Code != 422 {
		t.Errorf("unknown stream: status %d, want 422", rec.Code)
	}
}

func TestAuth(t *testing.T) {
	f := &fake{}
	rec := serve(t, f, "GET", "/api/v1/mail/streams/inbox", "", "")
	if rec.Code != 401 || len(f.calls) != 0 || rec.Header().Get("WWW-Authenticate") != "Bearer" || !isJSON(rec) {
		t.Fatalf("no token: %d %v %s", rec.Code, f.calls, rec.Body)
	}
	rec = serve(t, &fake{err: jmap.ErrUnauthorized}, "GET", "/api/v1/mail/streams/inbox", "expired", "")
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), "access token rejected") {
		t.Fatalf("rejected token: %d %s", rec.Code, rec.Body)
	}
	// The spec needs no token.
	if rec := serve(t, &fake{}, "GET", "/api/v1/openapi.json", "", ""); rec.Code != 200 {
		t.Fatalf("openapi.json: %d", rec.Code)
	}
}

func TestErrorMapping(t *testing.T) {
	upstream := fmt.Errorf("%w: serverFail secret-detail", jmap.ErrServer)
	for _, c := range []struct {
		err    error
		status int
		detail string
	}{
		{mail.ErrNotFound, 404, "message not found"},
		{fmt.Errorf("%w: sender must be a plain mail address", mail.ErrInvalid), 400, "sender must be a plain mail address"},
		{upstream, 502, "mail server error"},
		{errors.New("dial tcp: connection refused"), 502, "mail server error"},
	} {
		rec := serve(t, &fake{err: c.err}, "GET", "/api/v1/mail/messages/m1", "tok", "")
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.detail) || !isJSON(rec) ||
			strings.Contains(rec.Body.String(), "secret-detail") || strings.Contains(rec.Body.String(), "refused") {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body)
		}
	}
	// The mail server's rate limit goes through as a 429 with its Retry-After, at least a second.
	for _, c := range []struct {
		after time.Duration
		want  string
	}{{7 * time.Second, "7"}, {0, "1"}} {
		rec := serve(t, &fake{err: fmt.Errorf("search: %w", &jmap.RateLimited{After: c.after})}, "GET", "/api/v1/mail/messages/m1", "tok", "")
		if rec.Code != 429 || rec.Header().Get("Retry-After") != c.want || !strings.Contains(rec.Body.String(), "The mail server is busy") {
			t.Errorf("rate limited after %s: %d Retry-After %q %s", c.after, rec.Code, rec.Header().Get("Retry-After"), rec.Body)
		}
	}
}

// TestRequestID: every response names its request id in the header; an error body and the audit
// entry name the same one, and an id set by an in-process caller is kept.
func TestRequestID(t *testing.T) {
	c := config(t, &fake{err: errors.New("dial tcp: connection refused")})
	rec := call(c, "GET", "/api/v1/mail/messages/m1", "tok", "", nil)
	id := rec.Header().Get(HeaderRequestID)
	var body struct {
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(id) != 12 || body.RequestID != id {
		t.Fatalf("502: header %q, body %s", id, rec.Body)
	}
	entries, err := c.Log.Entries(func(audit.Entry) bool { return true })
	if err != nil || len(entries) != 1 || entries[0].RequestID != id {
		t.Fatalf("audit entry %+v, %v; want request id %s", entries, err, id)
	}
	// Errors written before the handler (no token) and successes carry an id too, a new one each time.
	rec = call(c, "GET", "/api/v1/mail/messages/m1", "", "", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 401 || body.RequestID == "" ||
		body.RequestID != rec.Header().Get(HeaderRequestID) || body.RequestID == id {
		t.Errorf("401: header %q, body %s", rec.Header().Get(HeaderRequestID), rec.Body)
	}
	if rec := call(config(t, &fake{}), "GET", "/api/v1/mail/messages/m1", "tok", "", nil); rec.Header().Get(HeaderRequestID) == "" {
		t.Error("200 without a request id")
	}
	mux, _ := New(c)
	req := httptest.NewRequestWithContext(WithRequestID(context.Background(), "mcp123"), "GET", "/api/v1/mail/messages/m1", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Header().Get(HeaderRequestID) != "mcp123" || !strings.Contains(rec.Body.String(), `"request_id":"mcp123"`) {
		t.Errorf("in-process id not kept: %q %s", rec.Header().Get(HeaderRequestID), rec.Body)
	}
}

func isJSON(rec *httptest.ResponseRecorder) bool {
	return json.Valid(rec.Body.Bytes()) && strings.Contains(rec.Header().Get("Content-Type"), "json")
}

// TestOpenAPIUpToDate fails when docs/api/openapi.json differs from the spec the code generates.
// Regenerate with: make api
func TestOpenAPIUpToDate(t *testing.T) {
	_, api := New(Config{})
	b, err := json.MarshalIndent(api.OpenAPI(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	if *update {
		if err := os.WriteFile(specFile, b, 0o644); err != nil { //nolint:gosec // a committed doc
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(specFile)
	if err != nil || !bytes.Equal(got, b) {
		t.Fatalf("%s is stale; run `make api` and commit it", specFile)
	}
}

// TestOpenAPIDescribed fails when an operation parameter or a schema property has no
// description, so a new field cannot reach the API reference or the MCP tools undocumented.
func TestOpenAPIDescribed(t *testing.T) {
	_, api := New(Config{})
	b, err := json.Marshal(api.OpenAPI())
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	for path, ops := range spec["paths"].(map[string]any) {
		for method, op := range ops.(map[string]any) {
			params, _ := op.(map[string]any)["parameters"].([]any)
			for _, p := range params {
				if p := p.(map[string]any); p["description"] == nil || p["description"] == "" {
					t.Errorf("%s %s: parameter %v has no description", method, path, p["name"])
				}
			}
		}
	}
	var walk func(where string, v any)
	walk = func(where string, v any) {
		switch v := v.(type) {
		case map[string]any:
			props, _ := v["properties"].(map[string]any)
			for name, p := range props {
				if d, _ := p.(map[string]any)["description"].(string); d == "" {
					t.Errorf("%s: property %s has no description", where, name)
				}
			}
			for k, x := range v {
				walk(where+"."+k, x)
			}
		case []any:
			for _, x := range v {
				walk(where, x)
			}
		}
	}
	walk("openapi", spec)
}

// The drive is off unless serve is given --drive-dir: without it no drive route answers.
func TestDriveRoutesOnlyWithDrive(t *testing.T) {
	paths := []string{"/dav/drive/", "/dav/drive/Team/a.txt", "/api/v1/drive/list"}
	mux, _ := New(Config{})
	for _, p := range paths {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("PROPFIND", p, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("drive off, %s: %d, want 404", p, w.Code)
		}
	}
	mux, _ = New(Config{Drive: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })})
	for _, p := range paths {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("PROPFIND", p, nil))
		if w.Code != http.StatusTeapot {
			t.Errorf("drive on, %s: %d, want the drive", p, w.Code)
		}
	}
}
