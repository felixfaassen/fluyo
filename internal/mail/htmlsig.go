package mail

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// HTMLSignature is the HTML signature for everyone (#80): built from blocks, or written as HTML code.
// An empty Mode means there is none, and mail carries the plain-text signature alone.
type HTMLSignature struct {
	Mode   string    `json:"mode" enum:"blocks,code," doc:"blocks: Fluyo builds the HTML from colour, lines and links; code: the HTML in code; empty: no HTML signature"`
	Colour string    `json:"colour,omitempty" pattern:"^(#[0-9A-Fa-f]{6})?$" doc:"House colour for the name, the line beside the logo and the links, as #RRGGBB"`
	Lines  []SigLine `json:"lines,omitempty" maxItems:"8" doc:"Blocks: the lines, with fields such as {name}. An empty field takes its separator (· or ,) with it; a line whose fields are all empty is left out"`
	Links  []SigLink `json:"links,omitempty" maxItems:"6" doc:"Blocks: links under the lines"`
	Code   string    `json:"code,omitempty" maxLength:"8000" doc:"Code: the HTML, with fields and {logo} as a picture's src. Fluyo removes scripts, forms, styles sheets, outside fonts and pictures. A line (up to a <br>) with an empty field is left out"`
}

// SigLine is one line of a blocks signature.
type SigLine struct {
	Text string `json:"text" maxLength:"200" doc:"The line, with fields in braces"`
	Bold bool   `json:"bold,omitempty" doc:"Bold, in the house colour, a little larger: the name line"`
}

// SigLink is a link of a blocks signature.
type SigLink struct {
	Text string `json:"text" minLength:"1" maxLength:"100" doc:"The link's text"`
	URL  string `json:"url" minLength:"1" maxLength:"500" doc:"An https, http or mailto address"`
}

// MaxLogo is the largest logo, in bytes; LogoTypes are the picture types every mail app shows.
const MaxLogo = 200 << 10

var LogoTypes = []string{"image/png", "image/jpeg", "image/gif"}

// LogoCID is the Content-ID of the logo in a sent message.
const LogoCID = "logo@fluyo"

const defaultColour = "#1f5f5b"

var colourRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// CleanHTMLSignature checks t and returns it as stored: code sanitised, blocks checked. removed
// names what the sanitiser took out of the code, for the editor's note.
func CleanHTMLSignature(t HTMLSignature) (HTMLSignature, []string, error) {
	switch t.Mode {
	case "":
		return HTMLSignature{}, nil, nil
	case "blocks":
		if t.Colour != "" && !colourRe.MatchString(t.Colour) {
			return t, nil, fmt.Errorf("%w: the colour must be #RRGGBB", ErrInvalid)
		}
		for _, l := range t.Lines {
			if err := ValidSignature(l.Text); err != nil {
				return t, nil, err
			}
		}
		for _, k := range t.Links {
			if (&sanitizer{}).link(k.URL) == "" {
				return t, nil, fmt.Errorf("%w: %q is not an https, http or mailto address", ErrInvalid, k.URL)
			}
		}
		t.Code = ""
		return t, nil, nil
	case "code":
		for _, m := range fieldRe.FindAllStringSubmatch(t.Code, -1) {
			if m[1] != "logo" && !known(m[1]) {
				return t, nil, fmt.Errorf("%w: {%s} is not a field; use %s or {logo}", ErrInvalid, m[1], "{"+strings.Join(SignatureFields, "}, {")+"}")
			}
		}
		clean, removed := sanitizeSignature(t.Code)
		return HTMLSignature{Mode: "code", Code: clean}, removed, nil
	}
	return t, nil, fmt.Errorf("%w: mode is blocks, code or empty", ErrInvalid)
}

// RenderHTMLSignature fills t with fields. logo is the logo's src (cid: in mail, a Fluyo URL in the
// web app and in copies); empty leaves the logo out. The result is "" when t has no mode.
func RenderHTMLSignature(t HTMLSignature, fields map[string]string, logo string) string {
	switch t.Mode {
	case "blocks":
		return renderBlocks(t, fields, logo)
	case "code":
		return renderCode(t.Code, fields, logo)
	}
	return ""
}

