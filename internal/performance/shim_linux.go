package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"acm/internal/core"
)

const (
	registryHost  = "registry.example"
	shimSamples   = 100
	fixtureClient = `#!/bin/sh
set -eu
[ "$PATH" = "$FIXTURE_PATH" ] || exit 6
[ -z "${ACM_CLIENT_SHIM_NOTICE:-}" ] || exit 14
[ -t 0 ] && [ -t 1 ] && [ -t 2 ] || exit 7
case "$FIXTURE_ID" in
  codex) [ "$1" = -c ] && [ "$2" = check_for_update_on_startup=false ] || exit 8; shift 2 ;;
  claude) [ "$DISABLE_AUTOUPDATER" = 1 ] || exit 9 ;;
esac
[ "$#" = 2 ] && [ "$1" = fixture-argument ] && [ "$2" = "with spaces" ] || exit 10
printf 'fixture-enter\n'
if [ "${FIXTURE_DIRTY_TTY:-}" = 1 ]; then
  stty -echo -icanon
  printf 'fixture-dirty\n'
fi
printf 'fixture-exit\n'
`
	terminalShell = `
set -m
"$@"
status=$?
[ "$status" = 0 ] || exit "$status"
printf 'fixture-shell-ready\n'
IFS= read -r reply
[ "$reply" = fixture-resume ] || exit 11
printf 'fixture-handback\n'
`
)

type terminalResult struct {
	entry, exit, handback time.Duration
	text                  string
	restored              bool
}

type terminalReplies uint8

const (
	terminalSilent terminalReplies = iota
	terminalDA1Only
	terminalModeAware
)

type shimFixture struct {
	id, entry, direct, path, resolvedPath string
	env                                   []string
}

// runFixtureNPM is invoked via the npm symlink on the fixture PATH.
func runFixtureNPM() {
	if len(os.Args) != 4 || os.Args[1] != "view" || !strings.HasSuffix(os.Args[2], "@latest") || os.Args[3] != "version" {
		os.Exit(1)
	}
	registry := os.Getenv("npm_config_registry")
	if registry != "https://"+registryHost || !strings.HasPrefix(os.Getenv("HTTPS_PROXY"), "http://127.0.0.1:") {
		os.Exit(1)
	}
	response, err := http.Get(registry)
	must(err)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		os.Exit(1)
	}
	_, err = io.Copy(os.Stdout, response.Body)
	must(err)
}

func measureShims(acm cli, root string) {
	var mode, requests, cancelled atomic.Int32
	env, closeServer := localHTTPSFixture(acm.proxy, root, registryHost, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch mode.Load() {
		case 1:
			<-r.Context().Done()
			cancelled.Add(1)
		case 2:
			http.Error(w, "fixture unavailable", http.StatusServiceUnavailable)
		default:
			fmt.Fprintln(w, "2.0.0")
		}
	}))
	defer closeServer()
	env = append(env, "npm_config_registry=https://"+registryHost)
	bin := filepath.Join(root, "fake-npm")
	must(os.Mkdir(bin, 0o700))
	executable, err := os.Executable()
	must(err)
	must(os.Symlink(executable, filepath.Join(bin, "npm")))

	managed := filepath.Join(acm.home, ".acm", "bin")
	managedPath := managed + ":" + bin + ":" + acm.path()

	for _, c := range clients {
		shim, err := os.ReadFile(filepath.Join(managed, c.id))
		must(err)
		wrapperDir := fixtureWrapperDir(acm.home, string(shim))
		direct, err := core.ManagedClientBinary(acm.home, c.id)
		must(err)
		managedFixture := shimFixture{id: c.id, entry: "bin", direct: direct, path: managedPath, resolvedPath: wrapperDir + ":" + managedPath, env: env}
		if c.id == "codex" {
			probeRegistry(acm, managedFixture, &mode, &requests, &cancelled)
		}
		measureShim(acm, managedFixture, &requests)
	}
}

