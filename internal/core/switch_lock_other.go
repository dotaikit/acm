//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package core

import (
	"io"
	"os"
)

func LockInheritedInstallFile() (bool, error) {
	return false, ErrSelfUpdateUnsupported
}

// tryLockFile has no file lock to use on this system; the file is opened
// only so callers handle the same errors.
func tryLockFile(path string) (io.Closer, bool, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	return file, true, nil
}
