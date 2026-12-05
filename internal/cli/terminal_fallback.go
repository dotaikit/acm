//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !windows

package cli

import "os"

func isTerminalFile(file *os.File) bool {
	return false
}
