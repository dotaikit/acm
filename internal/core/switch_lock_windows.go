//go:build windows

package core

import (
	"errors"
	"io"
	"os"
	"syscall"
)

// errorSharingViolation is ERROR_SHARING_VIOLATION, which package syscall
// does not name.
const errorSharingViolation = syscall.Errno(32)

func LockInheritedInstallFile() (bool, error) {
	return false, ErrSelfUpdateUnsupported
}

// tryLockFile opens the lock file with no sharing: while one process has it
// open, another open fails with a sharing violation.
func tryLockFile(path string) (io.Closer, bool, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, false, err
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err == nil {
		return os.NewFile(uintptr(handle), path), true, nil
	}
	if errors.Is(err, errorSharingViolation) {
		return nil, false, nil
	}
	return nil, false, err
}