// renderBlocks is table-based markup with inline styles, the kind Outlook and Gmail show as drawn.
func renderBlocks(t HTMLSignature, fields map[string]string, logo string) string {
	c := t.Colour
	if c == "" {
		c = defaultColour
	}
	var lines []string
	for _, l := range t.Lines {
		s, ok := blockLine(l.Text, fields)
		if !ok {
			continue
		}
		if l.Bold {
			s = `<b style="color:` + c + `;font-size:15px">` + s + `</b>`
		}
		lines = append(lines, s)
	}
	var links []string
	for _, k := range t.Links {
		links = append(links, `<a href="`+html.EscapeString(k.URL)+`" style="color:`+c+`">`+html.EscapeString(k.Text)+`</a>`)
	}
	if len(links) > 0 {
		lines = append(lines, strings.Join(links, "&nbsp;&nbsp;"))
	}
	if len(lines) == 0 && logo == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<table cellpadding="0" cellspacing="0" border="0" style="font-family:Arial,Helvetica,sans-serif;font-size:13px;line-height:1.55;color:#3d3d3a"><tr>`)
	if logo != "" {
		b.WriteString(`<td style="padding-right:14px;vertical-align:top"><img src="` + html.EscapeString(logo) + `" width="56" height="56" alt="Logo" style="display:block;border:0"></td>`)
	}
	b.WriteString(`<td style="border-left:2px solid ` + c + `;padding-left:14px;vertical-align:top">`)
	b.WriteString(strings.Join(lines, "<br>"))
	b.WriteString(`</td></tr></table>`)
	return b.String()
}

var (
	sepRe    = regexp.MustCompile(`\s*[·,]\s*`)
	importRe = regexp.MustCompile(`(?i)@import\s+(?:url\()?["']?([^"')\s;]+)`)
)

// blockLine fills a blocks line, escaped. A part between separators whose fields are all empty goes
// with the separator before it (or after it, for the first part); a line with fields that are all
// empty is left out (false). A line without fields stays as it is.
func blockLine(text string, fields map[string]string) (string, bool) {
	has, filled := false, false
	for _, m := range fieldRe.FindAllStringSubmatch(text, -1) {
		if known(m[1]) {
			has = true
			filled = filled || value(fields, m[1]) != ""
		}
	}
	if has && !filled {
		return "", false
	}
	seps := sepRe.FindAllString(text, -1)
	parts := sepRe.Split(text, -1)
	var b strings.Builder
	first := true
	for i, p := range parts {
		empty := false
		out := fieldRe.ReplaceAllStringFunc(p, func(f string) string {
			name := f[1 : len(f)-1]
			if !known(name) {
				return f
			}
			v := value(fields, name)
			if v == "" {
				empty = true
			}
			return v
		})
		if empty || strings.TrimSpace(out) == "" {
			continue
		}
		if !first {
			b.WriteString(html.EscapeString(seps[i-1]))
		}
		first = false
		b.WriteString(html.EscapeString(out))
	}
	return b.String(), b.Len() > 0
}

func value(fields map[string]string, name string) string {
	return strings.TrimSpace(strings.ReplaceAll(fields[name], "\n", " "))
}

// renderCode fills sanitised code: each field escaped, {logo} the logo's src. A line, the nodes
// between two <br> in one element, with an empty field is left out with its <br>, as in the plain text.
func renderCode(code string, fields map[string]string, logo string) string {
	root := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := xhtml.ParseFragment(strings.NewReader(code), root)
	if err != nil {
		return ""
	}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	dropEmptyLines(root, fields)
	fill(root, fields, logo)
	var b strings.Builder
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		_ = xhtml.Render(&b, c)
	}
	return b.String()
}

// dropEmptyLines removes, in every element, each run of children up to a <br> that holds an empty field.
func dropEmptyLines(n *xhtml.Node, fields map[string]string) {
	var line []*xhtml.Node
	end := func(br *xhtml.Node) {
		if slices.ContainsFunc(line, func(c *xhtml.Node) bool { return emptyField(c, fields) }) {
			for _, c := range line {
				n.RemoveChild(c)
			}
			if br != nil {
				n.RemoveChild(br)
			}
		}
		line = nil
	}
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == xhtml.ElementNode && c.Data == "br" {
			end(c)
		} else {
			line = append(line, c)
		}
		c = next
	}
	end(nil)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.ElementNode && !hasBr(c) {
			continue
		}
		dropEmptyLines(c, fields)
	}
}

// hasBr is true when n holds a <br> somewhere: only then has it lines of its own.
func hasBr(n *xhtml.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.ElementNode && (c.Data == "br" || hasBr(c)) {
			return true
		}
	}
	return false
}

// emptyField is true when n, or anything in it, names a known field that is empty, in text or an attribute.
func emptyField(n *xhtml.Node, fields map[string]string) bool {
	check := func(s string) bool {
		for _, m := range fieldRe.FindAllStringSubmatch(s, -1) {
			if known(m[1]) && value(fields, m[1]) == "" {
				return true
			}
		}
		return false
	}
	if n.Type == xhtml.TextNode {
		return check(n.Data)
	}
	if n.Type == xhtml.ElementNode && hasBr(n) {
		return false // it has lines of its own: those are checked one by one
	}
	for _, a := range n.Attr {
		if check(a.Val) {
			return true
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if emptyField(c, fields) {
			return true
		}
	}
	return false
}

// fill puts the fields in text and attributes (html.Render escapes them) and the logo in {logo};
// a picture of {logo} goes when there is no logo.
func fill(n *xhtml.Node, fields map[string]string, logo string) {
	sub := func(s string) string {
		return fieldRe.ReplaceAllStringFunc(s, func(f string) string {
			if name := f[1 : len(f)-1]; known(name) {
				return value(fields, name)
			}
			return f
		})
	}
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		switch c.Type {
		case xhtml.TextNode:
			c.Data = sub(c.Data)
		case xhtml.ElementNode:
			if c.Data == "img" && attr(c, "src") == "{logo}" && logo == "" {
				n.RemoveChild(c)
				break
			}
			for i, a := range c.Attr {
				if c.Data == "img" && a.Key == "src" && a.Val == "{logo}" {
					c.Attr[i].Val = logo
					continue
				}
				c.Attr[i].Val = sub(a.Val)
			}
			fill(c, fields, logo)
		}
		c = next
	}
}

