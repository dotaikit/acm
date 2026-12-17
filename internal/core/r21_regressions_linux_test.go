package core

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"acm/internal/ptytest"
)

func TestR21CredentialTOMLMode(t *testing.T) {
	for client, fixture := range map[string]string{
		"codex": "model = \"fixture\"\n",
		"grok":  "[model.fixture]\napi_key = \"fixture-key\"\n",
	} {
		t.Run(client, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, "."+client, "config.toml")
			saved := switchConfigDir(home, client, "work")
			mustWrite(t, filepath.Join(saved, "config.toml"), fixture)
			if client == "codex" {
				mustWrite(t, filepath.Join(saved, "auth.json"), "{}\n")
				mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "{}\n")
			}
			mustWrite(t, live, fixture)
			for attempt := 0; attempt < 2; attempt++ {
				if err := os.Chmod(live, 0o644); err != nil {
					t.Fatal(err)
				}
				if _, err := ApplySwitch(home, client, "work"); err != nil {
					t.Fatal(err)
				}
				if info, err := os.Stat(live); err != nil || info.Mode() != 0o600 {
					t.Fatalf("attempt %d: live mode = %v, %v", attempt, info, err)
				}
				if got := string(mustRead(t, live)); got != fixture {
					t.Fatalf("attempt %d: live bytes changed to %q", attempt, got)
				}
			}
		})
	}
}

func TestR21FirstSwitchSyncsJournalAncestors(t *testing.T) {
	const old = "GEMINI_API_KEY=fixture-live\n"
	const next = "GEMINI_API_KEY=fixture-saved\n"
	home := t.TempDir()
	path := filepath.Join(home, ".gemini", ".env")
	mustWrite(t, path, old)
	mustWrite(t, filepath.Join(switchConfigDir(home, "gemini", "work"), ".env"), next)
	sync := syncSwitchDirectory
	syncSwitchDirectory = func(dir string) error {
		if dir == filepath.Join(home, ".acm", "applied") {
			return errors.New("fixture journal ancestor sync failure")
		}
		return sync(dir)
	}
	t.Cleanup(func() { syncSwitchDirectory = sync })
	if _, err := ApplySwitch(home, "gemini", "work"); err == nil || !strings.Contains(err.Error(), "fixture journal ancestor sync failure") {
		t.Fatalf("first switch = %v", err)
	}
	if got := string(mustRead(t, path)); got != old {
		t.Fatalf("live bytes changed before the journal was durable: %q", got)
	}
	runR21CoreChild(t, "switch", home, 0)
	if got := string(mustRead(t, path)); got != next {
		t.Fatalf("fresh process did not complete switch: %q", got)
	}
}

