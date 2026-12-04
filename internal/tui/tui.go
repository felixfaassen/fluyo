// Package tui is `fluyo tui`: triage mail from the keyboard. It calls the Fluyo API like `fluyo mail`,
// so every action goes through the same checks and lands in the audit log.
package tui

import (
	"context"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/felixfaassen/fluyo/internal/client"
	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// API is the part of the Fluyo API client the TUI calls; *client.Client implements it.
type API interface {
	List(ctx context.Context, s mail.Stream, p mail.Page) ([]mail.Summary, []byte, error)
	Search(ctx context.Context, q mail.Query, p mail.Page) ([]mail.Summary, []byte, error)
	Read(ctx context.Context, id string) (mail.Message, []byte, error)
	Send(ctx context.Context, d mail.Draft) (string, []byte, error)
	Reply(ctx context.Context, id string, d mail.Draft) (string, []byte, error)
	Decide(ctx context.Context, sender string, d mail.Decision) error
	Pile(ctx context.Context, p mail.Stream, on bool, at time.Time, ids []string) (client.Managed, []byte, error)
	Manage(ctx context.Context, a mail.Action, ids []string, folder string) (client.Managed, []byte, error)
	Undo(ctx context.Context, before []mail.Before) error
	Folders(ctx context.Context) ([]mail.Folder, []byte, error)
}

// pageSize is how many messages of each stream the TUI loads.
// shortcut: no paging past the newest 50; load more on scroll when a stream outgrows it.
const pageSize = 50

// Run shows the TUI until the user quits; who is shown top right. Bubble Tea picks the colour
// profile from the terminal and the environment, NO_COLOR included.
func Run(ctx context.Context, api API, who string) error {
	_, err := tea.NewProgram(New(ctx, api, who, time.Now), tea.WithContext(ctx)).Run()
	return err
}

type mode int

const (
	browse mode = iota
	reading
	replying
	composing
	searching
	helping
	moving // picking the folder v moves to
)

// Model is the TUI's state.
type Model struct {
	ctx     context.Context
	api     API
	who     string
	now     func() time.Time
	w, h    int
	stream  int // index into mail.Streams
	lists   map[mail.Stream][]mail.Summary
	results []mail.Summary // search results; non-nil while they replace the list
	query   string
	cursor  int
	open    *mail.Message // the message being read
	scroll  int
	mode    mode
	prev    mode // where a draft returns to
	search  textinput.Model
	fields  []textinput.Model // compose: to, cc, subject
	body    textarea.Model    // reply and compose text
	focus   int               // compose: 0–2 a field, 3 the body
	confirm bool              // asking whether to discard the draft
	marked  map[string]bool   // s: the conversations a, d, U, v, t and p act on, by id, instead of the cursor's
	undo    []mail.Before     // what z puts back: the undo list of the last action
	folders []mail.Folder     // v: where the conversations can move
	pick    int               // v: the folder under the cursor
	moveIDs []string          // v: the conversations it moves, fixed when v was pressed
	moveOne bool              // v: pressed on an open message, so the ticks were not what it moves
	status  string
	plain   bool // no colour: labels show in brackets
}

type (
	listMsg struct {
		stream mail.Stream
		items  []mail.Summary
		err    error
		rest   []mail.Stream // the streams to load after this one
	}
	searchMsg struct {
		items []mail.Summary
		err   error
	}
	readMsg struct {
		msg mail.Message
		err error
	}
	// doneMsg reports a write; after a success the streams it changed reload, and an undo
	// list, when given, becomes what z puts back.
	doneMsg struct {
		text   string
		err    error
		reload []mail.Stream
		undo   []mail.Before
	}
	foldersMsg struct {
		items []mail.Folder
		err   error
	}
	// sentMsg reports a reply or new message; on failure the draft stays open.
	sentMsg struct{ err error }
)

// New returns the model; now is the clock for short dates.
func New(ctx context.Context, api API, who string, now func() time.Time) Model {
	s := textinput.New()
	s.Prompt = "/ "
	fields := make([]textinput.Model, 3)
	for i, p := range []string{"To:      ", "Cc:      ", "Subject: "} {
		fields[i] = textinput.New()
		fields[i].Prompt = p
	}
	b := textarea.New()
	b.ShowLineNumbers = false
	b.Prompt = ""
	b.CharLimit = 0
	return Model{ctx: ctx, api: api, who: who, now: now, lists: map[mail.Stream][]mail.Summary{},
		search: s, fields: fields, body: b, status: "Loading…"}
}

// Init loads every stream.
func (m Model) Init() tea.Cmd { return m.loadAll() }

// loadAll loads every stream, Inbox first. One at a time: Stalwart refuses an account's requests
// beyond a few at once, and the API answers those with 502.
func (m Model) loadAll() tea.Cmd { return m.load(mail.Streams...) }

// load loads the streams one after the other; each listMsg starts the next.
func (m Model) load(streams ...mail.Stream) tea.Cmd {
	if len(streams) == 0 {
		return nil
	}
	s := streams[0]
	return func() tea.Msg {
		items, _, err := m.api.List(m.ctx, s, mail.Page{Limit: pageSize})
		return listMsg{s, items, err, streams[1:]}
	}
}

// changed is the current stream and other, once: what a write can have changed.
func (m Model) changed(other mail.Stream) []mail.Stream {
	if other == "" || other == m.current() {
		return []mail.Stream{m.current()}
	}
	return []mail.Stream{m.current(), other}
}

func (m Model) current() mail.Stream { return mail.Streams[m.stream] }

// items is what the list shows: the search results or the current stream.
func (m Model) items() []mail.Summary {
	if m.results != nil {
		return m.results
	}
	return m.lists[m.current()]
}

func (m Model) selected() *mail.Summary {
	it := m.items()
	if m.cursor < 0 || m.cursor >= len(it) {
		return nil
	}
	return &it[m.cursor]
}

// in reports whether message id is in stream s, as far as the loaded list shows.
// in reports whether the conversation of it is in stream s: lists hold one item per
// conversation, and its newest message there may be another one than it.
func (m Model) in(s mail.Stream, it mail.Summary) bool {
	for _, x := range m.lists[s] {
		if x.ID == it.ID || it.ThreadID != "" && x.ThreadID == it.ThreadID {
			return true
		}
	}
	return false
}

// Update handles one event.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.ColorProfileMsg:
		m.plain = msg.Profile <= colorprofile.Ascii
		return m, nil
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.body.SetWidth(max(10, m.paneWidth()-5)) // the pane's content width, less a column for the cursor
		m.body.SetHeight(max(3, m.h-12))
		return m, nil
	case listMsg:
		next := m.load(msg.rest...)
		if msg.err != nil {
			m.status = errText(msg.err)
			return m, next
		}
		m.lists[msg.stream] = msg.items
		if msg.stream == m.current() && m.status == "Loading…" {
			m.status = ""
		}
		m.cursor = min(m.cursor, max(0, len(m.items())-1))
		return m, next
	case searchMsg:
		if msg.err != nil {
			m.status = errText(msg.err)
			return m, nil
		}
		m.results, m.cursor, m.status = msg.items, 0, ""
		if m.results == nil {
			m.results = []mail.Summary{}
		}
		return m, nil
	case readMsg:
		if msg.err != nil {
			m.status, m.mode = errText(msg.err), browse
			return m, nil
		}
		m.open, m.status = &msg.msg, ""
		return m, nil
	case doneMsg:
		if msg.err != nil {
			m.status = errText(msg.err)
			return m, nil
		}
		m.status = msg.text
		if msg.undo != nil {
			m.undo = msg.undo
		}
		return m, m.load(msg.reload...)
	case foldersMsg:
		if msg.err != nil {
			m.status = errText(msg.err)
			return m, nil
		}
		m.folders, m.pick, m.mode, m.status = moveTargets(msg.items), 0, moving, ""
		return m, nil
	case sentMsg:
		if msg.err != nil {
			m.status = errText(msg.err)
			return m, nil
		}
		m.status, m.mode = "Sent", m.prev
		m.body.Reset()
		return m, m.load(m.current())
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m Model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if k.String() == "ctrl+c" {
		return m, tea.Quit
	}
	// Fast-typed keys can arrive as one message with several characters; outside a text field
	// each is its own command.
	if r := []rune(k.Text); len(r) > 1 && (m.mode == browse || m.mode == reading) {
		var cmds []tea.Cmd
		for _, r := range r {
			next, cmd := m.key(tea.KeyPressMsg{Code: r, Text: string(r)})
			m, cmds = next.(Model), append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)
	}
	switch m.mode {
	case helping:
		m.mode = browse
		return m, nil
	case searching:
		return m.searchKey(k)
	case moving:
		return m.moveKey(k)
	case replying, composing:
		return m.draftKey(k)
	case reading:
		switch k.String() {
		case "esc":
			m.mode, m.open, m.scroll = browse, nil, 0
			return m, nil
		case "j", "down":
			m.scroll++
			return m, nil
		case "k", "up":
			m.scroll = max(0, m.scroll-1)
			return m, nil
		case "enter":
			return m, nil
		}
	}
	return m.browseKey(k)
}

