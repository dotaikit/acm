//go:build unix

package core

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func fakeNoticeNPM(t *testing.T, home, script string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home+":/usr/bin:/bin")
	t.Setenv("ACM_NPM_REGISTRY", "https://registry.example")
	t.Setenv("npm_config_userconfig", "fixture-config")
	body := `#!/bin/sh
set -eu
[ "$*" = "view @openai/codex@latest version --registry https://registry.example" ]
[ "$npm_config_userconfig" = fixture-config ]
echo view >> "$HOME/calls"
` + script
	if err := os.WriteFile(filepath.Join(home, "npm"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func noticeCalls(home string) int {
	data, _ := os.ReadFile(filepath.Join(home, "calls"))
	return strings.Count(string(data), "view\n")
}

func waitNoticeFile(t *testing.T, path string) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", path)
		}
	}
}

func refreshClientNotice(home, id string, timeout time.Duration) {
	lock := lockNoticeRefresh(updateNoticePath(home, id) + ".lock")
	if lock != nil {
		defer lock.Close()
		refreshLockedClientNotice(home, id, timeout)
	}
}

func TestClientPromptReportsNewerVersionWithoutInstalling(t *testing.T) {
	home := t.TempDir()
	fakeNoticeNPM(t, home, `
if [ ! -e "$HOME/first" ]; then
    touch "$HOME/first"
    exec sleep 60
elif [ ! -e "$HOME/second" ]; then
    touch "$HOME/second"
    exit 1
fi
echo 0.2.0
`)
	installNoticeClient(t, home)
	expectPrompt := func(want string, wantRefresh bool) {
		t.Helper()
		text, refresh, err := ClientPrompt(home, "codex")
		if err != nil || text != want || refresh != wantRefresh {
			t.Fatalf("prompt = %q, refresh %t, err %v", text, refresh, err)
		}
	}
	expire := func() {
		t.Helper()
		data, err := json.Marshal(updateNotice{Current: "0.1.0", Until: time.Now().Add(-time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		if err := writeFileAtomic(updateNoticePath(home, "codex"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	expectPrompt("", true)
	done := make(chan struct{})
	go func() {
		defer close(done)
		refreshClientNotice(home, "codex", 200*time.Millisecond)
	}()
	waitNoticeFile(t, filepath.Join(home, "first"))
	expectPrompt("", true)
	refreshClientNotice(home, "codex", time.Second)
	<-done
	expectPrompt("", false)
	refreshClientNotice(home, "codex", time.Second)
	if got := noticeCalls(home); got != 1 {
		t.Fatalf("queries after overlapping attempts and cached failure = %d", got)
	}
	expire()
	expectPrompt("", true)
	refreshClientNotice(home, "codex", time.Second)
	expectPrompt("", false)
	expire()
	refreshClientNotice(home, "codex", time.Second)
	expectPrompt("acm: codex 0.1.0 has a newer version 0.2.0. Run acm client update.", false)
	refreshClientNotice(home, "codex", time.Second)
	if got := noticeCalls(home); got != 3 {
		t.Fatalf("queries after recovery and fresh launch = %d", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "clients", "codex", "0.2.0")); !os.IsNotExist(err) {
		t.Fatal("notice installed the new version")
	}
	if err := PinManagedClient(home, "codex", "0.1.0"); err != nil {
		t.Fatal(err)
	}
	expectPrompt("", false)
}

func installNoticeClient(t *testing.T, home string) {
	t.Helper()
	if _, err := InstallManagedClient(home, "codex", "0.1.0", ClientRuntime{Probe: fixtureVersionProbe,
		Fetch: func(id, version, dest string) error {
			return os.WriteFile(filepath.Join(dest, id), []byte(version), 0o755)
		},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestClientPromptTreatsInvalidFilesAsMissing(t *testing.T) {
	for _, target := range []string{"pin", "update-notice.json"} {
		for _, kind := range []string{"oversize", "fifo", "directory", "symlink"} {
			t.Run(target+"/"+kind, func(t *testing.T) {
				home := t.TempDir()
				installNoticeClient(t, home)
				path := filepath.Join(filepath.Dir(updateNoticePath(home, "codex")), target)
				valid := "0.1.0\n"
				if target != "pin" {
					valid = fmt.Sprintf(`{"until":%q,"current":"0.1.0","latest":"0.2.0"}`, time.Now().Add(time.Hour).Format(time.RFC3339Nano))
				}
				var err error
				switch kind {
				case "oversize":
					// This would otherwise parse as valid state.
					err = os.WriteFile(path, []byte(valid+strings.Repeat(" ", updateNoticeLimit)), 0o600)
				case "fifo":
					err = syscall.Mkfifo(path, 0o600)
				case "directory":
					err = os.Mkdir(path, 0o700)
				case "symlink":
					if err := os.WriteFile(path+".valid", []byte(valid), 0o600); err != nil {
						t.Fatal(err)
					}
					err = os.Symlink(path+".valid", path)
				}
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan bool, 1)
				go func() {
					text, refresh, err := ClientPrompt(home, "codex")
					done <- (text == "" && refresh && err == nil)
				}()
				select {
				case ok := <-done:
					if !ok {
						t.Fatal("invalid state was treated as usable")
					}
				case <-time.After(time.Second):
					t.Fatal("invalid foreground state blocked the prompt")
				}
			})
		}
	}
}

func TestNoticeRejectsInvalidVersionAndLockFile(t *testing.T) {
	home := t.TempDir()
	installNoticeClient(t, home)
	path := updateNoticePath(home, "codex")
	payload := fmt.Sprintf(`{"until":%q,"current":"0.1.0","latest":"0.2.0\u001b[2J"}`, time.Now().Add(time.Hour).Format(time.RFC3339Nano))
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	if text, refresh, err := ClientPrompt(home, "codex"); text != "" || !refresh || err != nil {
		t.Fatal("invalid cached version was treated as usable")
	}
	fakeNoticeNPM(t, home, `printf '0.2.0\\033[2J\\n'`)
	for _, kind := range []string{"symlink", "fifo"} {
		lock := path + ".lock"
		if kind == "symlink" {
			if err := os.Symlink(path, lock); err != nil {
				t.Fatal(err)
			}
		} else if err := syscall.Mkfifo(lock, 0o600); err != nil {
			t.Fatal(err)
		}
		refreshClientNotice(home, "codex", time.Second)
		if noticeCalls(home) != 0 {
			t.Fatalf("queried registry with %s lock", kind)
		}
		if err := os.Remove(lock); err != nil {
			t.Fatal(err)
		}
	}
	refreshClientNotice(home, "codex", time.Second)
	notice, fresh := readUpdateNotice(home, "codex", "0.1.0")
	if noticeCalls(home) != 1 || !fresh || notice.Latest != "" || time.Until(notice.Until) > updateNoticeRetry {
		t.Fatal("invalid registry version was cached without failure backoff")
	}
	for _, version := range []string{"0.2.0", "1.2.3-rc.1+build.01", "v1.0.0"} {
		if !validNoticeVersion(version) {
			t.Errorf("rejected valid version %q", version)
		}
	}
	for _, version := range []string{"01.2.3", "1.2", "1.2.3-rc.01", "1.2.3+"} {
		if validNoticeVersion(version) {
			t.Errorf("accepted invalid version %q", version)
		}
	}
}

func TestClientNoticeRefreshWorker(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "--" {
		return
	}
	if os.Getenv("ACM_FIXTURE_CREDENTIAL") != "" || os.Getenv("HTTP_PROXY") != "fixture-proxy" || os.Getenv("SSL_CERT_FILE") != "fixture-ca" || os.Getenv("PATH") == "" {
		t.Fatal("refresh subprocess environment differs from allowlist")
	}
	home := os.Getenv("HOME")
	RefreshClientNotice(home, os.Args[len(os.Args)-1])
}

func TestClientNoticeRefreshBurstAndCleanup(t *testing.T) {
	home := t.TempDir()
	installNoticeClient(t, home)
	t.Setenv("ACM_FIXTURE_CREDENTIAL", "synthetic")
	t.Setenv("HTTP_PROXY", "fixture-proxy")
	t.Setenv("SSL_CERT_FILE", "fixture-ca")
	fakeNoticeNPM(t, home, `
if [ ! -e "$HOME/started" ]; then
    parent=$PPID
    touch "$HOME/started"
    while kill -0 "$parent" 2>/dev/null; do sleep .02; done
    touch "$HOME/stopped"
    exit 1
fi
echo 0.2.0
`)
	path := updateNoticePath(home, "codex")
	expired := `{"until":"2000-01-01T00:00:00Z","current":"0.1.0"}`
	if err := os.WriteFile(path, []byte(expired), 0o600); err != nil {
		t.Fatal(err)
	}
	newWorker := func() *exec.Cmd {
		command := exec.Command(os.Args[0], "-test.run=^TestClientNoticeRefreshWorker$", "--", "codex")
		command.Stdout, command.Stderr = os.Stdout, os.Stderr
		return command
	}
	starts := make(chan *exec.Cmd, 20)
	var burst sync.WaitGroup
	for i := 0; i < cap(starts); i++ {
		burst.Add(1)
		go func() {
			defer burst.Done()
			command := newWorker()
			if startClientNoticeRefresh(home, "codex", command) {
				starts <- command
			}
		}()
	}
	burst.Wait()
	close(starts)
	var workers []*exec.Cmd
	for command := range starts {
		workers = append(workers, command)
	}
	defer func() {
		for _, command := range workers {
			if command.ProcessState == nil {
				_ = command.Process.Kill()
				_ = command.Wait()
			}
		}
	}()
	if len(workers) != 1 {
		t.Fatalf("20 stale launches started %d refresh subprocesses", len(workers))
	}
	waitNoticeFile(t, filepath.Join(home, "started"))
	if err := workers[0].Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := workers[0].Wait(); err == nil || workers[0].ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatal("unexpected result from killed refresh subprocess")
	}
	waitNoticeFile(t, filepath.Join(home, "stopped"))
	if noticeCalls(home) != 1 {
		t.Fatal("burst made duplicate registry requests")
	}
	recovery := newWorker()
	if !startClientNoticeRefresh(home, "codex", recovery) {
		t.Fatal("worker exit left refresh lock held")
	}
	workers = append(workers, recovery)
	if err := recovery.Wait(); err != nil {
		t.Fatal(err)
	}
	if noticeCalls(home) != 2 {
		t.Fatal("recovery did not make exactly one registry request")
	}
	if text, refresh, err := ClientPrompt(home, "codex"); !strings.Contains(text, "0.2.0") || refresh || err != nil {
		t.Fatal("recovered worker did not publish fresh notice")
	}
}
