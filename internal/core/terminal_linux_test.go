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