func (m Model) browseKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.status = ""
	sel := m.selected()
	switch k := k.String(); k {
	case "q":
		return m, tea.Quit
	case "j", "down":
		m.cursor = min(m.cursor+1, max(0, len(m.items())-1))
	case "k", "up":
		m.cursor = max(0, m.cursor-1)
	case "tab", "shift+tab", "1", "2", "3", "4", "5", "6", "7":
		n := len(mail.Streams)
		switch k {
		case "tab":
			m.stream = (m.stream + 1) % n
		case "shift+tab":
			m.stream = (m.stream + n - 1) % n
		default:
			m.stream = int(k[0] - '1')
		}
		m.cursor, m.results, m.mode, m.open, m.marked = 0, nil, browse, nil, nil
	case "esc":
		m.results, m.cursor, m.marked = nil, 0, nil
	case "enter":
		if sel != nil {
			id := sel.ID
			m.mode, m.open, m.scroll, m.status = reading, nil, 0, "Loading…"
			return m, func() tea.Msg {
				msg, _, err := m.api.Read(m.ctx, id)
				return readMsg{msg, err}
			}
		}
	case "r":
		if sel != nil {
			m.prev, m.mode, m.confirm = m.mode, replying, false
			if m.open == nil || m.open.ID != sel.ID {
				m.open = &mail.Message{Summary: *sel}
			}
			m.body.Reset()
			return m, m.body.Focus()
		}
	case "c":
		m.prev, m.mode, m.confirm, m.focus = m.mode, composing, false, 0
		for i := range m.fields {
			m.fields[i].Reset()
			m.fields[i].Blur()
		}
		m.body.Reset()
		m.body.Blur()
		return m, m.fields[0].Focus()
	case "t", "p":
		if ids := m.targets(); len(ids) > 0 {
			s := mail.ToReply
			if k == "p" {
				s = mail.Keep
			}
			// On the pile unless every target is on it already: then t and p take them off.
			on := false
			for _, id := range ids {
				it := mail.Summary{ID: id}
				if m.open != nil && m.open.ID == id {
					it = m.open.Summary
				}
				for _, x := range m.items() {
					if x.ID == id {
						it = x
					}
				}
				on = on || !m.in(s, it)
			}
			if m.mode != reading {
				m.marked = nil
			}
			return m, m.pile(s, on, ids)
		}
	case "y", "u", "e", "x":
		if sel != nil && m.current() == mail.NewSenders && m.results == nil && len(sel.From) > 0 {
			d := map[string]mail.Decision{"y": mail.DecideIn, "u": mail.DecideUpdates, "e": mail.DecideReceipts, "x": mail.DecideBlock}[k]
			to := map[mail.Decision]string{mail.DecideIn: "Inbox", mail.DecideUpdates: "Updates", mail.DecideReceipts: "Receipts", mail.DecideBlock: "blocked"}[d]
			sender := sel.From[0].Email
			// A blocked sender's mail goes to the trash, which has no stream.
			reload := m.changed(map[mail.Decision]mail.Stream{mail.DecideIn: mail.Inbox, mail.DecideUpdates: mail.Updates, mail.DecideReceipts: mail.Receipts}[d])
			return m, func() tea.Msg {
				return doneMsg{text: fmt.Sprintf("%s: %s", sender, to), err: m.api.Decide(m.ctx, sender, d), reload: reload}
			}
		}
	case "a", "d", "U":
		if ids := m.targets(); len(ids) > 0 {
			a := map[string]mail.Action{"a": mail.Archive, "d": mail.Delete, "U": mail.Unread}[k]
			// From an open message, back to the list: the next conversation takes its place. The ticks
			// stay for later when the action was on the open message.
			if m.mode != reading {
				m.marked = nil
			}
			m.mode, m.open = browse, nil
			return m, m.manage(a, ids, mail.Folder{})
		}
	case "v":
		if m.moveIDs, m.moveOne = m.targets(), m.mode == reading; len(m.moveIDs) > 0 {
			m.status = "Loading…"
			return m, func() tea.Msg {
				items, _, err := m.api.Folders(m.ctx)
				return foldersMsg{items, err}
			}
		}
	case "s":
		if sel != nil {
			if m.marked == nil {
				m.marked = map[string]bool{}
			}
			if m.marked[sel.ID] = !m.marked[sel.ID]; !m.marked[sel.ID] {
				delete(m.marked, sel.ID)
			}
		}
	case "z":
		if m.undo == nil {
			m.status = "Nothing to undo"
			break
		}
		before := m.undo
		m.undo = nil
		return m, func() tea.Msg {
			return doneMsg{text: "Back as it was", err: m.api.Undo(m.ctx, before), reload: mail.Streams}
		}
	case "/":
		m.mode = searching
		m.search.Reset()
		return m, m.search.Focus()
	case "R":
		m.status = "Loading…"
		return m, m.loadAll()
	case "?":
		m.mode = helping
	}
	return m, nil
}

