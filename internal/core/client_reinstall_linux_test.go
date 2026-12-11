package core

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestActiveReinstallSurvivesProcessExit(t *testing.T) {
	const id = "gemini"
	const version = "1.2.3"
	fetch := func(body string) ClientRuntime {
		return ClientRuntime{Probe: fixtureVersionProbe, Fetch: func(id, _ string, dest string) error {
			if err := os.WriteFile(filepath.Join(dest, "payload"), []byte(body+"\n"), 0o600); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dest, id), []byte("#!/bin/sh\ncat \"$(dirname \"$0\")/payload\"\n"), 0o755)
		}}
	}
	if home := os.Getenv("ACM_TEST_REINSTALL_HOME"); home != "" {
		switch step := os.Getenv("ACM_TEST_REINSTALL_STEP"); step {
		case "inspect":
			version, err := currentManagedVersion(home, id)
			if err != nil || version != "1.2.3" {
				t.Fatalf("current version = %q, %v", version, err)
			}
			path, err := ManagedClientBinary(home, id)
			if err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(path).Output()
			if err != nil || strings.TrimSpace(string(out)) != os.Getenv("ACM_TEST_REINSTALL_WANT") {
				t.Fatalf("launcher = %q, %v", out, err)
			}
			return
		default:
			runtime := fetch("new")
			runtime.publishStep = func(at string) {
				if at == step {
					os.Exit(42)
				}
			}
			if _, err := ReinstallManagedClient(home, id, version, runtime); err != nil {
				t.Fatal(err)
			}
			t.Fatal("publication did not reach the interruption point")
		}
	}
	for _, step := range []string{"staged", "published", "selector staged", "selector replaced"} {
		t.Run(step, func(t *testing.T) {
			home := t.TempDir()
			if _, err := InstallManagedClient(home, id, version, fetch("old")); err != nil {
				t.Fatal(err)
			}
			if err := PinManagedClient(home, id, version); err != nil {
				t.Fatal(err)
			}
			reinstall := exec.Command(os.Args[0], "-test.run=^TestActiveReinstallSurvivesProcessExit$")
			reinstall.Env = append(os.Environ(), "ACM_TEST_REINSTALL_HOME="+home, "ACM_TEST_REINSTALL_STEP="+step)
			var interrupted *exec.ExitError
			if out, err := reinstall.CombinedOutput(); !errors.As(err, &interrupted) || interrupted.ExitCode() != 42 {
				t.Fatalf("reinstall did not stop at %q: %s, %v", step, out, err)
			}
			want := "old"
			if step == "selector replaced" {
				want = "new"
			}
			inspect := exec.Command(os.Args[0], "-test.run=^TestActiveReinstallSurvivesProcessExit$")
			inspect.Env = append(os.Environ(), "ACM_TEST_REINSTALL_HOME="+home, "ACM_TEST_REINSTALL_STEP=inspect", "ACM_TEST_REINSTALL_WANT="+want)
			if out, err := inspect.CombinedOutput(); err != nil {
				t.Fatalf("fresh process: %s, %v", out, err)
			}
			if pin, err := pinnedVersion(home, id); err != nil || pin != version {
				t.Fatalf("pin = %q, %v", pin, err)
			}
		})
	}
}

func TestActiveReinstallKeepsOnlyOnePreviousCopy(t *testing.T) {
	home := t.TempDir()
	const id, version, inactive = "gemini", "1.2.3", "1.1.0"
	parent := filepath.Dir(currentLink(home, id))
	fetch := func(id, version, dest string) error {
		return os.WriteFile(filepath.Join(dest, id), []byte("#!/bin/sh\n"), 0o755)
	}
	runtime := ClientRuntime{Probe: fixtureVersionProbe, Fetch: fetch}
	for _, chosen := range []string{inactive, version} {
		if _, err := InstallManagedClient(home, id, chosen, runtime); err != nil {
			t.Fatal(err)
		}
	}
	if err := PinManagedClient(home, id, version); err != nil {
		t.Fatal(err)
	}
	// A copy published by an interrupted reinstall or older build can
	// exist beside the current directory.
	orphan := filepath.Join(parent, version+"~1")
	mustWrite(t, filepath.Join(orphan, id), "#!/bin/sh\n")
	inactiveTarget := inactive + "~1"
	if err := os.Mkdir(filepath.Join(parent, inactiveTarget), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := fetch(id, inactive, filepath.Join(parent, inactiveTarget)); err != nil {
		t.Fatal(err)
	}
	const wantCount = 3
	for i := 1; i <= 4; i++ {
		previous, err := currentManagedTarget(home, id)
		if err != nil {
			t.Fatal(err)
		}
		payload := fmt.Sprintf("#!/bin/sh\n# reinstall %d\n", i)
		runtime.Fetch = func(id, _, dest string) error {
			return os.WriteFile(filepath.Join(dest, id), []byte(payload), 0o755)
		}
		if _, err := ReinstallManagedClient(home, id, version, runtime); err != nil {
			t.Fatal(err)
		}
		current, err := currentManagedTarget(home, id)
		if err != nil || current == previous || managedVersionFromTarget(current) != version {
			t.Fatalf("selector = %q after %q, %v", current, previous, err)
		}
		path, err := ManagedClientBinary(home, id)
		if err != nil || string(mustRead(t, path)) != payload {
			t.Fatalf("could not resolve the newly installed launcher: %v", err)
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			t.Fatal(err)
		}
		var packages []string
		for _, entry := range entries {
			if entry.IsDir() {
				packages = append(packages, entry.Name())
			}
		}
		if len(packages) != wantCount {
			t.Fatalf("reinstall %d retained %v, want current, previous, and inactive", i, packages)
		}
		for _, name := range []string{previous, inactiveTarget} {
			if _, err := os.Stat(filepath.Join(parent, name, id)); err != nil {
				t.Fatalf("reinstall %d removed %s: %v", i, name, err)
			}
		}
		if pin, err := pinnedVersion(home, id); err != nil || pin != version {
			t.Fatalf("pin = %q, %v", pin, err)
		}
	}
}
