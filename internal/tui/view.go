package tui

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/mail"
)

// wide is the width from which the reading pane shows beside the list.
const wide = 100

const streamsWidth = 19

var (
	accent    = lipgloss.NewStyle().Foreground(lipgloss.Color("#2B5F7A")).Bold(true)
	quiet     = lipgloss.NewStyle().Foreground(lipgloss.Color("#8A8F8C"))
	bold      = lipgloss.NewStyle().Bold(true)
	pillReply = lipgloss.NewStyle().Foreground(lipgloss.Color("#24506A")).Background(lipgloss.Color("#DCE7EC")).Padding(0, 1)
	pillKeep  = lipgloss.NewStyle().Foreground(lipgloss.Color("#3F4643")).Background(lipgloss.Color("#ECEDE9")).Padding(0, 1)
)

var names = map[mail.Stream]string{mail.Inbox: "Inbox", mail.NewSenders: "New senders", mail.Updates: "Updates",
	mail.Receipts: "Receipts", mail.ToReply: "To reply", mail.Keep: "Keep", mail.Remind: "Remind me"}

var empty = map[mail.Stream]string{
	mail.Inbox:      "Nothing here. Enjoy the quiet.",
	mail.NewSenders: "No new senders waiting.",
	mail.Updates:    "No updates right now.",
	mail.Receipts:   "No receipts yet.",
	mail.ToReply:    "Nothing to reply to. Well done.",
	mail.Keep:       "Nothing kept yet.",
	mail.Remind:     "No reminders waiting.",
}

// View renders the screen on the alternate screen.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	if m.w == 0 {
		return ""
	}
	h := max(3, m.h-2)
	title := names[m.current()]
	if m.results != nil {
		title = "Search: " + m.query
	}
	head := " fluyo · " + title
	head += strings.Repeat(" ", max(1, m.w-ansi.StringWidth(head)-ansi.StringWidth(m.who)-1)) + quiet.Render(m.who)

	var body string
	switch {
	case m.mode == helping:
		body = box("Keys", helpLines, m.w, h)
	case m.mode == moving:
		body = box("Move to · ↵ moves · esc cancels", m.folderLines(), m.w, h)
	case m.w < wide && m.mode != browse && m.mode != searching:
		body = box("", m.pane(m.w-4, h-2), m.w, h)
	case m.w < wide:
		body = lipgloss.JoinHorizontal(lipgloss.Top, m.streamsBox(h), m.listBox(m.w-streamsWidth, h))
	default:
		pw := m.paneWidth()
		body = lipgloss.JoinHorizontal(lipgloss.Top, m.streamsBox(h), m.listBox(m.w-streamsWidth-pw, h), box("", m.pane(pw-4, h-2), pw, h))
	}
	return head + "\n" + body + "\n" + m.footer()
}

// paneWidth is the width of the reading pane, or the whole screen when it is folded away.
func (m Model) paneWidth() int {
	if m.w < wide {
		return m.w
	}
	return (m.w - streamsWidth) * 2 / 5
}

func (m Model) footer() string {
	var s string
	switch {
	case m.mode == searching:
		s = m.search.View()
	case m.status != "":
		s = " " + m.status
	default:
		s = " " + quiet.Render(m.hints())
	}
	return ansi.Truncate(s, m.w, "…")
}

func (m Model) hints() string {
	switch {
	case m.mode == replying:
		return "ctrl+s send · esc cancel"
	case m.mode == composing:
		return "tab next field · ctrl+s send · esc cancel"
	case m.mode == reading:
		return "esc back · j/k scroll · r reply · t to reply · p keep · a archive · d delete · ? help"
	case m.current() == mail.NewSenders && m.results == nil:
		return "y inbox · u updates · e receipts · x block · j/k move · ↵ open · ? help"
	}
	return "j/k move · ↵ open · r reply · a archive · d delete · s select · z undo · ? help"
}

// folderLines lists where v moves to, with the cursor on one.
func (m Model) folderLines() []string {
	lines := make([]string, len(m.folders))
	for i, f := range m.folders {
		if i == m.pick {
			lines[i] = accent.Render("▸ " + f.Name)
		} else {
			lines[i] = "  " + f.Name
		}
	}
	return lines
}