func TestR21InterruptedWrapperRefresh(t *testing.T) {
	home := t.TempDir()
	runtime := ClientRuntime{Probe: fixtureVersionProbe, Fetch: func(id, _ string, dir string) error {
		return os.WriteFile(filepath.Join(dir, id), []byte("#!/bin/sh\nprintf 'fixture launch\\n'\n"), 0o755)
	}}
	for _, spec := range managedClientSpecs() {
		if _, err := InstallManagedClient(home, spec.ID, "1.0.0", runtime); err != nil {
			t.Fatal(err)
		}
	}
	wrapper := filepath.Join(NpmWrapperDir(home), "npm")
	runR21CoreChild(t, "wrapper", home, -1)
	if entries, err := os.ReadDir(NpmWrapperDir(home)); err != nil || len(entries) != 1 || entries[0].Name() != "npm" {
		t.Fatalf("npm-bin after killed refresh: %v, %v", entries, err)
	}
	launchShim := func(client string) error {
		command := exec.Command(shimPath(home, client))
		command.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
		out, err := command.CombinedOutput()
		if err != nil || string(out) != "fixture launch\n" {
			return fmt.Errorf("shim = %q, %v", out, err)
		}
		return nil
	}
	for _, spec := range managedClientSpecs() {
		if err := launchShim(spec.ID); err != nil {
			t.Fatal(err)
		}
		if err := PrepareClientLaunch(home, spec.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(wrapper, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := launchShim("codex"); err == nil {
		t.Fatal("shim accepted a nonexecutable npm wrapper")
	}
	for _, path := range []string{wrapper, npmWrapperPath(home)} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := launchShim("codex"); err == nil {
		t.Fatal("shim accepted matching modified wrappers")
	}
	if err := PrepareClientLaunch(home, "codex"); err != nil {
		t.Fatalf("Go launch could not restore generated wrapper: %v", err)
	}

	realDir := filepath.Join(home, "fixture-bin")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "npm"), []byte("#!/bin/sh\nprintf '%s\\n' \"$PATH\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(wrapper, "--version")
	command.Env = []string{"PATH=" + NpmWrapperDir(home) + ":" + filepath.Dir(NpmWrapperDir(home)) + ":" + realDir + ":/usr/bin:/bin"}
	output, err := command.CombinedOutput()
	if err != nil || string(output) != realDir+":/usr/bin:/bin\n" {
		t.Fatalf("npm inherited %q, %v", output, err)
	}
}

func runR21CoreChild(t *testing.T, action, home string, code int) {
	t.Helper()
	command := exec.Command(os.Args[0], "-test.run=^TestR21CoreChild$")
	command.Env = append(os.Environ(), "ACM_R21_ACTION="+action, "ACM_R21_HOME="+home)
	output, err := command.CombinedOutput()
	if command.ProcessState == nil || command.ProcessState.ExitCode() != code || code == 0 && err != nil {
		t.Fatalf("%s child = %q, %v", action, output, err)
	}
}

func TestR21CoreChild(t *testing.T) {
	home := os.Getenv("ACM_R21_HOME")
	switch os.Getenv("ACM_R21_ACTION") {
	case "switch":
		if _, err := ApplySwitch(home, "gemini", "work"); err != nil {
			t.Fatal(err)
		}
	case "wrapper":
		path := filepath.Join(NpmWrapperDir(home), "npm")
		atomicBeforeRename = func(dest string) error {
			if dest == path {
				return syscall.Kill(os.Getpid(), syscall.SIGKILL)
			}
			return nil
		}
		if err := writeGeneratedFile(home, path, npmWrapper()+"# refreshed\n"); err != nil {
			t.Fatal(err)
		}
		t.Fatal("wrapper refresh survived")
	case "secret":
		_, _ = ReadSecretLine(os.Stdin)
		t.Fatal("hidden input did not terminate")
	}
}

func TestR21HiddenInputRestoresEchoOnSignals(t *testing.T) {
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(signal.String(), func(t *testing.T) {
			_, slave := ptytest.Open(t)
			fd := int(slave.Fd())
			snap := snapTTY(t, fd)
			cmd := exec.Command(os.Args[0], "-test.run=^TestR21CoreChild$")
			cmd.Env = append(os.Environ(), "ACM_R21_ACTION=secret")
			cmd.Stdin = slave
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cmd.Process.Kill() })
			deadline := time.Now().Add(2 * time.Second)
			for {
				term, err := getTermios(fd)
				if err != nil {
					t.Fatal(err)
				}
				if term.Lflag&syscall.ECHO == 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("child never disabled echo")
				}
				time.Sleep(time.Millisecond)
			}
			if err := cmd.Process.Signal(signal); err != nil {
				t.Fatal(err)
			}
			withinBudget(t, 2*time.Second, func() { _ = cmd.Process.Kill() }, func() { _ = cmd.Wait() })
			if status := cmd.ProcessState.Sys().(syscall.WaitStatus); !status.Signaled() || status.Signal() != signal {
				t.Fatalf("child status = %v", status)
			}
			snap.matches(t, fd)
		})
	}
}

