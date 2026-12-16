//go:build linux

package core

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestMain(m *testing.M) {
	switch os.Getenv("ACM_TTY_HELPER") {
	case "raw-exit":
		makeRawStdin()
		os.Exit(0)
	case "raw-stop":
		makeRawStdin()
		_ = syscall.Kill(os.Getpid(), syscall.SIGSTOP)
		os.Exit(0)
	case "exit":
		code, _ := strconv.Atoi(os.Getenv("ACM_TTY_CODE"))
		os.Exit(code)
	case "print":
		_, _ = os.Stdout.WriteString("codex-cli 0.174.0\n")
		os.Exit(0)
	case "kill-with-modes":
		makeRawStdin()
		_, _ = os.Stdout.WriteString("\x1b[=31u\x1b[?1049h")
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		select {}
	case "read-line":
		_, _ = os.Stdout.WriteString("client-ready\n")
		text, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil {
			os.Exit(4)
		}
		fmt.Fprintf(os.Stdout, "received:%x\n", text)
		os.Exit(0)
	case "launch-with-replay":
		char := byte('\n')
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdin.Fd(), syscall.TIOCSTI, uintptr(unsafe.Pointer(&char)))
		switch errno {
		case 0:
		case syscall.EIO, syscall.EPERM, syscall.EACCES:
			os.Exit(77)
		default:
			fmt.Fprintln(os.Stderr, errno)
			os.Exit(5)
		}
		if n, err := os.Stdin.Read([]byte{0}); n != 1 || err != nil {
			os.Exit(5)
		}
		code, err := LaunchManagedClient(os.Args[0], nil, append(os.Environ(), "ACM_TTY_HELPER=read-line"))
		if err != nil {
			os.Exit(6)
		}
		os.Exit(code)
	default:
		os.Exit(m.Run())
	}
}

func makeRawStdin() {
	fd := int(os.Stdin.Fd())
	term, err := getTermios(fd)
	if err != nil {
		os.Exit(2)
	}
	term.Lflag &^= syscall.ECHO | syscall.ICANON
	if err := setTermios(fd, term); err != nil {
		os.Exit(3)
	}
}

