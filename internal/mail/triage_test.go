package mail

import (
	"errors"
	"strings"
	"testing"
)

func TestRenderRoundTrip(t *testing.T) {
	var st senders
	st.put("a@x.test", ScreenFeed)
	st.put(`q"b\@x.test`, ScreenOut)
	st.put("a@x.test", ScreenIn) // a decision replaces the earlier one
	boxes := map[string]string{"trash": "t", "Feed": "f", "Paper Trail": "p", "Screener": "s"}
	names := map[string]string{"t": "Deleted Items", "f": "Feed", "p": "Paper Trail", "s": "Screener"}
	script := render(st, boxes, names)

	got := parseState(script)
	if len(got.In) != 1 || got.In[0] != "a@x.test" || len(got.Feed) != 0 || len(got.Out) != 1 {
		t.Fatalf("state after round trip: %+v", got)
	}
	for _, want := range []string{
		`if address :all :is "from" ["q\"b\\@x.test"] { fileinto :mailboxid "t" "Deleted Items"; stop; }`,
		`if not address :all :is "from" ["a@x.test"] { fileinto :mailboxid "s" "Screener"; stop; }`,
		`include :personal :optional "managed";`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %s\n%s", want, script)
		}
	}
	if strings.Contains(script, `"f" "Feed"`) {
		t.Errorf("an empty list must not render a rule:\n%s", script)
	}
	// Without screened-in senders, every unlisted sender waits in the Screener.
	if s := render(senders{}, boxes, names); !strings.Contains(s, "\r\nfileinto :mailboxid \"s\" \"Screener\"; stop;\r\n") {
		t.Errorf("empty state:\n%s", s)
	}
}

func TestSender(t *testing.T) {
	if got, err := sender("Bob@Example.TEST"); err != nil || got != "bob@example.test" {
		t.Errorf("sender: %q %v", got, err)
	}
	for _, bad := range []string{"", "not an address", "Bob <bob@x.test>", "a@b\r\nx"} {
		if _, err := sender(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("sender(%q): %v, want ErrInvalid", bad, err)
		}
	}
}
