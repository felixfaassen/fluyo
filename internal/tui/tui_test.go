package tui

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/felixfaassen/fluyo/internal/client"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

var update = flag.Bool("update", false, "rewrite the golden screens")

func TestMain(m *testing.M) {
	lipgloss.SetColorProfile(termenv.Ascii) // as under NO_COLOR
	os.Exit(m.Run())
}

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

func (f *fakeAPI) Search(_ context.Context, q string, _ mail.Page) ([]mail.Summary, []byte, error) {
	f.calls = append(f.calls, "search "+q)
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

func (f *fakeAPI) ToReply(_ context.Context, id string, on bool) error {
	f.calls = append(f.calls, fmt.Sprintf("toreply %s %v", id, on))
	return f.err
}

func (f *fakeAPI) Keep(_ context.Context, id string, on bool) error {
	f.calls = append(f.calls, fmt.Sprintf("keep %s %v", id, on))
	return f.err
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
		case listMsg, searchMsg, readMsg, doneMsg, sentMsg:
			m = step(t, m, out)
		}
	case <-time.After(50 * time.Millisecond):
	}
	return m
}

func keys(t *testing.T, m Model, ks ...any) Model {
	t.Helper()
	for _, k := range ks {
		switch k := k.(type) {
		case string:
			m = step(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		case tea.KeyType:
			m = step(t, m, tea.KeyMsg{Type: k})
		}
	}
	return m
}

func start(t *testing.T, f *fakeAPI, w int) Model {
	t.Helper()
	m := New(context.Background(), f, "fluyo.local", func() time.Time { return now })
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
	// A held key arrives as several runes in one message.
	if m = keys(t, m, "kk"); m.cursor != 0 {
		t.Errorf("cursor %d after kk, want 0", m.cursor)
	}
	for _, c := range []struct {
		key  any
		want mail.Stream
	}{{tea.KeyTab, mail.NewSenders}, {"6", mail.Keep}, {tea.KeyTab, mail.Inbox}, {tea.KeyShiftTab, mail.Keep}, {"1", mail.Inbox}} {
		if m = keys(t, m, c.key); m.current() != c.want || m.cursor != 0 {
			t.Errorf("after %v: stream %s cursor %d, want %s 0", c.key, m.current(), m.cursor, c.want)
		}
	}
}

func TestDecisions(t *testing.T) {
	f := newFake()
	m := keys(t, start(t, f, 120), "2")
	for k, d := range map[string]mail.Decision{"y": mail.DecideIn, "u": mail.DecideUpdates, "e": mail.DecideReceipts, "x": mail.DecideBlock} {
		m = keys(t, m, k)
		if got := strings.Join(f.calls, ","); !strings.HasPrefix(got, "decide news@shop.example "+string(d)) || !strings.Contains(got, "list newsenders") {
			t.Errorf("%s: calls %s, want the decision %s and a refresh", k, got, d)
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
	m = keys(t, m, "t", "j", "t", "j", "p", "k", "k", "p")
	want := "toreply a1 true,toreply j1 false,keep m1 false,keep a1 true"
	if got := strings.Join(f.writes(), ","); got != want {
		t.Errorf("calls %s, want %s", got, want)
	}
	if m.status != "Added to Keep" {
		t.Errorf("status %q", m.status)
	}
}

func TestReply(t *testing.T) {
	f := newFake()
	m := keys(t, start(t, f, 120), "r", "Dank je")
	if m.mode != replying {
		t.Fatalf("mode %d, want replying", m.mode)
	}
	// esc asks first when text was typed; any key but y keeps writing.
	m = keys(t, m, tea.KeyEsc, "n")
	if m.mode != replying || m.body.Value() != "Dank je" {
		t.Fatalf("draft lost: mode %d, %q", m.mode, m.body.Value())
	}
	// A failed send keeps the draft.
	f.err = errors.New("boom (HTTP 502)")
	if m = keys(t, m, tea.KeyCtrlS); m.mode != replying || !strings.Contains(m.status, "HTTP 502") {
		t.Fatalf("after a failed send: mode %d, status %q", m.mode, m.status)
	}
	f.err = nil
	m = keys(t, m, tea.KeyCtrlS)
	if got := strings.Join(f.writes(), ","); got != `reply a1 "Dank je",reply a1 "Dank je"` || m.mode != browse || m.status != "Sent" {
		t.Errorf("calls %s, mode %d, status %q", got, m.mode, m.status)
	}
	m = keys(t, m, "r", "weg", tea.KeyEsc, "y")
	if m.mode != browse || len(f.writes()) != 0 {
		t.Errorf("discard: mode %d", m.mode)
	}
}

func TestCompose(t *testing.T) {
	f := newFake()
	m := keys(t, start(t, f, 120), "c", "Alma <alma@example.com>", tea.KeyTab, "bob@example.com", tea.KeyTab, "Lunch", tea.KeyTab, "Noon?", tea.KeyCtrlS)
	want := `send alma@example.com bob@example.com "Lunch" "Noon?"`
	if got := strings.Join(f.writes(), ","); got != want || m.mode != browse {
		t.Errorf("calls %s, mode %d", got, m.mode)
	}
	if m = keys(t, m, "c", "not an address", tea.KeyCtrlS); m.status != "To needs at least one valid address" || len(f.writes()) != 0 {
		t.Errorf("bad To: status %q", m.status)
	}
}

func TestSearch(t *testing.T) {
	f := newFake()
	m := keys(t, start(t, f, 120), "/", "contract", tea.KeyEnter)
	if got := f.writes(); len(got) != 1 || got[0] != "search contract" || len(m.items()) != 1 || m.items()[0].ID != "m1" {
		t.Fatalf("calls %v, items %v", got, m.items())
	}
	if m = keys(t, m, tea.KeyEsc); m.results != nil || len(m.items()) != 4 {
		t.Errorf("esc kept the results")
	}
}

func TestErrorInStatusBar(t *testing.T) {
	f := newFake()
	f.err = errors.New("Stalwart is down (HTTP 502)")
	m := keys(t, start(t, f, 120), "t")
	if !strings.Contains(m.View(), "Error: Stalwart is down (HTTP 502)") {
		t.Errorf("no error in the status bar:\n%s", m.View())
	}
	f.err = client.ErrUnauthorized
	if m = keys(t, m, "t"); !strings.Contains(m.status, "fluyo login") {
		t.Errorf("status %q", m.status)
	}
}

func TestNarrowOpensFullScreen(t *testing.T) {
	f := newFake()
	m := start(t, f, 80)
	if v := m.View(); strings.Contains(v, "Hoi Felix") {
		t.Errorf("reading pane shows below %d columns:\n%s", wide, v)
	}
	m = keys(t, m, tea.KeyEnter)
	if v := m.View(); !strings.Contains(v, "hierbij de offerte.") || strings.Contains(v, "Streams") {
		t.Errorf("enter did not open the message full-screen:\n%s", v)
	}
	if m = keys(t, m, tea.KeyEsc); m.mode != browse || !strings.Contains(m.View(), "Streams") {
		t.Errorf("esc did not return to the list")
	}
}

// TestGolden compares the wide and narrow screen with testdata; regenerate with -update.
func TestGolden(t *testing.T) {
	for _, c := range []struct {
		name string
		w    int
		keys []any
	}{{"wide", 120, nil}, {"narrow", 80, nil}, {"newsenders", 80, []any{"2"}}, {"empty", 120, []any{"4"}}, {"help", 100, []any{"?"}}} {
		v := keys(t, start(t, newFake(), c.w), c.keys...).View()
		if strings.Contains(v, "\x1b") {
			t.Errorf("%s: escape codes without colour", c.name)
		}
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
