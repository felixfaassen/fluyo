package tui

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/felixfaassen/fluyo/internal/client"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

var update = flag.Bool("update", false, "rewrite the golden screens")

var now = time.Date(2026, 12, 2, 16, 0, 0, 0, time.UTC)

func msg(id, name, email, subject string, at time.Time, unread bool) mail.Summary {
	return mail.Summary{ID: id, From: []jmap.Address{{Name: name, Email: email}}, Subject: subject, ReceivedAt: at,
		Unread: unread, Preview: "Hoi Felix, hierbij de offerte voor het eerste kwartaal."}
}

// fakeAPI serves fixed lists and records every call.
type fakeAPI struct {
	lists map[mail.Stream][]mail.Summary
	calls []string
	err   error // returned by every write
}

func newFake() *fakeAPI {
	anna := msg("a1", "Anna de Vries", "anna@example.com", "Offerte Q1", time.Date(2026, 12, 2, 9, 12, 0, 0, time.UTC), true)
	joost := msg("j1", "Joost Bakker", "joost@example.com", "Planning", time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC), false)
	// A conversation of three: the list shows everyone who wrote and the count.
	joost.Count, joost.Participants = 3, []jmap.Address{{Name: "Joost Bakker", Email: "joost@example.com"}, {Name: "Ilse Smit", Email: "ilse@example.com"}}
	mila := msg("m1", "Mila Jansen", "mila@example.com", "Contract", time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC), false)
	sam := msg("s1", "Sam Peters", "sam@example.com", "Lunch vrijdag", time.Date(2026, 11, 20, 12, 30, 0, 0, time.UTC), false)
	news := msg("n1", "", "news@shop.example", "Welkom", time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC), true)
	return &fakeAPI{lists: map[mail.Stream][]mail.Summary{
		mail.Inbox: {anna, joost, mila, sam}, mail.NewSenders: {news}, mail.ToReply: {joost}, mail.Keep: {mila},
	}}
}

func (f *fakeAPI) List(_ context.Context, s mail.Stream, _ mail.Page) ([]mail.Summary, []byte, error) {
	f.calls = append(f.calls, "list "+string(s))
	return f.lists[s], nil, nil
}

func (f *fakeAPI) Search(_ context.Context, q mail.Query, _ mail.Page) ([]mail.Summary, []byte, error) {
	f.calls = append(f.calls, "search "+q.Text)
	return f.lists[mail.Keep], nil, nil
}

func (f *fakeAPI) Read(_ context.Context, id string) (mail.Message, []byte, error) {
	f.calls = append(f.calls, "read "+id)
	for _, x := range f.lists[mail.Inbox] {
		if x.ID == id {
			return mail.Message{Summary: x, Text: "Hoi Felix,\n\nhierbij de offerte.\n\nGroet, Anna"}, nil, nil
		}
	}
	return mail.Message{}, nil, &client.Error{Status: 404}
}

func (f *fakeAPI) Send(_ context.Context, d mail.Draft) (string, []byte, error) {
	f.calls = append(f.calls, fmt.Sprintf("send %s %s %q %q", d.To[0].Email, addrList(d.Cc), d.Subject, d.Text))
	return "x", nil, f.err
}

func (f *fakeAPI) Reply(_ context.Context, id string, d mail.Draft) (string, []byte, error) {
	f.calls = append(f.calls, fmt.Sprintf("reply %s %q", id, d.Text))
	return "x", nil, f.err
}

func (f *fakeAPI) Decide(_ context.Context, sender string, d mail.Decision) error {
	f.calls = append(f.calls, "decide "+sender+" "+string(d))
	return f.err
}

func (f *fakeAPI) Pile(_ context.Context, p mail.Stream, on bool, _ time.Time, ids []string) (client.Managed, []byte, error) {
	f.calls = append(f.calls, fmt.Sprintf("%s %s %v", p, strings.Join(ids, ","), on))
	var out client.Managed
	for _, id := range ids {
		out.Results = append(out.Results, mail.Outcome{ID: id})
		out.Undo = append(out.Undo, mail.Before{ID: id, MailboxIDs: []string{"inbox"}})
	}
	return out, nil, f.err
}

