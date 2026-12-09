package mail

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
)

// SplitVersion numbers the rules below. A stored split with another version is split again, so a
// change to the rules reaches mail that arrived before it: raise it with every such change.
const SplitVersion = 1

// Split is a newsletter cut into its stories, as stored on arrival.
type Split struct {
	Version int          `json:"version"`
	Remote  bool         `json:"remote"` // the message has pictures on the web
	Stories []SplitStory `json:"stories"`
	Alma    string       `json:"alma,omitempty"` // the model that tidied it; empty while Alma has not seen it
}

// SplitStory is one story as found in the message. Picture is "cid:<content id>" for a picture of
// the message itself or an https URL for one on the web; Text is a fragment of safe HTML.
type SplitStory struct {
	Title   string `json:"title"`
	Lead    string `json:"lead"`
	Text    string `json:"text"`
	Picture string `json:"picture,omitempty"`
	Link    string `json:"link,omitempty"`
	Whole   bool   `json:"whole,omitempty"` // nothing split: the story is the whole message in its own layout
	Plain   bool   `json:"plain,omitempty"` // a plain-text message
	// LeadByAlma: Alma wrote the lead, as plain text, for a story that had none.
	LeadByAlma bool `json:"leadByAlma,omitempty"`
}

const (
	maxTitle = 200
	maxLead  = 280
	// longText is the length from which text before the first story heading counts as a story of
	// its own, not as a masthead or a line under the logo.
	longText = 80
)

// A text block with one of these is a footer or a mail-client line: it is left out of every story.
var footerWords = regexp.MustCompile(`(?i)unsubscribe|uitschrijven|afmelden|view (this|it|the) (e-?mail|newsletter|message)|in (your|je) browser|you (get|receive) this|je ontvangt deze|manage (your )?preferences|update your preferences|privacy (policy|statement)`)

// block is one piece of a newsletter, in reading order.
type block struct {
	kind  string // "h", "text", "list", "table", "pic"
	level int    // heading level
	plain string // text, whitespace folded
	html  string // safe HTML for text, list and table
	src   string // picture: cid:… or https URL
	w, h  int
	links []string
}

// splitter walks a parsed message into blocks.
type splitter struct {
	cids   map[string]bool
	remote bool
	blocks []block
	run    inline // the inline content not yet in a block
}

// splitHTML cuts a newsletter's HTML into stories: at its headings, else at repeated cards of a
// picture, a title and a link. When neither is there it is one whole story with the subject as
// its title. cids are the content ids of the pictures the message carries.
func splitHTML(src, subject string, cids map[string]bool) Split {
	root, err := xhtml.Parse(strings.NewReader(src))
	sp := Split{Version: SplitVersion}
	if err != nil {
		return whole(sp, subject, "")
	}
	s := &splitter{cids: cids}
	if cards := s.cards(root); len(cards) >= 2 {
		sp.Remote = s.remote
		sp.Stories = cards
		return sp
	}
	s.remote = false
	s.walk(root)
	s.flush()
	sp.Remote = s.remote
	if stories := s.stories(); len(stories) > 0 {
		sp.Stories = stories
		return sp
	}
	lead := ""
	for _, b := range s.blocks {
		if b.kind == "text" && len(b.plain) >= longText {
			lead = b.plain
			break
		}
	}
	return whole(sp, subject, lead)
}

func whole(sp Split, subject, lead string) Split {
	sp.Stories = []SplitStory{{Title: clip(subject, maxTitle), Lead: clip(lead, maxLead), Whole: true}}
	return sp
}

// splitPlain makes a plain-text message one story: the subject is its title, its first paragraph
// of some length its lead.
func splitPlain(text, subject string) Split {
	paras := strings.Split(strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n"), "\n\n")
	var b strings.Builder
	lead := ""
	for _, p := range paras {
		p = strings.TrimRight(p, " \t\n")
		if strings.TrimSpace(p) == "" {
			continue
		}
		if lead == "" && len(strings.TrimSpace(p)) >= 40 {
			lead = strings.Join(strings.Fields(p), " ")
		}
		b.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(p), "\n", "<br>") + "</p>")
	}
	return Split{Version: SplitVersion, Stories: []SplitStory{{
		Title: clip(subject, maxTitle), Lead: clip(lead, maxLead), Text: b.String(), Plain: true,
	}}}
}

