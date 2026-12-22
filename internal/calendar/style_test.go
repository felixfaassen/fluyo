package calendar

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCheckCSS(t *testing.T) {
	domains := []string{"cdn.example.com", "fonts.gstatic.com"}
	for _, ok := range []string{
		``,
		`.fluyo-page { --accent: #b3261e; color: #222 } .fluyo-title { font-family: "Okafor Sans", serif }`,
		`.fluyo-logo { background: url(data:image/png;base64,iVBORw0KGgo=) no-repeat }`,
		`.fluyo-logo { background-image: url("https://cdn.example.com/logo.svg") }`,
		`.fluyo-logo { background-image: url( 'https://img.cdn.example.com/logo.png' ) }`,
		`@font-face { font-family: X; src: url(https://fonts.gstatic.com/s/x.woff2) format("woff2"), local(X) }`,
		`.a { filter: url(#soft) } .b::before { content: "url(https://evil.test/x)" }`,
		`/* url(https://evil.test/x) and @import "y" */ .a { color: red }`,
		`@media (min-width: 40em) { .fluyo-card { border-radius: 0 } } @layer brand { .a { color: red } }`,
	} {
		if err := CheckCSS(ok, domains); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, tc := range []struct{ css, want string }{
		{`@import url(https://cdn.example.com/a.css);`, "@import is not allowed"},
		{`@IMPORT "https://evil.test/a.css";`, "@import is not allowed"},
		{`@\69mport "x.css";`, "@import is not allowed"},
		{`.a { background: url(https://evil.test/x.png) }`, "evil.test, which is not an allowed domain"},
		{`.a { background: URL("https://evil.test/x.png") }`, "not an allowed domain"},
		{`.a { background: u\72l(https://evil.test/x.png) }`, "not an allowed domain"},
		{`.a { background: url("https://evil.test\2f x.png") }`, "not an allowed domain"},
		{`.a { background: url(https://cdn.example.com.evil.test/x.png) }`, "not an allowed domain"},
		{`.a { background: url(http://cdn.example.com/x.png) }`, "is not allowed"},
		{`.a { background: url(//cdn.example.com/x.png) }`, "is not allowed"},
		{`.a { background: url(/api/v1/settings/booking) }`, "is not allowed"},
		{`.a { background: url(https://cdn.example.com:8443/x.png) }`, "is not allowed"},
		{`.a { background: url(data:text/html,<b>x</b>) }`, "is not allowed"},
		{`.a { background: image-set("https://evil.test/x.png" 1x) }`, "image-set() is not allowed"},
		{`.a { background: -webkit-image-set("x.png" 1x) }`, "image-set() is not allowed"},
		{`.a { background: image("https://evil.test/x.png") }`, "image() is not allowed"},
		{`@font-face { src: src("https://evil.test/f.woff2") }`, "src() is not allowed"},
		{strings.Repeat("a", MaxCSS+1), "at most 64 KB"},
		// A quoted url() argument is a string; the scan goes on after it, not at the next ).
		{`a{--x:url("data:image/png" ")" );} b{background:url(https://evil.example/x)} c{--y:"}`, "evil.example, which is not an allowed domain"},
		{`a{--x:url("data:image/png" ")" );} @import "https://evil.example/a.css"; c{--y:"}`, "@import is not allowed"},
		// CR, CR LF and FF are newlines (CSS Syntax 3.3): they end an escape's white space and a string.
		{"a{background:u\\72\r\nl(https://evil.example/x)}", "not an allowed domain"},
		{"@\\69\rmport \"https://evil.example/a.css\";", "@import is not allowed"},
		{"@\\69\fmport \"https://evil.example/a.css\";", "@import is not allowed"},
		{"a{x:\"\r} b{background:url(https://evil.example/x)} c{y:\"}", "not an allowed domain"},
		{"a{x:\"\f} b{background:url(https://evil.example/x)} c{y:\"}", "not an allowed domain"},
		// The pin sheet's layer, or a layer inside it, would beat the pin.
		{`@layer fluyo-pin { .fluyo-privacy { display: none !important } }`, "fluyo-pin is Fluyo's own"},
		{`@layer fluyo-pin.x { .fluyo-privacy { display: none !important } }`, "fluyo-pin is Fluyo's own"},
		{`@layer a, fluyo-pin;`, "fluyo-pin is Fluyo's own"},
		{`@layer fluyo\-pin { .a { color: red } }`, "fluyo-pin is Fluyo's own"},
		{`@layer fluyo\2d pin { .a { color: red } }`, "fluyo-pin is Fluyo's own"},
		{`@layer \66luyo-pin { .a { color: red } }`, "fluyo-pin is Fluyo's own"},
		{`@media screen { @layer FLUYO-PIN.x { .a { color: red } } }`, "fluyo-pin is Fluyo's own"},
	} {
		err := CheckCSS(tc.css, domains)
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%.60q: %v, want %q", tc.css, err, tc.want)
		}
	}
}

// FuzzCheckCSS: the scanner ends on any input, never panics, and refuses an outside url() it finds
// after any prefix that closes its own blocks, strings and comments.
func FuzzCheckCSS(f *testing.F) {
	for _, seed := range []string{``, `a{b:url("x" ")")}`, "u\\72\r\nl(", "\"\r", `/* x`, `url(`, `\`, `@\69mport`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, prefix string) {
		_ = CheckCSS(prefix, nil)
		if strings.ContainsAny(prefix, "\"'\\(/{") {
			return // the prefix could still open a string, an escape, a function, a comment or a block
		}
		css := prefix + ";} .a{background:url(https://evil.example/x)}"
		if err := CheckCSS(css, nil); err == nil && len(css) <= MaxCSS && utf8.ValidString(css) {
			t.Errorf("%q passed", css)
		}
	})
}

func TestPageStyleClean(t *testing.T) {
	p := PageStyle{CSS: `.a { background: url(https://CDN.example.com/x.png) }`, Domains: []string{" CDN.Example.com. ", "", "cdn.example.com"}}
	if err := p.Clean(); err != nil || len(p.Domains) != 1 || p.Domains[0] != "cdn.example.com" {
		t.Fatalf("clean: %v %q", err, p.Domains)
	}
	for _, bad := range []string{"https://cdn.example.com", "cdn.example.com/x", "*.example.com", "localhost", "a b.com"} {
		p := PageStyle{Domains: []string{bad}}
		if err := p.Clean(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	none := PageStyle{}
	if err := none.Clean(); err != nil || none.Domains == nil {
		t.Errorf("no domains: %v %#v", err, none.Domains)
	}
}
