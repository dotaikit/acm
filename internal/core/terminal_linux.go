//go:build linux

package core

import "syscall"

const terminalInputRequest = syscall.TIOCINQ

func getTermios(fd int) (*syscall.Termios, error) {
	return ioctlGetTermios(fd, syscall.TCGETS)
}

func setTermios(fd int, term *syscall.Termios) error {
	return ioctlSetTermios(fd, syscall.TCSETS, term)
}
