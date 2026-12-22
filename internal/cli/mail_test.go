package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/audit"
	"github.com/felixfaassen/fluyo/internal/calendar"
	"github.com/felixfaassen/fluyo/internal/config"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
	"github.com/felixfaassen/fluyo/internal/mcp"
	apiserver "github.com/felixfaassen/fluyo/internal/server"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/golden and docs/cli-reference.md")

// stubMail answers the real API handlers from the fixtures in testdata/api; it runs under the fake's lock.
type stubMail struct {
	f   *fakeStalwart
	tok string
}

// newAPI is the real API over stubMail, with an audit log in a temporary directory. Every token
// names the same user; stubMail decides which token Stalwart would accept.
func newAPI(f *fakeStalwart) http.Handler {
	dir := f.t.TempDir()
	log, err := audit.Open(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { _ = log.Close() })
	grants, err := audit.OpenGrants(filepath.Join(dir, "grants.json"))
	if err != nil {
		f.t.Fatal(err)
	}
	settings, err := audit.OpenSettings(filepath.Join(dir, "settings.json"))
	if err != nil {
		f.t.Fatal(err)
	}
	bookings, err := apiserver.OpenBookings(filepath.Join(dir, "bookings.json"), func() time.Time { return time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC) })
	if err != nil {
		f.t.Fatal(err)
	}
	c := apiserver.Config{
		Bookings: bookings,
		Open:     func(tok string) apiserver.Mailer { return &stubMail{f, tok} },
		Calendar: func(tok string) apiserver.Calendar { return &stubCal{f, tok} },
		Who: func(context.Context, string) (apiserver.Identity, error) {
			if f.admin.Load() {
				return apiserver.Identity{User: "admin@example.com", ClientID: "tester-client"}, nil
			}
			return apiserver.Identity{User: "bob@example.com", ClientID: "tester-client"}, nil
		},
		Admins: []string{"admin@example.com"},
		Org:    calendar.Org{Everyone: "everyone-5f3a@example.com", Calendars: "calendars@example.com"},
		Log:    log, Grants: grants, Settings: settings,
	}
	mux, api := apiserver.New(c)
	h, err := mcp.Handler(mcp.Config{API: api, Handler: mux, Who: c.Who, Enabled: c.MCPEnabled})
	if err != nil {
		f.t.Fatal(err)
	}
	mux.Handle("/mcp", h)
	// The tests send Fluyo-Agent: tester, so the token's client is bound to tester with every operation.
	var all []string
	for _, p := range api.OpenAPI().Paths {
		for _, o := range []*huma.Operation{p.Get, p.Put, p.Post, p.Delete, p.Patch} {
			if o != nil {
				all = append(all, o.OperationID)
			}
		}
	}
	if err := grants.Put("bob@example.com", audit.Grant{Name: "tester", Allow: all, Client: "tester-client"}); err != nil {
		f.t.Fatal(err)
	}
	return mux
}

func (s *stubMail) record(op string) error {
	s.f.op = op
	if s.tok != s.f.live {
		return jmap.ErrUnauthorized
	}
	return nil
}

func (s *stubMail) summaries() ([]mail.Summary, error) {
	var l []mail.Summary
	if err := json.Unmarshal(s.f.fixture("api/summaries.json"), &l); err != nil {
		s.f.t.Fatal(err)
	}
	return l, nil
}

func (s *stubMail) List(_ context.Context, st mail.Stream, p mail.Page) ([]mail.Summary, error) {
	if err := s.record(fmt.Sprintf("List %s %d %d", st, p.Offset, p.Limit)); err != nil {
		return nil, err
	}
	return s.summaries()
}

func (s *stubMail) ListMessages(_ context.Context, st mail.Stream, p mail.Page) ([]mail.Summary, error) {
	if err := s.record(fmt.Sprintf("ListMessages %s %d %d", st, p.Offset, p.Limit)); err != nil {
		return nil, err
	}
	return s.summaries()
}

func (s *stubMail) Follow(context.Context, time.Time) ([]mail.Followed, error) { return nil, nil }

