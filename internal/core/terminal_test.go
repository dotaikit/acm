package core

import (
	"strings"
	"testing"
)

func TestClientShimDelegatesTerminalLaunch(t *testing.T) {
	for _, spec := range managedClientSpecs() {
		id := spec.ID
		body := clientShim(spec)
		// acm on PATH always gets the launch, terminal or not.
		if !strings.Contains(body, "exec \"$acm\" client run "+id+" -- \"$@\"") || strings.Contains(body, "[ -t 0 ]") ||
			!strings.Contains(body, generatedLine()) {
			t.Fatalf("%s shim = %s", id, body)
		}
	}
}

func TestTerminalResetDoesNotPopKittyStack(t *testing.T) {
	for _, piece := range []string{"\x1b[?25h", "\x1b[?1000l"} {
		if !strings.Contains(terminalPrivateModeReset, piece) {
			t.Fatalf("reset missing %q", piece)
		}
	}
	if strings.Contains(terminalPrivateModeReset, "\x1b[?1049l") {
		t.Fatal("unconditional reset leaves the alternate screen")
	}
	if strings.Contains(terminalPrivateModeReset, "\x1b[<u") {
		t.Fatal("reset pops the kitty stack")
	}
}