var helpLines = []string{
	"j/k ↓/↑       move; scroll a message",
	"tab ⇧tab 1–7  switch stream",
	"↵             open the message",
	"esc           back; end a search",
	"r             reply; ctrl+s sends",
	"c             new message; ctrl+s sends",
	"t             add to or take out of To reply",
	"p             add to or take out of Keep",
	"a d U         archive, delete, mark unread",
	"v             move to a folder",
	"s             select, for actions on several",
	"z             undo the last action",
	"y u e x       New senders: Inbox, Updates, Receipts, block",
	"/             search all mail",
	"R             refresh",
	"?             this help; any key closes it",
	"q, ctrl+c     quit",
}

func (m Model) streamsBox(h int) string {
	lines := make([]string, len(mail.Streams))
	for i, s := range mail.Streams {
		n := ""
		if l, ok := m.lists[s]; ok {
			n = fmt.Sprint(len(l))
			if len(l) >= pageSize {
				n += "+"
			}
		}
		marker := "  "
		if i == m.stream {
			marker = "▸ "
		}
		line := fmt.Sprintf("%s%-*s%*s", marker, streamsWidth-6-len(n), names[s], len(n), n)
		if i == m.stream {
			line = accent.Render(line)
		}
		lines[i] = line
	}
	return box("Streams", lines, streamsWidth, h)
}

func (m Model) listBox(w, h int) string {
	title := names[m.current()]
	if m.results != nil {
		title = "Search"
	}
	items, inner := m.items(), w-4
	var lines []string
	switch _, loaded := m.lists[m.current()]; {
	case m.results != nil && len(items) == 0:
		lines = []string{"", "No messages match “" + m.query + "”."}
	case m.results == nil && !loaded:
		lines = []string{"", quiet.Render("Loading…")}
	case len(items) == 0:
		lines = []string{"", empty[m.current()]}
	}
	// Keep the cursor on screen.
	first := max(0, m.cursor-(h-3))
	for i := first; i < len(items) && i < first+h-2; i++ {
		lines = append(lines, m.row(items[i], i == m.cursor, inner))
	}
	return box(title, lines, w, h)
}

func (m Model) row(it mail.Summary, sel bool, w int) string {
	marker := []rune("  ")
	if sel {
		marker[0] = '▸'
	}
	if m.marked[it.ID] {
		marker[1] = '✓'
	}
	fw := min(18, w/4)
	who := sender(it.From)
	if len(it.Participants) > 0 { // a conversation: everyone who wrote in it
		who = firstNames(it.Participants)
	}
	from := ansi.Truncate(who, fw, "…")
	from += strings.Repeat(" ", fw+1-ansi.StringWidth(from))
	if it.Unread {
		from = bold.Render(from)
	}
	pills := ""
	if m.in(mail.ToReply, it) && m.current() != mail.ToReply {
		pills += m.pill(pillReply, "To reply") + " "
	}
	if m.in(mail.Keep, it) && m.current() != mail.Keep {
		pills += m.pill(pillKeep, "Keep") + " "
	}
	date := shortDate(it.ReceivedAt, m.now())
	subject := it.Subject
	if it.Count > 1 {
		subject = fmt.Sprintf("%s (%d)", subject, it.Count)
	}
	left := ansi.Truncate(string(marker)+from+pills+subject, max(0, w-len(date)-1), "…")
	line := left + strings.Repeat(" ", max(1, w-ansi.StringWidth(left)-len(date))) + quiet.Render(date)
	if sel {
		line = accent.Render(ansi.Strip(line))
	}
	return line
}

// pill is a status label: coloured, or in brackets without colour.
func (m Model) pill(st lipgloss.Style, s string) string {
	if m.plain {
		return "[" + s + "]"
	}
	return st.Render(s)
}

