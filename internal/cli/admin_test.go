package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/felixfaassen/fluyo/internal/calendar"
)

// TestAdminBookingVerbs: a non-admin gets the API's 403 on both verbs; an admin reads the default
// policy and changes it, flags left out keeping their value.
func TestAdminBookingVerbs(t *testing.T) {
	f, h := loggedIn(t)
	for _, args := range [][]string{{"admin", "booking", "show"}, {"admin", "booking", "set", "--ahead", "14"}} {
		if code := h.run(args...); code != 1 || !strings.Contains(h.err.String(), "only a Fluyo admin") {
			t.Errorf("%v as a non-admin: exit %d %q", args, code, h.err.String())
		}
	}
	f.admin.Store(true)
	if code := h.run("booking", "set", "--ahead", "28", "--notice", "60"); code != 0 {
		t.Fatalf("the admin's own booking page: exit %d %s", code, h.err.String())
	}
	for _, tc := range []struct {
		args []string
		out  string
	}{
		{[]string{"admin", "booking", "show"}, "Booking links:   allowed\nLongest window:  56 days\nShortest notice: 0 min\nOutside agents:  allowed\n"},
		{[]string{"admin", "booking", "set", "--ahead", "14", "--notice", "240", "--agents=false"}, "Booking links:   allowed\nLongest window:  14 days\nShortest notice: 240 min\nOutside agents:  not allowed\n"},
		{[]string{"admin", "booking", "set", "--allowed=false"}, "Booking links:   not allowed\nLongest window:  14 days\nShortest notice: 240 min\nOutside agents:  not allowed\n"},
	} {
		h.out.Reset()
		if code := h.run(tc.args...); code != 0 || h.out.String() != tc.out {
			t.Errorf("%v: exit %d\n%s\nwant\n%s%s", tc.args, code, h.out.String(), tc.out, h.err.String())
		}
	}
	if f.op != "" {
		t.Errorf("the policy reached the mail server: %s", f.op)
	}

	// Under the policy (14 days, 240 minutes) a save of another field keeps the person's own window and notice.
	if code := h.run("booking", "set", "--before", "10"); code != 0 {
		t.Fatalf("booking set under the policy: exit %d %s", code, h.err.String())
	}
	h.out.Reset()
	if code := h.run("booking", "show", "--json"); code != 0 {
		t.Fatalf("booking show --json: exit %d", code)
	}
	var page calendar.BookingPage
	if err := json.Unmarshal(h.out.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Own != (calendar.Limits{Ahead: 28, Notice: 60}) || page.Ahead != 14 || page.Notice != 240 || page.Before != 10 {
		t.Errorf("booking set under the policy: own %+v, applies %d days %d min, before %d", page.Own, page.Ahead, page.Notice, page.Before)
	}
	h.out.Reset()
	if code := h.run("admin", "booking", "show", "--json"); code != 0 || !strings.Contains(h.out.String(), `"allowed": false`) {
		t.Errorf("show --json: exit %d %s", code, h.out.String())
	}
	for _, bad := range [][]string{
		{"admin", "booking", "set", "--agents=maybe"},
		{"admin", "booking", "nonsense"},
		{"admin", "calendar", "show"},
	} {
		if code := h.run(bad...); code != 2 {
			t.Errorf("%v: exit %d, want 2", bad, code)
		}
	}
	if code := h.run("admin", "booking", "set", "--ahead", "90"); code != 1 {
		t.Errorf("a window past 8 weeks: exit %d", code)
	}
}
