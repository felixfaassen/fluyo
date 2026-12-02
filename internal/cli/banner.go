package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// wordmark is the Fluyo wordmark the banner shows.
const wordmark = `  ╭╴ ╷
 ╶┼╴ │ ╷ ╷ ╷ ╷ ╭─╮
  │  │ │ │ │ │ │ │
  ╵  ╰ ╰─╯ ╰─┤ ╰─╯
           ╶─╯
`

// accent is the design system's accent, #2B5F7A, as a 24-bit ANSI foreground colour.
const accent = "\x1b[38;2;43;95;122m"

// isTerminal reports whether w is a terminal; pipes, files and test buffers are not.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// banner greets a person at a terminal: the wordmark in the accent colour and one line under it.
// It writes nothing unless tty, and no colour under NO_COLOR or without 24-bit colour support.
func banner(w io.Writer, tty bool) {
	if !tty {
		return
	}
	art := wordmark
	ct := os.Getenv("COLORTERM")
	if os.Getenv("NO_COLOR") == "" && (ct == "truecolor" || ct == "24bit") {
		art = accent + strings.TrimSuffix(art, "\n") + "\x1b[0m\n"
	}
	_, _ = fmt.Fprintf(w, "%s fluyo %s · mail, calendar and files for people and agents\n\n", art, Version)
}
