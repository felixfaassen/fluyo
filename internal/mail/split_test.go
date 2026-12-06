package mail

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fixture reads one of the seed newsletters in testdata/seed/updates, as make seed delivers them:
// its subject, its HTML or plain body and the content ids of its pictures.
func fixture(t *testing.T, name string) (subject, body string, plain bool, cids map[string]bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "seed", "updates", name))
	if err != nil {
		t.Fatal(err)
	}
	src := strings.ReplaceAll(string(b), "\r\n", "\n")
	subject = regexp.MustCompile(`(?m)^Subject: (.*)$`).FindStringSubmatch(src)[1]
	cids = map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^Content-ID: <([^>]+)>$`).FindAllStringSubmatch(src, -1) {
		cids[m[1]] = true
	}
	head, rest, _ := strings.Cut(src, "\n\n")
	if strings.Contains(head, "Content-Type: text/plain") {
		return subject, rest, true, cids
	}
	if !strings.Contains(head, "multipart/") {
		return subject, rest, false, cids
	}
	_, part, _ := strings.Cut(rest, "Content-Type: text/html; charset=utf-8\n\n")
	part, _, _ = strings.Cut(part, "\n--b1")
	return subject, part, false, cids
}

func titles(sp Split) []string {
	var out []string
	for _, s := range sp.Stories {
		out = append(out, s.Title)
	}
	return out
}

func TestSplitSeedNewsletters(t *testing.T) {
	for _, tc := range []struct {
		file    string
		titles  []string
		whole   bool
		plain   bool
		remote  bool
		picture []string // each story's picture, "" for none
		link    []string // each story's link, "" for none
	}{
		{file: "1-stadslab.eml",
			titles:  []string{"The school street stays", "Four more streets try it in spring"},
			picture: []string{"cid:street@stadslab.test", ""},
			link:    []string{"", "https://stadslab.test/trial"}},
		{file: "2-pakhuis.eml",
			titles:  []string{"Winter market, film nights and the ice rink"},
			picture: []string{"cid:market@pakhuis.test"}, link: []string{""}},
		{file: "3-binnenvaart.eml",
			titles:  []string{"Low water on the Waal held barges at half load for most of the week.", "Ports report", "The new locks at Terneuzen"},
			picture: []string{"", "", "cid:locks@binnenvaart.test"}, link: []string{"", "", ""}},
		{file: "4-fietsclub.eml",
			titles:  []string{"Winter rides start on Sunday", "A new route map", "Club evening"},
			picture: []string{"cid:street@fietsclub-ronde.test", "cid:locks@fietsclub-ronde.test", "cid:market@fietsclub-ronde.test"},
			link:    []string{"", "", ""}}, // its one picture on the web is a tracking pixel: it is no picture
		{file: "5-bieb-oost.eml", titles: []string{"Opening hours over the holidays"}, plain: true, picture: []string{""}, link: []string{""}},
		{file: "6-reisblad.eml",
			titles:  []string{"Three slow routes through the north", "Where to stay"},
			picture: []string{"https://picsum.photos/id/1018/1200/480", "https://picsum.photos/id/1043/600/300"},
			link:    []string{"", "https://reisblad.test/routes"}, remote: true},
		{file: "7-nachtkrant.eml", titles: []string{"After dark: the night ferry, the late market and a quiet bar"}, whole: true,
			picture: []string{""}, link: []string{""}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			subject, body, plain, cids := fixture(t, tc.file)
			var sp Split
			if plain {
				sp = splitPlain(body, subject)
			} else {
				sp = splitHTML(body, subject, cids)
			}
			if got := titles(sp); strings.Join(got, "|") != strings.Join(tc.titles, "|") {
				t.Fatalf("titles = %q, want %q", got, tc.titles)
			}
			if sp.Version != SplitVersion || sp.Remote != tc.remote {
				t.Errorf("version %d remote %v, want %d %v", sp.Version, sp.Remote, SplitVersion, tc.remote)
			}
			for i, s := range sp.Stories {
				if s.Whole != tc.whole || s.Plain != tc.plain {
					t.Errorf("story %d: whole %v plain %v", i, s.Whole, s.Plain)
				}
				if s.Picture != tc.picture[i] {
					t.Errorf("story %d picture = %q, want %q", i, s.Picture, tc.picture[i])
				}
				if s.Link != tc.link[i] {
					t.Errorf("story %d link = %q, want %q", i, s.Link, tc.link[i])
				}
				if !s.Whole && s.Lead == "" && s.Title != "Ports report" {
					t.Errorf("story %d %q has no lead", i, s.Title)
				}
				// Header and footer stay out: the masthead, the logo's words and the tracking pixel.
				for _, out := range []string{"Club news, December", "Vakblad Binnenvaart", "track.fietsclub", "style=", "<img", "<script"} {
					if strings.Contains(s.Text, out) || strings.Contains(s.Lead, out) {
						t.Errorf("story %d %q holds %q: %s", i, s.Title, out, s.Text)
					}
				}
			}
		})
	}
}

func TestSplitStoryText(t *testing.T) {
	subject, body, _, cids := fixture(t, "3-binnenvaart.eml")
	sp := splitHTML(body, subject, cids)
	intro, ports := sp.Stories[0], sp.Stories[1]
	if intro.Lead != "The forecast for next week is better." {
		t.Errorf("intro lead = %q", intro.Lead)
	}
	if !strings.Contains(ports.Text, "<table><tr><td><strong>Port</strong></td>") || !strings.Contains(ports.Text, "<td>Rotterdam</td><td>1,204,000</td>") {
		t.Errorf("ports report keeps its table as data, got %s", ports.Text)
	}
	_, body, _, cids = fixture(t, "1-stadslab.eml")
	st := splitHTML(body, "", cids).Stories[1]
	want := `<p>Want a trial in your street? Tell us before 31 January.</p><p><a href="https://stadslab.test/trial" target="_blank" rel="noopener noreferrer">Sign up your street</a></p>`
	if !strings.HasSuffix(st.Text, want) {
		t.Errorf("text = %s\nwant it to end with %s", st.Text, want)
	}
}

func TestSplitPlain(t *testing.T) {
	sp := splitPlain("Dear reader,\n\nOver the holidays the library keeps <shorter> hours:\n  24 December\n\nHappy reading", "Hours")
	s := sp.Stories[0]
	if s.Lead != "Over the holidays the library keeps <shorter> hours: 24 December" {
		t.Errorf("lead = %q", s.Lead)
	}
	if s.Text != "<p>Dear reader,</p><p>Over the holidays the library keeps &lt;shorter&gt; hours:<br>  24 December</p><p>Happy reading</p>" {
		t.Errorf("text = %q", s.Text)
	}
}

// The text of a story is safe to put in a page: only kept tags, no attributes but checked links.
func TestSplitSafe(t *testing.T) {
	src := `<h2 onclick="x()">One <img src=x onerror=alert(1)></h2><p style="color:red">Hi <a href="javascript:alert(1)">no</a>
		<a href="https://ok.test/a?b=1&amp;c=2" onmouseover="x">yes</a><script>alert(1)</script><span class="x">&lt;b&gt;</span></p>
		<h2>Two</h2><p>Unsubscribe here</p><iframe src="https://evil.test"></iframe>`
	sp := splitHTML(src, "s", nil)
	if len(sp.Stories) != 2 {
		t.Fatalf("stories = %q", titles(sp))
	}
	got := sp.Stories[0].Text
	want := `<p>Hi no <a href="https://ok.test/a?b=1&amp;c=2" target="_blank" rel="noopener noreferrer">yes</a>&lt;b&gt;</p>`
	if got != want {
		t.Errorf("text = %s\nwant   %s", got, want)
	}
	if sp.Stories[1].Text != "" {
		t.Errorf("footer kept: %s", sp.Stories[1].Text)
	}
}

func TestSplitCards(t *testing.T) {
	card := func(n int) string {
		return `<td><a href="https://shop.test/` + string(rune('a'+n)) + `"><img src="cid:p` + string(rune('a'+n)) + `" width="280" height="200"></a>
			<p><b>Coat ` + string(rune('A'+n)) + `</b><br>Warm wool for the winter.</p><a href="https://shop.test/` + string(rune('a'+n)) + `">Shop</a></td>`
	}
	src := `<table><tr><td><img src="cid:logo" width="200" height="50"></td></tr><tr>` + card(0) + card(1) + card(2) + `</tr></table>`
	sp := splitHTML(src, "New coats", map[string]bool{"pa": true, "pb": true, "pc": true, "logo": true})
	if got := strings.Join(titles(sp), "|"); got != "Coat A|Coat B|Coat C" {
		t.Fatalf("titles = %s", got)
	}
	if s := sp.Stories[1]; s.Picture != "cid:pb" || s.Link != "https://shop.test/b" || s.Lead != "Warm wool for the winter." {
		t.Errorf("card = %+v", s)
	}
}

func TestClip(t *testing.T) {
	if got := clip("one two three four", 9); got != "one two…" {
		t.Errorf("clip = %q", got)
	}
	if got := clip("ééééé", 5); got != "éé…" {
		t.Errorf("clip = %q", got)
	}
}
