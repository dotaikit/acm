//go:build darwin

package core

import "syscall"

const terminalInputRequest = 0x4004667f // FIONREAD

func getTermios(fd int) (*syscall.Termios, error) {
	return ioctlGetTermios(fd, syscall.TIOCGETA)
}

func setTermios(fd int, term *syscall.Termios) error {
	return ioctlSetTermios(fd, syscall.TIOCSETA, term)
}