// stories groups the blocks into stories at the heading level used most.
func (s *splitter) stories() []SplitStory {
	count := map[int]int{}
	for _, b := range s.blocks {
		if b.kind == "h" {
			count[b.level]++
		}
	}
	level := 0
	for l := 1; l <= 6; l++ {
		if count[l] > count[level] {
			level = l
		}
	}
	if level == 0 {
		return nil
	}
	var out []SplitStory
	var cur *storyBuilder
	var pending string // a picture above the first story, such as a hero
	var pre []block    // what comes before the first story heading
	for _, b := range s.blocks {
		if b.kind == "h" && b.level == level {
			if cur != nil {
				out = append(out, cur.done())
			}
			cur = &storyBuilder{title: b.plain}
			continue
		}
		if cur == nil {
			pre = append(pre, b)
			continue
		}
		cur.add(b)
	}
	if cur != nil {
		out = append(out, cur.done())
	}
	// Text before the first heading: a long paragraph is a story of its own, titled by its first
	// sentence; a masthead or a line under the logo is left out. Its picture goes to the first story.
	var intro *storyBuilder
	for _, b := range pre {
		switch {
		case b.kind == "pic" && pending == "" && !logo(b):
			pending = b.src
		case intro == nil && b.kind == "text" && len(b.plain) >= longText:
			title, rest := firstSentence(b.plain)
			intro = &storyBuilder{title: title, lead: rest}
			intro.text.WriteString("<p>" + b.html + "</p>")
			intro.links = append(intro.links, b.links...)
		case intro != nil:
			intro.add(b)
		}
	}
	if intro != nil {
		out = append([]SplitStory{intro.done()}, out...)
	}
	if pending != "" && len(out) > 0 {
		out[0].Picture = pending
	}
	return out
}

type storyBuilder struct {
	title, lead string
	text        strings.Builder
	picture     string
	links       []string
}

func (b *storyBuilder) add(x block) {
	switch x.kind {
	case "pic":
		// shortcut: a story keeps its first picture only; a later one is left out of its text.
		if b.picture == "" && !logo(x) {
			b.picture = x.src
		}
		return
	case "h":
		b.text.WriteString("<h3>" + html.EscapeString(x.plain) + "</h3>")
	case "text":
		if b.lead == "" {
			b.lead = x.plain
		}
		b.text.WriteString("<p>" + x.html + "</p>")
	case "list", "table":
		b.text.WriteString(x.html)
	}
	b.links = append(b.links, x.links...)
}

func (b *storyBuilder) done() SplitStory {
	st := SplitStory{Title: clip(b.title, maxTitle), Lead: clip(b.lead, maxLead), Text: b.text.String(), Picture: b.picture}
	for _, l := range b.links {
		if isRemote(l) {
			st.Link = l
			break
		}
	}
	return st
}

// logo reports whether a picture is too small to lead a story: a logo, an icon or a button.
func logo(b block) bool {
	return b.w > 0 && b.h > 0 && b.w <= 320 && b.h <= 120
}

var sentenceEnd = regexp.MustCompile(`[.!?](\s|$)`)

// firstSentence splits text after its first sentence.
func firstSentence(t string) (string, string) {
	if loc := sentenceEnd.FindStringIndex(t); loc != nil && loc[0] < maxTitle {
		return strings.TrimSpace(t[:loc[0]+1]), strings.TrimSpace(t[loc[1]:])
	}
	return t, ""
}

// clip cuts s to at most n bytes at a word, with an ellipsis.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := strings.LastIndexByte(s[:n], ' ')
	if cut < n/2 {
		cut = n
		for !utf8.RuneStart(s[cut]) {
			cut--
		}
	}
	return strings.TrimRight(s[:cut], " ,;:") + "…"
}

// Block-level elements end a run of inline content.
var blockTags = set("address", "article", "aside", "blockquote", "center", "dd", "details", "div", "dl", "dt",
	"figcaption", "figure", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hr", "li", "main",
	"nav", "ol", "p", "pre", "section", "summary", "table", "tbody", "td", "tfoot", "th", "thead", "tr", "ul", "body", "html")

// skipTags are never read: their content is not part of the story.
var skipTags = set("head", "style", "title")

