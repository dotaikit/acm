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

// openLockFile opens the lock file with no sharing: while one process has it
// open, another open fails with a sharing violation.
func openLockFile(path string, create bool) (io.Closer, bool, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, false, err
	}
	access, mode := uint32(syscall.GENERIC_READ), uint32(syscall.OPEN_EXISTING)
	if create {
		access |= syscall.GENERIC_WRITE
		mode = syscall.OPEN_ALWAYS
	}
	handle, err := syscall.CreateFile(name, access, 0, nil, mode, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err == nil {
		return os.NewFile(uintptr(handle), path), true, nil
	}
	if errors.Is(err, errorSharingViolation) {
		return nil, false, nil
	}
	return nil, false, err
}
