package cli

import (
	"strings"
	"testing"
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