func (s *splitter) walk(n *xhtml.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == xhtml.TextNode:
			s.run.text(c.Data)
		case c.Type != xhtml.ElementNode || c.Namespace != "" || droppedTags[c.Data] || skipTags[c.Data]:
		case c.Data == "img":
			s.flush()
			s.picture(c)
		case c.Data == "br":
			s.run.br()
		case len(c.Data) == 2 && c.Data[0] == 'h' && c.Data[1] >= '1' && c.Data[1] <= '6':
			s.flush()
			if t := strings.Join(strings.Fields(textOf(c)), " "); t != "" {
				s.blocks = append(s.blocks, block{kind: "h", level: int(c.Data[1] - '0'), plain: t})
			}
		case c.Data == "ul" || c.Data == "ol":
			s.flush()
			s.list(c)
		case c.Data == "table" && !layoutTable(c):
			s.flush()
			s.table(c)
		case blockTags[c.Data] || hasBlock(c):
			s.flush()
			s.walk(c)
			s.flush()
		default: // inline: a, b, span, font and the like
			s.run.open(c, s)
			s.walk(c)
			s.run.close(c)
		}
	}
}

// flush ends the current run of inline content as a text block.
func (s *splitter) flush() {
	h, plain, links := s.run.take()
	if plain == "" {
		return
	}
	if footerWords.MatchString(plain) {
		return
	}
	s.blocks = append(s.blocks, block{kind: "text", plain: plain, html: h, links: links})
}

// pixel reports a tracking pixel: a picture at most 2 px wide or high.
func pixel(w, h int) bool { return w > 0 && w <= 2 || h > 0 && h <= 2 }

func (s *splitter) picture(c *xhtml.Node) {
	w, h := num(attr(c, "width")), num(attr(c, "height"))
	if pixel(w, h) {
		return
	}
	src := s.source(attr(c, "src"))
	if src == "" {
		return
	}
	s.blocks = append(s.blocks, block{kind: "pic", src: src, w: w, h: h, plain: attr(c, "alt")})
}

// source returns how a picture is stored: cid:<id> for one the message carries, its https URL
// for one on the web, "" for any other.
func (s *splitter) source(raw string) string {
	raw = strings.TrimSpace(raw)
	switch low := strings.ToLower(raw); {
	case strings.HasPrefix(low, "cid:"):
		id, err := url.PathUnescape(strings.Trim(raw[4:], "<>"))
		if err == nil && s.cids[id] {
			return "cid:" + id
		}
	case isRemote(raw):
		u, err := url.Parse(raw)
		if err == nil && u.Host != "" {
			s.remote = true
			u.Scheme = "https"
			return u.String()
		}
	}
	return ""
}

func (s *splitter) list(n *xhtml.Node) {
	var b strings.Builder
	var plain []string
	var links []string
	b.WriteString("<" + n.Data + ">")
	for li := n.FirstChild; li != nil; li = li.NextSibling {
		if li.Type != xhtml.ElementNode || li.Data != "li" {
			continue
		}
		var r inline
		r.collect(li, s)
		h, p, l := r.take()
		if p == "" {
			continue
		}
		b.WriteString("<li>" + h + "</li>")
		plain = append(plain, p)
		links = append(links, l...)
	}
	b.WriteString("</" + n.Data + ">")
	if len(plain) > 0 && !footerWords.MatchString(strings.Join(plain, " ")) {
		s.blocks = append(s.blocks, block{kind: "list", plain: strings.Join(plain, " "), html: b.String(), links: links})
	}
}

