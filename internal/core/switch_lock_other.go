//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package core

import (
	"io"
	"os"
)

func LockInheritedInstallFile() (bool, error) {
	return false, ErrSelfUpdateUnsupported
}

// openLockFile has no file lock to use on this system; the file is opened
// only so callers handle the same errors.
func openLockFile(path string, create bool) (io.Closer, bool, error) {
	flags := os.O_RDONLY
	if create {
		flags = os.O_CREATE | os.O_RDWR
	}
	file, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return nil, false, err
	}
	return file, true, nil
}
