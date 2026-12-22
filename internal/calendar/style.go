package calendar

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// MaxCSS is the largest style sheet the booking pages take, in bytes.
const MaxCSS = 64 << 10

// MaxDomains is how many outside domains an admin may allow for pictures and fonts.
const MaxDomains = 20

// PageStyle is the organisation's look for the public booking and offer pages: one style sheet, whether
// people may add their own on top, and the outside domains pictures and fonts may come from. The
// zero value is no style, people may not add their own, and no outside domains.
type PageStyle struct {
	CSS     string   `json:"css" doc:"The organisation's style sheet for the public booking and offer pages, at most 64 KB; empty: the Fluyo look. No @import; url() only to a data: URL or https on an allowed domain"`
	People  bool     `json:"peopleMayAdd" doc:"People may add their own style sheet on top of the organisation's"`
	Domains []string `json:"domains" maxItems:"20" doc:"Outside domains pictures and fonts may come from, such as fonts.gstatic.com; a domain allows its subdomains too. Empty: only data: URLs"`
}

// OwnStyle is a person's style sheet for their booking page, with what bounds it.
type OwnStyle struct {
	CSS     string   `json:"css" doc:"Your own style sheet, on top of the organisation's; empty: none"`
	Allowed bool     `json:"allowed" doc:"Your organisation lets people add their own style sheet; while off, a saved one is kept but not served"`
	Org     string   `json:"org" doc:"The organisation's style sheet, which yours goes on top of"`
	Domains []string `json:"domains" doc:"The outside domains pictures and fonts may come from"`
}

var domainRE = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Clean lowers and trims the domains, drops empty ones and duplicates, and checks them and the sheet.
func (p *PageStyle) Clean() error {
	var ds []string
	for _, d := range p.Domains {
		d = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d)), ".")
		if d == "" || slices.Contains(ds, d) {
			continue
		}
		if !domainRE.MatchString(d) {
			return fmt.Errorf("%w: %q is not a domain; give a name such as fonts.gstatic.com, without https:// or a path", ErrInvalid, d)
		}
		ds = append(ds, d)
	}
	if len(ds) > MaxDomains {
		return fmt.Errorf("%w: at most %d domains", ErrInvalid, MaxDomains)
	}
	if ds == nil {
		ds = []string{}
	}
	p.Domains = ds
	return CheckCSS(p.CSS, ds)
}

// CheckCSS refuses a style sheet that is too large or would load anything from outside: any @import,
// and url() to anything but a data: URL for a picture or font, https on one of domains (or a
// subdomain), or a fragment (#id). image-set(), image() and src() name URLs without url(), so they are refused
// too, and so is the name fluyo-pin anywhere: a rule in that cascade layer, or a layer inside it,
// would beat the pin sheet that keeps the booking controls visible. The sheet is read the way a
// browser tokenises it (CSS Syntax 3): newlines normalised first, comments skipped, escapes decoded,
// a quoted url() argument read as a string, so none of them hides a URL or a name. The page's
// Content-Security-Policy blocks the same loads; this says so when the sheet is saved.
func CheckCSS(css string, domains []string) error {
	if len(css) > MaxCSS {
		return fmt.Errorf("%w: the style sheet is %d KB; at most %d KB", ErrInvalid, (len(css)+1023)/1024, MaxCSS>>10)
	}
	if !utf8.ValidString(css) {
		return fmt.Errorf("%w: the style sheet is not UTF-8 text", ErrInvalid)
	}
	return scanCSS(normalise(css), func(kind, v string) error {
		switch {
		case v == PinLayer && (kind == "ident" || kind == "at"):
			return fmt.Errorf("%w: the name %s is Fluyo's own; it keeps the booking controls visible. Use another layer name", ErrInvalid, PinLayer)
		case kind == "at" && v == "import":
			return fmt.Errorf("%w: @import is not allowed; put the rules in this style sheet itself", ErrInvalid)
		case kind == "func" && (v == "image-set" || v == "-webkit-image-set" || v == "image" || v == "src"):
			return fmt.Errorf("%w: %s() is not allowed; name each picture or font with url()", ErrInvalid, v)
		case kind == "url":
			return checkURL(v, domains)
		}
		return nil
	})
}

// PinLayer is the cascade layer of the pin sheet (web/public/book-pin.css); no custom sheet may name it.
const PinLayer = "fluyo-pin"

// normalise does what CSS Syntax 3 §3.3 does before tokenising: CR LF, CR and FF become LF, NUL
// becomes U+FFFD. The scanner then sees the same newlines, and so the same escapes and strings, as a browser.
func normalise(css string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n", "\f", "\n", "\x00", "\uFFFD").Replace(css)
}