func TestR21LaunchWithStoppedTerminalOutput(t *testing.T) {
	master, slave := ptytest.Open(t)
	fd := int(slave.Fd())
	snap := snapTTY(t, fd)
	const tcxonc, tcooff = 0x540a, 0
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), tcxonc, tcooff); errno != 0 {
		t.Fatal(errno)
	}
	limit := 360 * time.Millisecond
	var code int
	var err error
	withinBudget(t, limit, func() { _ = master.Close() }, func() {
		env := append(os.Environ(), "ACM_TTY_HELPER=exit", "ACM_TTY_CODE=5", "GORACE=atexit_sleep_ms=0")
		code, err = runAttached(os.Args[0], nil, env, slave, slave, slave, slave)
	})
	if code != 5 || err != nil {
		t.Fatalf("stub exit = %d, %v", code, err)
	}
	snap.matches(t, fd)
}

func TestR21QueryLeavesPendingInput(t *testing.T) {
	for _, typed := range []string{"already typed\n", "already typed"} {
		t.Run(fmt.Sprintf("complete=%t", strings.HasSuffix(typed, "\n")), func(t *testing.T) {
			master, slave := ptytest.Open(t)
			fd := int(slave.Fd())
			snap := snapTTY(t, fd)
			output := readPTY(t, master, func([]byte) []byte { return nil })
			if _, err := master.WriteString(typed); err != nil {
				t.Fatal(err)
			}
			// Wait for the PTY worker to enqueue the injected keystrokes.
			time.Sleep(10 * time.Millisecond)
			env := append(os.Environ(), "ACM_TTY_HELPER=exit")
			if code, err := runAttached(os.Args[0], nil, env, slave, slave, slave, slave); code != 0 || err != nil {
				t.Fatalf("launch = %d, %v", code, err)
			}
			snap.matches(t, fd)
			if transcript := output(); bytes.Contains(transcript, []byte(primaryDeviceAttributesQuery)) {
				t.Fatalf("queried the tty with pending input: %q", transcript)
			}
			if !strings.HasSuffix(typed, "\n") {
				if _, err := master.WriteString("\n"); err != nil {
					t.Fatal(err)
				}
				typed += "\n"
			}
			var got strings.Builder
			deadline := time.Now().Add(time.Second)
			for got.Len() < len(typed) && time.Now().Before(deadline) {
				var count int32
				if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TIOCINQ, uintptr(unsafe.Pointer(&count))); errno != 0 {
					t.Fatal(errno)
				}
				if count == 0 {
					time.Sleep(time.Millisecond)
					continue
				}
				buf := make([]byte, count)
				n, err := slave.Read(buf)
				if err != nil {
					t.Fatal(err)
				}
				got.Write(buf[:n])
			}
			if got.String() != typed {
				t.Fatalf("typed line = %q, want %q", got.String(), typed)
			}
		})
	}
}

