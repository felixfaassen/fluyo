package cli

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestNoTerminalQueryAtStart fails when the fluyo binary links a package that asks the terminal
// something while the program starts: Bubble Tea v1 asks for the background colour in an init(),
// through termenv, and every command at a terminal that never answers then waits 5 s.
func TestNoTerminalQueryAtStart(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "github.com/felixfaassen/fluyo/cmd/fluyo").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	deps := strings.Fields(string(out))
	for _, p := range []string{"github.com/charmbracelet/bubbletea", "github.com/charmbracelet/lipgloss", "github.com/muesli/termenv"} {
		if slices.Contains(deps, p) {
			t.Errorf("fluyo links %s, which queries the terminal at start; use charm.land/bubbletea/v2 and charm.land/lipgloss/v2", p)
		}
	}
}