// targets is what a, d, U, v, t and p act on: the open message while one is read, else the conversations
// ticked with s in the list, else the one under the cursor.
func (m Model) targets() []string {
	if m.mode == reading && m.open != nil {
		return []string{m.open.ID}
	}
	var ids []string
	for _, it := range m.items() {
		if m.marked[it.ID] {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 {
		if sel := m.selected(); sel != nil {
			ids = []string{sel.ID}
		}
	}
	return ids
}

// manage runs action a on the conversations of ids; every stream reloads, as a conversation can
// leave several, and z can put them back.
func (m Model) manage(a mail.Action, ids []string, f mail.Folder) tea.Cmd {
	return func() tea.Msg {
		res, _, err := m.api.Manage(m.ctx, a, ids, f.ID)
		if err != nil {
			return doneMsg{err: err}
		}
		done := 0
		for _, r := range res.Results {
			if r.Error == "" {
				done++
			}
		}
		return doneMsg{text: doneText(a, done, len(res.Results)-done, f.Name), reload: mail.Streams, undo: res.Undo}
	}
}

// pile puts the conversations of ids on pile s or takes them off; z can undo it.
func (m Model) pile(s mail.Stream, on bool, ids []string) tea.Cmd {
	reload := m.changed(s)
	return func() tea.Msg {
		res, _, err := m.api.Pile(m.ctx, s, on, time.Time{}, ids)
		if err != nil {
			return doneMsg{err: err}
		}
		done := 0
		for _, r := range res.Results {
			if r.Error == "" {
				done++
			}
		}
		n := "1 conversation"
		if done != 1 {
			n = fmt.Sprintf("%d conversations", done)
		}
		name := map[mail.Stream]string{mail.ToReply: "To reply", mail.Keep: "Keep"}[s]
		text := "Added " + n + " to " + name
		if !on {
			text = "Took " + n + " out of " + name
		}
		if failed := len(res.Results) - done; failed > 0 {
			text += fmt.Sprintf("; %d could not be changed", failed)
		}
		return doneMsg{text: text + " · z undoes", reload: reload, undo: res.Undo}
	}
}

// doneText is the status after an action: "Archived 2 conversations · z undoes".
func doneText(a mail.Action, done, failed int, folder string) string {
	n := "1 conversation"
	if done != 1 {
		n = fmt.Sprintf("%d conversations", done)
	}
	s := map[mail.Action]string{mail.Archive: "Archived " + n, mail.Delete: "Moved " + n + " to the trash",
		mail.Unread: "Marked " + n + " unread", mail.Move: "Moved " + n + " to " + folder}[a]
	if failed > 0 {
		s += fmt.Sprintf("; %d could not be changed", failed)
	}
	return s + " · z undoes"
}

// moveTargets is where v can move to, as the web app's Move to: the Inbox and the Archive, then
// the folders people made.
func moveTargets(all []mail.Folder) []mail.Folder {
	var out []mail.Folder
	for _, role := range []string{"inbox", "archive", ""} {
		for _, f := range all {
			if f.Role == role {
				out = append(out, f)
			}
		}
	}
	return out
}

// moveKey handles keys while picking a folder: j/k choose, ↵ moves, esc cancels.
func (m Model) moveKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "j", "down":
		m.pick = min(m.pick+1, max(0, len(m.folders)-1))
	case "k", "up":
		m.pick = max(0, m.pick-1)
	case "esc":
		m.mode = browse
	case "enter":
		ids := m.moveIDs
		if !m.moveOne {
			m.marked = nil // the ticks were what moved
		}
		m.mode, m.open = browse, nil
		if m.pick < len(m.folders) && len(ids) > 0 {
			f := m.folders[m.pick]
			return m, m.manage(mail.Move, ids, f)
		}
	}
	return m, nil
}