func (s *stubMail) Everyone(context.Context, string) ([]jmap.Address, []jmap.Address, error) {
	return []jmap.Address{}, []jmap.Address{}, nil
}

func (s *stubMail) Search(_ context.Context, q mail.Query, p mail.Page) ([]mail.Summary, error) {
	if err := s.record(fmt.Sprintf("Search %+v %d %d", q, p.Offset, p.Limit)); err != nil {
		return nil, err
	}
	l, err := s.summaries()
	l[0].In, l[0].Piles = "archive", []mail.Stream{mail.ToReply}
	l[1].In, l[1].Folder = "folder", "Havenkwartier"
	return l, err
}

func (s *stubMail) SearchMessages(context.Context, mail.Query, mail.Page) ([]mail.Summary, error) {
	return s.summaries()
}

func (s *stubMail) Read(_ context.Context, id string) (mail.Message, error) {
	var m mail.Message
	if err := s.record("Read " + id); err != nil {
		return m, err
	}
	if id != "eaaaaab" {
		return m, mail.ErrNotFound
	}
	if err := json.Unmarshal(s.f.fixture("api/message.json"), &m); err != nil {
		s.f.t.Fatal(err)
	}
	return m, nil
}

func (s *stubMail) Manage(_ context.Context, a mail.Action, ids []string, folder string) ([]mail.Outcome, []mail.Before, error) {
	out := []mail.Outcome{}
	for _, id := range ids {
		o := mail.Outcome{ID: id}
		if id == "gone" {
			o.Error = "not found"
		}
		out = append(out, o)
	}
	return out, []mail.Before{{ID: ids[0], MailboxIDs: []string{"in"}, Seen: true}},
		s.record(strings.TrimSpace(fmt.Sprintf("Manage %s %s %s", a, strings.Join(ids, ","), folder)))
}

func (s *stubMail) Undo(_ context.Context, b []mail.Before) error {
	return s.record("Undo " + mustJSON(b))
}

func (s *stubMail) DeleteMessage(_ context.Context, id string) ([]mail.Before, error) {
	return []mail.Before{{ID: id, MailboxIDs: []string{"se"}, Seen: true}}, s.record("DeleteMessage " + id)
}

func (s *stubMail) UnreadFrom(_ context.Context, id string) ([]mail.Before, error) {
	return []mail.Before{{ID: id, MailboxIDs: []string{"in"}, Seen: true}}, s.record("UnreadFrom " + id)
}

func (s *stubMail) Forward(_ context.Context, id string, d mail.Draft) (string, error) {
	return "sent-3", s.record("Forward " + id + " " + mustJSON(d))
}

func (s *stubMail) Folders(context.Context) ([]mail.Folder, error) {
	return []mail.Folder{{ID: "b1", Name: "Belastingen 2026"}, {ID: "in", Name: "Inbox", Role: "inbox"}, {ID: "tr", Name: "Trash", Role: "trash"}},
		s.record("Folders")
}

func (s *stubMail) ListFolder(_ context.Context, id string, p mail.Page) ([]mail.Summary, error) {
	if err := s.record(fmt.Sprintf("ListFolder %s %d %d", id, p.Offset, p.Limit)); err != nil {
		return nil, err
	}
	return s.summaries()
}

func (s *stubMail) EmptyTrash(context.Context) (int, error) { return 3, s.record("EmptyTrash") }

func (s *stubMail) Thread(_ context.Context, id string, _ bool) ([]mail.Message, error) {
	if err := s.record("Thread " + id); err != nil {
		return nil, err
	}
	if id != "taaaaab" {
		return nil, mail.ErrNotFound
	}
	var m mail.Message
	if err := json.Unmarshal(s.f.fixture("api/message.json"), &m); err != nil {
		s.f.t.Fatal(err)
	}
	return []mail.Message{m, m}, nil
}

func (s *stubMail) Seen(_ context.Context, id string, on bool) error {
	return s.record(fmt.Sprintf("Seen %s %t", id, on))
}

func (s *stubMail) Send(_ context.Context, d mail.Draft) (string, error) {
	return "sent-1", s.record("Send " + mustJSON(d))
}

