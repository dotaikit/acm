//go:build unix

package core

import (
	"os"
	"syscall"
)

func checkManagedOwner(path string, info os.FileInfo) error {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Uid != uint32(os.Geteuid()) {
		return &ManagedOwnerError{Path: path}
	}
	return nil
}
