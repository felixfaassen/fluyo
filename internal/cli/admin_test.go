package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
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
		{"admin", "calendar", "nonsense"},
		{"admin", "calendar", "set", "everything"},
		{"admin", "calendar", "share", "k.b", "maybe"},
	} {
		if code := h.run(bad...); code != 2 {
			t.Errorf("%v: exit %d, want 2", bad, code)
		}
	}
	if code := h.run("admin", "booking", "set", "--ahead", "90"); code != 1 {
		t.Errorf("a window past 8 weeks: exit %d", code)
	}
}

// TestStyleVerbs: the admin sets the look of the public pages from a file, with domains and people's
// own sheets; a person's own sheet is refused until that is allowed; an outside url() is refused.
func TestStyleVerbs(t *testing.T) {
	f, h := loggedIn(t)
	sheet := filepath.Join(t.TempDir(), "brand.css")
	if err := os.WriteFile(sheet, []byte(".fluyo-title { color: #b3261e }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := h.run("admin", "booking", "style"); code != 1 || !strings.Contains(h.err.String(), "only a Fluyo admin") {
		t.Errorf("style as a non-admin: exit %d %q", code, h.err.String())
	}
	f.admin.Store(true)
	for _, tc := range []struct {
		args []string
		out  string
	}{
		{[]string{"admin", "booking", "style"}, "People's own style: not allowed\nOutside domains:    none; only data: URLs\nStyle sheet: none\n"},
		{[]string{"admin", "booking", "set-style", "--file", sheet, "--domains", "fonts.gstatic.com, CDN.example.com"},
			"People's own style: not allowed\nOutside domains:    fonts.gstatic.com, cdn.example.com\nStyle sheet:\n.fluyo-title { color: #b3261e }\n"},
		{[]string{"booking", "style"}, "Your own style: not allowed; a saved one is kept but not served\nYour style sheet: none\n"},
	} {
		h.out.Reset()
		if code := h.run(tc.args...); code != 0 || h.out.String() != tc.out {
			t.Errorf("%v: exit %d\n%s\nwant\n%s%s", tc.args, code, h.out.String(), tc.out, h.err.String())
		}
	}
	h.err.Reset()
	if code := h.run("booking", "set-style", "--file", sheet); code != 1 || !strings.Contains(h.err.String(), "does not let people add their own") {
		t.Errorf("own sheet while not allowed: exit %d %q", code, h.err.String())
	}
	h.out.Reset()
	if code := h.run("admin", "booking", "set-style", "--people=true"); code != 0 || !strings.Contains(h.out.String(), "People's own style: allowed\nOutside domains:    fonts.gstatic.com, cdn.example.com\nStyle sheet:\n.fluyo-title") {
		t.Errorf("allow people, keeping the rest: exit %d %s", code, h.out.String())
	}
	h.app.in = strings.NewReader(".fluyo-logo { background: url(https://evil.test/logo.png) }")
	h.err.Reset()
	if code := h.run("booking", "set-style", "--file", "-"); code != 1 || !strings.Contains(h.err.String(), "not an allowed domain") {
		t.Errorf("outside url: exit %d %q", code, h.err.String())
	}
	h.out.Reset()
	if code := h.run("booking", "set-style", "--file", sheet); code != 0 || !strings.Contains(h.out.String(), "Your own style: allowed\nYour style sheet:\n.fluyo-title") {
		t.Errorf("own sheet: exit %d %s %s", code, h.out.String(), h.err.String())
	}
	for _, bad := range [][]string{{"booking", "set-style"}, {"booking", "set-style", "--clear", "--file", sheet}, {"admin", "booking", "set-style", "--people=maybe"}} {
		if code := h.run(bad...); code != 2 {
			t.Errorf("%v: exit %d, want 2", bad, code)
		}
	}
}

// TestAdminCalendarVerbs: a non-admin gets the API's 403; an admin sets what colleagues see (which
// applies to their own calendar at once), makes a shared calendar and switches one off; rooms list
// for everyone.
func TestAdminCalendarVerbs(t *testing.T) {
	f, h := loggedIn(t)
	if code := h.run("admin", "calendar", "show"); code != 1 || !strings.Contains(h.err.String(), "only a Fluyo admin") {
		t.Errorf("show as a non-admin: exit %d %q", code, h.err.String())
	}
	h.out.Reset()
	if code := h.run("calendar", "rooms"); code != 0 || h.out.String() != "Room Maas  maas@example.com  First floor\n" {
		t.Errorf("calendar rooms: exit %d %q %s", code, h.out.String(), h.err.String())
	}
	f.admin.Store(true)
	h.out.Reset()
	// Applied 1: the admin's own calendar took the setting at once.
	if code := h.run("admin", "calendar", "set", "details"); code != 0 ||
		!strings.HasPrefix(h.out.String(), "Colleagues see:  titles, times and places\nApplied:         1 people\n") ||
		!strings.Contains(h.out.String(), "k.oc  Office closures  everyone reads it") || !strings.Contains(h.out.String(), "Room Maas") {
		t.Errorf("set details: exit %d, op %q\n%s%s", code, f.op, h.out.String(), h.err.String())
	}
	h.out.Reset()
	if code := h.run("admin", "calendar", "new", "Team holidays"); code != 0 || f.op != `CreateShared "Team holidays"` ||
		!strings.HasPrefix(h.out.String(), "Made Team holidays (k.n); everyone reads it.") {
		t.Errorf("new: exit %d, op %q, %q", code, f.op, h.out.String())
	}
	h.out.Reset()
	if code := h.run("admin", "calendar", "share", "k.bm", "off"); code != 0 || f.op != `SetShared ["k.bm",false]` ||
		h.out.String() != "Board meetings: only the admins see it.\n" {
		t.Errorf("share off: exit %d, op %q, %q", code, f.op, h.out.String())
	}
}