func TestRunAttachedRestoresEchoAndModes(t *testing.T) {
	master, slave := openPTY(t)
	cooked, err := getTermios(int(slave.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	cooked.Lflag |= syscall.ECHO | syscall.ICANON
	if err := setTermios(int(slave.Fd()), cooked); err != nil {
		t.Fatal(err)
	}
	output := readPTY(t, master, func([]byte) []byte { return nil })

	env := append(os.Environ(), "ACM_TTY_HELPER=raw-exit")
	code, err := runAttached(os.Args[0], nil, env, slave, slave, slave, slave)
	if err != nil || code != 0 {
		t.Fatalf("run = %d %v", code, err)
	}
	got, err := getTermios(int(slave.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if got.Lflag&syscall.ECHO == 0 || got.Lflag&syscall.ICANON == 0 {
		t.Fatalf("terminal left raw: lflag=%#x", got.Lflag)
	}
	recorded := output()
	for _, piece := range []string{"\x1b[?25h"} {
		if !bytes.Contains(recorded, []byte(piece)) {
			t.Fatalf("output missing %q in %q", piece, recorded)
		}
	}
	if bytes.Contains(recorded, []byte("\x1b[?1049l")) {
		t.Fatalf("left alternate screen while it was off: %q", recorded)
	}
	if bytes.Contains(recorded, []byte("\x1b[<u")) {
		t.Fatal("popped kitty stack")
	}
}

func TestRunAttachedKeepsOneLineOutput(t *testing.T) {
	for _, fixture := range []struct {
		name      string
		kitty     string
		alternate string
	}{
		{name: "DA1 only"},
		{name: "mode replies and DA1", kitty: "\x1b[?0u", alternate: "\x1b[?1049;2$y"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			master, slave := openPTY(t)
			snapshot := snapTTY(t, int(slave.Fd()))
			requests := 0
			output := readPTY(t, master, func(transcript []byte) []byte {
				count := bytes.Count(transcript, []byte(primaryDeviceAttributesQuery))
				if count <= requests {
					return nil
				}
				requests = count
				if count == 1 {
					return []byte(fixture.kitty + "\x1b[?1;2c")
				}
				return []byte(fixture.alternate + "\x1b[?1;2c")
			})
			env := append(os.Environ(), "ACM_TTY_HELPER=print", "GORACE=atexit_sleep_ms=0")
			var code int
			var err error
			withinBudget(t, terminalQueryBudget, func() { master.Close() }, func() {
				code, err = runAttached(os.Args[0], nil, env, slave, slave, slave, slave)
			})
			if err != nil || code != 0 {
				t.Fatalf("run = %d %v", code, err)
			}
			recorded := output()
			startup := bytes.Index(recorded, []byte("\x1b[?u\x1b[c"))
			version := bytes.Index(recorded, []byte("codex-cli 0.174.0"))
			handback := bytes.Index(recorded, []byte("\x1b[?1049$p\x1b[c"))
			if startup < 0 || version <= startup || handback <= version {
				t.Fatalf("expected startup query, version, and handback query in order: %q", recorded)
			}
			if count := bytes.Count(recorded, []byte(primaryDeviceAttributesQuery)); count != 2 {
				t.Fatalf("DA1 query count = %d in %q", count, recorded)
			}
			if bytes.Contains(recorded, []byte("\x1b[?1049l")) {
				t.Fatalf("version output followed by alternate-screen exit: %q", recorded)
			}
			snapshot.matches(t, int(slave.Fd()))
		})
	}
}

func TestRunAttachedRestoresObservedModesAfterKill(t *testing.T) {
	master, slave := openPTY(t)
	snapshot := snapTTY(t, int(slave.Fd()))
	da := 0
	output := readPTY(t, master, func(transcript []byte) []byte {
		if count := bytes.Count(transcript, []byte(primaryDeviceAttributesQuery)); count > da {
			da = count
			if count == 1 {
				return []byte("\x1b[?5u\x1b[?1;2c")
			}
			return []byte("\x1b[?1049;1$y\x1b[?1;2c")
		}
		return nil
	})
	env := append(os.Environ(), "ACM_TTY_HELPER=kill-with-modes")
	code, err := runAttached(os.Args[0], nil, env, slave, slave, slave, slave)
	if err != nil || code != 128+int(syscall.SIGKILL) {
		t.Fatalf("launch = %d, %v", code, err)
	}
	transcript := output()
	for _, sequence := range []string{"\x1b[?u\x1b[c", "\x1b[?1049$p\x1b[c", "\x1b[?1049l", "\x1b[=5u"} {
		if !bytes.Contains(transcript, []byte(sequence)) {
			t.Errorf("missing %q in %q", sequence, transcript)
		}
	}
	if bytes.Contains(transcript, []byte("\x1b[<")) {
		t.Fatalf("kitty stack was popped in %q", transcript)
	}
	snapshot.matches(t, int(slave.Fd()))
}

func TestTerminalQueryDA1AndDeadline(t *testing.T) {
	for _, fixture := range []struct {
		name, reply, expected string
		limit                 time.Duration
	}{
		{"DA1 only", "\x1b[?1;2c", "", terminalQueryBudget - 5*time.Millisecond},
		{"mode and DA1", "\x1b[?5u\x1b[?1;2c", "5", terminalQueryBudget - 5*time.Millisecond},
		{"missing DA1", "\x1b[?5u", "5", terminalQueryBudget + 75*time.Millisecond},
		{"silent", "", "", terminalQueryBudget + 75*time.Millisecond},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			master, slave := openPTY(t)
			snapshot := snapTTY(t, int(slave.Fd()))
			dup, err := syscall.Dup(int(slave.Fd()))
			if err != nil {
				t.Fatal(err)
			}
			defer syscall.Close(dup)
			answered := false
			readPTY(t, master, func(transcript []byte) []byte {
				if !answered && bytes.Contains(transcript, []byte("\x1b[?u\x1b[c")) {
					answered = true
					return []byte(fixture.reply)
				}
				return nil
			})
			var value string
			elapsed := withinBudget(t, fixture.limit, func() { master.Close() }, func() {
				value = queryTerminal(dup, "\x1b[?u", kittyFlagsReply)
			})
			if value != fixture.expected || fixture.limit > terminalQueryBudget && elapsed < terminalQueryBudget {
				t.Fatalf("query = %q in %v, want %q", value, elapsed, fixture.expected)
			}
			snapshot.matches(t, int(slave.Fd()))
		})
	}
}

func TestTerminalReinsertsKeystrokesOnControllingPTY(t *testing.T) {
	master, slave := openPTY(t)
	answers := 0
	const line = "before after\n"
	output := readPTY(t, master, func(transcript []byte) []byte {
		count := bytes.Count(transcript, []byte(primaryDeviceAttributesQuery))
		if count > answers {
			answers = count
			if count == 1 {
				return []byte("before \x1b[?5u\x1b[?1;2cafter\n")
			}
			return []byte("\x1b[?1;2c")
		}
		return nil
	})
	command := exec.Command(os.Args[0])
	command.Stdin, command.Stdout, command.Stderr = slave, slave, slave
	command.Env = append(os.Environ(), "ACM_TTY_HELPER=launch-with-replay", "GORACE=atexit_sleep_ms=0")
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	var err error
	withinBudget(t, time.Second, func() { _ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }, func() {
		err = command.Wait()
	})
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 77 {
		t.Skip("TIOCSTI is restricted on this controlling PTY")
	}
	transcript := output()
	if err != nil || !bytes.Contains(transcript, []byte(fmt.Sprintf("received:%x", line))) {
		t.Fatalf("tty client = %v, output = %q", err, transcript)
	}
}

func TestTerminalQueryReplaysOnlyKeystrokes(t *testing.T) {
	master, slave := openPTY(t)
	fd := int(slave.Fd())
	snapshot := snapTTY(t, fd)
	answered := false
	readPTY(t, master, func(transcript []byte) []byte {
		if !answered && bytes.Contains(transcript, []byte("\x1b[?u\x1b[c")) {
			answered = true
			_, _ = master.WriteString("before \x1b[?")
			time.Sleep(5 * time.Millisecond)
			_, _ = master.WriteString("5u\x1b[D middle \x1b[?1;")
			time.Sleep(5 * time.Millisecond)
			return []byte("2cafter")
		}
		return nil
	})
	var replay []byte
	flags := queryTerminalWithReinsert(fd, "\x1b[?u", kittyFlagsReply, func(fd int, input []byte) {
		snapshot.matches(t, fd)
		replay = append(replay, input...)
		// Writing at the PTY master exercises the same cooked input queue
		// even when this environment denies TIOCSTI on the slave.
		if _, err := master.Write(append(input, '\n')); err != nil {
			t.Fatal(err)
		}
	})
	const typed = "before \x1b[D middle after"
	if flags != "5" || string(replay) != typed {
		t.Fatalf("flags = %q, replay = %q", flags, replay)
	}
	snapshot.matches(t, fd)
	var line string
	var err error
	withinBudget(t, time.Second, func() { master.Close() }, func() {
		line, err = bufio.NewReader(slave).ReadString('\n')
	})
	if err != nil || line != typed+"\n" {
		t.Fatalf("input received by foreground tty = %q, %v", line, err)
	}
}

func TestRunAttachedRestoresTerminalWhileClientIsStopped(t *testing.T) {
	_, slave := openPTY(t)
	cooked, err := getTermios(int(slave.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	cooked.Lflag |= syscall.ECHO | syscall.ICANON
	if err := setTermios(int(slave.Fd()), cooked); err != nil {
		t.Fatal(err)
	}
	original := suspendForShell
	suspended := false
	suspendForShell = func() {
		suspended = true
		term, err := getTermios(int(slave.Fd()))
		if err != nil {
			t.Errorf("termios while stopped: %v", err)
			return
		}
		if term.Lflag&syscall.ECHO == 0 {
			t.Errorf("echo still off while stopped: %#x", term.Lflag)
		}
	}
	defer func() { suspendForShell = original }()

	env := append(os.Environ(), "ACM_TTY_HELPER=raw-stop")
	code, err := runAttached(os.Args[0], nil, env, slave, slave, slave, slave)
	if err != nil || code != 0 {
		t.Fatalf("run = %d %v", code, err)
	}
	if !suspended {
		t.Fatal("client stop did not suspend acm")
	}
}

func TestRunAttachedKeepsExitCode(t *testing.T) {
	_, slave := openPTY(t)
	env := append(os.Environ(), "ACM_TTY_HELPER=exit", "ACM_TTY_CODE=7")
	code, err := runAttached(os.Args[0], nil, env, slave, slave, slave, slave)
	if err != nil || code != 7 {
		t.Fatalf("run = %d %v", code, err)
	}
}

func openPTY(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { master.Close() })
	var unlock int32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(master.Fd()), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); errno != 0 {
		t.Fatal(errno)
	}
	var number uint32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(master.Fd()), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&number))); errno != 0 {
		t.Fatal(errno)
	}
	slave, err := os.OpenFile("/dev/pts/"+strconv.FormatUint(uint64(number), 10), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { slave.Close() })
	return master, slave
}

