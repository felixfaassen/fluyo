package calendar

import (
	"errors"
	"strings"
	"testing"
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
		{`@font-face { src: src("https://evil.test/f.woff2") }`, "src() is not allowed"},
		{strings.Repeat("a", MaxCSS+1), "at most 64 KB"},
	} {
		err := CheckCSS(tc.css, domains)
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%.60q: %v, want %q", tc.css, err, tc.want)
		}
	}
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