func (s *stubMail) Reply(_ context.Context, id string, d mail.Draft) (string, error) {
	return "sent-2", s.record("Reply " + id + " " + mustJSON(d))
}

func (s *stubMail) Decide(_ context.Context, sender string, d mail.Decision) error {
	return s.record("Decide " + sender + " " + string(d))
}

func (s *stubMail) MoveToStream(_ context.Context, sender string, st mail.Stream) error {
	return s.record("MoveToStream " + sender + " " + string(st))
}

func (s *stubMail) Undecide(_ context.Context, sender string) error {
	return s.record("Undecide " + sender)
}

func (s *stubMail) Clear(_ context.Context, st mail.Stream) ([]string, error) {
	return []string{"m1", "m2"}, s.record("Clear " + string(st))
}

func (s *stubMail) Restore(_ context.Context, st mail.Stream, ids []string) ([]string, error) {
	return []string{"gone"}, s.record("Restore " + string(st) + " " + strings.Join(ids, ","))
}

func (s *stubMail) Pile(_ context.Context, p mail.Stream, on bool, at time.Time, ids []string) ([]mail.Outcome, []mail.Before, error) {
	call := fmt.Sprintf("%s %s %t", map[mail.Stream]string{mail.ToReply: "ToReply", mail.Keep: "Keep"}[p], strings.Join(ids, ","), on)
	switch {
	case p == mail.Remind && on:
		call = "Remind " + strings.Join(ids, ",") + " " + at.UTC().Format(time.RFC3339)
	case p == mail.Remind:
		call = "Unremind " + strings.Join(ids, ",")
	}
	out := []mail.Outcome{}
	for _, id := range ids {
		out = append(out, mail.Outcome{ID: id})
	}
	return out, []mail.Before{{ID: ids[0], MailboxIDs: []string{"in"}, Seen: true}}, s.record(call)
}

func (s *stubMail) SchedulerKey(context.Context) (string, error) { return "", nil }

// App passwords, for fluyo app-password.
func (s *stubMail) AppPasswords(context.Context) ([]mail.AppPassword, error) {
	if err := s.record("AppPasswords"); err != nil {
		return nil, err
	}
	return []mail.AppPassword{{ID: "ap1", Device: "Phone (DAVx5)", Created: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}}, nil
}

func (s *stubMail) CreateAppPassword(_ context.Context, device string) (mail.AppPassword, string, error) {
	if err := s.record("CreateAppPassword " + device); err != nil {
		return mail.AppPassword{}, "", err
	}
	return mail.AppPassword{ID: "ap2", Device: device, Created: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)}, "app_s3cret", nil
}

func (s *stubMail) DeleteAppPassword(_ context.Context, id string) error {
	if err := s.record("DeleteAppPassword " + id); err != nil {
		return err
	}
	if id != "ap1" {
		return mail.ErrNotFound
	}
	return nil
}
func (s *stubMail) SaveDraft(context.Context, mail.Draft) (string, error) { return "d", nil }

func (s *stubMail) ReadDraft(_ context.Context, id string) (mail.SavedDraft, error) {
	return mail.SavedDraft{ID: id, SavedAt: time.Date(2026, 12, 4, 10, 14, 0, 0, time.UTC), To: []jmap.Address{{Name: "Femke Hoogland", Email: "femke@fluyo.test"}},
		Subject: "Travel claim", Text: "Hi Femke,\n\nHere is the receipt.\n",
		Attachments: []mail.Attachment{{BlobID: "b1", Name: "ns-november.pdf", Type: "application/pdf", Size: 48213}}}, s.record("ReadDraft " + id)
}

func (s *stubMail) Drafts(_ context.Context, p mail.Page) ([]mail.DraftSummary, error) {
	return []mail.DraftSummary{{ID: "dr1", SavedAt: time.Date(2026, 12, 4, 10, 14, 0, 0, time.UTC), To: []jmap.Address{{Email: "femke@fluyo.test"}}},
		{ID: "dr2", SavedAt: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC), Subject: "Workshop"}}, s.record(fmt.Sprintf("Drafts %d %d", p.Offset, p.Limit))
}