func readPTY(t *testing.T, master *os.File, reply func([]byte) []byte) func() []byte {
	t.Helper()
	var mu sync.Mutex
	var recorded []byte
	go func() {
		buf := make([]byte, 256)
		for {
			_ = master.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			n, err := master.Read(buf)
			if n > 0 {
				mu.Lock()
				recorded = append(recorded, buf[:n]...)
				response := reply(recorded)
				mu.Unlock()
				if len(response) > 0 {
					_, _ = master.Write(response)
				}
			}
			if err != nil && !os.IsTimeout(err) {
				return
			}
		}
	}()
	return func() []byte {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			if bytes.Contains(recorded, []byte("\x1b[?25h")) {
				out := append([]byte(nil), recorded...)
				mu.Unlock()
				return out
			}
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
		}
		mu.Lock()
		defer mu.Unlock()
		return append([]byte(nil), recorded...)
	}
}

func TestRunPlainKeepsExitCodeWithoutTerminal(t *testing.T) {
	code, err := runPlain("/bin/sh", []string{"-c", "exit 4"}, nil, nil, nil, nil)
	if err != nil || code != 4 {
		t.Fatalf("plain = %d %v", code, err)
	}
}

func TestRunPlainReportsSignalWithoutTerminal(t *testing.T) {
	code, err := runPlain("/bin/sh", []string{"-c", "kill -TERM $$"}, nil, nil, nil, nil)
	if err != nil || code != 128+int(syscall.SIGTERM) {
		t.Fatalf("plain SIGTERM = %d %v", code, err)
	}
}

