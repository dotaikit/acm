//go:build unix

package core

import (
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

// terminalQueryBudget is how long a mode query waits for the terminal.
// The reply is consumed inside this window. A longer wait makes every
// one-line command feel slow when the terminal has nothing to say.
const terminalQueryBudget = 80 * time.Millisecond

// suspendForShell stops acm so the parent shell notices the job. Tests replace it.
var suspendForShell = func() {
	signal.Reset(syscall.SIGTSTP)
	_ = syscall.Kill(os.Getpid(), syscall.SIGTSTP)
}

func LaunchManagedClient(path string, args, env []string) (int, error) {
	if !fileIsTerminal(os.Stdin) {
		return runPlain(path, args, env, nil, nil, nil)
	}
	tty, err := os.OpenFile("/dev/fd/"+strconv.Itoa(int(os.Stdin.Fd())), os.O_RDWR, 0)
	if err != nil {
		return runPlain(path, args, env, nil, nil, nil)
	}
	defer tty.Close()
	return runAttached(path, args, env, tty, os.Stdin, os.Stdout, os.Stderr)
}

func fileIsTerminal(file *os.File) bool {
	if file == nil {
		return false
	}
	_, err := getTermios(int(file.Fd()))
	return err == nil
}

func runAttached(path string, args, env []string, tty, in, out, errOut *os.File) (int, error) {
	fd := int(tty.Fd())
	saved, err := getTermios(fd)
	if err != nil {
		return runPlain(path, args, env, in, out, errOut)
	}
	var kitty *int
	if flags, ok := queryKitty(fd); ok {
		kitty = &flags
	}

	command := exec.Command(path, args...)
	if env != nil {
		command.Env = env
	}
	command.Stdin = in
	command.Stdout = out
	command.Stderr = errOut
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		return 127, err
	}

	signal.Ignore(syscall.SIGTTIN, syscall.SIGTTOU)
	defer signal.Reset(syscall.SIGTTIN, syscall.SIGTTOU)
	_ = tcsetpgrp(fd, command.Process.Pid)
	return waitForeground(command.Process.Pid, fd, saved, kitty)
}

func queryKitty(fd int) (int, bool) {
	buf, ok := queryTerminal(fd, []byte("\x1b[?u"), func(buf []byte) bool {
		_, parsed := parseKittyFlags(buf)
		return parsed
	})
	if !ok {
		return 0, false
	}
	return parseKittyFlags(buf)
}

func alternateScreenActive(fd int) bool {
	buf, ok := queryTerminal(fd, []byte("\x1b[?1049$p"), func(buf []byte) bool {
		_, parsed := parsePrivateMode(buf, 1049)
		return parsed
	})
	if !ok {
		return false
	}
	set, parsed := parsePrivateMode(buf, 1049)
	return parsed && set
}

// queryTerminal writes a mode query and reads the reply before returning the
// terminal to the shell. An unread reply stays in the input buffer and appears
// as typed text, such as 1049;2$y. The query is skipped when this process
// cannot read the controlling terminal.
func queryTerminal(fd int, request []byte, ready func([]byte) bool) ([]byte, bool) {
	deadline := time.Now().Add(terminalQueryBudget)
	if !claimTerminal(fd) {
		return nil, false
	}
	saved, err := getTermios(fd)
	if err != nil {
		return nil, false
	}
	flags, err := fileStatusFlags(fd)
	if err != nil {
		return nil, false
	}
	if pending, err := terminalInputBytes(fd); err != nil || pending != 0 {
		return nil, false
	}
	if err := setFileStatusFlags(fd, flags|syscall.O_NONBLOCK); err != nil {
		return nil, false
	}
	// /dev/fd can share the shell's file description. Restore its flags
	// before returning. VMIN and VTIME also bound reads on Darwin.
	defer func() { _ = setFileStatusFlags(fd, flags) }()
	temp := *saved
	temp.Lflag &^= syscall.ICANON | syscall.ECHO
	temp.Cc[syscall.VMIN] = 0
	temp.Cc[syscall.VTIME] = 0
	if err := setTermios(fd, &temp); err != nil {
		return nil, false
	}
	defer func() { _ = setTermios(fd, saved) }()
	// Switching off canonical mode can reveal a partial line the user
	// had already typed. Leave it in the input queue for the client.
	if pending, err := terminalInputBytes(fd); err != nil || pending != 0 {
		return nil, false
	}
	if !time.Now().Before(deadline) {
		return nil, false
	}
	if n, err := syscall.Write(fd, request); err != nil || n != len(request) {
		return nil, false
	}
	buf := make([]byte, 0, 128)
	tmp := make([]byte, 128)
	readChunk := func() bool {
		for spins := 0; spins < 8; spins++ {
			n, readErr := syscall.Read(fd, tmp)
			if readErr == syscall.EINTR {
				continue
			}
			if n > 0 {
				buf = append(buf, tmp[:n]...)
				return true
			}
			return false
		}
		return false
	}
	for time.Now().Before(deadline) {
		if readChunk() {
			if ready != nil && ready(buf) {
				return buf, true
			}
			continue
		}
		remain := time.Until(deadline)
		if remain <= 0 {
			break
		}
		pause := 2 * time.Millisecond
		if remain < pause {
			pause = remain
		}
		time.Sleep(pause)
	}
	// A reply can arrive during the last pause. One more read does not wait.
	if readChunk() && ready != nil && ready(buf) {
		return buf, true
	}
	if ready != nil && len(buf) > 0 && ready(buf) {
		return buf, true
	}
	return nil, false
}

