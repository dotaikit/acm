package core

import (
	"strings"
	"testing"
)

func TestParseKittyFlags(t *testing.T) {
	flags, ok := parseKittyFlags([]byte("\x1b[?5u"))
	if !ok || flags != 5 {
		t.Fatalf("flags = %d %v", flags, ok)
	}
	flags, ok = parseKittyFlags([]byte("noise\x1b[?0u"))
	if !ok || flags != 0 {
		t.Fatalf("zero flags = %d %v", flags, ok)
	}
	if _, ok := parseKittyFlags([]byte("no reply")); ok {
		t.Fatal("parsed a missing reply")
	}
}

func TestClientShimDelegatesTerminalLaunch(t *testing.T) {
	for _, spec := range managedClientSpecs() {
		id := spec.ID
		body := clientShim(spec)
		// acm on PATH always gets the launch, terminal or not.
		if !strings.Contains(body, "exec acm client run "+id+" -- \"$@\"") || strings.Contains(body, "[ -t 0 ]") ||
			!strings.Contains(body, generatedLine()) {
			t.Fatalf("%s shim = %s", id, body)
		}
	}
}

func TestParsePrivateMode(t *testing.T) {
	set, ok := parsePrivateMode([]byte("\x1b[?1049;1$y"), 1049)
	if !ok || !set {
		t.Fatalf("set = %v %v", set, ok)
	}
	set, ok = parsePrivateMode([]byte("noise\x1b[?1049;2$y"), 1049)
	if !ok || set {
		t.Fatalf("reset = %v %v", set, ok)
	}
	set, ok = parsePrivateMode([]byte("\x1b[?1049;3$y"), 1049)
	if !ok || !set {
		t.Fatalf("permanent = %v %v", set, ok)
	}
	if _, ok := parsePrivateMode([]byte("\x1b[?47;1$y"), 1049); ok {
		t.Fatal("accepted a different mode")
	}
	if _, ok := parsePrivateMode([]byte("no reply"), 1049); ok {
		t.Fatal("parsed a missing reply")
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
	if alternateScreenExit != "\x1b[?1049l" {
		t.Fatalf("exit = %q", alternateScreenExit)
	}
	if strings.Contains(terminalPrivateModeReset, "\x1b[<u") || strings.Contains(alternateScreenExit, "\x1b[<u") {
		t.Fatal("reset pops the kitty stack")
	}
	if string(kittySet(5)) != "\x1b[=5u" {
		t.Fatalf("set = %q", kittySet(5))
	}
}
