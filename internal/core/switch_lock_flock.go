//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package core

import (
	"errors"
	"io"
	"os"
	"syscall"
)

func openLockFile(path string, create bool) (io.Closer, bool, error) {
	flags := os.O_RDONLY
	if create {
		flags = os.O_CREATE | os.O_RDWR
	}
	file, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return nil, false, err
	}
	acquired, err := tryFlock(int(file.Fd()))
	if acquired {
		return file, true, nil
	}
	_ = file.Close()
	return nil, false, err
}

// LockInheritedInstallFile locks the installer's open file description.
// The parent shell keeps descriptor 9 open while it replaces the executable.
func LockInheritedInstallFile() (bool, error) {
	return tryFlock(9)
}

func tryFlock(fd int) (bool, error) {
	for {
		err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, syscall.EWOULDBLOCK):
			return false, nil
		case !errors.Is(err, syscall.EINTR):
			return false, err
		}
	}
}