// Manage takes the conversations out of every stream, as archive, delete and move do; unread leaves them.
func (f *fakeAPI) Manage(_ context.Context, a mail.Action, ids []string, folder string) (client.Managed, []byte, error) {
	f.calls = append(f.calls, fmt.Sprintf("%s %s %s", a, strings.Join(ids, ","), folder))
	if f.err != nil {
		return client.Managed{}, nil, f.err
	}
	var out client.Managed
	for _, id := range ids {
		out.Results = append(out.Results, mail.Outcome{ID: id})
		out.Undo = append(out.Undo, mail.Before{ID: id, MailboxIDs: []string{"inbox"}})
	}
	if a != mail.Unread {
		for s, l := range f.lists {
			var keep []mail.Summary
			for _, x := range l {
				if !strings.Contains(","+strings.Join(ids, ",")+",", ","+x.ID+",") {
					keep = append(keep, x)
				}
			}
			f.lists[s] = keep
		}
	}
	return out, nil, nil
}

func (f *fakeAPI) Undo(_ context.Context, before []mail.Before) error {
	ids := make([]string, len(before))
	for i, b := range before {
		ids[i] = b.ID
	}
	f.calls = append(f.calls, "undo "+strings.Join(ids, ","))
	return f.err
}

func (f *fakeAPI) Folders(context.Context) ([]mail.Folder, []byte, error) {
	f.calls = append(f.calls, "folders")
	return []mail.Folder{{ID: "b-tr", Name: "Trash", Role: "trash"}, {ID: "b-hk", Name: "Havenkwartier"}, {ID: "b-ar", Name: "Archive", Role: "archive"}, {ID: "b-in", Name: "Inbox", Role: "inbox"}}, nil, f.err
}

// writes returns the calls other than lists.
func (f *fakeAPI) writes() []string {
	var out []string
	for _, c := range f.calls {
		if !strings.HasPrefix(c, "list ") {
			out = append(out, c)
		}
	}
	f.calls = nil
	return out
}

// step feeds msg to m and runs the commands it returns, feeding back their results. Commands
// that do not answer at once (a cursor blink) are dropped.
func step(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, cmd := m.Update(msg)
	m = next.(Model)
	return run(t, m, cmd)
}

func run(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case out := <-ch:
		switch out := out.(type) {
		case tea.BatchMsg:
			for _, c := range out {
				m = run(t, m, c)
			}
		case listMsg, searchMsg, readMsg, doneMsg, sentMsg, foldersMsg:
			m = step(t, m, out)
		}
	case <-time.After(10 * time.Millisecond):
	}
	return m
}

// Special keys for keys.
var (
	esc      = tea.KeyPressMsg{Code: tea.KeyEscape}
	enter    = tea.KeyPressMsg{Code: tea.KeyEnter}
	tab      = tea.KeyPressMsg{Code: tea.KeyTab}
	shiftTab = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	ctrlS    = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
)

