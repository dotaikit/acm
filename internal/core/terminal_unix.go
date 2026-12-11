//go:build unix

package core

import (
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"unsafe"
)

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
	kitty := observeKittyFlags(fd)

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

// claimTerminal makes the wrapper foreground so it can read and restore the
// terminal. A detached tty cannot leave a reply in the parent shell's input.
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
	alternate := queryTerminal(fd, "\x1b[?1049$p", alternateScreenReply)
	flags, err := fileStatusFlags(fd)
	if err != nil || setFileStatusFlags(fd, flags|syscall.O_NONBLOCK) != nil {
		return
	}
	defer func() { _ = setFileStatusFlags(fd, flags) }()
	reset := terminalPrivateModeReset
	if alternate == "1" || alternate == "3" {
		reset = "\x1b[?1049l" + reset
	}
	if kitty != nil {
		reset += "\x1b[=" + strconv.Itoa(*kitty) + "u"
	}
	_, _ = syscall.Write(fd, []byte(reset))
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
