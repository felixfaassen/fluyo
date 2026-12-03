package mail

import (
	"errors"
	"slices"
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
	if got, err := sender("@MobilityDays.EU"); err != nil || got != "@mobilitydays.eu" {
		t.Errorf("sender of a domain: %q %v", got, err)
	}
	for _, bad := range []string{"", "not an address", "Bob <bob@x.test>", "a@b\r\nx",
		"@", "@localhost", "@a..b", "@-x.test", "@x .test", "@x.test\"", "@" + strings.Repeat("a", 64) + ".test"} {
		if _, err := sender(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("sender(%q): %v, want ErrInvalid", bad, err)
		}
	}
}

func TestRenderDomains(t *testing.T) {
	var st senders
	st.put("@mobilitydays.eu", DecideUpdates)
	st.put("eva@mobilitydays.eu", DecideIn) // an address decision wins over its domain's
	st.put("@spam.test", DecideBlock)
	st.put("@friends.test", DecideIn)
	boxes := map[string]string{"trash": "t", "Updates": "u", "Receipts": "r", "New senders": "n"}
	names := map[string]string{"t": "Deleted Items", "u": "Updates", "r": "Receipts", "n": "New senders"}
	script := render(st, boxes, names)

	if got := parseState(script); !slices.Equal(got.In, []string{"@friends.test", "eva@mobilitydays.eu"}) ||
		!slices.Equal(got.Updates, []string{"@mobilitydays.eu"}) || !slices.Equal(got.Block, []string{"@spam.test"}) {
		t.Fatalf("state after round trip: %+v", got)
	}
	want := `if not address :all :is "from" ["eva@mobilitydays.eu"] { ` +
		`if address :domain :is "from" ["spam.test"] { fileinto :mailboxid "t" "Deleted Items"; stop; } ` +
		`if address :domain :is "from" ["mobilitydays.eu"] { fileinto :mailboxid "u" "Updates"; stop; } ` +
		`if not address :domain :is "from" ["friends.test"] { fileinto :mailboxid "n" "New senders"; stop; } }` + "\r\n"
	if !strings.Contains(script, want) {
		t.Errorf("script lacks\n%s\n%s", want, script)
	}
	if strings.Contains(script, `:all :is "from" ["@`) || strings.Contains(script, `:domain :is "from" ["eva`) {
		t.Errorf("a domain in an address rule or an address in a domain rule:\n%s", script)
	}
}

// A script written before domain decisions existed parses to the same state and renders the same.
func TestParseStateWithoutDomains(t *testing.T) {
	old := "# Managed by Fluyo: changes made here are overwritten.\r\n" +
		`# fluyo-state: {"in":["a@x.test"],"block":[],"updates":["n@y.test"],"receipts":null}` + "\r\n" +
		`require ["fileinto", "mailboxid", "include"];` + "\r\n" +
		`if address :all :is "from" ["n@y.test"] { fileinto :mailboxid "u" "Updates"; stop; }` + "\r\n" +
		`if not address :all :is "from" ["a@x.test"] { fileinto :mailboxid "n" "New senders"; stop; }` + "\r\n" +
		`include :personal :optional "managed";` + "\r\n"
	st := parseState(old)
	if !slices.Equal(st.In, []string{"a@x.test"}) || !slices.Equal(st.Updates, []string{"n@y.test"}) {
		t.Fatalf("state: %+v", st)
	}
	boxes := map[string]string{"trash": "t", "Updates": "u", "Receipts": "r", "New senders": "n"}
	names := map[string]string{"t": "Deleted Items", "u": "Updates", "r": "Receipts", "n": "New senders"}
	if got := render(st, boxes, names); !strings.Contains(got, old[strings.Index(old, "require"):]) {
		t.Errorf("rules changed:\n%s", got)
	}
}

func TestMatches(t *testing.T) {
	own := map[string]bool{"eva@mobilitydays.eu": true}
	for _, c := range []struct {
		addr, who string
		want      bool
	}{
		{"Bob@X.test", "bob@x.test", true},
		{"bob@x.test", "ann@x.test", false},
		{"Jan@MobilityDays.eu", "@mobilitydays.eu", true},
		{"eva@mobilitydays.eu", "@mobilitydays.eu", false}, // her own decision stands
		{"a@sub.mobilitydays.eu", "@mobilitydays.eu", false},
		{"a@notmobilitydays.eu", "@mobilitydays.eu", false},
	} {
		if got := matches(c.addr, c.who, own); got != c.want {
			t.Errorf("matches(%q, %q) = %v", c.addr, c.who, got)
		}
	}
}
