//go:build unix

package core

import (
	"io"
	"os"
	"syscall"
)

func secretFile(r io.Reader) (*os.File, bool) {
	file, ok := r.(*os.File)
	if !ok || !fileIsTerminal(file) {
		return nil, false
	}
	return file, true
}

func readHiddenFile(file *os.File) (string, error) {
	fd := int(file.Fd())
	saved, err := getTermios(fd)
	if err != nil {
		return readPlainLine(file)
	}
	hidden := *saved
	hidden.Lflag &^= syscall.ECHO
	if err := setTermios(fd, &hidden); err != nil {
		return "", err
	}
	defer func() { _ = setTermios(fd, saved) }()
	return readPlainLine(file)
}
