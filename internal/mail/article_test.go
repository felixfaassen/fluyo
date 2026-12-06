package mail

import (
	"context"
	"slices"
	"strings"
	"testing"
)

const base = "https://fluyo.example.test/api/v1/mail/messages/m1/pictures/"

func body(t *testing.T, src string, allowed bool) (string, string, string) {
	t.Helper()
	doc, images, hero := sanitize(src, base, map[string]bool{"logo@x": true}, allowed)
	_, b, ok := strings.Cut(doc, "<body>")
	if !ok {
		t.Fatalf("no body in %q", doc)
	}
	return strings.TrimSuffix(b, "</body></html>"), images, hero
}

func TestSanitizeDropsWhatRuns(t *testing.T) {
	for _, c := range []struct{ name, in, gone string }{
		{"script", `<p>Hi</p><script>alert(1)</script>`, "alert"},
		{"onerror", `<img src="https://x.test/a.png" onerror="alert(1)">`, "onerror"},
		{"onclick on a link", `<a href="https://x.test" onclick="alert(1)">x</a>`, "onclick"},
		{"javascript link", `<a href="javascript:alert(1)">x</a>`, "javascript"},
		{"javascript link with a tab", `<a href="java	script:alert(1)">x</a>`, "script"},
		{"form", `<form action="https://x.test"><input name="q"><button>Go</button></form>`, "<form"},
		{"input", `<form action="https://x.test"><input name="q"></form>`, "<input"},
		{"base", `<base href="https://x.test/">`, "<base"},
		{"meta refresh", `<meta http-equiv="refresh" content="0;url=https://x.test">`, "refresh"},
		{"iframe", `<iframe src="https://x.test"></iframe>`, "iframe"},
		{"svg script", `<svg><script>alert(1)</script></svg>`, "alert"},
		{"css import", `<style>@import url(https://x.test/a.css); p{color:red}</style>`, "@import"},
		{"css escape", `<p style="background:u\72l(https://track.test/p.gif)">x</p>`, "track.test"},
		{"own api, relative", `<img src="/api/v1/mail/messages/m2">`, "/api/"},
		{"own api, absolute", `<img src="https://fluyo.example.test/api/v1/mail/messages/m2">`, "/api/"},
		{"own api, protocol-relative", `<img src="//fluyo.example.test/api/v1/mail/messages/m2">`, "/api/"},
		{"own api, link", `<a href="https://fluyo.example.test/api/v1/mail/trash/empty">x</a>`, "/api/"},
		{"own api, background", `<td background="/api/v1/x">x</td>`, "/api/"},
		{"own api, css", `<p style="background:url(/api/v1/mail/messages/m2)">x</p>`, "/api/"},
		{"srcset", `<img src="cid:logo@x" srcset="https://track.test/a.png 2x">`, "track.test"},
		{"css with </style", `<p style="color:red</style><b>evil">x</p>`, "evil"},
		{"css with an unclosed url", `<p style="background:url(https://track.test/p.gif">x</p>`, "track.test"},
		{"css that the @import cut puts together", `<style></sty@import ;le><img src="/api/v1/x"></style>`, "/api/"},
	} {
		for _, allowed := range []bool{false, true} {
			if got, _, _ := body(t, c.in, allowed); strings.Contains(got, c.gone) {
				t.Errorf("%s (allowed %v): %q still has %q", c.name, allowed, got, c.gone)
			}
		}
	}
}

func TestSanitizeBlocksCSSPictures(t *testing.T) {
	for _, in := range []string{`<p style="background:url(https://track.test/p.gif)">x</p>`,
		`<style>p{background:url('https://track.test/p.gif')}</style>`} {
		if got, images, _ := body(t, in, false); strings.Contains(got, "track.test") || images != ImagesBlocked {
			t.Errorf("%q: images %q, body %q", in, images, got)
		}
		if got, _, _ := body(t, in, true); !strings.Contains(got, "track.test") {
			t.Errorf("%q allowed: %q", in, got)
		}
	}
}

func TestSanitizeKeepsTheLayout(t *testing.T) {
	got, images, _ := body(t, `<html><head><title>T</title><style>.c{color:#123}</style></head>`+
		`<body bgcolor="ffffff" text="#eee" background="cid:logo@x" style="color:#222" id="top"><table width="600"><tr><td class="c" style="padding:8px">Hi <a href="https://x.test/a">read</a></td></tr></table></body></html>`, false)
	for _, want := range []string{`<style>.c{color:#123}</style>`, `<div id="top" style="background-color:#ffffff;color:#eee;background-image:url(&#34;` + base + `logo@x&#34;);color:#222">`, `<table width="600">`,
		`style="padding:8px"`, `href="https://x.test/a" target="_blank" rel="noopener noreferrer"`} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	if images != ImagesNone || strings.Contains(got, "<title>") {
		t.Errorf("images %q, body %q", images, got)
	}
}