// Elements and attributes a signature keeps; everything else is unwrapped or, for droppedTags, removed.
var (
	sigTags  = set("a", "b", "big", "br", "center", "div", "em", "font", "hr", "i", "img", "p", "small", "span", "strong", "table", "tbody", "td", "th", "thead", "tr", "u")
	sigAttrs = set("align", "alt", "bgcolor", "border", "cellpadding", "cellspacing", "color", "colspan", "face", "height", "rowspan", "size", "valign", "width")
)

// sanitizeSignature cleans HTML code for a signature: only sigTags with sigAttrs, inline styles
// without URLs, links to http, https and mailto, and one kind of picture: {logo}. removed names each
// kind of thing taken out, once, in words the editor shows.
func sanitizeSignature(src string) (string, []string) {
	root := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := xhtml.ParseFragment(strings.NewReader(src), root)
	if err != nil {
		return "", []string{"everything: it is not HTML"}
	}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	var removed []string
	note := func(s string) {
		if !slices.Contains(removed, s) {
			removed = append(removed, s)
		}
	}
	var clean func(n *xhtml.Node)
	clean = func(n *xhtml.Node) {
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			switch {
			case c.Type == xhtml.TextNode:
			case c.Type == xhtml.CommentNode:
				n.RemoveChild(c)
			case c.Type != xhtml.ElementNode || c.Namespace != "":
				n.RemoveChild(c)
				note("a picture or drawing in SVG")
			case c.Data == "link" && strings.Contains(strings.ToLower(attr(c, "href")), "font"):
				n.RemoveChild(c)
				note("a font from " + host(attr(c, "href")))
			case c.Data == "style":
				n.RemoveChild(c)
				if m := importRe.FindStringSubmatch(textOf(c)); m != nil {
					note("a font from " + host(m[1]))
				} else {
					note("a style sheet; styles in a style attribute stay")
				}
			case droppedTags[c.Data] || c.Data == "form":
				n.RemoveChild(c)
				note("<" + c.Data + ">")
			case c.Data == "img" && strings.TrimSpace(attr(c, "src")) != "{logo}":
				n.RemoveChild(c)
				note("a picture from " + host(attr(c, "src")) + "; the logo is the only picture, as {logo}")
			case sigTags[c.Data]:
				sigClean(c, note)
				clean(c)
			default:
				clean(c)
				for g := c.FirstChild; g != nil; g = c.FirstChild {
					c.RemoveChild(g)
					n.InsertBefore(g, c)
				}
				n.RemoveChild(c)
			}
			c = next
		}
	}
	clean(root)
	var b strings.Builder
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		_ = xhtml.Render(&b, c)
	}
	return strings.TrimSpace(b.String()), removed
}

// sigClean keeps c's allowed attributes: href checked, style without URLs, src only as {logo}.
func sigClean(c *xhtml.Node, note func(string)) {
	kept := c.Attr[:0]
	for _, a := range c.Attr {
		switch {
		case a.Namespace != "":
		case a.Key == "href" && c.Data == "a":
			if v := (&sanitizer{}).link(a.Val); v != "" || fieldRe.MatchString(a.Val) && strings.HasPrefix(strings.ToLower(a.Val), "mailto:") {
				kept = append(kept, a)
			} else {
				note("a link that is not https, http or mailto")
			}
		case a.Key == "src" && c.Data == "img":
			kept = append(kept, xhtml.Attribute{Key: "src", Val: "{logo}"})
		case a.Key == "style":
			if strings.Contains(strings.ToLower(a.Val), "url(") || cssUnsafe.MatchString(a.Val) || strings.Contains(strings.ToLower(a.Val), "@import") {
				note("a style with a web address in it")
			} else {
				kept = append(kept, a)
			}
		case sigAttrs[a.Key]:
			kept = append(kept, a)
		case strings.HasPrefix(a.Key, "on"):
			note("a script in an attribute (" + a.Key + ")")
		}
	}
	c.Attr = kept
}

// host is the host name in raw, or "the web" when it names none.
func host(raw string) string {
	if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "the web"
}
