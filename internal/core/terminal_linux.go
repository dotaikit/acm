//go:build linux

package core

import "syscall"

const terminalInputRequest = syscall.TIOCINQ
const terminalReinsertRequest = syscall.TIOCSTI

func getTermios(fd int) (*syscall.Termios, error) {
	return ioctlGetTermios(fd, syscall.TCGETS)
}

func setTermios(fd int, term *syscall.Termios) error {
	return ioctlSetTermios(fd, syscall.TCSETS, term)
}