func TestSanitizeRemoteImages(t *testing.T) {
	in := `<p>x</p><img src="https://pics.test/a.png" alt="A street" width="200" height="200"><img src="https://pics.test/pixel.gif" width="1" height="1">`
	got, images, _ := body(t, in, false)
	if images != ImagesBlocked || strings.Contains(got, "pics.test") || !strings.Contains(got, `alt="A street"`) || !strings.Contains(got, "data-blocked") {
		t.Errorf("blocked: images %q, body %q", images, got)
	}
	got, images, _ = body(t, in, true)
	if images != ImagesAllowed || !strings.Contains(got, `src="https://pics.test/a.png"`) || !strings.Contains(got, `referrerpolicy="no-referrer"`) {
		t.Errorf("allowed: images %q, body %q", images, got)
	}
	if strings.Contains(got, "pixel") {
		t.Errorf("tracking pixel kept: %q", got)
	}
	got, _, _ = body(t, `<img src="http://pics.test/a.png">`, true)
	if !strings.Contains(got, `src="https://pics.test/a.png"`) {
		t.Errorf("http picture not upgraded: %q", got)
	}
}

func TestSanitizeCSP(t *testing.T) {
	doc, _, _ := sanitize(`<p>x</p>`, base, nil, false)
	// flow-root keeps a first child's margin inside the body, so the frame the page sizes to body.scrollHeight holds it.
	if !strings.Contains(doc, "html,body{margin:0!important}body{overflow-wrap:break-word;display:flow-root}") {
		t.Errorf("no flow-root body: %q", doc)
	}
	if !strings.Contains(doc, `default-src &#39;none&#39;; script-src &#39;none&#39;`) || !strings.Contains(doc, "img-src data: "+base+`"`) {
		t.Errorf("blocked CSP: %q", doc)
	}
	doc, _, _ = sanitize(`<p>x</p>`, base, nil, true)
	if !strings.Contains(doc, "img-src data: "+base+" https:") {
		t.Errorf("allowed CSP: %q", doc)
	}
}

func TestSanitizeCid(t *testing.T) {
	got, images, _ := body(t, `<img src="cid:logo@x"><img src="cid:other@x"><p style="background:url(cid:logo@x)">x</p>`, false)
	if !strings.Contains(got, `src="`+base+`logo@x"`) || !strings.Contains(got, `url(&#34;`+base+`logo@x&#34;)`) {
		t.Errorf("cid not rewritten: %q", got)
	}
	if strings.Contains(got, "other@x") || images != ImagesNone {
		t.Errorf("unknown cid kept or counted remote: %q %q", got, images)
	}
}

func TestSanitizeHero(t *testing.T) {
	in := `<img src="https://pics.test/logo.png" width="120" height="40"><img src="https://pics.test/hero.jpg" width="600" height="300"><img src="https://pics.test/b.jpg" width="600" height="300">`
	got, _, hero := body(t, in, true)
	if hero != "https://pics.test/hero.jpg" || strings.Contains(got, "hero.jpg") || !strings.Contains(got, "b.jpg") {
		t.Errorf("hero %q, body %q", hero, got)
	}
	if _, _, hero := body(t, in, false); hero != "" {
		t.Errorf("hero %q while blocked", hero)
	}
	for _, in := range []string{
		`<img src="https://pics.test/tall.jpg" width="600" height="900">`,
		`<img src="https://pics.test/strip.jpg" width="1200" height="100">`,
		`<p>1</p><img src="https://pics.test/1.png" width="50" height="50"><img src="https://pics.test/2.png" width="50" height="50"><img src="https://pics.test/3.png" width="50" height="50"><img src="https://pics.test/late.jpg" width="600" height="300">`,
	} {
		if _, _, hero := body(t, in, true); hero != "" {
			t.Errorf("hero %q from %q", hero, in)
		}
	}
}

func TestShowImagesAndBlockAgain(t *testing.T) {
	ctx := context.Background()
	f := updates()
	m := f.serve(t)
	if err := m.ShowImages(ctx, "Lab@Stadslab.example", true); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.ImageSenders(ctx); !slices.Equal(got, []string{"lab@stadslab.example"}) {
		t.Errorf("image senders: %v", got)
	}
	if !strings.Contains(f.script, `"images":["lab@stadslab.example"]`) {
		t.Errorf("the choice is kept in the Sieve state: %s", f.script)
	}
	if h, _ := m.Hidden(ctx); len(h) != 0 {
		t.Errorf("showing images hides nobody: %v", h)
	}
	if err := m.ShowImages(ctx, "lab@stadslab.example", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.ImageSenders(ctx); len(got) != 0 || strings.Contains(f.script, `"images"`) {
		t.Errorf("blocked again: %v %s", got, f.script)
	}
	// Blocking an address that a domain entry allows takes that entry out too; other domains stay.
	for _, s := range []string{"@stadslab.example", "@pakhuis.example"} {
		if err := m.ShowImages(ctx, s, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.ShowImages(ctx, "lab@stadslab.example", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.ImageSenders(ctx); !slices.Equal(got, []string{"@pakhuis.example"}) {
		t.Errorf("blocking an address under an allowed domain: %v", got)
	}
	if err := m.ShowImages(ctx, "not an address", true); err == nil {
		t.Error("a sender that is no address is refused")
	}
}