func (m Model) searchKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.mode = browse
		m.search.Blur()
		return m, nil
	case "enter":
		q := strings.TrimSpace(m.search.Value())
		m.mode, m.query = browse, q
		m.search.Blur()
		if q == "" {
			m.results = nil
			return m, nil
		}
		m.status = "Searching…"
		return m, func() tea.Msg {
			items, _, err := m.api.Search(m.ctx, mail.Query{Text: q}, mail.Page{Limit: pageSize})
			return searchMsg{items, err}
		}
	}
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(k)
	return m, cmd
}

// draftKey handles keys while writing a reply or a new message.
func (m Model) draftKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.confirm {
		m.confirm, m.status = false, ""
		if k.String() == "y" {
			m.body.Reset()
			m.mode = m.prev
		}
		return m, nil
	}
	switch k.String() {
	case "esc":
		if m.typed() {
			m.confirm, m.status = true, "Discard this draft? y discards, any other key keeps writing"
			return m, nil
		}
		m.mode = m.prev
		return m, nil
	case "ctrl+s":
		return m.send()
	case "tab", "shift+tab":
		if m.mode == composing {
			d := 1
			if k.String() == "shift+tab" {
				d = 3
			}
			return m, m.focusField((m.focus + d) % 4)
		}
	}
	var cmd tea.Cmd
	if m.mode == composing && m.focus < 3 {
		m.fields[m.focus], cmd = m.fields[m.focus].Update(k)
	} else {
		m.body, cmd = m.body.Update(k)
	}
	return m, cmd
}