// keys types each string one character per key, and sends each special key.
func keys(t *testing.T, m Model, ks ...any) Model {
	t.Helper()
	for _, k := range ks {
		switch k := k.(type) {
		case string:
			for _, r := range k {
				m = step(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
			}
		case tea.KeyPressMsg:
			m = step(t, m, k)
		}
	}
	return m
}

// screen is the view as a terminal without colour shows it (NO_COLOR).
func screen(t *testing.T, m Model) string {
	t.Helper()
	var b strings.Builder
	w := &colorprofile.Writer{Forward: &b, Profile: colorprofile.Ascii}
	if _, err := w.WriteString(m.View().Content); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func start(t *testing.T, f *fakeAPI, w int) Model {
	t.Helper()
	m := New(context.Background(), f, "fluyo.local", func() time.Time { return now })
	m = step(t, m, tea.ColorProfileMsg{Profile: colorprofile.Ascii}) // as under NO_COLOR
	m = step(t, m, tea.WindowSizeMsg{Width: w, Height: 14})
	m = run(t, m, m.Init())
	f.calls = nil
	return m
}

func TestMoveAndSwitch(t *testing.T) {
	m := start(t, newFake(), 120)
	if m = keys(t, m, "j", "j", "j", "j", "j", "k"); m.cursor != 2 {
		t.Errorf("cursor %d, want 2 (clamped at the last of 4, then up)", m.cursor)
	}
	// Fast-typed keys can arrive as one message with several characters.
	if m = keys(t, m, tea.KeyPressMsg{Code: 'k', Text: "kk"}); m.cursor != 0 {
		t.Errorf("cursor %d after kk, want 0", m.cursor)
	}
	for _, c := range []struct {
		key  any
		want mail.Stream
	}{{tab, mail.NewSenders}, {"6", mail.Keep}, {tab, mail.Remind}, {tab, mail.Inbox}, {shiftTab, mail.Remind}, {"7", mail.Remind}, {"1", mail.Inbox}} {
		if m = keys(t, m, c.key); m.current() != c.want || m.cursor != 0 {
			t.Errorf("after %v: stream %s cursor %d, want %s 0", c.key, m.current(), m.cursor, c.want)
		}
	}
}

func TestDecisions(t *testing.T) {
	f := newFake()
	m := keys(t, start(t, f, 120), "2")
	// After a decision only New senders and the stream the sender goes to reload.
	for k, want := range map[string]string{
		"y": "decide news@shop.example in,list newsenders,list inbox",
		"u": "decide news@shop.example updates,list newsenders,list updates",
		"e": "decide news@shop.example receipts,list newsenders,list receipts",
		"x": "decide news@shop.example block,list newsenders",
	} {
		m = keys(t, m, k)
		if got := strings.Join(f.calls, ","); got != want {
			t.Errorf("%s: calls %s, want %s", k, got, want)
		}
		f.calls = nil
	}
	// The decision keys do nothing outside New senders.
	if keys(t, m, "1", "y", "x"); len(f.writes()) != 0 {
		t.Error("a decision key acted outside New senders")
	}
}

func TestToReplyAndKeepToggle(t *testing.T) {
	f := newFake()
	m := start(t, f, 120)
	// A toggle reloads the stream in view and the one the message went in or out of.
	m = keys(t, m, "t")
	if got := strings.Join(f.calls, ","); got != "toreply a1 true,list inbox,list toreply" {
		t.Errorf("calls %s", got)
	}
	f.calls = nil
	m = keys(t, m, "6", "p")
	if got := strings.Join(f.calls, ","); got != "keep m1 false,list keep" {
		t.Errorf("toggle in Keep itself: calls %s", got)
	}
	f.calls = nil
	m = keys(t, m, "1", "j", "t", "j", "p", "k", "k", "p")
	want := "toreply j1 false,keep m1 false,keep a1 true"
	if got := strings.Join(f.writes(), ","); got != want {
		t.Errorf("calls %s, want %s", got, want)
	}
	if m.status != "Added 1 conversation to Keep · z undoes" {
		t.Errorf("status %q", m.status)
	}
}

// With rows ticked, t and p act on the ticks, as a and d do, and z undoes it.
func TestPileTicked(t *testing.T) {
	f := newFake()
	m := keys(t, start(t, f, 120), "s", "j", "s", "t")
	if got := strings.Join(f.writes(), ","); got != "toreply a1,j1 true" {
		t.Errorf("calls %s", got)
	}
	if len(m.marked) != 0 || m.status != "Added 2 conversations to To reply · z undoes" {
		t.Errorf("marked %v, status %q", m.marked, m.status)
	}
	keys(t, m, "z")
	if got := f.writes(); len(got) != 1 || !strings.HasPrefix(got[0], "undo ") {
		t.Errorf("z: %v", got)
	}
}

func TestArchiveSelectAndUndo(t *testing.T) {
	f := newFake()
	m := keys(t, start(t, f, 120), "j", "a")
	// The cursor stays at its place, on the conversation below the one archived.
	if got := f.writes(); strings.Join(got, ",") != "archive j1 " {
		t.Errorf("calls %v", got)
	}
	if sel := m.selected(); sel == nil || sel.ID != "m1" || !strings.HasPrefix(m.status, "Archived 1 conversation · z undoes") {
		t.Errorf("after archive: selected %v, status %q", sel, m.status)
	}
	m = keys(t, m, "z")
	if got := f.writes(); strings.Join(got, ",") != "undo j1" || m.status != "Back as it was" || m.undo != nil {
		t.Errorf("undo: calls %v, status %q", got, m.status)
	}
	if m = keys(t, m, "z"); m.status != "Nothing to undo" {
		t.Errorf("a second z: status %q", m.status)
	}
	// s ticks conversations and ticks off again; U acts on the ticked ones, not the cursor's.
	// The list is Anna, Mila, Sam (the fake's undo leaves Joost out), the cursor on Mila.
	m = keys(t, m, "s", "j", "s", "s", "k", "k", "s", "U")
	if got := f.writes(); strings.Join(got, ",") != "unread a1,m1 " {
		t.Errorf("ticked: calls %v", got)
	}
	if len(m.marked) != 0 {
		t.Errorf("ticks stay after the action: %v", m.marked)
	}
	// From an open message, d goes back to the list.
	m = keys(t, m, enter, "d")
	if got := f.writes(); strings.Join(got, ",") != "read a1,delete a1 " || m.mode != browse || m.open != nil {
		t.Errorf("from an open message: calls %v, mode %d", got, m.mode)
	}
}

func TestOpenMessageWinsOverTicks(t *testing.T) {
	f := newFake()
	// Tick Anna, open Joost: d deletes Joost, the open one, and Anna's tick stays.
	m := keys(t, start(t, f, 120), "s", "j", enter, "d")
	if got := strings.Join(f.writes(), ","); got != "read j1,delete j1 " {
		t.Errorf("calls %s", got)
	}
	if !m.marked["a1"] || m.mode != browse {
		t.Errorf("ticks %v, mode %d", m.marked, m.mode)
	}
	// v on an open message moves that one too, whatever is ticked. The cursor is on Mila, below Joost.
	keys(t, m, enter, "v", enter)
	if got := strings.Join(f.writes(), ","); got != "read m1,folders,move m1 b-in" {
		t.Errorf("v on an open message: calls %s", got)
	}
}

func TestMoveClearsTicksAfterAReply(t *testing.T) {
	// r leaves an open message behind after esc; v on the list still moves the ticked rows and clears them.
	f := newFake()
	m := keys(t, start(t, f, 120), "r", esc, "s", "j", "s", "v", enter)
	if got := strings.Join(f.writes(), ","); got != "folders,move a1,j1 b-in" {
		t.Errorf("calls %s", got)
	}
	if len(m.marked) != 0 {
		t.Errorf("ticks stay after the move: %v", m.marked)
	}
}

func TestMoveToFolder(t *testing.T) {
	f := newFake()
	m := keys(t, start(t, f, 120), "v")
	if m.mode != moving || len(m.folders) != 3 || m.folders[0].Name != "Inbox" || m.folders[2].Name != "Havenkwartier" {
		t.Fatalf("mode %d, folders %v", m.mode, m.folders)
	}
	if !strings.Contains(screen(t, m), "Havenkwartier") {
		t.Errorf("the folders do not show:\n%s", screen(t, m))
	}
	if m = keys(t, m, esc); m.mode != browse {
		t.Errorf("esc did not cancel")
	}
	m = keys(t, m, "v", "j", "j", "j", enter)
	if got := f.writes(); strings.Join(got, ",") != "folders,folders,move a1 b-hk" || !strings.HasPrefix(m.status, "Moved 1 conversation to Havenkwartier") {
		t.Errorf("calls %v, status %q", got, m.status)
	}
}

func TestReply(t *testing.T) {
	f := newFake()
	m := keys(t, start(t, f, 120), "r", "Dank je")
	if m.mode != replying {
		t.Fatalf("mode %d, want replying", m.mode)
	}
	// esc asks first when text was typed; any key but y keeps writing.
	m = keys(t, m, esc, "n")
	if m.mode != replying || m.body.Value() != "Dank je" {
		t.Fatalf("draft lost: mode %d, %q", m.mode, m.body.Value())
	}
	// A failed send keeps the draft.
	f.err = errors.New("boom (HTTP 502)")
	if m = keys(t, m, ctrlS); m.mode != replying || !strings.Contains(m.status, "HTTP 502") {
		t.Fatalf("after a failed send: mode %d, status %q", m.mode, m.status)
	}
	f.err = nil
	m = keys(t, m, ctrlS)
	if got := strings.Join(f.writes(), ","); got != `reply a1 "Dank je",reply a1 "Dank je"` || m.mode != browse || m.status != "Sent" {
		t.Errorf("calls %s, mode %d, status %q", got, m.mode, m.status)
	}
	m = keys(t, m, "r", "weg", esc, "y")
	if m.mode != browse || len(f.writes()) != 0 {
		t.Errorf("discard: mode %d", m.mode)
	}
}

func TestCompose(t *testing.T) {
	f := newFake()
	m := keys(t, start(t, f, 120), "c", "Alma <alma@example.com>", tab, "bob@example.com", tab, "Lunch", tab, "Noon?", ctrlS)
	want := `send alma@example.com bob@example.com "Lunch" "Noon?"`
	if got := strings.Join(f.writes(), ","); got != want || m.mode != browse {
		t.Errorf("calls %s, mode %d", got, m.mode)
	}
	if m = keys(t, m, "c", "not an address", ctrlS); m.status != "To needs at least one valid address" || len(f.writes()) != 0 {
		t.Errorf("bad To: status %q", m.status)
	}
}

func TestSearch(t *testing.T) {
	f := newFake()
	m := keys(t, start(t, f, 120), "/", "contract", enter)
	if got := f.writes(); len(got) != 1 || got[0] != "search contract" || len(m.items()) != 1 || m.items()[0].ID != "m1" {
		t.Fatalf("calls %v, items %v", got, m.items())
	}
	if m = keys(t, m, esc); m.results != nil || len(m.items()) != 4 {
		t.Errorf("esc kept the results")
	}
}

func TestErrorInStatusBar(t *testing.T) {
	f := newFake()
	f.err = &client.Error{Status: 502, RequestID: "a1b2c3d4e5f6"}
	m := keys(t, start(t, f, 120), "t")
	if !strings.Contains(screen(t, m), "(request a1b2c3d4e5f6)") {
		t.Errorf("no error in the status bar:\n%s", screen(t, m))
	}
	f.err = client.ErrUnauthorized
	if m = keys(t, m, "t"); !strings.Contains(m.status, "fluyo login") {
		t.Errorf("status %q", m.status)
	}
}

func TestNarrowOpensFullScreen(t *testing.T) {
	f := newFake()
	m := start(t, f, 80)
	if v := screen(t, m); strings.Contains(v, "Hoi Felix") {
		t.Errorf("reading pane shows below %d columns:\n%s", wide, v)
	}
	m = keys(t, m, enter)
	if v := screen(t, m); !strings.Contains(v, "hierbij de offerte.") || strings.Contains(v, "Streams") {
		t.Errorf("enter did not open the message full-screen:\n%s", v)
	}
	if m = keys(t, m, esc); m.mode != browse || !strings.Contains(screen(t, m), "Streams") {
		t.Errorf("esc did not return to the list")
	}
}

// colour matches an SGR sequence that sets a colour (30–49, 90–107, or 38/48 with a palette or RGB).
var colour = regexp.MustCompile(`\x1b\[([0-9;]*;)?(3[0-9]|4[0-9]|9[0-7]|10[0-7])(;[0-9;]*)?m`)

// TestGolden compares the wide and narrow screen with testdata; regenerate with -update.
func TestGolden(t *testing.T) {
	for _, c := range []struct {
		name string
		w    int
		keys []any
	}{{"wide", 120, nil}, {"narrow", 80, nil}, {"newsenders", 80, []any{"2"}}, {"empty", 120, []any{"4"}}, {"help", 100, []any{"?"}}} {
		v := screen(t, keys(t, start(t, newFake(), c.w), c.keys...))
		if colour.MatchString(v) {
			t.Errorf("%s: colour codes under NO_COLOR", c.name)
		}
		v = ansi.Strip(v) // bold stays without colour; the golden file holds the text
		p := "testdata/" + c.name + ".golden"
		if *update {
			if err := os.WriteFile(p, []byte(v), 0o644); err != nil { //nolint:gosec // test fixture
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(p) //nolint:gosec // test fixture
		if err != nil || string(want) != v {
			t.Errorf("%s differs from %s; run go test ./internal/tui -update and review the diff:\n%s", c.name, p, v)
		}
	}
}

func TestShortDate(t *testing.T) {
	for _, c := range []struct {
		t    time.Time
		want string
	}{
		{time.Date(2026, 12, 2, 9, 12, 0, 0, time.UTC), "09:12"},
		{time.Date(2026, 12, 1, 23, 59, 0, 0, time.UTC), "yesterday"},
		{time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC), "Mon"},
		{time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC), "25 Nov"},
		{time.Date(2025, 12, 2, 8, 0, 0, 0, time.UTC), "2 Dec 2025"},
	} {
		if got := shortDate(c.t, now); got != c.want {
			t.Errorf("%v: %q, want %q", c.t, got, c.want)
		}
	}
}

func TestPlain(t *testing.T) {
	in := "<html><style>p{}</style><body><p>Hoi &amp; dag</p><p>Tot<br>morgen</p></body></html>"
	if got := plain(in); got != "Hoi & dag\nTot\nmorgen" {
		t.Errorf("%q", got)
	}
	if got := plain("a < b and c > d"); got != "a < b and c > d" {
		t.Errorf("plain text changed: %q", got)
	}
}
