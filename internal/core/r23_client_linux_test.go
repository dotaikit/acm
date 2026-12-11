//go:build linux

package core

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func verifiedLauncher(id, version, dir string) error {
	body := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' %s\n", strconv.Quote(version))
	return os.WriteFile(filepath.Join(dir, id), []byte(body), 0o755)
}

func TestR23LauncherProbePreservesSelectionAndPin(t *testing.T) {
	oldTimeout := clientProbeTimeout
	clientProbeTimeout = 200 * time.Millisecond
	t.Cleanup(func() { clientProbeTimeout = oldTimeout })
	for _, reinstall := range []bool{false, true} {
		for _, body := range []string{
			"#!/bin/sh\nsleep 20\n",
			"#!/fixture-missing-interpreter\n",
			"#!/bin/sh\n[ -z \"${OPENAI_API_KEY:-}\" ] || exit 2\nprintf '9.9.9\\n'\n",
		} {
			home := t.TempDir()
			if _, err := InstallManagedClient(home, "codex", "1.0.0", ClientRuntime{Fetch: verifiedLauncher}); err != nil {
				t.Fatal(err)
			}
			if err := PinManagedClient(home, "codex", "1.0.0"); err != nil {
				t.Fatal(err)
			}
			shim := mustRead(t, shimPath(home, "codex"))
			selectBefore, err := os.Readlink(currentLink(home, "codex"))
			if err != nil {
				t.Fatal(err)
			}
			runtime := ClientRuntime{Fetch: func(id, _, dir string) error {
				return os.WriteFile(filepath.Join(dir, id), []byte(body), 0o755)
			}}
			if reinstall {
				_, err = ReinstallManagedClient(home, "codex", "1.0.0", runtime)
			} else {
				_, err = InstallManagedClient(home, "codex", "2.0.0", runtime)
			}
			actual, readErr := os.Readlink(currentLink(home, "codex"))
			if err == nil || readErr != nil || actual != selectBefore ||
				string(mustRead(t, shimPath(home, "codex"))) != string(shim) ||
				string(mustRead(t, pinPath(home, "codex"))) != "1.0.0\n" {
				t.Fatalf("probe error or changed launch state: %v / %v, selected %s", err, readErr, actual)
			}
		}
	}
}

func assertStandaloneFixture(t *testing.T, home, id, version string) {
	t.Helper()
	command := exec.Command(shimPath(home, id), "--version")
	command.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	output, err := command.CombinedOutput()
	if err != nil || string(output) != version+"\n" {
		t.Fatalf("standalone %s: %v %q", id, err, output)
	}
}

func TestR23RefreshKeepsEachPublishedShimLaunchable(t *testing.T) {
	if home := os.Getenv("FIXTURE_REFRESH_HOME"); home != "" {
		Version = "2.0.0"
		count, _ := strconv.Atoi(os.Getenv("FIXTURE_REFRESH_STOP"))
		atomicAfterRename = func(string) {
			count--
			if count == 0 {
				_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
			}
		}
		_, err := RefreshShims(home)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	for cut := 1; cut <= 7; cut++ {
		t.Run(strconv.Itoa(cut), func(t *testing.T) {
			home := t.TempDir()
			for _, spec := range managedClientSpecs() {
				if _, err := InstallManagedClient(home, spec.ID, "1.0.0", ClientRuntime{Fetch: verifiedLauncher}); err != nil {
					t.Fatal(err)
				}
			}
			child := exec.Command(os.Args[0], "-test.run=^TestR23RefreshKeepsEachPublishedShimLaunchable$")
			child.Env = []string{"FIXTURE_REFRESH_HOME=" + home, fmt.Sprintf("FIXTURE_REFRESH_STOP=%d", cut)}
			if err := child.Run(); err == nil || !child.ProcessState.Sys().(syscall.WaitStatus).Signaled() {
				t.Fatalf("refresh did not stop at rename %d: %v", cut, err)
			}
			for _, spec := range managedClientSpecs() {
				assertStandaloneFixture(t, home, spec.ID, "1.0.0")
			}
		})
	}
}

func TestR23CleansOnlyRecognizedLegacyNPMStage(t *testing.T) {
	home := t.TempDir()
	if _, err := InstallManagedClient(home, "gemini", "1.0.0", ClientRuntime{Fetch: verifiedLauncher}); err != nil {
		t.Fatal(err)
	}
	legacy := legacyNpmWrapperDir(home)
	for _, action := range []func() error{
		func() error { _, err := RefreshShims(home); return err },
		func() error { return PrepareClientLaunch(home, "gemini") },
	} {
		debris := filepath.Join(legacy, ".acm-123456789")
		if err := os.WriteFile(debris, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := action(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(debris); !os.IsNotExist(err) {
			t.Fatalf("staging file remains: %v", err)
		}
		unrelated := filepath.Join(legacy, "unexpected")
		if err := os.WriteFile(unrelated, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := action(); err == nil || !strings.Contains(err.Error(), "unexpected") {
			t.Fatalf("unrecognized wrapper entry accepted: %v", err)
		}
		if err := os.Remove(unrelated); err != nil {
			t.Fatal(err)
		}
	}
}

func TestR23NpmTildeGreaterSemantics(t *testing.T) {
	for version, want := range map[string]bool{"20.11.0": true, "20.11.9": true, "20.12.0": false, "20.11.1-rc.1": false, "20.10.9": false} {
		if got := nodeRangeMatches(version, "~> 20.11"); got != want {
			t.Errorf("%s: ~> 20.11 = %t, want %t", version, got, want)
		}
	}
}

func TestR23StandaloneShimEscapesPathControls(t *testing.T) {
	home := t.TempDir()
	if _, err := InstallManagedClient(home, "gemini", "1.0.0", ClientRuntime{Fetch: verifiedLauncher}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(versionDir(home, "gemini", "1.0.0"), "fixture\x1b\nentry")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o660); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(shimPath(home, "gemini"))
	command.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	out, err := command.CombinedOutput()
	if err == nil || strings.ContainsRune(string(out), '\x1b') || strings.Count(string(out), "\n") != 1 ||
		!strings.Contains(string(out), `fixture\x1b\x0aentry`) {
		t.Fatalf("unsafe shim path diagnostic: %q, %v", out, err)
	}
}