func terminalInputBytes(fd int) (int32, error) {
	var count int32
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), terminalInputRequest, uintptr(unsafe.Pointer(&count)))
	if errno != 0 {
		return 0, errno
	}
	return count, nil
}

func fileStatusFlags(fd int) (int, error) {
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), uintptr(syscall.F_GETFL), 0)
	if errno != 0 {
		return 0, errno
	}
	return int(flags), nil
}

func setFileStatusFlags(fd, flags int) error {
	_, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), uintptr(syscall.F_SETFL), uintptr(flags))
	if errno != 0 {
		return errno
	}
	return nil
}

// claimTerminal makes the caller the foreground process group. A controlling
// terminal only delivers input to that group. ENOTTY means the fd is not the
// controlling terminal, so a reply cannot reach the parent shell.
func claimTerminal(fd int) bool {
	pgid, err := syscall.Getpgid(0)
	if err != nil {
		return false
	}
	err = tcsetpgrp(fd, pgid)
	return err == nil || err == syscall.ENOTTY
}

func waitForeground(pid, fd int, saved *syscall.Termios, kitty *int) (int, error) {
	var status syscall.WaitStatus
	for {
		_, err := syscall.Wait4(pid, &status, syscall.WUNTRACED, nil)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			restoreTTY(fd, saved, kitty)
			return 1, err
		}
		switch {
		case status.Stopped():
			// The shell is waiting on acm, not on the client. Hand the
			// terminal back and stop acm; fg continues acm, which continues
			// the client.
			restoreTTY(fd, saved, kitty)
			if pgid, err := syscall.Getpgid(0); err == nil {
				_ = tcsetpgrp(fd, pgid)
			}
			suspendForShell()
			_ = tcsetpgrp(fd, pid)
			continueProcess(pid)
		case status.Exited():
			restoreTTY(fd, saved, kitty)
			return status.ExitStatus(), nil
		case status.Signaled():
			restoreTTY(fd, saved, kitty)
			return 128 + int(status.Signal()), nil
		}
	}
}

func continueProcess(pid int) {
	if err := syscall.Kill(-pid, syscall.SIGCONT); err != nil {
		_ = syscall.Kill(pid, syscall.SIGCONT)
	}
}

func restoreTTY(fd int, saved *syscall.Termios, kitty *int) {
	claimTerminal(fd)
	if saved != nil {
		_ = setTermios(fd, saved)
	}
	// Leaving the alternate screen restores the previous buffer. Do it only
	// when that screen is still up, or a one-line command loses its output.
	alternate := alternateScreenActive(fd)
	flags, err := fileStatusFlags(fd)
	if err != nil || setFileStatusFlags(fd, flags|syscall.O_NONBLOCK) != nil {
		return
	}
	defer func() { _ = setFileStatusFlags(fd, flags) }()
	if alternate {
		_, _ = syscall.Write(fd, []byte(alternateScreenExit))
	}
	_, _ = syscall.Write(fd, []byte(terminalPrivateModeReset))
	// Set the flags observed at startup. Popping the stack would also remove
	// a mode the terminal itself had pushed.
	if kitty != nil {
		_, _ = syscall.Write(fd, kittySet(*kitty))
	}
}

func ioctlGetTermios(fd int, req uintptr) (*syscall.Termios, error) {
	var term syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(unsafe.Pointer(&term)))
	if errno != 0 {
		return nil, errno
	}
	return &term, nil
}

func ioctlSetTermios(fd int, req uintptr, term *syscall.Termios) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(unsafe.Pointer(term)))
	if errno != 0 {
		return errno
	}
	return nil
}

func tcsetpgrp(fd, pgrp int) error {
	value := int32(pgrp)
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TIOCSPGRP, uintptr(unsafe.Pointer(&value)))
	if errno != 0 {
		return errno
	}
	return nil
}
