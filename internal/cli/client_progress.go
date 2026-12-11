package cli

import (
	"fmt"
	"io"
	"os"
	"time"
)

func clientStepOutput(stderr io.Writer) (func(string, string, string), func()) {
	label := func(step, id, version string) string {
		if id != "" {
			return publicText(step + " " + id + " " + version)
		}
		return step
	}
	file, ok := stderr.(*os.File)
	if !ok || !isTerminalFile(file) {
		return func(step, id, version string) {
			fmt.Fprintln(stderr, label(step, id, version))
		}, func() {}
	}
	out, finishOutput := upgradeDiagnostics(stderr)
	var stop, done chan struct{}
	finishStep := func() {
		if stop != nil {
			close(stop)
			<-done
			fmt.Fprintln(out)
		}
	}
	return func(step, id, version string) {
			finishStep()
			text := label(step, id, version)
			start := time.Now()
			fmt.Fprintf(out, "%s (0s)", text)
			stop, done = make(chan struct{}), make(chan struct{})
			go func(stop, done chan struct{}) {
				defer close(done)
				ticker := time.NewTicker(time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-stop:
						return
					case <-ticker.C:
						fmt.Fprintf(out, "\r%s (%ds)\x1b[K", text, int(time.Since(start)/time.Second))
					}
				}
			}(stop, done)
		}, func() {
			finishStep()
			finishOutput()
		}
}
