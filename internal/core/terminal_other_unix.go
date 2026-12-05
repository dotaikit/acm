//go:build unix && !linux && !darwin

package core

import (
	"errors"
	"syscall"
)

func getTermios(int) (*syscall.Termios, error) {
	return nil, errors.New("terminal restore is unavailable")
}

func setTermios(int, *syscall.Termios) error {
	return errors.New("terminal restore is unavailable")
}