func (s *stubMail) DeleteDraft(_ context.Context, id string) error {
	return s.record("DeleteDraft " + id)
}

func (s *stubMail) People(context.Context) ([]jmap.Address, error) { return nil, nil }

// Upload records a file's name, type and bytes; Send records last, so a test sees the uploads in its draft.
func (s *stubMail) Upload(_ context.Context, name, typ string, r io.Reader) (mail.Attachment, error) {
	b, _ := io.ReadAll(r)
	return mail.Attachment{BlobID: "blob-" + name, Name: name, Type: typ, Size: int64(len(b))}, s.record("Upload " + name)
}

func (s *stubMail) MaxUpload(context.Context) (int64, error) { return 1 << 20, nil }
func (s *stubMail) Me(context.Context) (jmap.Address, error) {
	return jmap.Address{Name: "Noor Bakker", Email: "noor@example.nl"}, nil
}

// Files gives two files; a sheet takes a second call, as a scan that found nothing in its first window.
func (s *stubMail) Files(_ context.Context, q mail.FileQuery, cursor string, limit int) (mail.Files, error) {
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	err := s.record(fmt.Sprintf("Files %q %s %q %d", q.Text, q.Kind, cursor, limit))
	if q.Kind == mail.Sheet && cursor == "" {
		return mail.Files{Files: []mail.File{}, Next: "500"}, err
	}
	if q.Kind == mail.Sheet {
		return mail.Files{Files: []mail.File{{BlobID: "Bs", Name: "costs.xlsx", Kind: mail.Sheet, Size: 38_000, ReceivedAt: at,
			From: []jmap.Address{{Name: "Noor Bakker", Email: "noor@fluyo.test"}}}}}, err
	}
	return mail.Files{Files: []mail.File{
		{BlobID: "Bp", Name: "plan.pdf", Kind: mail.PDF, Size: 2_400_000, ReceivedAt: at, From: []jmap.Address{{Name: "Ruben de Wit", Email: "ruben@fluyo.test"}}},
		{BlobID: "Bi", Name: "zone-map.jpg", Kind: mail.Image, Size: 840, ReceivedAt: at, Inside: true, From: []jmap.Address{{Email: "marloes@fluyo.test"}}},
	}, Next: "2"}, err
}

func (s *stubMail) Download(_ context.Context, blobID, name, typ string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("%PDF-1.4 " + blobID)), s.record("Download " + blobID + " " + name + " " + typ)
}

func (s *stubMail) ReadUpdates(_ context.Context, p mail.Page) ([]mail.Reading, error) {
	return []mail.Reading{{ID: "u1", From: []jmap.Address{{Name: "Pakhuis Agenda", Email: "news@pakhuis.test"}}, Subject: "December at the Pakhuis",
		ReceivedAt: time.Date(2026, 12, 4, 6, 2, 0, 0, time.UTC), Unread: true, Text: "Winter market on the 19th.\n\nSoup is free."}}, s.record(fmt.Sprintf("ReadUpdates %d %d", p.Offset, p.Limit))
}

func (s *stubMail) MarkRead(_ context.Context, ids []string) ([]mail.Before, error) {
	return []mail.Before{{ID: ids[0], MailboxIDs: []string{"up"}}}, s.record("MarkRead " + strings.Join(ids, ","))
}

func (s *stubMail) Hide(_ context.Context, sender string, hidden bool) error {
	return s.record(fmt.Sprintf("Hide %s %t", sender, hidden))
}

func (s *stubMail) Hidden(context.Context) ([]string, error) {
	return []string{"news@pakhuis.test"}, s.record("Hidden")
}

func (s *stubMail) Article(context.Context, string, string) (mail.Article, error) {
	return mail.Article{}, s.record("Article")
}

func (s *stubMail) Picture(context.Context, string, string) ([]byte, string, error) {
	return nil, "", s.record("Picture")
}

func (s *stubMail) ShowImages(_ context.Context, sender string, show bool) error {
	return s.record(fmt.Sprintf("ShowImages %s %t", sender, show))
}

