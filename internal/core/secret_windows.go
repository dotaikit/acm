package core

import (
	"io"
	"os"
	"syscall"
)

var setConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

func secretFile(r io.Reader) (*os.File, bool) {
	file, ok := r.(*os.File)
	if !ok {
		return nil, false
	}
	var mode uint32
	return file, syscall.GetConsoleMode(syscall.Handle(file.Fd()), &mode) == nil
}

func readHiddenFile(file *os.File) (string, error) {
	const enableEchoInput = 0x0004
	fd := file.Fd()
	var mode uint32
	if err := syscall.GetConsoleMode(syscall.Handle(fd), &mode); err != nil {
		return "", err
	}
	if result, _, err := setConsoleMode.Call(fd, uintptr(mode&^enableEchoInput)); result == 0 {
		return "", err
	}
	defer setConsoleMode.Call(fd, uintptr(mode))
	return readPlainLine(file)
}