func fixtureWrapperDir(home, shim string) string {
	libexec := filepath.Join(home, ".acm", "libexec")
	for _, line := range strings.Split(shim, "\n") {
		if value, ok := strings.CutPrefix(line, `wrapper_dir="$managed/libexec/`); ok {
			name, quoted := strings.CutSuffix(value, `"`)
			if quoted && strings.HasPrefix(name, "npm-bin") && filepath.Base(name) == name {
				return filepath.Join(libexec, name)
			}
		}
	}
	if strings.Contains(shim, `export PATH="$managed/libexec:$PATH"`) {
		return libexec
	}
	return core.NpmWrapperDir(home)
}

func measureShim(acm cli, fixture shimFixture, requests *atomic.Int32) {
	for _, state := range []string{"missing", "expired", "fresh"} {
		label := fixture.id + " " + fixture.entry + " " + state
		var entry, handback []time.Duration
		for i := 0; i < shimSamples; i++ {
			var direct, wrapped terminalResult
			before := requests.Load()
			setNoticeState(acm, fixture.id, state)
			if i%2 == 0 {
				direct = fixture.launch(acm, false)
				wrapped = fixture.launch(acm, true)
			} else {
				wrapped = fixture.launch(acm, true)
				direct = fixture.launch(acm, false)
			}
			assertNotice(label, wrapped, state == "fresh")
			if state != "fresh" {
				waitForNotice(acm, fixture.id, "2.0.0")
				before++
			}
			if requests.Load() != before {
				panic(label + ": unexpected number of registry requests")
			}
			directHandback := direct.handback - direct.exit
			wrappedHandback := wrapped.handback - wrapped.exit
			entry = append(entry, wrapped.entry-direct.entry)
			handback = append(handback, wrappedHandback-directHandback)
			fmt.Printf("pair_ns\t%s\t%d\t%d\t%d\t%d\t%d\n",
				label, i+1, direct.entry.Nanoseconds(), wrapped.entry.Nanoseconds(), directHandback.Nanoseconds(), wrappedHandback.Nanoseconds())
		}
		target := budget{median: 20 * time.Millisecond, p95: 50 * time.Millisecond}
		if state == "fresh" {
			target = budget{median: 10 * time.Millisecond, p95: 25 * time.Millisecond}
		}
		printSamples(label+" entry overhead", entry, target)
		printSamples(label+" handback overhead", handback, target)
	}
}

func probeRegistry(acm cli, fixture shimFixture, mode, requests, cancelled *atomic.Int32) {
	mode.Store(1)
	setNoticeState(acm, fixture.id, "missing")
	before := requests.Load()
	label := "shim slow registry"
	direct := fixture.launch(acm, false)
	first := fixture.launch(acm, true)
	assertNotice(label, first, false)
	setNoticeState(acm, fixture.id, "expired")
	until(func() bool { return requests.Load() == before+1 }, label)
	expired := fixture.launch(acm, true)
	assertNotice(label, expired, false)
	setNoticeState(acm, fixture.id, "fresh")
	fresh := fixture.launch(acm, true)
	assertNotice(label, fresh, true)
	if cancelled.Load() != 0 {
		panic("slow registry: refresh finished before interactive launches")
	}
	until(func() bool { return cancelled.Load() == 1 }, label)
	waitForNotice(acm, fixture.id, "")
	if requests.Load() != before+1 {
		panic("slow registry: overlapping launches repeated refresh")
	}

	mode.Store(2)
	setNoticeState(acm, fixture.id, "expired")
	offline := fixture.launch(acm, true)
	assertNotice("shim unavailable registry", offline, false)
	waitForNotice(acm, fixture.id, "")
	backoff := fixture.launch(acm, true)
	assertNotice("shim cached registry failure", backoff, false)
	if requests.Load() != before+2 {
		panic("unavailable registry: cached failure repeated refresh")
	}

	mode.Store(0)
	setNoticeState(acm, fixture.id, "expired")
	recovered := fixture.launch(acm, true)
	assertNotice("shim recovered registry", recovered, false)
	waitForNotice(acm, fixture.id, "2.0.0")
	cached := fixture.launch(acm, true)
	assertNotice("shim cached recovered registry", cached, true)
	if requests.Load() != before+3 {
		panic("recovered registry: unexpected request count")
	}
	target := budget{median: 20 * time.Millisecond, p95: 50 * time.Millisecond}
	printSamples("shim slow registry entry overhead", []time.Duration{first.entry - direct.entry, expired.entry - direct.entry}, target)
	printSamples("shim unavailable registry entry overhead", []time.Duration{offline.entry - direct.entry, backoff.entry - direct.entry}, target)
	printSamples("shim recovered registry entry overhead", []time.Duration{recovered.entry - direct.entry, cached.entry - direct.entry}, target)
}

