//go:build linux

package core

import (
	"bytes"
	"os"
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
	output := readPTY(t, master, scriptTerminal(map[string]string{"kitty": "\x1b[?5u", "alt": "\x1b[?1049;2$y"}))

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
	for _, piece := range []string{"\x1b[?25h", "\x1b[=5u"} {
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
	master, slave := openPTY(t)
	output := readPTY(t, master, scriptTerminal(map[string]string{"alt": "\x1b[?1049;2$y"}))
	env := append(os.Environ(), "ACM_TTY_HELPER=print")
	code, err := runAttached(os.Args[0], nil, env, slave, slave, slave, slave)
	if err != nil || code != 0 {
		t.Fatalf("run = %d %v", code, err)
	}
	recorded := output()
	if !bytes.Contains(recorded, []byte("codex-cli 0.174.0")) {
		t.Fatalf("output = %q", recorded)
	}
	if bytes.Contains(recorded, []byte("\x1b[?1049l")) {
		t.Fatalf("version output followed by alternate-screen exit: %q", recorded)
	}
}

func TestRunAttachedConsumesAlternateScreenReply(t *testing.T) {
	master, slave := openPTY(t)
	output := readPTY(t, master, scriptTerminal(map[string]string{"alt": "\x1b[?1049;2$y"}))
	env := append(os.Environ(), "ACM_TTY_HELPER=print")
	code, err := runAttached(os.Args[0], nil, env, slave, slave, slave, slave)
	if err != nil || code != 0 {
		t.Fatalf("run = %d %v", code, err)
	}
	recorded := output()
	if bytes.Contains(recorded, []byte("\x1b[?1049l")) {
		t.Fatalf("left alternate screen while it was off: %q", recorded)
	}
	side, err := os.OpenFile("/dev/fd/"+strconv.Itoa(int(slave.Fd())), os.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer side.Close()
	buf := make([]byte, 128)
	n, _ := syscall.Read(int(side.Fd()), buf)
	if n > 0 && bytes.Contains(buf[:n], []byte("1049")) {
		t.Fatalf("mode reply left in the input: %q", buf[:n])
	}
}

func TestRunAttachedLeavesAlternateScreenWhenActive(t *testing.T) {
	master, slave := openPTY(t)
	output := readPTY(t, master, scriptTerminal(map[string]string{"alt": "\x1b[?1049;1$y"}))
	env := append(os.Environ(), "ACM_TTY_HELPER=exit", "ACM_TTY_CODE=0")
	code, err := runAttached(os.Args[0], nil, env, slave, slave, slave, slave)
	if err != nil || code != 0 {
		t.Fatalf("run = %d %v", code, err)
	}
	recorded := output()
	if !bytes.Contains(recorded, []byte("\x1b[?1049l")) {
		t.Fatalf("active alternate screen was not left: %q", recorded)
	}
}

func scriptTerminal(replies map[string]string) func([]byte) []byte {
	answered := map[string]bool{}
	return func(buf []byte) []byte {
		if !answered["kitty"] && bytes.Contains(buf, []byte("\x1b[?u")) {
			answered["kitty"] = true
			if replies["kitty"] != "" {
				return []byte(replies["kitty"])
			}
		}
		if !answered["alt"] && bytes.Contains(buf, []byte("\x1b[?1049$p")) {
			answered["alt"] = true
			if replies["alt"] != "" {
				return []byte(replies["alt"])
			}
		}
		return nil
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

// queryReturnMargin is scheduling room after a query that stops at its budget.
// The read itself does not wait.
const queryReturnMargin = 200 * time.Millisecond

// TestQueryTerminalSharedDescriptorBudget models a macOS /dev/fd reopen:
// the read descriptor is a duplicate, so it shares the caller's file
// description and O_NONBLOCK does not create a private nonblocking mode.
// The pre.8 read on that descriptor stays blocked for the whole budget.
// The fixed query returns within the budget plus a small margin, blocking
// or not, and leaves the caller's termios, flags, and description in place.
func TestQueryTerminalSharedDescriptorBudget(t *testing.T) {
	provePre8SharedReadExceedsBudget(t)
	for _, nonblocking := range []bool{false, true} {
		name := "blocking"
		if nonblocking {
			name = "nonblocking"
		}
		t.Run(name, func(t *testing.T) {
			master, slave := openPTY(t)
			fd := int(slave.Fd())
			shared := duplicateSharingDescription(t, fd)
			defer syscall.Close(shared)
			if err := syscall.SetNonblock(shared, nonblocking); err != nil {
				t.Fatal(err)
			}
			if nonblocking == (statusFlags(t, fd)&syscall.O_NONBLOCK == 0) {
				t.Fatal("duplicate did not share file status flags")
			}
			snap := snapTTY(t, fd)
			var kittyOK, alt bool
			limit := 2*terminalQueryBudget + queryReturnMargin
			elapsed := withinBudget(t, limit, func() { master.Close() }, func() {
				_, kittyOK = queryKitty(shared)
				alt = alternateScreenActive(shared)
			})
			if kittyOK {
				t.Fatal("silent terminal reported kitty flags")
			}
			if alt {
				t.Fatal("silent terminal reported the alternate screen")
			}
			if elapsed > limit {
				t.Fatalf("silent queries took %s", elapsed)
			}
			snap.matches(t, fd)
		})
	}
}

func TestQueryTerminalReadsCompleteKittyReply(t *testing.T) {
	for _, nonblocking := range []bool{false, true} {
		name := "blocking"
		if nonblocking {
			name = "nonblocking"
		}
		t.Run(name, func(t *testing.T) {
			master, slave := openPTY(t)
			fd := int(slave.Fd())
			shared := duplicateSharingDescription(t, fd)
			defer syscall.Close(shared)
			if err := syscall.SetNonblock(shared, nonblocking); err != nil {
				t.Fatal(err)
			}
			go writeWhenContains(master, []byte("\x1b[?u"), []byte("\x1b[?5u"))
			snap := snapTTY(t, fd)
			var flags int
			var ok bool
			limit := terminalQueryBudget + queryReturnMargin
			elapsed := withinBudget(t, limit, func() { master.Close() }, func() {
				flags, ok = queryKitty(shared)
			})
			if !ok || flags != 5 {
				t.Fatalf("kitty flags = %d, ok %v, after %s", flags, ok, elapsed)
			}
			if queued := queuedInput(t, shared); queued != 0 {
				t.Fatalf("left %d reply bytes unread", queued)
			}
			snap.matches(t, fd)
		})
	}
}

// provePre8SharedReadExceedsBudget runs the pre.8 read: non-canonical mode
// without VMIN=0, and a blocking read on a duplicate of the caller's
// descriptor. That is the macOS /dev/fd case, where O_NONBLOCK does not
// apply. The read is still blocked when the budget ends.
func provePre8SharedReadExceedsBudget(t *testing.T) {
	t.Helper()
	master, slave := openPTY(t)
	fd := int(slave.Fd())
	if err := syscall.SetNonblock(fd, false); err != nil {
		t.Fatal(err)
	}
	term, err := getTermios(fd)
	if err != nil {
		t.Fatal(err)
	}
	raw := *term
	raw.Lflag &^= syscall.ICANON | syscall.ECHO
	if raw.Cc[syscall.VMIN] == 0 && raw.Cc[syscall.VTIME] == 0 {
		t.Fatal("fixture would not block in non-canonical mode")
	}
	entered := make(chan struct{})
	done := make(chan struct{})
	go func() {
		pre8SharedRead(fd, entered)
		close(done)
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("pre.8 shared read did not start")
	}
	select {
	case <-done:
		t.Fatal("pre.8 shared read returned inside the budget")
	case <-time.After(terminalQueryBudget):
	}
	if _, err := master.Write(bytes.Repeat([]byte{1}, 64)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("pre.8 shared read stayed blocked after input arrived")
	}
}

// pre8SharedRead is the pre.8 query read on a descriptor that shares the
// caller's file description. It does not set VMIN or O_NONBLOCK. entered is
// closed once that read is about to block.
func pre8SharedRead(fd int, entered chan struct{}) {
	saved, err := getTermios(fd)
	if err != nil {
		return
	}
	temp := *saved
	temp.Lflag &^= syscall.ICANON | syscall.ECHO
	if err := setTermios(fd, &temp); err != nil {
		return
	}
	defer setTermios(fd, saved)
	side, err := syscall.Dup(fd)
	if err != nil {
		return
	}
	defer syscall.Close(side)
	_ = syscall.SetNonblock(side, false)
	close(entered)
	buf := make([]byte, 8)
	_, _ = syscall.Read(side, buf)
}

func duplicateSharingDescription(t *testing.T, fd int) int {
	t.Helper()
	shared, err := syscall.Dup(fd)
	if err != nil {
		t.Fatal(err)
	}
	return shared
}

func writeWhenContains(master *os.File, needle, reply []byte) {
	buf := make([]byte, 256)
	var pending []byte
	for {
		n, err := master.Read(buf)
		if n > 0 {
			pending = append(pending, buf[:n]...)
			if bytes.Contains(pending, needle) {
				_, _ = master.Write(reply)
				return
			}
		}
		if err != nil {
			return
		}
	}
}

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

func queuedInput(t *testing.T, fd int) int {
	t.Helper()
	var n int
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TIOCINQ, uintptr(unsafe.Pointer(&n)))
	if errno != 0 {
		t.Fatal(errno)
	}
	return n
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
