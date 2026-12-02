package mail

import (
	"errors"
	"strings"
	"testing"
)

func TestRenderRoundTrip(t *testing.T) {
	var st senders
	st.put("a@x.test", DecideUpdates)
	st.put(`q"b\@x.test`, DecideBlock)
	st.put("a@x.test", DecideIn) // a decision replaces the earlier one
	boxes := map[string]string{"trash": "t", "Updates": "u", "Receipts": "r", "New senders": "n"}
	names := map[string]string{"t": "Deleted Items", "u": "Updates", "r": "Receipts", "n": "New senders"}
	script := render(st, boxes, names)

	got := parseState(script)
	if len(got.In) != 1 || got.In[0] != "a@x.test" || len(got.Updates) != 0 || len(got.Block) != 1 {
		t.Fatalf("state after round trip: %+v", got)
	}
	for _, want := range []string{
		`if address :all :is "from" ["q\"b\\@x.test"] { fileinto :mailboxid "t" "Deleted Items"; stop; }`,
		`if not address :all :is "from" ["a@x.test"] { fileinto :mailboxid "n" "New senders"; stop; }`,
		`include :personal :optional "managed";`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %s\n%s", want, script)
		}
	}
	if strings.Contains(script, `"u" "Updates"`) {
		t.Errorf("an empty list must not render a rule:\n%s", script)
	}
	// Without senders let in, every unlisted sender waits in New senders.
	if s := render(senders{}, boxes, names); !strings.Contains(s, "\r\nfileinto :mailboxid \"n\" \"New senders\"; stop;\r\n") {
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
