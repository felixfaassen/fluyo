package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestBanner(t *testing.T) {
	_, h := setup(t)
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("NO_COLOR", "")
	line := "mail, calendar and files for people and agents"

	for _, tc := range []struct {
		tty    bool
		args   []string
		banner bool
	}{
		{true, []string{"--help"}, true},
		{true, []string{"help"}, true},
		{true, []string{}, true},
		{true, []string{"version"}, true},
		{true, []string{"version", "--json"}, false},
		{true, []string{"mail", "--help"}, false},
		{false, []string{"--help"}, false},
		{false, []string{"version"}, false},
	} {
		h.app.tty = tc.tty
		h.run(tc.args...)
		if got := strings.Contains(h.out.String(), line); got != tc.banner {
			t.Errorf("tty %v, fluyo %s: banner %v, want %v\n%s", tc.tty, strings.Join(tc.args, " "), got, tc.banner, h.out.String())
		}
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	if isTerminal(w) {
		t.Error("a pipe counts as a terminal")
	}

	h.app.tty = true
	h.run("version", "--json")
	if !json.Valid(h.out.Bytes()) {
		t.Errorf("version --json on a terminal is not plain JSON: %q", h.out.String())
	}
	h.run("--help")
	if !strings.Contains(h.out.String(), accent) {
		t.Errorf("no accent colour on a 24-bit terminal: %q", h.out.String())
	}
	t.Setenv("NO_COLOR", "1")
	h.run("--help")
	if strings.Contains(h.out.String(), "\x1b[") || !strings.Contains(h.out.String(), line) {
		t.Errorf("NO_COLOR: want the banner without colour codes, got %q", h.out.String())
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("COLORTERM", "")
	h.run("--help")
	if strings.Contains(h.out.String(), "\x1b[") {
		t.Errorf("no 24-bit colour support: want plain, got %q", h.out.String())
	}
}