func (s *stubMail) UpdateStories(_ context.Context, p mail.Page, _ string) ([]mail.Story, error) {
	return []mail.Story{{ID: "u1.0", MessageID: "u1", Title: "The school street stays", Lead: "Twelve weeks of trial",
			Sender: jmap.Address{Name: "Stadslab", Email: "lab@stadslab.test"}, Site: "stadslab.test", Unread: true}},
		s.record(fmt.Sprintf("UpdateStories %d %d", p.Offset, p.Limit))
}

func (s *stubMail) Stories(_ context.Context, id, _ string) ([]mail.Story, error) {
	return []mail.Story{{ID: id + ".0", MessageID: id, Title: "Four more streets try it in spring", Link: "https://stadslab.test/trial", Site: "stadslab.test",
			Sender: jmap.Address{Name: "Stadslab", Email: "lab@stadslab.test"}, Text: "<p>Want a trial in your street?</p><ul><li>Tell us before 31 January.</li></ul>"}},
		s.record("Stories " + id)
}

func (s *stubMail) ImageSenders(context.Context) ([]string, error) {
	return []string{"lab@stadslab.test"}, s.record("ImageSenders")
}

// loggedIn logs in against the fake and stores its URL as the API.
func loggedIn(t *testing.T) (*fakeStalwart, *harness) {
	f, h := setup(t)
	if code := h.run("login", "--server", f.srv.URL); code != 0 {
		t.Fatalf("login exit %d: %s", code, h.err.String())
	}
	cfg, _ := config.Load()
	cfg.API = f.srv.URL
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	return f, h
}