// table keeps a table of data, row by row, with only its cells' text and links.
func (s *splitter) table(n *xhtml.Node) {
	var b strings.Builder
	var plain []string
	var links []string
	b.WriteString("<table>")
	for _, tr := range rows(n) {
		b.WriteString("<tr>")
		for td := tr.FirstChild; td != nil; td = td.NextSibling {
			if td.Type != xhtml.ElementNode || td.Data != "td" && td.Data != "th" {
				continue
			}
			var r inline
			r.collect(td, s)
			h, p, l := r.take()
			b.WriteString("<" + td.Data + ">" + h + "</" + td.Data + ">")
			plain = append(plain, p)
			links = append(links, l...)
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</table>")
	text := strings.Join(strings.Fields(strings.Join(plain, " ")), " ")
	if text != "" && !footerWords.MatchString(text) {
		s.blocks = append(s.blocks, block{kind: "table", plain: text, html: b.String(), links: links})
	}
}

// rows returns the tr elements of table n, not those of a table inside it.
func rows(n *xhtml.Node) []*xhtml.Node {
	var out []*xhtml.Node
	var find func(*xhtml.Node)
	find = func(p *xhtml.Node) {
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != xhtml.ElementNode {
				continue
			}
			switch c.Data {
			case "tr":
				out = append(out, c)
			case "thead", "tbody", "tfoot":
				find(c)
			}
		}
	}
	find(n)
	return out
}

// layoutTable reports whether a table lays out the page rather than holding data: it has one
// column, or holds headings, pictures, paragraphs or other tables.
func layoutTable(n *xhtml.Node) bool {
	cols := 0
	for _, tr := range rows(n) {
		c := 0
		for td := tr.FirstChild; td != nil; td = td.NextSibling {
			if td.Type == xhtml.ElementNode && (td.Data == "td" || td.Data == "th") {
				c++
			}
		}
		cols = max(cols, c)
	}
	if cols < 2 {
		return true
	}
	layout := false
	var look func(*xhtml.Node)
	look = func(p *xhtml.Node) {
		for c := p.FirstChild; c != nil && !layout; c = c.NextSibling {
			if c.Type != xhtml.ElementNode {
				continue
			}
			switch c.Data {
			case "table", "img", "h1", "h2", "h3", "h4", "h5", "h6", "p", "ul", "ol", "div":
				layout = true
			default:
				look(c)
			}
		}
	}
	for _, tr := range rows(n) {
		look(tr)
	}
	return layout
}

// hasBlock reports whether an inline element holds a block or a picture, as a link around a
// picture or a font around paragraphs does: it is then walked as a block.
func hasBlock(n *xhtml.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.ElementNode && (blockTags[c.Data] || c.Data == "img" || c.Data == "ul" || c.Data == "ol" || hasBlock(c)) {
			return true
		}
	}
	return false
}

func textOf(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(p *xhtml.Node) {
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == xhtml.TextNode:
				b.WriteString(c.Data)
			case c.Type == xhtml.ElementNode && !droppedTags[c.Data] && !skipTags[c.Data]:
				if c.Data == "br" {
					b.WriteString(" ")
				}
				walk(c)
			}
		}
	}
	walk(n)
	return b.String()
}

// inline gathers a run of text with its emphasis, line breaks and links as safe HTML.
type inline struct {
	b      strings.Builder
	plain  strings.Builder
	links  []string
	tags   []string // the tags written and not yet closed
	spaced bool     // the run ends in a space
}

// The inline elements a story keeps; any other is unwrapped.
var inlineKept = map[string]string{"b": "strong", "strong": "strong", "i": "em", "em": "em"}

func (r *inline) text(t string) {
	t = htmlSpace.ReplaceAllString(t, " ")
	if t == "" {
		return
	}
	if r.plain.Len() == 0 || r.spaced {
		t = strings.TrimLeft(t, " ")
	}
	if t == "" {
		return
	}
	r.b.WriteString(html.EscapeString(t))
	r.plain.WriteString(t)
	r.spaced = strings.HasSuffix(t, " ")
}

func (r *inline) br() {
	if r.plain.Len() == 0 {
		return
	}
	r.b.WriteString("<br>")
	r.plain.WriteString(" ")
	r.spaced = true
}

// open writes the start of an inline element worth keeping: emphasis, or a link to the web or
// to a mail address.
func (r *inline) open(n *xhtml.Node, s *splitter) {
	if tag, ok := inlineKept[n.Data]; ok {
		r.b.WriteString("<" + tag + ">")
		r.tags = append(r.tags, tag)
		return
	}
	if n.Data == "a" {
		if href := safeLink(attr(n, "href")); href != "" {
			r.b.WriteString(`<a href="` + html.EscapeString(href) + `" target="_blank" rel="noopener noreferrer">`)
			r.tags = append(r.tags, "a")
			r.links = append(r.links, href)
			return
		}
	}
	r.tags = append(r.tags, "")
}

