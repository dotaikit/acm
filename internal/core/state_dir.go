package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func makeAcmDir(home, dir string) error {
	return makeManagedDir(filepath.Join(home, ".acm"), dir)
}

// Secure each parent before creating or writing to its children. Leave
// permissions outside the managed root, including HOME, alone.
func makeManagedDir(root, dir string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("directory %q is outside the managed root %q", dir, root)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	if err := tightenManagedDir(root); err != nil {
		return err
	}
	path := root
	for _, name := range strings.Split(rel, string(filepath.Separator)) {
		if name == "." {
			continue
		}
		path = filepath.Join(path, name)
		if err := os.Mkdir(path, 0o700); err != nil && !os.IsExist(err) {
			return err
		}
		if err := tightenManagedDir(path); err != nil {
			return err
		}
	}
	return nil
}

func tightenManagedDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("managed path %q must be a directory", path)
	}
	if err := checkManagedOwner(path, info); err != nil {
		return err
	}
	const sharedWrite = 0o022
	if mode := info.Mode(); mode&sharedWrite != 0 {
		return os.Chmod(path, mode&^sharedWrite)
	}
	return nil
}

type ManagedOwnerError struct {
	Path string
}

func (err *ManagedOwnerError) Error() string {
	quoted := "'" + strings.ReplaceAll(err.Path, "'", "'\\''") + "'"
	return fmt.Sprintf("managed path %q is owned by another user. Verify its contents, then have an administrator run sudo chown %d %s", err.Path, os.Geteuid(), quoted)
}

func writeAcmFile(home, path string, data []byte, mode os.FileMode) error {
	if err := makeAcmDir(home, filepath.Dir(path)); err != nil {
		return err
	}
	return writeFileAtomic(path, data, mode)
}