func TestMailVerbs(t *testing.T) {
	loc := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = loc })
	t.Setenv("FLUYO_AGENT", "tester")
	t.Setenv("FLUYO_INSTRUCTION", "triage my mail\nand reply")
	f, h := loggedIn(t)
	body := filepath.Join(t.TempDir(), "body.txt")
	if err := os.WriteFile(body, []byte("From a file\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		golden string
		args   []string
		stdin  string
		op     string
	}{
		{"list", []string{"list"}, "", "List inbox 0 20"},
		{"list-json", []string{"list", "--stream", "newsenders", "--limit", "5", "--offset", "2", "--json"}, "", "List newsenders 2 5"},
		{"read", []string{"read", "eaaaaab"}, "", "Read eaaaaab"},
		{"read-json", []string{"read", "--json", "eaaaaab"}, "", "Read eaaaaab"},
		{"thread", []string{"thread", "taaaaab"}, "", "Thread taaaaab"},
		{"seen", []string{"seen", "eaaaaab"}, "", "Seen eaaaaab true"},
		{"seen-off", []string{"seen", "eaaaaab", "--off"}, "", "Seen eaaaaab false"},
		{"search", []string{"search", "spike", "--limit", "2"}, "", "Search {Text:spike From: HasAttachment:false In:} 0 2"},
		{"search-json", []string{"search", "--json", "spike"}, "", "Search {Text:spike From: HasAttachment:false In:} 0 20"},
		{"search-filters", []string{"search", "spike in:trash", "--from", "ruben", "--has-attachment"}, "", "Search {Text:spike From:ruben HasAttachment:true In:trash} 0 20"},
		{"search-in", []string{"search", "", "--in", "Havenkwartier"}, "", "Search {Text: From: HasAttachment:false In:Havenkwartier} 0 20"},
		{"send", []string{"send", "--to", "Alice Test <alice@fluyo.test>, carol@fluyo.test", "--cc", "dan@fluyo.test", "--bcc", "erin@fluyo.test", "--subject", "Hi", "--body", "Hello"}, "",
			`Send {"to":[{"name":"Alice Test","email":"alice@fluyo.test"},{"name":"","email":"carol@fluyo.test"}],"cc":[{"name":"","email":"dan@fluyo.test"}],"bcc":[{"name":"","email":"erin@fluyo.test"}],"subject":"Hi","text":"Hello"}`},
		{"send-json", []string{"send", "--json", "--to", "alice@fluyo.test", "--subject", "Hi"}, "From stdin\n",
			`Send {"to":[{"name":"","email":"alice@fluyo.test"}],"subject":"Hi","text":"From stdin\n"}`},
		{"send-attach", []string{"send", "--to", "alice@fluyo.test", "--subject", "Hi", "--body", "See attached", "--attach", body}, "",
			`Send {"to":[{"name":"","email":"alice@fluyo.test"}],"subject":"Hi","text":"See attached","attachments":[{"blobId":"blob-body.txt","name":"body.txt","type":"text/plain","size":12}]}`},
		{"files", []string{"files", "--limit", "2"}, "", `Files ""  "" 2`},
		{"files-sheet", []string{"files", "--type", "sheet", "--query", "cost"}, "", `Files "cost" sheet "500" 20`},
		{"download", []string{"download", "Bp", "--name", "plan.pdf", "--type", "application/pdf"}, "", "Download Bp plan.pdf application/pdf"},
		{"draft-list", []string{"draft", "list"}, "", "Drafts 0 20"},
		{"draft-show", []string{"draft", "show", "dr1"}, "", "ReadDraft dr1"},
		{"draft-delete", []string{"draft", "delete", "dr1"}, "", "DeleteDraft dr1"},
		{"reply", []string{"reply", "eaaaaab", "--bcc", "erin@fluyo.test", "--body-file", body}, "", `Reply eaaaaab {"bcc":[{"name":"","email":"erin@fluyo.test"}],"text":"From a file\n"}`},
		{"decide", []string{"decide", "news@fluyo.test", "updates"}, "", "Decide news@fluyo.test updates"},
		{"decide-json", []string{"decide", "--json", "news@fluyo.test", "block"}, "", "Decide news@fluyo.test block"},
		{"stream", []string{"stream", "news@fluyo.test", "receipts"}, "", "MoveToStream news@fluyo.test receipts"},
		{"undecide", []string{"undecide", "news@fluyo.test"}, "", "Undecide news@fluyo.test"},
		{"clear", []string{"clear", "updates"}, "", "Clear updates"},
		{"restore", []string{"restore", "updates", "m1", "gone"}, "", "Restore updates m1,gone"},
		{"restore-conversation", []string{"restore", "eaaaaab"}, "", "Manage restore eaaaaab"},
		{"archive", []string{"archive", "eaaaaab", "gone"}, "", "Manage archive eaaaaab,gone"},
		{"undo", []string{"undo"}, "", `Undo [{"id":"eaaaaab","mailboxIds":["in"],"seen":true}]`},
		{"delete", []string{"delete", "eaaaaab"}, "", "Manage delete eaaaaab"},
		{"delete-message", []string{"delete", "--message", "eaaaaab"}, "", "DeleteMessage eaaaaab"},
		{"spam-json", []string{"spam", "--json", "eaaaaab"}, "", "Manage spam eaaaaab"},
		{"unread", []string{"unread", "eaaaaab"}, "", "Manage unread eaaaaab"},
		{"unread-from", []string{"unread", "--from", "eaaaaab"}, "", "UnreadFrom eaaaaab"},
		{"move", []string{"move", "eaaaaab", "--folder", "belastingen 2026"}, "", "Manage move eaaaaab b1"},
		{"folders", []string{"folders"}, "", "Folders"},
		{"list-folder", []string{"list", "--folder", "b1"}, "", "ListFolder b1 0 20"},
		{"empty-trash", []string{"empty-trash", "--yes"}, "", "EmptyTrash"},
		{"forward", []string{"forward", "eaaaaab", "--to", "ines@fluyo.test", "--body", "FYI"}, "", `Forward eaaaaab {"to":[{"name":"","email":"ines@fluyo.test"}],"text":"FYI"}`},
		{"to-reply", []string{"to-reply", "eaaaaab", "eaaaaac"}, "", "ToReply eaaaaab,eaaaaac true"},
		{"to-reply-off", []string{"to-reply", "eaaaaab", "--off"}, "", "ToReply eaaaaab false"},
		{"keep", []string{"keep", "eaaaaab"}, "", "Keep eaaaaab true"},
		{"keep-off-json", []string{"keep", "eaaaaab", "--off", "--json"}, "", "Keep eaaaaab false"},
		{"remind", []string{"remind", "eaaaaab", "eaaaaac", "2099-12-14T08:00:00Z"}, "", "Remind eaaaaab,eaaaaac 2099-12-14T08:00:00Z"},
		{"remind-off", []string{"remind", "eaaaaab", "--off"}, "", "Unremind eaaaaab"},
		{"updates", []string{"updates", "--limit", "5"}, "", "ReadUpdates 0 5"},
		{"updates-read", []string{"updates", "read", "u1", "u2"}, "", "MarkRead u1,u2"},
		{"updates-hide", []string{"updates", "hide", "news@pakhuis.test"}, "", "Hide news@pakhuis.test true"},
		{"updates-show", []string{"updates", "show", "@pakhuis.test"}, "", "Hide @pakhuis.test false"},
		{"updates-hidden", []string{"updates", "hidden"}, "", "Hidden"},
		{"updates-stories", []string{"updates", "stories", "--limit", "3"}, "", "UpdateStories 0 3"},
		{"updates-stories-one", []string{"updates", "stories", "u1"}, "", "Stories u1"},
		{"updates-images", []string{"updates", "images"}, "", "ImageSenders"},
		{"updates-images-show", []string{"updates", "images", "lab@stadslab.test"}, "", "ShowImages lab@stadslab.test true"},
		{"updates-images-block", []string{"updates", "block-images", "lab@stadslab.test"}, "", "ShowImages lab@stadslab.test false"},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			f.op, f.header = "", nil
			h.app.in = strings.NewReader(tc.stdin)
			if code := h.run(append([]string{"mail"}, tc.args...)...); code != 0 {
				t.Fatalf("exit %d: %s", code, h.err.String())
			}
			if f.op != tc.op {
				t.Errorf("API ran %q, want %q", f.op, tc.op)
			}
			for k, want := range map[string]string{"Authorization": "Bearer access-1", "Fluyo-Client": "cli",
				"Fluyo-Agent": "tester", "Fluyo-Instruction": "triage my mail and reply"} {
				if got := f.header.Get(k); got != want {
					t.Errorf("header %s = %q, want %q", k, got, want)
				}
			}
			golden(t, tc.golden, h.out.String())
		})
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", "golden", name+".txt")
	if *update {
		if err := os.WriteFile(p, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p) //nolint:gosec // G304: a test fixture path
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("output differs from %s:\n%s\nwant:\n%s", p, got, want)
	}
}