func (m *Model) focusField(i int) tea.Cmd {
	m.focus = i
	for j := range m.fields {
		m.fields[j].Blur()
	}
	m.body.Blur()
	if i == 3 {
		return m.body.Focus()
	}
	return m.fields[i].Focus()
}

// typed reports whether the draft holds any text, so leaving it asks first.
func (m Model) typed() bool {
	if strings.TrimSpace(m.body.Value()) != "" {
		return true
	}
	for _, f := range m.fields {
		if m.mode == composing && strings.TrimSpace(f.Value()) != "" {
			return true
		}
	}
	return false
}

func (m Model) send() (tea.Model, tea.Cmd) {
	text := m.body.Value()
	if m.mode == replying {
		if strings.TrimSpace(text) == "" {
			m.status = "Write a reply first"
			return m, nil
		}
		id := m.open.ID
		m.status = "Sending…"
		return m, func() tea.Msg {
			_, _, err := m.api.Reply(m.ctx, id, mail.Draft{Text: text})
			return sentMsg{err}
		}
	}
	to, err := addrs(m.fields[0].Value())
	if err != nil || len(to) == 0 {
		m.status = "To needs at least one valid address"
		return m, nil
	}
	cc, err := addrs(m.fields[1].Value())
	if err != nil {
		m.status = "Cc has an address that is not valid"
		return m, nil
	}
	subject := strings.TrimSpace(m.fields[2].Value())
	if subject == "" {
		m.status = "Subject is empty"
		return m, nil
	}
	m.status = "Sending…"
	return m, func() tea.Msg {
		_, _, err := m.api.Send(m.ctx, mail.Draft{To: to, Cc: cc, Subject: subject, Text: text})
		return sentMsg{err}
	}
}

// addrs parses a comma-separated address list; empty is no addresses.
func addrs(s string) ([]jmap.Address, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	l, err := netmail.ParseAddressList(s)
	if err != nil {
		return nil, err
	}
	out := make([]jmap.Address, len(l))
	for i, a := range l {
		out[i] = jmap.Address{Name: a.Name, Email: a.Address}
	}
	return out, nil
}

// errText is an error for the status bar; an API error ends with its request id.
func errText(err error) string {
	if errors.Is(err, client.ErrUnauthorized) {
		return "Session expired: quit and run `fluyo login`"
	}
	return "Error: " + err.Error()
}
