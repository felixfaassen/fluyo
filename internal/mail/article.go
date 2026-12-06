package mail

import (
	"context"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// The states of an article's remote pictures.
const (
	ImagesNone    = "none"    // the message loads no picture from the web
	ImagesBlocked = "blocked" // it has pictures on the web, which do not load: loading them tells the sender it was opened
	ImagesAllowed = "allowed" // the user lets this sender's pictures load
)

// Article is a message's HTML made safe to show in a sandboxed frame: the reading view of
// Updates and the conversation page show it in its sender's own layout.
type Article struct {
	ID     string `json:"id" doc:"Message id"`
	HTML   string `json:"html" doc:"A whole HTML document for an iframe's srcdoc, with no scripts, forms or event handlers and a Content-Security-Policy that lets pictures load only from the message itself and, when images is allowed, the web; empty when the message has no HTML"`
	Images string `json:"images" enum:"none,blocked,allowed" doc:"none: no pictures from the web; blocked: there are some and they do not load; allowed: they load, the user allowed this sender"`
	Hero   string `json:"hero" doc:"URL of the picture to show above the article, taken out of the layout; empty when there is none or the pictures are blocked"`
}

// Article returns message id's HTML body, sanitised. Its own pictures (cid:) are served under
// cidBase, an absolute URL ending in "/" that the picture's content id is appended to.
func (m *Mail) Article(ctx context.Context, id, cidBase string) (Article, error) {
	if err := m.ensure(ctx); err != nil {
		return Article{}, err
	}
	e, err := m.parts(ctx, id, true)
	if err != nil {
		return Article{}, err
	}
	var src []string
	for _, p := range e.HTMLBody {
		if p.Type == "text/html" {
			src = append(src, e.BodyValues[p.PartID].Value)
		}
	}
	a := Article{ID: id, Images: ImagesNone}
	if len(src) == 0 {
		return a, nil
	}
	allow := parseState(m.sieve.text).Images
	cids := map[string]bool{}
	for _, p := range slices.Concat(e.HTMLBody, e.Attachments) {
		if p.CID != "" && pictureTypes[p.Type] {
			cids[p.CID] = true
		}
	}
	a.HTML, a.Images, a.Hero = sanitize(strings.Join(src, "\n"), cidBase, cids,
		slices.ContainsFunc(e.From, func(a jmap.Address) bool { return inList(a.Email, allow) }))
	return a, nil
}

// pictureTypes are the pictures served from a message; an SVG is left out, it can carry a script.
var pictureTypes = set("image/png", "image/gif", "image/jpeg", "image/webp")

// maxPicture bounds a picture held in memory; a larger one is not served.
const maxPicture = 16 << 20

// Picture returns the picture with content id cid of message id, and its media type. Only a
// picture of that message is served.
func (m *Mail) Picture(ctx context.Context, id, cid string) ([]byte, string, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, "", err
	}
	e, err := m.parts(ctx, id, false)
	if err != nil {
		return nil, "", err
	}
	for _, p := range slices.Concat(e.HTMLBody, e.Attachments) {
		if p.CID == cid && pictureTypes[p.Type] {
			r, err := m.c.Download(ctx, p.BlobID, "part", p.Type)
			if err != nil {
				return nil, "", err
			}
			defer func() { _ = r.Close() }()
			b, err := io.ReadAll(io.LimitReader(r, maxPicture+1))
			if err == nil && len(b) > maxPicture {
				return nil, "", ErrNotFound
			}
			return b, p.Type, err
		}
	}
	return nil, "", ErrNotFound
}

// ShowImages lets a sender's pictures on the web load in their articles, or blocks them again.
// The choice is kept in the Sieve script beside the other sender lists; it files nothing.
func (m *Mail) ShowImages(ctx context.Context, from string, show bool) error {
	return m.listSender(ctx, from, func(s *senders) *[]string { return &s.Images }, show, true)
}

// ImageSenders returns the senders whose pictures load, addresses and "@" domains, sorted.
func (m *Mail) ImageSenders(ctx context.Context) ([]string, error) {
	if err := m.ensure(ctx); err != nil {
		return nil, err
	}
	return list(parseState(m.sieve.text).Images), nil
}

