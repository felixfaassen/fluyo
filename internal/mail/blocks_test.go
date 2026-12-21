package mail

import (
	"strings"
	"testing"
)

// An offer of times in the text goes out as its own HTML in the HTML part, the text around it as
// written, and the plain signature under it when there is no HTML one.
func TestBlocksHTML(t *testing.T) {
	block := Block{Text: "Tuesday 8 December\n10:00  https://x.test/t/a/1", HTML: `<table><a href="https://x.test/t/a/1">10:00</a></table>`}
	d := Draft{Text: "Hi <Tomás>,\n\nPick a time:\n\n" + block.Text + "\n\nNoor\n-- \nNoor Bakker", Signature: "Noor Bakker", Blocks: []Block{block}}
	got := signHTML(d, "")
	want := `<div style="white-space:pre-wrap">Hi &lt;Tomás&gt;,` + "\n\n" + `Pick a time:</div>` + block.HTML +
		`<div style="white-space:pre-wrap">Noor</div><br><div style="white-space:pre-wrap">-- ` + "\nNoor Bakker</div>"
	if !strings.Contains(got, want) {
		t.Fatalf("html:\n%s\nwant in it:\n%s", got, want)
	}
	// Without a block or an HTML signature the message stays plain text.
	if signHTML(Draft{Text: "Hi", Signature: "Noor"}, "") != "" {
		t.Fatal("a plain message got an HTML part")
	}
	// A block the person edited is not in the text: the text goes out as written.
	d.Text = strings.Replace(d.Text, "10:00", "10:15", 1)
	if got := signHTML(d, ""); strings.Contains(got, "<table>") || !strings.Contains(got, "10:15  https://x.test/t/a/1") {
		t.Fatalf("an edited block: %s", got)
	}
}
