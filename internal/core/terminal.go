package core

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
)

// alternateScreenExit leaves the alternate screen. It also restores the screen
// from before that screen was entered, so it is sent only when the terminal
// reports that the alternate screen is still active.
const alternateScreenExit = "\x1b[?1049l"

// terminalPrivateModeReset shows the cursor and disables mouse tracking.
// These modes live in the terminal emulator, so restoring termios does not
// clear them. Each sequence is idempotent and does not restore a screen buffer.
const terminalPrivateModeReset = "\x1b[?25h\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?1007l\x1b[?1015l\x1b[?1016l"

var kittyReply = regexp.MustCompile("\x1b\\[\\?([0-9]+)u")
var privateModeReply = regexp.MustCompile("\x1b\\[\\?([0-9]+);([0-9]+)\\$y")

func parseKittyFlags(buf []byte) (int, bool) {
	matches := kittyReply.FindAllSubmatch(buf, -1)
	if len(matches) == 0 {
		return 0, false
	}
	flags, err := strconv.Atoi(string(matches[len(matches)-1][1]))
	if err != nil {
		return 0, false
	}
	return flags, true
}

func kittySet(flags int) []byte {
	return []byte(fmt.Sprintf("\x1b[=%du", flags))
}

// parsePrivateMode reads a DECRQM reply. set is true only when the requested
// mode is on. A missing or unrecognized reply reports ok false.
func parsePrivateMode(buf []byte, mode int) (set bool, ok bool) {
	matches := privateModeReply.FindAllSubmatch(buf, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		got, err := strconv.Atoi(string(matches[i][1]))
		if err != nil || got != mode {
			continue
		}
		state, err := strconv.Atoi(string(matches[i][2]))
		if err != nil {
			return false, false
		}
		return state == 1 || state == 3, true
	}
	return false, false
}

func runPlain(path string, args, env []string, in, out, errOut *os.File) (int, error) {
	command := exec.Command(path, args...)
	if env != nil {
		command.Env = env
	}
	if in != nil {
		command.Stdin = in
		command.Stdout = out
		command.Stderr = errOut
	} else {
		command.Stdin = os.Stdin
		command.Stdout = os.Stdout
		command.Stderr = os.Stderr
	}
	err := command.Run()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return 127, err
}