func assertNotice(label string, result terminalResult, expected bool) {
	count := strings.Count(result.text, "has a newer version 2.0.0")
	if count > 1 || (count == 1) != expected {
		panic(label + ": unexpected update notice")
	}
}

func noticePath(acm cli, id string) string {
	return filepath.Join(acm.home, ".acm", "clients", id, "update-notice.json")
}

func setNoticeState(acm cli, id, state string) {
	path := noticePath(acm, id)
	if state == "missing" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			must(err)
		}
		return
	}
	expiry := time.Now().Add(time.Hour)
	if state == "expired" {
		expiry = time.Now().Add(-time.Hour)
	}
	must(os.WriteFile(path, []byte(fmt.Sprintf(`{"until":%q,"current":"1.0.0","latest":"2.0.0"}`, expiry.Format(time.RFC3339Nano))), 0o600))
}

func waitForNotice(acm cli, id, latest string) {
	until(func() bool {
		data, err := os.ReadFile(noticePath(acm, id))
		if err != nil {
			return false
		}
		var notice struct {
			Until  time.Time
			Latest string
		}
		return json.Unmarshal(data, &notice) == nil && time.Now().Before(notice.Until) && notice.Latest == latest
	}, "fresh notice cache")
	// Cache publication comes before process exit. Reap the worker before
	// resetting the fixture, outside of the measured interval.
	if !waitForChildren(5 * time.Second) {
		panic("notice refresh process did not exit after publishing the cache")
	}
}

func until(ready func() bool, label string) {
	deadline := time.Now().Add(5 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			panic(label + ": fixture deadline exceeded")
		}
		time.Sleep(time.Millisecond)
	}
}

func (fixture shimFixture) launch(acm cli, wrapped bool) terminalResult {
	path, command := fixture.resolvedPath, fixture.direct
	args := []string{"fixture-argument", "with spaces"}
	env := append(append([]string{}, fixture.env...), "FIXTURE_ID="+fixture.id, "FIXTURE_PATH="+fixture.resolvedPath)
	if wrapped {
		path, command = fixture.path, fixture.id
	} else {
		args = core.ManagedClientArgs(fixture.id, args)
		env = core.ManagedClientEnv(fixture.id, env)
	}
	env = append(env, "PATH="+path)
	master, slave := openPTY()
	defer master.Close()
	defer slave.Close()
	var original syscall.Termios
	must(ioctlPTY(slave, syscall.TCGETS, unsafe.Pointer(&original)))
	cmd := acm.command("/bin/bash", env, append([]string{"--noprofile", "--norc", "-c", terminalShell, "fixture-shell", command}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	start := time.Now()
	must(acm.start(cmd))
	slave.Close()
	read := make(chan terminalResult, 1)
	go func() { read <- readTerminal(master, start, cmd.Process.Pid, original) }()
	waited := make(chan int, 1)
	go func() {
		_ = cmd.Wait()
		waited <- cmd.ProcessState.ExitCode()
	}()
	timeout := time.NewTimer(time.Until(start.Add(2 * time.Second)))
	defer timeout.Stop()
	var result terminalResult
	var code int
	var shellExited bool
	for remaining := 2; remaining > 0; remaining-- {
		select {
		case result = <-read:
		case code = <-waited:
			shellExited = true
		case <-timeout.C:
			var foreground int32
			if ioctlPTY(master, syscall.TIOCGPGRP, unsafe.Pointer(&foreground)) == nil && foreground > 0 {
				_ = syscall.Kill(-int(foreground), syscall.SIGKILL)
			}
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			master.Close()
			if !shellExited {
				<-waited
			}
			panic(fixture.id + " " + fixture.entry + ": PTY exceeded harness limit")
		}
	}
	if code != 0 || result.entry == 0 || result.exit < result.entry || result.handback < result.exit {
		panic(fmt.Sprintf("%s %s: wrapped=%t, exit=%d, entry=%t, client exit=%t, terminal handback=%t",
			fixture.id, fixture.entry, wrapped, code, result.entry > 0, result.exit > 0, result.handback > 0))
	}
	if !result.restored {
		panic(fixture.id + " " + fixture.entry + ": foreground process group or terminal modes were not restored")
	}
	return result
}

func openPTY() (*os.File, *os.File) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	must(err)
	var unlock int32
	must(ioctlPTY(master, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)))
	var number uint32
	must(ioctlPTY(master, syscall.TIOCGPTN, unsafe.Pointer(&number)))
	slave, err := os.OpenFile("/dev/pts/"+strconv.FormatUint(uint64(number), 10), os.O_RDWR|syscall.O_NOCTTY, 0)
	must(err)
	return master, slave
}

