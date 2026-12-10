//go:build !unix

package core

import "os"

// Windows uses filesystem ACLs rather than POSIX ownership and mode bits.
func checkManagedOwner(string, os.FileInfo) error { return nil }