func TestMailErrors(t *testing.T) {
	t.Setenv("FLUYO_AGENT", "tester")
	f, h := loggedIn(t)
	check := func(code int, want string, args ...string) {
		t.Helper()
		if got := h.run(append([]string{"mail"}, args...)...); got != code || !strings.Contains(h.err.String(), want) {
			t.Errorf("%v: exit %d, %q; want exit %d with %q", args, got, h.err.String(), code, want)
		}
	}
	check(1, "fluyo: no message nope (request ", "read", "nope") // the API's request id ends the error
	check(1, "decision", "decide", "news@fluyo.test", "maybe")   // the API's 422 detail names the field
	check(2, "Usage: fluyo mail read <id>", "read")
	check(2, "--to and --subject are required", "send", "--subject", "x", "--body", "y")
	check(2, "unknown verb", "zap", "x")
	check(2, "add --yes", "empty-trash")
	check(2, "--folder is required", "move", "eaaaaab")
	check(1, `no folder "Nope"`, "move", "eaaaaab", "--folder", "Nope")

	f.live = "" // the server no longer accepts the token
	check(1, "run `fluyo login <address>`", "list")

	f.api = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"status":403,"title":"Forbidden","detail":"not granted"}`))
	})
	check(1, "fluyo: agent tester may not send-message\n", "send", "--to", "a@fluyo.test", "--subject", "x", "--body", "y")

	cfg, _ := config.Load()
	cfg.API = ""
	_ = config.Save(cfg)
	check(1, "pass --api <url> or set \"api\"", "list")
	if !strings.Contains(h.err.String(), "fluyo serve") {
		t.Errorf("no hint at fluyo serve: %q", h.err.String())
	}
}

func TestMailHelp(t *testing.T) {
	_, h := setup(t)
	if code := h.run("mail", "--help"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	help := h.out.String()
	for _, v := range mailVerbs {
		if !strings.Contains(help, "  "+v.name+" ") {
			t.Errorf("mail --help does not list %s:\n%s", v.name, help)
		}
		if code := h.run("mail", v.name, "--help"); code != 0 || !strings.Contains(h.err.String(), "Example:\n  "+v.example) ||
			!strings.Contains(h.err.String(), "-json") {
			t.Errorf("mail %s --help: exit %d\n%s", v.name, code, h.err.String())
		}
	}
	if code := h.run("mail"); code != 2 {
		t.Errorf("bare mail: exit %d", code)
	}
}

// TestMailCoversAPI fails when the spec has a Mail or Triage operation that no verb calls.
func TestMailCoversAPI(t *testing.T) {
	b, err := os.ReadFile("../../docs/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string   `json:"operationId"`
			Tags        []string `json:"tags"`
		}
	}
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	var covered []string
	for _, v := range mailVerbs {
		covered = append(covered, v.ops...)
	}
	n := 0
	for path, ops := range spec.Paths {
		for method, op := range ops {
			if !slices.Contains(op.Tags, "Mail") && !slices.Contains(op.Tags, "Triage") && !slices.Contains(op.Tags, "Manage") &&
				!slices.Contains(op.Tags, "Drafts") && !slices.Contains(op.Tags, "Files") {
				continue
			}
			// New message in the web app saves as the person types; the CLI sends in one go.
			if op.OperationID == "save-draft" || op.OperationID == "compose-info" {
				continue
			}
			n++
			if !slices.Contains(covered, op.OperationID) {
				t.Errorf("%s %s (%s) has no `fluyo mail` verb", method, path, op.OperationID)
			}
		}
	}
	if covered = slices.Compact(slices.Sorted(slices.Values(covered))); n != len(covered) {
		t.Errorf("spec has %d mail operations, the verbs name %d", n, len(covered))
	}
}

func TestParseWhen(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	now := time.Date(2026, 12, 3, 9, 30, 0, 0, loc) // a Thursday
	for in, want := range map[string]time.Time{
		"later":                time.Date(2026, 12, 3, 17, 0, 0, 0, loc),
		"tomorrow":             time.Date(2026, 12, 4, 8, 0, 0, 0, loc),
		"next-week":            time.Date(2026, 12, 7, 8, 0, 0, 0, loc),
		"2h":                   now.Add(2 * time.Hour),
		"2026-12-14 08:00":     time.Date(2026, 12, 14, 8, 0, 0, 0, loc),
		"2026-12-14":           time.Date(2026, 12, 14, 8, 0, 0, 0, loc),
		"2026-12-14T07:00:00Z": time.Date(2026, 12, 14, 7, 0, 0, 0, time.UTC),
	} {
		if got, err := parseWhen(in, now); err != nil || !got.Equal(want) {
			t.Errorf("parseWhen(%q) = %v %v, want %v", in, got, err, want)
		}
	}
	// On a Monday, next week is the Monday after.
	if got, _ := parseWhen("next-week", time.Date(2026, 12, 7, 9, 0, 0, 0, loc)); got.Day() != 14 {
		t.Errorf("next-week on a Monday: %v", got)
	}
	// After 17:00, later has passed: a usage error that points to tomorrow, before the API is called.
	if _, err := parseWhen("later", time.Date(2026, 12, 3, 17, 0, 0, 0, loc)); err == nil || err.Error() != "later is 17:00 today; use tomorrow" {
		t.Errorf("later at 17:00: %v", err)
	}
	for _, bad := range []string{"", "soon", "-2h"} {
		if _, err := parseWhen(bad, now); err == nil {
			t.Errorf("parseWhen(%q) must fail", bad)
		}
	}
}
