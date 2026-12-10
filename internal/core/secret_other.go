//go:build !unix && !windows

package core

import (
	"io"
	"os"
)

func secretFile(io.Reader) (*os.File, bool) {
	return nil, false
}

func readHiddenFile(file *os.File) (string, error) {
	return readPlainLine(file)
}
