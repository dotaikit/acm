package core

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// terminalPrivateModeReset shows the cursor and disables mouse tracking.
// These modes live in the terminal emulator, so restoring termios does not
// clear them. Each sequence is idempotent and does not restore a screen buffer.
const terminalPrivateModeReset = "\x1b[?25h\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?1007l\x1b[?1015l\x1b[?1016l"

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
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal()), nil
		}
		return exitErr.ExitCode(), nil
	}
	return 127, err
}