func (r *inline) close(*xhtml.Node) {
	if len(r.tags) == 0 {
		return
	}
	tag := r.tags[len(r.tags)-1]
	r.tags = r.tags[:len(r.tags)-1]
	if tag != "" {
		r.b.WriteString("</" + tag + ">")
	}
}

// collect gathers all of n's content inline, for a list item or a table cell.
func (r *inline) collect(n *xhtml.Node, s *splitter) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == xhtml.TextNode:
			r.text(c.Data)
		case c.Type != xhtml.ElementNode || droppedTags[c.Data] || skipTags[c.Data] || c.Data == "img":
		case c.Data == "br":
			r.br()
		case blockTags[c.Data] || c.Data == "ul" || c.Data == "ol":
			if r.plain.Len() > 0 && !r.spaced {
				r.text(" ")
			}
			r.collect(c, s)
		default:
			r.open(c, s)
			r.collect(c, s)
			r.close(c)
		}
	}
}

// take returns the run as HTML, as text and its links, and starts a new one. Tags left open are closed.
func (r *inline) take() (string, string, []string) {
	for len(r.tags) > 0 {
		r.close(nil)
	}
	h := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(r.b.String()), "<br>"))
	plain := strings.TrimSpace(r.plain.String())
	links := r.links
	*r = inline{}
	if strings.Trim(plain, "  ") == "" {
		return "", "", nil
	}
	return h, plain, links
}

// safeLink returns href when it is an http, https or mailto link, else "".
func safeLink(href string) string {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "mailto":
		return u.String()
	case "http", "https":
		if u.Host != "" {
			return u.String()
		}
	}
	return ""
}

// cards finds a newsletter without headings that is built of repeated cards: two or more
// sibling elements that each hold one picture, a short bold title and a link. Each card is a story.
func (s *splitter) cards(root *xhtml.Node) []SplitStory {
	var found []SplitStory
	var visit func(*xhtml.Node)
	visit = func(n *xhtml.Node) {
		if len(found) > 0 || n.Type != xhtml.ElementNode && n.Type != xhtml.DocumentNode {
			return
		}
		var group []SplitStory
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if st, ok := s.card(c); ok {
				group = append(group, st)
			}
		}
		if len(group) >= 2 {
			found = group
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	if hasHeading(root) {
		return nil
	}
	visit(root)
	return found
}

func hasHeading(n *xhtml.Node) bool {
	if n.Type == xhtml.ElementNode && len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '6' {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if hasHeading(c) {
			return true
		}
	}
	return false
}

// card reads n as a card: exactly one picture that is no logo, a bold title and a link.
func (s *splitter) card(n *xhtml.Node) (SplitStory, bool) {
	if n.Type != xhtml.ElementNode || n.Data != "td" && n.Data != "div" && n.Data != "tr" && n.Data != "table" && n.Data != "article" {
		return SplitStory{}, false
	}
	var pics []block
	var title string
	var walk func(*xhtml.Node)
	walk = func(p *xhtml.Node) {
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != xhtml.ElementNode {
				continue
			}
			switch {
			case c.Data == "img":
				w, h := num(attr(c, "width")), num(attr(c, "height"))
				if src := s.source(attr(c, "src")); src != "" && !pixel(w, h) {
					pics = append(pics, block{kind: "pic", src: src, w: w, h: h})
				}
			case (c.Data == "b" || c.Data == "strong") && title == "":
				title = strings.Join(strings.Fields(textOf(c)), " ")
			default:
				walk(c)
			}
		}
	}
	walk(n)
	if len(pics) != 1 || logo(pics[0]) || title == "" || len(title) > maxTitle {
		return SplitStory{}, false
	}
	sub := &splitter{cids: s.cids}
	sub.walk(n)
	sub.flush()
	b := &storyBuilder{title: title, picture: pics[0].src}
	for _, x := range sub.blocks {
		if x.kind == "text" && strings.HasPrefix(x.plain, title) {
			// The title's own line; what follows it on that line is the lead.
			rest := strings.TrimSpace(strings.TrimPrefix(x.plain, title))
			if rest != "" && b.lead == "" {
				b.lead = rest
			}
			b.links = append(b.links, x.links...)
			continue
		}
		if x.kind != "pic" {
			b.add(x)
		}
	}
	st := b.done()
	if st.Link == "" {
		return SplitStory{}, false
	}
	return st, true
}
