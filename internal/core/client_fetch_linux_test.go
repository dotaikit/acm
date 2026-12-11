package core

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestManagedNPMTimeoutKillsProcessGroup(t *testing.T) {
	home := t.TempDir()
	_, err := InstallManagedClient(home, "codex", "1.0.0", ClientRuntime{Probe: fixtureVersionProbe,
		Fetch: func(id, _, dest string) error {
			return os.WriteFile(filepath.Join(dest, id), []byte("#!/bin/sh\nprintf 'old fixture\n'\n"), 0o755)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	pidFile := filepath.Join(bin, "child.pid")
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("NPM_CHILD_PID", pidFile)
	script := `#!/bin/sh
set -eu
printf 'first diagnostic\n' >&2
head -c 4096 /dev/zero | tr '\000' x >&2
printf '\nlast diagnostic\n' >&2
sleep 60 &
printf '%s\n' "$!" > "$NPM_CHILD_PID"
wait
`
	if err := os.WriteFile(filepath.Join(bin, "npm"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	rows, err := UpdateClients(home, "codex", false, ClientRuntime{
		Probe:  fixtureVersionProbe,
		Latest: func(string) (string, error) { return "2.0.0", nil },
		Fetch: func(id, version, dest string) error {
			return fetchManagedArchiveWithContext(ctx, id, version, dest)
		},
	})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "deadline reached") ||
		strings.Contains(err.Error(), "diagnostic") {
		t.Fatalf("unexpected npm result: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("npm exceeded its deadline: %v", elapsed)
	}
	if len(rows) != 1 || rows[0].State != "update failed" || rows[0].Current != "1.0.0" {
		t.Fatalf("update rows after timeout: %+v", rows)
	}
	shim := exec.Command(shimPath(home, "codex"))
	shim.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	if out, err := shim.CombinedOutput(); err != nil || string(out) != "old fixture\n" {
		t.Fatalf("previous shim is unavailable: %q, %v", out, err)
	}
	pid, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	stat := filepath.Join("/proc", strings.TrimSpace(string(pid)), "stat")
	for limit := time.Now().Add(time.Second); ; {
		data, err := os.ReadFile(stat)
		if errors.Is(err, os.ErrNotExist) || strings.Contains(string(data), ") Z ") {
			break
		}
		if err != nil || time.Now().After(limit) {
			t.Fatalf("npm child was still running: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestManagedLauncherStaysInsidePublishedVersion(t *testing.T) {
	for _, mode := range []string{"npm chain", "absolute external", "relative escape on promotion", "external reuse"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			parent := filepath.Dir(versionDir(home, "codex", "2.0.0"))
			outside := filepath.Join(parent, "version", "real")
			if err := os.MkdirAll(filepath.Dir(outside), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(outside, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			fetch := func(id, _ string, dest string) error {
				switch mode {
				case "npm chain":
					if err := os.Mkdir(filepath.Join(dest, "bin"), 0o700); err != nil {
						return err
					}
					if err := os.WriteFile(filepath.Join(dest, "real"), nil, 0o600); err != nil {
						return err
					}
					if err := os.Symlink("../real", filepath.Join(dest, "bin", id)); err != nil {
						return err
					}
					return os.Symlink("bin/"+id, filepath.Join(dest, id))
				case "relative escape on promotion":
					if err := os.WriteFile(filepath.Join(dest, "real"), nil, 0o600); err != nil {
						return err
					}
					return os.Symlink("../version/real", filepath.Join(dest, id))
				default:
					return os.Symlink(outside, filepath.Join(dest, id))
				}
			}
			if mode == "external reuse" {
				version := versionDir(home, "codex", "2.0.0")
				if err := os.Mkdir(version, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, filepath.Join(version, "codex")); err != nil {
					t.Fatal(err)
				}
				fetch = func(string, string, string) error { t.Fatal("reusable version was restaged"); return nil }
			}
			_, err := InstallManagedClient(home, "codex", "2.0.0", ClientRuntime{Probe: fixtureVersionProbe, Fetch: fetch})
			if mode == "npm chain" {
				if err != nil {
					t.Fatal(err)
				}
				info, statErr := os.Stat(filepath.Join(versionDir(home, "codex", "2.0.0"), "real"))
				if statErr != nil || info.Mode().Perm() != 0o755 {
					t.Fatalf("published launcher mode: %v, %v", info, statErr)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), "outside its version directory") {
					t.Fatalf("escaped launcher result: %v", err)
				}
				if _, err := os.Lstat(currentLink(home, "codex")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("invalid version was activated: %v", err)
				}
			}
			info, err := os.Stat(outside)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("external mode changed: %v, %v", info, err)
			}
		})
	}
}