// pane is the content of the reading pane, w wide and h high.
func (m Model) pane(w, h int) []string {
	var lines []string
	switch m.mode {
	case composing:
		for _, f := range m.fields {
			lines = append(lines, f.View())
		}
		return append(append(lines, ""), strings.Split(m.body.View(), "\n")...)
	case replying:
		lines = []string{bold.Render("Reply to " + sender(m.open.From)), quiet.Render("Re: " + strings.TrimPrefix(m.open.Subject, "Re: ")), ""}
		return append(lines, strings.Split(m.body.View(), "\n")...)
	case reading:
		if m.open == nil {
			return []string{quiet.Render("Loading…")}
		}
		lines = header(m.open.Summary, m.now())
		if to := addrList(m.open.To); to != "" {
			lines = append(lines, quiet.Render("To "+to))
		}
		if cc := addrList(m.open.Cc); cc != "" {
			lines = append(lines, quiet.Render("Cc "+cc))
		}
		body := strings.Split(ansi.Wrap(plain(m.open.Text), w, ""), "\n")
		lines = append(lines, "")
		start := min(m.scroll, max(0, len(body)-(h-len(lines))))
		return append(lines, body[max(0, start):]...)
	}
	sel := m.selected()
	if sel == nil {
		return nil
	}
	lines = header(*sel, m.now())
	return append(append(lines, ""), strings.Split(ansi.Wrap(sel.Preview, w, ""), "\n")...)
}

func header(s mail.Summary, now time.Time) []string {
	date := s.ReceivedAt.In(now.Location()).Format("2 Jan 15:04")
	return []string{bold.Render(sender(s.From)), s.Subject, quiet.Render(date)}
}

// firstNames is the first names in l, or the address where a name is missing, comma-separated.
func firstNames(l []jmap.Address) string {
	s := make([]string, len(l))
	for i, a := range l {
		s[i], _, _ = strings.Cut(sender([]jmap.Address{a}), " ")
	}
	return strings.Join(s, ", ")
}

func sender(l []jmap.Address) string {
	if len(l) == 0 {
		return "(no sender)"
	}
	if l[0].Name != "" {
		return l[0].Name
	}
	return l[0].Email
}

func addrList(l []jmap.Address) string {
	s := make([]string, len(l))
	for i, a := range l {
		s[i] = a.Email
	}
	return strings.Join(s, ", ")
}

// shortDate is the time today, "yesterday", the weekday within a week, else the day and month.
func shortDate(t, now time.Time) string {
	t = t.In(now.Location())
	day := func(x time.Time) time.Time { y, m, d := x.Date(); return time.Date(y, m, d, 0, 0, 0, 0, x.Location()) }
	days := int(day(now).Sub(day(t)).Hours() / 24)
	switch {
	case days == 0:
		return t.Format("15:04")
	case days == 1:
		return "yesterday"
	case days > 1 && days < 7:
		return t.Format("Mon")
	case t.Year() == now.Year():
		return t.Format("2 Jan")
	}
	return t.Format("2 Jan 2006")
}

var (
	tagRe   = regexp.MustCompile(`(?is)<(script|style)\b.*?</(script|style)>|<[^>]*>`)
	breakRe = regexp.MustCompile(`(?i)<br\s*/?>|</(p|div|li|tr|h[1-6])>`)
	blankRe = regexp.MustCompile(`\n[ \t]*(\n[ \t]*)+\n`)
	htmlRe  = regexp.MustCompile(`(?i)<(html|body|div|p|br|table)\b`)
)

// plain returns text as is, or HTML turned into text when the message has only an HTML body.
func plain(s string) string {
	if !htmlRe.MatchString(s) {
		return s
	}
	s = breakRe.ReplaceAllString(s, "\n")
	s = html.UnescapeString(tagRe.ReplaceAllString(s, ""))
	return strings.TrimSpace(blankRe.ReplaceAllString(s, "\n\n"))
}

// box draws lines in a rounded border w wide and h high, with title in the top edge and a space
// on either side of the lines, so they get w-4 columns.
func box(title string, lines []string, w, h int) string {
	inner := max(0, w-2)
	top := strings.Repeat("─", inner)
	if title != "" {
		t := ansi.Truncate(" "+title+" ", max(0, inner-1), "…")
		top = "─" + t + strings.Repeat("─", max(0, inner-1-ansi.StringWidth(t)))
	}
	var b strings.Builder
	b.WriteString(quiet.Render("╭"+top+"╮") + "\n")
	for i := range max(0, h-2) {
		l := ""
		if i < len(lines) {
			l = ansi.Truncate(lines[i], max(0, inner-2), "…")
		}
		b.WriteString(quiet.Render("│") + " " + l + strings.Repeat(" ", max(0, inner-1-ansi.StringWidth(l))) + quiet.Render("│") + "\n")
	}
	b.WriteString(quiet.Render("╰" + strings.Repeat("─", inner) + "╯"))
	return b.String()
}