func checkURL(raw string, domains []string) error {
	v := strings.TrimSpace(raw)
	short := v
	if len(short) > 60 {
		short = short[:60] + "…"
	}
	low := strings.ToLower(v)
	switch {
	case strings.HasPrefix(v, "#"):
		return nil
	case strings.HasPrefix(low, "data:image/"), strings.HasPrefix(low, "data:font/"):
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Port() != "" || u.User != nil {
		return fmt.Errorf("%w: url(%s) is not allowed; a picture or font is a data: URL or an https address on a domain the admin allowed", ErrInvalid, short)
	}
	host := strings.ToLower(u.Hostname())
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return nil
		}
	}
	return fmt.Errorf("%w: url(%s) is on %s, which is not an allowed domain; an admin can allow it on the Admin page", ErrInvalid, short, host)
}

// scanCSS calls visit for every at-rule ("at"), function ("func"), other name ("ident") and url()
// ("url") in css, which normalise has prepared, with the name lowered or the URL as written,
// comments skipped and escapes decoded. A quoted url() argument is a string, after which the scan
// goes on as the browser's does; an unquoted one runs to the first ), as a url or bad-url token does.
func scanCSS(css string, visit func(kind, v string) error) error {
	i := 0
	n := len(css)
	for i < n {
		c := css[i]
		switch {
		case c == '/' && i+1 < n && css[i+1] == '*':
			end := strings.Index(css[i+2:], "*/")
			if end < 0 {
				return nil
			}
			i += 2 + end + 2
		case c == '"' || c == '\'':
			_, i = readString(css, i)
		case c == '@':
			name, j := readIdent(css, i+1)
			if err := visit("at", name); err != nil {
				return err
			}
			i = max(j, i+1)
		case identStart(css, i):
			name, j := readIdent(css, i)
			if j < n && css[j] == '(' {
				if name == "url" {
					u, k := readURL(css, j+1)
					if err := visit("url", u); err != nil {
						return err
					}
					i = k
					continue
				}
				if err := visit("func", name); err != nil {
					return err
				}
			} else if err := visit("ident", name); err != nil {
				return err
			}
			i = max(j, i+1)
		default:
			i++
		}
	}
	return nil
}

func isName(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c >= 0x80
}

func identStart(s string, i int) bool {
	c := s[i]
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-' || c == '_' || c == '\\' || c >= 0x80
}

// readIdent reads a name from i, its escapes decoded and lowered; it returns the name and the index after it.
func readIdent(s string, i int) (string, int) {
	var b strings.Builder
	for i < len(s) {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s) && s[i+1] != '\n':
			r, j := readEscape(s, i+1)
			b.WriteRune(r)
			i = j
		case isName(c):
			b.WriteByte(c)
			i++
		default:
			return strings.ToLower(b.String()), i
		}
	}
	return strings.ToLower(b.String()), i
}

// readEscape decodes the escape after a backslash at i: up to six hex digits and one white space, or one character.
func readEscape(s string, i int) (rune, int) {
	j := i
	var v rune
	for j < len(s) && j-i < 6 && isHex(s[j]) {
		v = v*16 + hexVal(s[j])
		j++
	}
	if j == i {
		r, size := utf8.DecodeRuneInString(s[i:])
		return r, i + size
	}
	if j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n') {
		j++
	}
	if v == 0 || v > utf8.MaxRune || v >= 0xD800 && v <= 0xDFFF {
		v = utf8.RuneError
	}
	return v, j
}

func isHex(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

func hexVal(c byte) rune {
	switch {
	case c >= 'a':
		return rune(c-'a') + 10
	case c >= 'A':
		return rune(c-'A') + 10
	}
	return rune(c - '0')
}

// readString reads the quoted string at i, its escapes decoded; it returns its text and the index after it.
func readString(s string, i int) (string, int) {
	q := s[i]
	var b strings.Builder
	i++
	for i < len(s) {
		switch c := s[i]; {
		case c == q:
			return b.String(), i + 1
		case c == '\\' && i+1 < len(s):
			if s[i+1] == '\n' {
				i += 2
				continue
			}
			r, j := readEscape(s, i+1)
			b.WriteRune(r)
			i = j
		case c == '\n':
			return b.String(), i // a bad string ends at the line
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String(), i
}

// readURL reads the argument of url( from i and returns it with the index the scan goes on from: for
// a quoted URL the index after its string, for a bare one the index after the closing parenthesis.
func readURL(s string, i int) (string, int) {
	for i < len(s) && strings.IndexByte(" \t\n", s[i]) >= 0 {
		i++
	}
	if i < len(s) && (s[i] == '"' || s[i] == '\'') {
		// url( and a string: a function token, so what follows the string is tokenised as usual.
		return readString(s, i)
	}
	var b strings.Builder
	for i < len(s) && s[i] != ')' {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] != '\n' {
			r, j := readEscape(s, i+1)
			b.WriteRune(r)
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String(), min(i+1, len(s))
}