type part struct {
	PartID string `json:"partId"`
	BlobID string `json:"blobId"`
	Type   string `json:"type"`
	CID    string `json:"cid"`
}

type htmlEmail struct {
	From        []jmap.Address `json:"from"`
	HTMLBody    []part         `json:"htmlBody"`
	Attachments []part         `json:"attachments"`
	BodyValues  map[string]struct {
		Value string `json:"value"`
	} `json:"bodyValues"`
}

// parts gets message id's HTML parts and attachments, with the HTML itself when values is set.
func (m *Mail) parts(ctx context.Context, id string, values bool) (htmlEmail, error) {
	res, err := m.c.Call(ctx, jmap.Invocation{"Email/get", map[string]any{
		"accountId": m.acct, "ids": []string{id}, "fetchHTMLBodyValues": values,
		"properties":     []string{"from", "htmlBody", "attachments", "bodyValues"},
		"bodyProperties": []string{"partId", "blobId", "type", "cid"},
	}, "0"})
	if err != nil {
		return htmlEmail{}, err
	}
	var g struct {
		List []htmlEmail `json:"list"`
	}
	if err := decode(res[0], &g); err != nil {
		return htmlEmail{}, err
	}
	if len(g.List) == 0 {
		return htmlEmail{}, ErrNotFound
	}
	return g.List[0], nil
}

// Elements kept as they are, with their allowed attributes. Elements in neither list are
// unwrapped: their content stays. body becomes a div, so its background stays.
var keptTags = set("a", "abbr", "address", "article", "aside", "b", "bdi", "bdo", "big", "blockquote", "br",
	"caption", "center", "cite", "code", "col", "colgroup", "dd", "del", "details", "dfn", "div", "dl", "dt", "em",
	"figcaption", "figure", "font", "footer", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hr", "i", "img", "ins",
	"kbd", "li", "main", "mark", "nav", "ol", "p", "pre", "q", "s", "samp", "section", "small", "span", "strike",
	"strong", "sub", "summary", "sup", "table", "tbody", "td", "tfoot", "th", "thead", "time", "tr", "tt", "u", "ul",
	"var", "wbr")

// Elements dropped with everything in them.
var droppedTags = set("script", "noscript", "iframe", "frame", "frameset", "object", "embed", "applet", "param",
	"base", "link", "meta", "title", "template", "svg", "math", "audio", "video", "source", "track", "canvas",
	"input", "button", "select", "textarea", "option", "optgroup", "datalist", "output", "dialog", "portal")

var keptAttrs = set("align", "alt", "bgcolor", "border", "cellpadding", "cellspacing", "class", "color", "colspan",
	"dir", "face", "height", "id", "lang", "rowspan", "size", "span", "start", "title", "valign", "width")

func set(s ...string) map[string]bool {
	m := make(map[string]bool, len(s))
	for _, v := range s {
		m[v] = true
	}
	return m
}

var (
	cssURL    = regexp.MustCompile(`(?i)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)"'\s]*))\s*\)`)
	cssImport = regexp.MustCompile(`(?i)@import[^;]*;?`)
	// A CSS escape can spell url or @import past the checks above, so CSS with one is dropped.
	cssUnsafe = regexp.MustCompile(`(?i)\\|image-set|expression\s*\(|behavior\s*:|-moz-binding|javascript:`)
	dataImage = regexp.MustCompile(`(?i)^data:image/(png|gif|jpeg|webp);base64,`)
)

// The frame's own styles: pictures fit the reading width, and flow-root keeps a first margin inside the body, so the
// height the page measures holds it.
const baseCSS = `html,body{margin:0!important}body{overflow-wrap:break-word;display:flow-root}img{max-width:100%;height:auto}`

// heroScan is how many pictures from the top a hero is looked for in.
const heroScan = 3

type sanitizer struct {
	cidBase string
	self    string // host name of Fluyo, taken from cidBase: URLs to it would carry the session cookie
	cids    map[string]bool
	allowed bool
	remote  bool // the message has pictures on the web
	hero    string
	seen    int // pictures seen, for the hero
}