func ioctlPTY(file *os.File, request uintptr, value unsafe.Pointer) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), request, uintptr(value)); errno != 0 {
		return errno
	}
	return nil
}

func readTerminal(master *os.File, start time.Time, shellPID int, original syscall.Termios) terminalResult {
	var result terminalResult
	var output strings.Builder
	var replyOffset int
	var shell bool
	var buffer [512]byte
	for {
		n, err := master.Read(buffer[:])
		when := time.Since(start)
		output.Write(buffer[:n])
		text := output.String()
		replyOffset += replyToTerminalQueries(master, text[replyOffset:], terminalModeAware)
		if result.entry == 0 && strings.Contains(text, "fixture-enter\r\n") {
			result.entry = when
		}
		if result.exit == 0 && strings.Contains(text, "fixture-exit\r\n") {
			result.exit = when
		}
		if !shell && strings.Contains(text, "fixture-shell-ready\r\n") {
			shell = true
			var foreground int32
			var current syscall.Termios
			result.restored = ioctlPTY(master, syscall.TIOCGPGRP, unsafe.Pointer(&foreground)) == nil &&
				int(foreground) == shellPID && ioctlPTY(master, syscall.TCGETS, unsafe.Pointer(&current)) == nil &&
				current == original
			_, _ = master.WriteString("fixture-resume\n")
		}
		if result.handback == 0 && strings.Contains(text, "fixture-handback\r\n") {
			result.handback = when
		}
		if err != nil {
			result.text = text
			return result
		}
	}
}

func replyToTerminalQueries(master *os.File, text string, replies terminalReplies) int {
	if replies == terminalSilent {
		return len(text)
	}
	var consumed int
	for {
		start := strings.IndexByte(text, '\x1b')
		if start < 0 {
			return consumed + len(text)
		}
		text = text[start:]
		consumed += start
		size := 1
		for _, fixture := range [...]struct {
			query, reply string
			mode         bool
		}{
			{"\x1b[?u", "\x1b[?0u", true},
			{"\x1b[?1049$p", "\x1b[?1049;2$y", true},
			{"\x1b[c", "\x1b[?1;2c", false},
		} {
			if strings.HasPrefix(text, fixture.query) {
				if replies == terminalModeAware || !fixture.mode {
					_, _ = master.WriteString(fixture.reply)
				}
				size = len(fixture.query)
				break
			}
			if strings.HasPrefix(fixture.query, text) {
				return consumed
			}
		}
		text = text[size:]
		consumed += size
	}
}
