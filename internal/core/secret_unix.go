//go:build unix

package core

import (
	"io"
	"os"
	"os/signal"
	"sync"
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
		return "", err
	}
	hidden := *saved
	hidden.Lflag &^= syscall.ECHO
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, syscall.SIGINT, syscall.SIGTERM)
	if err := setTermios(fd, &hidden); err != nil {
		signal.Stop(interrupted)
		return "", err
	}
	restore := sync.OnceFunc(func() { _ = setTermios(fd, saved) })
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		select {
		case <-done:
			return
		case sig := <-interrupted:
			restore()
			signal.Reset(sig)
			_ = syscall.Kill(os.Getpid(), sig.(syscall.Signal))
		}
	}()
	defer func() {
		restore()
		signal.Stop(interrupted)
		close(done)
		<-finished
	}()
	return readPlainLine(file)
}