// sanitize turns a message's HTML into a document for a sandboxed srcdoc frame (see Article).
func sanitize(src, cidBase string, cids map[string]bool, allowed bool) (doc, images, hero string) {
	root, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return "", ImagesNone, ""
	}
	s := &sanitizer{cidBase: cidBase, cids: cids, allowed: allowed}
	if u, err := url.Parse(cidBase); err == nil {
		s.self = strings.ToLower(u.Hostname())
	}
	s.clean(root)
	var b strings.Builder
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		_ = html.Render(&b, c)
	}
	images = ImagesNone
	if s.remote {
		images = map[bool]string{true: ImagesAllowed, false: ImagesBlocked}[allowed]
	}
	img := "data: " + cidBase
	if allowed {
		img += " https:"
	}
	csp := "default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src " + img
	return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="` +
		html.EscapeString(csp) + `"><meta name="referrer" content="no-referrer"><style>` + baseCSS +
		`</style></head><body>` + b.String() + `</body></html>`, images, s.hero
}

// clean sanitises the children of n in place.
func (s *sanitizer) clean(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		switch {
		case c.Type == html.TextNode:
		case c.Type != html.ElementNode || c.Namespace != "" || droppedTags[c.Data]:
			n.RemoveChild(c)
		case c.Data == "style":
			s.style(n, c)
		case c.Data == "img":
			s.img(n, c)
		case c.Data == "body":
			c.Data, c.DataAtom = "div", atom.Div
			text := attr(c, "text") // attrs drops it: text means something on a body only
			s.attrs(c)
			bodyStyle(c, text)
			s.clean(c)
		case keptTags[c.Data]:
			s.attrs(c)
			s.clean(c)
		default:
			s.clean(c)
			for g := c.FirstChild; g != nil; g = c.FirstChild {
				c.RemoveChild(g)
				n.InsertBefore(g, c)
			}
			n.RemoveChild(c)
		}
		c = next
	}
}

// style keeps a style sheet with its URLs checked, or drops it.
func (s *sanitizer) style(n, c *html.Node) {
	c.Attr = nil
	if t := c.FirstChild; t != nil && t.Type == html.TextNode && t.NextSibling == nil {
		if css, ok := s.css(t.Data); ok {
			t.Data = css
			return
		}
	}
	n.RemoveChild(c)
}

// img keeps a picture that may load, drops a tracking pixel, and takes out the hero.
func (s *sanitizer) img(n, c *html.Node) {
	w, h := num(attr(c, "width")), num(attr(c, "height"))
	if w > 0 && w <= 2 || h > 0 && h <= 2 {
		n.RemoveChild(c)
		return
	}
	src := attr(c, "src")
	s.attrs(c)
	u := s.picture(src)
	s.seen++
	if u != "" && s.hero == "" && s.seen <= heroScan && w >= 400 && h > 0 && w >= h && w <= 3*h {
		s.hero = u
		n.RemoveChild(c)
		return
	}
	c.Attr = append(c.Attr, html.Attribute{Key: "referrerpolicy", Val: "no-referrer"})
	if u != "" {
		c.Attr = append(c.Attr, html.Attribute{Key: "src", Val: u})
	} else if isRemote(src) && !s.allowed {
		c.Attr = append(c.Attr, html.Attribute{Key: "data-blocked"})
	}
}

// attrs keeps the allowed attributes of c, with their URLs checked.
func (s *sanitizer) attrs(c *html.Node) {
	kept := c.Attr[:0]
	for _, a := range c.Attr {
		switch {
		case a.Namespace != "":
			continue
		case a.Key == "href" && c.Data == "a":
			a.Val = s.link(a.Val)
		case a.Key == "background":
			a.Val = s.picture(a.Val)
		case a.Key == "style":
			a.Val, _ = s.css(a.Val)
		case keptAttrs[a.Key]:
			kept = append(kept, a)
			continue
		default:
			continue
		}
		if a.Val != "" {
			kept = append(kept, a)
		}
	}
	c.Attr = kept
	if c.Data == "a" {
		c.Attr = append(c.Attr, html.Attribute{Key: "target", Val: "_blank"}, html.Attribute{Key: "rel", Val: "noopener noreferrer"})
	}
}

