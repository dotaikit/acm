package core

import (
	"bufio"
	"io"
	"strings"
)

// ReadSecretLine reads one credential. A terminal file is read with echo
// disabled. Any other reader is read as a single line.
func ReadSecretLine(r io.Reader) (string, error) {
	if file, ok := secretFile(r); ok {
		return readHiddenFile(file)
	}
	return readPlainLine(r)
}

// SecretInputHidden reports whether ReadSecretLine will disable echo.
func SecretInputHidden(r io.Reader) bool {
	_, ok := secretFile(r)
	return ok
}

func readPlainLine(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