func TestR21NodeRequirementPreservesSelection(t *testing.T) {
	home := t.TempDir()
	node := filepath.Join(home, "node")
	setNode := func(version string) {
		t.Helper()
		if err := os.WriteFile(node, []byte("#!/bin/sh\n[ \"$1\" = --version ] || exit 1\nprintf '%s\\n' '"+version+"'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	setNode("v22.1.0")
	pkg, _ := npmPackage("gemini")
	runtime := ClientRuntime{
		Probe: fixtureVersionProbe,
		LookPath: func(name string) (string, error) {
			if name != "node" {
				return "", os.ErrNotExist
			}
			_, err := os.Stat(node)
			return node, err
		},
		Latest: func(string) (string, error) { return "2.0.0", nil },
		Fetch: func(id, version string, dir string) error {
			if version == "" {
				version = "2.0.0"
			}
			manifest := filepath.Join(dir, "node_modules", pkg, "package.json")
			mustWrite(t, manifest, `{"version":"`+version+`","engines":{"node":"^22.0.0 || >=24"}}`)
			return os.WriteFile(filepath.Join(dir, id), []byte("#!/bin/sh\nexit 0\n"), 0o755)
		},
	}
	if _, err := InstallManagedClient(home, "gemini", "1.0.0", runtime); err != nil {
		t.Fatal(err)
	}
	setNode("v23.1.0")
	if _, err := UpdateClients(home, "gemini", false, runtime); err == nil || !strings.Contains(err.Error(), "^22.0.0 || >=24") || !strings.Contains(err.Error(), "23.1.0") {
		t.Fatalf("unsupported update: %v", err)
	}
	if err := os.Remove(node); err != nil {
		t.Fatal(err)
	}
	if _, err := ReinstallManagedClient(home, "gemini", "1.0.0", runtime); err == nil || !strings.Contains(err.Error(), "^22.0.0 || >=24") || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("missing Node reinstall: %v", err)
	}
	if target, err := currentManagedTarget(home, "gemini"); err != nil || target != "1.0.0" {
		t.Fatalf("prior selector changed: %q, %v", target, err)
	}
	setNode("v24.0.0")
	if _, err := UpdateClients(home, "gemini", false, runtime); err != nil {
		t.Fatal(err)
	}
	if target, err := currentManagedTarget(home, "gemini"); err != nil || target != "2.0.0" {
		t.Fatalf("supported update did not activate: %q, %v", target, err)
	}
}

func TestR21SyncsNewPackageBeforeActivating(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the package needs an unreadable file for this fault test")
	}
	home := t.TempDir()
	runtime := ClientRuntime{Probe: fixtureVersionProbe, Fetch: func(id, version, dir string) error {
		if err := os.WriteFile(filepath.Join(dir, id), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			return err
		}
		if version == "2.0.0" {
			return os.WriteFile(filepath.Join(dir, "unreadable"), []byte("fixture"), 0)
		}
		return nil
	}}
	if _, err := InstallManagedClient(home, "gemini", "1.0.0", runtime); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallManagedClient(home, "gemini", "2.0.0", runtime); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("package sync fault = %v", err)
	}
	if target, err := currentManagedTarget(home, "gemini"); err != nil || target != "1.0.0" {
		t.Fatalf("selector after package sync failure = %q, %v", target, err)
	}
	if _, err := os.Stat(versionDir(home, "gemini", "2.0.0")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsynced package was published: %v", err)
	}
}

func TestR21GeminiRestoresPre7DuplicateIndices(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".gemini", ".env")
	mustWrite(t, live, "# tail\n")
	// Each deletion in pre.7 recorded index 0. The original order can be
	// recovered from the remaining assignment anchors.
	mustWrite(t, filepath.Join(switchAppliedDir(home, "gemini"), stackStateFile), `{
	  "name":"empty",
	  "covered":{
	    ".env\u0000GOOGLE_GEMINI_BASE_URL":"GOOGLE_GEMINI_BASE_URL=https://relay.example/v1",
	    ".env\u0000GEMINI_MODEL":"GEMINI_MODEL=fixture",
	    ".env\u0000GEMINI_API_KEY":"GEMINI_API_KEY=fixture-key"
	  },
	  "seen":{},
	  "envLines":{
	    "GOOGLE_GEMINI_BASE_URL":{"index":0,"ending":"\n","after":["key:GEMINI_MODEL","key:GEMINI_API_KEY"]},
	    "GEMINI_MODEL":{"index":0,"ending":"\n","after":["key:GEMINI_API_KEY"]},
	    "GEMINI_API_KEY":{"index":0,"ending":"\n"}
	  }
	}`)
	for _, name := range []string{"empty", "other"} {
		mustWrite(t, filepath.Join(switchConfigDir(home, "gemini", name), "settings.json"), "{}\n")
	}
	if _, err := ApplySwitch(home, "gemini", "other"); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, live)); got != "GOOGLE_GEMINI_BASE_URL=https://relay.example/v1\nGEMINI_MODEL=fixture\nGEMINI_API_KEY=fixture-key\n# tail\n" {
		t.Fatalf("restored order = %q", got)
	}
}