// colorName is a bgcolor or text value safe to put in a style: a name or a hex colour.
var (
	colorName = regexp.MustCompile(`^#?[0-9A-Za-z]+$`)
	bareHex   = regexp.MustCompile(`^(?:[0-9A-Fa-f]{3}|[0-9A-Fa-f]{6})$`)
)

// color returns a bgcolor or text value as CSS, with the # a browser adds to bare hex, or "".
func color(v string) string {
	v = strings.TrimSpace(v)
	if bareHex.MatchString(v) {
		return "#" + v
	}
	if colorName.MatchString(v) {
		return v
	}
	return ""
}

// bodyStyle turns the bgcolor, text and background of a body that became a div, where they do
// nothing, into its style. attrs has checked background already: a picture URL that may load.
func bodyStyle(c *html.Node, text string) {
	var css string
	if v := color(attr(c, "bgcolor")); v != "" {
		css += "background-color:" + v + ";"
	}
	if v := color(text); v != "" {
		css += "color:" + v + ";"
	}
	if v := attr(c, "background"); v != "" {
		css += `background-image:url("` + strings.ReplaceAll(v, `"`, "%22") + `");`
	}
	kept := c.Attr[:0]
	for _, a := range c.Attr {
		switch a.Key {
		case "bgcolor", "background":
		case "style":
			css += a.Val // the body's own style comes last and wins, as it does over bgcolor on a body
		default:
			kept = append(kept, a)
		}
	}
	c.Attr = kept
	if css != "" {
		c.Attr = append(c.Attr, html.Attribute{Key: "style", Val: css})
	}
}

// css checks every URL in a style sheet or style attribute; false means drop it whole.
func (s *sanitizer) css(src string) (string, bool) {
	src = cssImport.ReplaceAllString(src, "")
	low := strings.ToLower(src)
	// A </style would end the sheet early; an unclosed url( hides a URL from cssURL; an @import left
	// after the cut was put together by it ("@im@import ;port").
	if cssUnsafe.MatchString(src) || strings.Contains(low, "</style") || strings.Contains(low, "@import") ||
		strings.Count(low, "url(") != len(cssURL.FindAllStringIndex(src, -1)) {
		return "", false
	}
	return cssURL.ReplaceAllStringFunc(src, func(m string) string {
		g := cssURL.FindStringSubmatch(m)
		if u := s.picture(g[1] + g[2] + g[3]); u != "" {
			return `url("` + strings.ReplaceAll(u, `"`, "%22") + `")`
		}
		return "none"
	}), true
}

// picture returns the URL a picture may load from, or "" when it may not load: a picture of the
// message itself (cid:), an inline data picture, or, when the sender is allowed, one on the web.
// Relative URLs and URLs to Fluyo itself never load: the frame is same-origin.
func (s *sanitizer) picture(raw string) string {
	raw = strings.TrimSpace(raw)
	low := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(low, "cid:"):
		id, err := url.PathUnescape(strings.Trim(raw[4:], "<>"))
		if err == nil && s.cids[id] {
			return s.cidBase + url.PathEscape(id)
		}
	case dataImage.MatchString(raw):
		return raw
	case isRemote(raw):
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || strings.ToLower(u.Hostname()) == s.self {
			return ""
		}
		s.remote = true
		if s.allowed {
			// The browser upgrades a plain http picture on an https page anyway; the frame's CSP allows https only.
			u.Scheme = "https"
			return u.String()
		}
	}
	return ""
}

// link returns href when it is an http, https or mailto link away from Fluyo, else "".
func (s *sanitizer) link(href string) string {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "mailto":
		return u.String()
	case "http", "https":
		if u.Host != "" && strings.ToLower(u.Hostname()) != s.self {
			return u.String()
		}
	}
	return ""
}

func isRemote(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://")
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key && a.Namespace == "" {
			return a.Val
		}
	}
	return ""
}

// num reads a width or height attribute such as "600" or "600px"; anything else is 0.
func num(v string) int {
	n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), "px"))
	return n
}
