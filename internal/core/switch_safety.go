package core

import (
	"os"
	"path/filepath"
)

// atomicBeforeRename runs after the temporary file is complete and synced,
// just before it replaces path. Tests use it to stop a write at that point.
var atomicBeforeRename func(path string) error

// writeFileAtomic writes data to a temporary file in the same directory,
// syncs it, and renames it over path, so a write stopped at any point leaves
// either the old file or the new one, never a truncated file.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".acm-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = temp.Close()
			_ = os.Remove(tempName)
		}
	}()
	// Restrict the temp file before the bytes are written, so a crash cannot
	// leave the contents world-readable when the target is tighter.
	if err := temp.Chmod(mode); err != nil {
		return err
	}
	if _, err := temp.Write(data); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if atomicBeforeRename != nil {
		if err := atomicBeforeRename(path); err != nil {
			return err
		}
	}
	if err := os.Rename(tempName, path); err != nil {
		return err
	}
	cleanup = false
	syncDir(dir)
	return nil
}

// syncDir makes a rename in dir durable. Some systems cannot sync a
// directory; the rename itself has already happened.
func syncDir(dir string) {
	handle, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = handle.Sync()
	_ = handle.Close()
}
