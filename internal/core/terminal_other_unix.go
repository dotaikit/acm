//go:build unix && !linux && !darwin

package core

import (
	"errors"
	"syscall"
)

const terminalInputRequest = 0
const terminalReinsertRequest = 0

func getTermios(int) (*syscall.Termios, error) {
	return nil, errors.New("terminal restore is unavailable")
}

func setTermios(int, *syscall.Termios) error {
	return errors.New("terminal restore is unavailable")
}