// queryReturnMargin is scheduling room after a query that stops at its budget.
// The read itself does not wait.
const queryReturnMargin = 200 * time.Millisecond

// TestQueryTerminalSharedDescriptorBudget models a macOS /dev/fd reopen:
// the read descriptor is a duplicate, so it shares the caller's file
// description and O_NONBLOCK does not create a private nonblocking mode.
// The pre.8 read on that descriptor stays blocked for the whole budget.
type ttySnap struct {
	term  syscall.Termios
	flags int
	stat  syscall.Stat_t
}

func snapTTY(t *testing.T, fd int) ttySnap {
	t.Helper()
	term, err := getTermios(fd)
	if err != nil {
		t.Fatal(err)
	}
	var stat syscall.Stat_t
	if err := syscall.Fstat(fd, &stat); err != nil {
		t.Fatal(err)
	}
	return ttySnap{term: *term, flags: statusFlags(t, fd), stat: stat}
}

func (snap ttySnap) matches(t *testing.T, fd int) {
	t.Helper()
	got := snapTTY(t, fd)
	if got.term != snap.term {
		t.Fatalf("termios changed: %#v -> %#v", snap.term, got.term)
	}
	if got.flags != snap.flags {
		t.Fatalf("file status flags changed: %#x -> %#x", snap.flags, got.flags)
	}
	if got.stat.Dev != snap.stat.Dev || got.stat.Ino != snap.stat.Ino {
		t.Fatalf("stdin description changed: %d:%d -> %d:%d", snap.stat.Dev, snap.stat.Ino, got.stat.Dev, got.stat.Ino)
	}
}

func statusFlags(t *testing.T, fd int) int {
	t.Helper()
	flags, err := fileStatusFlags(fd)
	if err != nil {
		t.Fatal(err)
	}
	return flags
}

func withinBudget(t *testing.T, limit time.Duration, cancel func(), fn func()) time.Duration {
	t.Helper()
	done := make(chan struct{})
	start := time.Now()
	go func() {
		defer close(done)
		fn()
	}()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-done:
		elapsed := time.Since(start)
		if elapsed > limit {
			t.Fatalf("took %s, limit %s", elapsed, limit)
		}
		return elapsed
	case <-timer.C:
		if cancel != nil {
			cancel()
		}
		t.Fatalf("still running after %s", limit)
		return limit
	}
}
