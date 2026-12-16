//go:build linux

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"acm/internal/core"
	"acm/internal/ptytest"
)

// TestClientRunStartsOnSilentPty runs acm client run with stdin on a pty
// that never answers mode queries. The stub must start within the query
// budget plus a small margin. terminalQueryBudget in core is 80ms; one
// silent query uses that whole budget before the process is started.
func TestClientRunStartsOnSilentPty(t *testing.T) {
	master, slave := ptytest.Open(t)
	go discardPTY(master)
	home := t.TempDir()
	marker := filepath.Join(home, "started")
	runtime := core.ClientRuntime{Probe: fixtureVersionProbe, Fetch: func(id, _, dest string) error {
		script := "#!/bin/sh\nprintf started > " + strconv.Quote(marker) + "\n"
		return os.WriteFile(filepath.Join(dest, id), []byte(script), 0o755)
	}}
	if _, err := core.InstallManagedClient(home, "gemini", "1.0.0", runtime); err != nil {
		t.Fatal(err)
	}
	oldStdin := os.Stdin
	os.Stdin = slave
	t.Cleanup(func() { os.Stdin = oldStdin })

	// 80ms is core.terminalQueryBudget. The margin covers shim refresh and
	// process start. A blocking read would still be waiting here.
	const launchLimit = 80*time.Millisecond + 250*time.Millisecond
	done := make(chan int, 1)
	started := time.Now()
	go func() {
		var stdout, stderr bytes.Buffer
		done <- RunWithOptions([]string{"client", "run", "gemini"}, &stdout, &stderr, Options{Home: home})
	}()
	deadline := time.Now().Add(launchLimit)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			master.Close()
			select {
			case <-done:
			case <-time.After(time.Second):
			}
			t.Fatalf("stub did not start after %s (limit %s)", time.Since(started), launchLimit)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if elapsed := time.Since(started); elapsed > launchLimit {
		t.Fatalf("stub started after %s, limit %s", elapsed, launchLimit)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("client run exit = %d", code)
		}
	case <-time.After(time.Second):
		master.Close()
		t.Fatal("client run did not return after the stub started")
	}
}

func discardPTY(master *os.File) {
	buf := make([]byte, 256)
	for {
		if _, err := master.Read(buf); err != nil {
			return
		}
	}
}
