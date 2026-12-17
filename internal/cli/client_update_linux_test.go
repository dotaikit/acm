//go:build linux

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"acm/internal/core"
)

func TestClientUpdateCheckWithNetworkDisabled(t *testing.T) {
	home := t.TempDir()
	installClientUpdateFixture(t, home)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	mustWriteFile(t, filepath.Join(bin, "npm"), "#!/bin/sh\necho 'npm error code ENETUNREACH' >&2\nexit 1\n", 0o755)
	options := Options{Home: home}
	for _, mode := range []string{"text", "json"} {
		args := []string{"client", "update", "--check"}
		if mode == "json" {
			args = append(args, "--json")
		}
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(args, &stdout, &stderr, options)
		if code != 1 || !strings.Contains(stderr.String(), "could not read the latest version") {
			t.Fatalf("%s: exit %d, stderr %q", mode, code, stderr.String())
		}
		if mode == "json" {
			var result clientUpdateListJSON
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil ||
				len(result.Clients) != 4 || result.Clients[0].State != "latest unreadable" ||
				result.Clients[0].Current != "1.0.0" || result.Clients[0].Target != "" ||
				result.Clients[1].State != "not installed" {
				t.Fatalf("result %s, decode error %v", stdout.String(), err)
			}
		} else if !strings.Contains(stdout.String(), "codex   1.0.0            latest unreadable") {
			t.Fatalf("text result %q", stdout.String())
		}
	}
	if err := core.PinManagedClient(home, "codex", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"client", "update", "--check"}, &stdout, &stderr, options)
	if code != 0 || !strings.Contains(stdout.String(), "codex   1.0.0    1.0.0   pinned") {
		t.Fatalf("pinned check exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"client", "update", "claude", "--check"}, &stdout, &stderr, options)
	if code != 1 || !strings.Contains(stdout.String(), "claude                   not installed") ||
		!strings.Contains(stderr.String(), "no installed clients were available to check") {
		t.Fatalf("missing client check exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestClientFailedNPMKeepsPreviousExecutableAndShim(t *testing.T) {
	home := t.TempDir()
	installClientUpdateFixture(t, home)
	bin := t.TempDir()
	log := filepath.Join(home, "npm-called")
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("NPM_FIXTURE_LOG", log)
	pidPath := filepath.Join(home, "npm-child")
	t.Setenv("NPM_FIXTURE_CHILD", pidPath)
	const marker = "_authToken=fixture-should-never-appear"
	mustWriteFile(t, filepath.Join(bin, "npm"), `#!/bin/sh
set -eu
[ "$1" = install ] && [ "$2" = --prefix ]
printf 'called\n' >> "$NPM_FIXTURE_LOG"
printf 'partial' > "$3/partial"
printf '%s\n' '`+marker+`'
head -c 4096 /dev/zero >&2
printf '%s\n' '`+marker+`' >&2
sleep 60 &
printf '%s\n' "$!" > "$NPM_FIXTURE_CHILD"
exit 42
`, 0o755)
	options := Options{Home: home, Client: core.ClientRuntime{Probe: fixtureVersionProbe,
		Fetch: core.FetchManagedClient, Latest: func(string) (string, error) { return "2.0.0", nil },
	}}
	shim := filepath.Join(home, ".acm", "bin", "codex")
	wantShim, err := os.ReadFile(shim)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"client", "install", "codex"}, {"client", "update", "codex"}, {"client", "update", "codex", "--json"}} {
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(args, &stdout, &stderr, options)
		if code != 1 || !strings.Contains(stderr.String(), "exit status 42") ||
			!strings.Contains(stderr.String(), "retry 'acm "+strings.Join(args, " ")+"'") ||
			strings.Contains(stdout.String()+stderr.String(), marker) {
			t.Fatalf("%v exit %d, stderr %q", args, code, stderr.String())
		}
		clientDir := filepath.Join(home, ".acm", "clients", "codex")
		if target, err := os.Readlink(filepath.Join(clientDir, "current")); err != nil || target != "1.0.0" {
			t.Fatalf("current changed to %q: %v", target, err)
		}
		if _, err := os.Stat(filepath.Join(clientDir, "2.0.0")); !os.IsNotExist(err) {
			t.Fatalf("failed installation left a version directory: %v", err)
		}
		if got, err := os.ReadFile(shim); err != nil || !bytes.Equal(got, wantShim) {
			t.Fatalf("shim changed: %v", err)
		}
		assertNPMChildStopped(t, pidPath)
		assertNoClientStaging(t, clientDir)
		assertOldClientActive(t, home)
	}
	if data, err := os.ReadFile(log); err != nil || string(data) != "called\ncalled\ncalled\n" {
		t.Fatalf("fake npm calls %q, %v", data, err)
	}
}

func installClientUpdateFixture(t *testing.T, home string) {
	t.Helper()
	_, err := core.InstallManagedClient(home, "codex", "1.0.0", core.ClientRuntime{Probe: fixtureVersionProbe,
		Fetch: func(id, _, dest string) error {
			return os.WriteFile(filepath.Join(dest, id), []byte("#!/bin/sh\nprintf 'fixture client 1.0.0\\n'\n"), 0o755)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOverlappingClientInstallsKeepPublishedVersion(t *testing.T) {
	home := t.TempDir()
	installClientUpdateFixture(t, home)
	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("NPM_FIXTURE_HOME", home)
	mustWriteFile(t, filepath.Join(bin, "node"), "#!/bin/sh\necho v24.0.0\n", 0o755)
	mustWriteFile(t, filepath.Join(bin, "npm"), "#!/bin/sh\nset -eu\n"+
		"if mkdir \"$NPM_FIXTURE_HOME/first\" 2>/dev/null; then\n"+
		"  touch \"$NPM_FIXTURE_HOME/ready\"\n"+
		"  while [ ! -e \"$NPM_FIXTURE_HOME/release\" ]; do sleep 0.02; done\n"+
		"  exit 42\n"+
		"fi\n"+
		"mkdir -p \"$3/bin\" \"$3/node_modules/@openai/codex\"\n"+
		"echo '{\"version\":\"2.0.0\"}' > \"$3/node_modules/@openai/codex/package.json\"\n"+
		"printf '#!/bin/sh\\nprintf \"fixture client 2.0.0\\\\n\"\\n' > \"$3/bin/codex\"\n"+
		"chmod +x \"$3/bin/codex\"\n", 0o755)
	options := Options{Home: home, Client: core.ClientRuntime{Probe: fixtureVersionProbe,
		Fetch: core.FetchManagedClient, Latest: func(string) (string, error) { return "2.0.0", nil },
	}}
	run := func() int {
		return RunWithOptions([]string{"client", "install", "codex"}, io.Discard, io.Discard, options)
	}
	failed := make(chan int, 1)
	go func() { failed <- run() }()
	release := filepath.Join(home, "release")
	defer os.WriteFile(release, nil, 0o600)
	for deadline := time.Now().Add(5 * time.Second); ; {
		if _, err := os.Stat(filepath.Join(home, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fake npm did not reach the first staging directory")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if code := run(); code != 0 {
		t.Fatalf("second install exited %d", code)
	}
	mustWriteFile(t, release, "", 0o600)
	if code := <-failed; code != 1 {
		t.Fatalf("first install exited %d", code)
	}
	shim := filepath.Join(home, ".acm", "bin", "codex")
	cmd := exec.Command(shim)
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	if output, err := cmd.CombinedOutput(); err != nil || string(output) != "fixture client 2.0.0\n" {
		t.Fatalf("active shim: %q %v", output, err)
	}
	var stdout bytes.Buffer
	if code := RunWithOptions([]string{"client", "list"}, &stdout, io.Discard, options); code != 0 ||
		!strings.Contains(stdout.String(), "2.0.0") {
		t.Fatalf("client list: %d %q", code, stdout.String())
	}
}

func TestClientUpdateReportsOfflineAndMixedBatches(t *testing.T) {
	home := t.TempDir()
	installClientUpdateFixture(t, home)
	markInstalled(t, home, "claude")
	options := Options{Home: home, Client: core.ClientRuntime{
		Probe:  fixtureVersionProbe,
		Latest: func(string) (string, error) { return "", errors.New("fixture lookup failed") },
	}}
	for _, args := range [][]string{{"client", "update", "codex", "--json"}, {"client", "update", "--json"}} {
		var stdout, stderr bytes.Buffer
		if code := RunWithOptions(args, &stdout, &stderr, options); code != 1 ||
			!strings.Contains(stdout.String(), "latest unreadable") ||
			!strings.Contains(stderr.String(), "Check the npm registry connection") ||
			strings.Contains(stderr.String(), "config status") {
			t.Fatalf("args %v: stdout %s stderr %s", args, stdout.String(), stderr.String())
		}
	}
	options.Client.Latest = func(id string) (string, error) {
		if id == "claude" {
			return "2.0.0", nil
		}
		return "", errors.New("fixture lookup failed")
	}
	options.Client.Fetch = latestFixtureFetch(t, "2.0.0")
	var stdout, stderr bytes.Buffer
	if code := RunWithOptions([]string{"client", "update", "--json"}, &stdout, &stderr, options); code != 0 ||
		!strings.Contains(stdout.String(), "latest unreadable") || !strings.Contains(stdout.String(), "updated") {
		t.Fatalf("mixed batch: exit %d stdout %s stderr %s", code, stdout.String(), stderr.String())
	}
}

func TestClientUpdateCheckPreservesLaunchersAndRetryScope(t *testing.T) {
	home := t.TempDir()
	installClientUpdateFixture(t, home)
	paths := []string{filepath.Join(home, ".acm", "bin", "codex"), filepath.Join(home, ".acm", "libexec", "npm")}
	for _, path := range paths {
		mustWriteFile(t, path, "stale fixture launcher", 0o755)
	}
	options := Options{Home: home, Client: core.ClientRuntime{
		Probe:  fixtureVersionProbe,
		Latest: func(string) (string, error) { return "", errors.New("registry unavailable") },
	}}
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"client", "update", "codex", "--check", "--json"}, &stdout, &stderr, options)
	if code != 1 || !strings.Contains(stderr.String(), "retry 'acm client update codex --check --json'") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	for _, path := range paths {
		if got, err := os.ReadFile(path); err != nil || string(got) != "stale fixture launcher" {
			t.Fatalf("check changed %s: %q, %v", filepath.Base(path), got, err)
		}
	}
}

func TestClientUpdateReportsActiveVersionWhenLauncherWritesFail(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("directory write failure requires the unprivileged test user")
	}
	for _, launcher := range []string{"npm wrapper", "bin/codex"} {
		t.Run(launcher, func(t *testing.T) {
			home := t.TempDir()
			installClientUpdateFixture(t, home)
			path := filepath.Join(home, ".acm", launcher)
			if launcher == "npm wrapper" {
				path = filepath.Join(core.NpmWrapperDir(home), "npm")
			}
			before := mustReadCLI(t, path)
			blockedDir := filepath.Dir(path)
			if launcher == "npm wrapper" {
				blockedDir = filepath.Dir(blockedDir)
			}
			oldVersion := core.Version
			t.Cleanup(func() {
				_ = os.Chmod(blockedDir, 0o700)
				core.Version = oldVersion
			})
			fetch := latestFixtureFetch(t, "2.0.0")
			options := Options{Home: home, Client: core.ClientRuntime{
				Probe:  fixtureVersionProbe,
				Latest: func(string) (string, error) { return "2.0.0", nil },
				Fetch: func(id, version, dest string) error {
					if launcher == "npm wrapper" {
						core.Version = "2.0.0"
					}
					if err := os.Chmod(blockedDir, 0o500); err != nil {
						return err
					}
					return fetch(id, version, dest)
				},
			}}
			var stdout, stderr bytes.Buffer
			code := RunWithOptions([]string{"client", "update", "codex", "--json"}, &stdout, &stderr, options)
			var result clientUpdateListJSON
			want := clientUpdateJSON{Client: "codex", State: "update failed", Current: "1.0.0", Target: "2.0.0"}
			if err := json.Unmarshal(stdout.Bytes(), &result); code != 1 || err != nil || len(result.Clients) != 1 || result.Clients[0] != want ||
				!strings.Contains(stderr.String(), "retry 'acm client update codex --json'") ||
				!strings.Contains(stderr.String(), "'acm client list'") || strings.Contains(stderr.String(), "config status") {
				t.Fatalf("exit %d, stdout %q, stderr %q, decode %v", code, stdout.String(), stderr.String(), err)
			}
			assertOldClientActive(t, home)
			if !bytes.Equal(mustReadCLI(t, path), before) {
				t.Fatal("the live launcher changed during the failed write")
			}
		})
	}
}

func TestClientUpdateHonorsPinWrittenDuringNPMStaging(t *testing.T) {
	for _, unpin := range []bool{false, true} {
		name := "pin"
		if unpin {
			name = "unpin"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			installClientUpdateFixture(t, home)
			bin := t.TempDir()
			ready := filepath.Join(home, "npm-ready")
			release := filepath.Join(home, "npm-release")
			t.Setenv("PATH", bin+":/usr/bin:/bin")
			t.Setenv("NPM_READY", ready)
			t.Setenv("NPM_RELEASE", release)
			mustWriteFile(t, filepath.Join(bin, "npm"), `#!/bin/sh
set -eu
touch "$NPM_READY"
while [ ! -f "$NPM_RELEASE" ]; do sleep .02; done
mkdir -p "$3/bin" "$3/node_modules/@openai/codex"
echo '{"version":"2.0.0"}' > "$3/node_modules/@openai/codex/package.json"
printf '#!/bin/sh\nexit 0\n' > "$3/bin/codex"
`, 0o755)
			if unpin {
				if err := core.PinManagedClient(home, "codex", "2.0.0"); err != nil {
					t.Fatal(err)
				}
			}
			options := Options{Home: home, Client: core.ClientRuntime{
				Probe:  fixtureVersionProbe,
				Latest: func(string) (string, error) { return "2.0.0", nil }, Fetch: core.FetchManagedClient,
			}}
			var stdout, stderr bytes.Buffer
			done := make(chan int, 1)
			go func() {
				done <- RunWithOptions([]string{"client", "update", "codex", "--json"}, &stdout, &stderr, options)
			}()
			defer os.WriteFile(release, nil, 0o600)
			for deadline := time.Now().Add(5 * time.Second); ; {
				if _, err := os.Stat(ready); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("npm staging did not start")
				}
				time.Sleep(10 * time.Millisecond)
			}
			if unpin {
				if err := core.UnpinManagedClient(home, "codex"); err != nil {
					t.Fatal(err)
				}
			} else if err := core.PinManagedClient(home, "codex", "3.0.0"); err != nil {
				t.Fatal(err)
			}
			mustWriteFile(t, release, "", 0o600)
			code := <-done
			var result clientUpdateListJSON
			want := clientUpdateJSON{Client: "codex", State: "update failed", Current: "1.0.0", Target: "2.0.0"}
			if err := json.Unmarshal(stdout.Bytes(), &result); code != 1 || err != nil ||
				len(result.Clients) != 1 || result.Clients[0] != want || !strings.Contains(stderr.String(), "pin changed during update") ||
				!strings.Contains(stderr.String(), "Retry 'acm client update codex --json'") {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
			if _, err := os.Stat(filepath.Join(home, ".acm", "clients", "codex", "2.0.0")); !os.IsNotExist(err) {
				t.Fatalf("a stale target was published: %v", err)
			}
			assertOldClientActive(t, home)
		})
	}
}

func TestClientInterruptStopsNPMAndRemovesStaging(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	installClientUpdateFixture(t, home)
	if err := core.PinManagedClient(home, "codex", "2.0.0"); err != nil {
		t.Fatal(err)
	}
	pidPath := filepath.Join(home, "npm-child")
	mustWriteFile(t, filepath.Join(bin, "npm"), `#!/bin/sh
set -eu
printf partial > "$3/artifact"
sleep 60 &
printf '%s\n' "$!" > "$HOME/npm-child"
wait
`, 0o755)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestManagedClientCLIProcess$", "--", "client", "update", "codex", "--json")
	cmd.Env = append(os.Environ(), "ACM_FIXTURE_CLIENT_CLI=1", "HOME="+home, "PATH="+bin+":/usr/bin:/bin")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		if data, err := os.ReadFile(pidPath); err == nil && len(data) > 0 {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("npm never reached staging: %v", <-done)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := <-done; !errors.As(err, &exit) || exit.ExitCode() != 1 ||
		!strings.Contains(stdout.String(), "update failed") || !strings.Contains(stderr.String(), "context canceled") {
		t.Fatalf("interrupt result: %v, %q, %q", err, stdout.String(), stderr.String())
	}
	assertNPMChildStopped(t, pidPath)
	assertNoClientStaging(t, filepath.Join(home, ".acm", "clients", "codex"))
	assertOldClientActive(t, home)
}

func TestManagedClientCLIProcess(t *testing.T) {
	if os.Getenv("ACM_FIXTURE_CLIENT_CLI") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Exit(Run(os.Args[i+1:], os.Stdout, os.Stderr))
		}
	}
	t.Fatal("missing fixture CLI arguments")
}

func assertNPMChildStopped(t *testing.T, pidPath string) {
	t.Helper()
	pid := strings.TrimSpace(string(mustReadCLI(t, pidPath)))
	stat := filepath.Join("/proc", pid, "stat")
	for until := time.Now().Add(time.Second); ; {
		data, err := os.ReadFile(stat)
		// Reading an already-open proc entry can return ESRCH if the child
		// was reaped after the open.
		if os.IsNotExist(err) || errors.Is(err, syscall.ESRCH) || strings.Contains(string(data), ") Z ") {
			return
		}
		if err != nil || time.Now().After(until) {
			t.Fatalf("npm child survived: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func assertNoClientStaging(t *testing.T, clientDir string) {
	t.Helper()
	if stages, err := filepath.Glob(filepath.Join(clientDir, ".install-*")); err != nil || len(stages) != 0 {
		t.Fatalf("temporary stages: %v, %v", stages, err)
	}
}

func TestManagedClientExecutionChecksContainment(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	installClientUpdateFixture(t, home)
	root := filepath.Join(home, ".acm", "clients", "codex")
	version := filepath.Join(root, "1.0.0")
	launcher := filepath.Join(version, "codex")
	nested := filepath.Join(version, "node_modules", ".bin", "codex")
	if err := os.MkdirAll(filepath.Dir(nested), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(launcher, nested); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("node_modules/.bin/codex", launcher); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(home, "outside")
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(outside, "codex")
	mustWriteFile(t, external, "#!/bin/sh\necho outside\n", 0o755)
	mustWriteFile(t, filepath.Join(bin, "acm"), "#!/bin/sh\nexec \""+os.Args[0]+"\" -test.run=^TestManagedClientCLIProcess$ -- \"$@\"\n", 0o755)
	shim := filepath.Join(home, ".acm", "bin", "codex")
	for _, mode := range []string{"normal chain", "external launcher", "external current", "aliased version"} {
		t.Run(mode, func(t *testing.T) {
			switch mode {
			case "external launcher":
				if err := os.Remove(launcher); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(external, launcher); err != nil {
					t.Fatal(err)
				}
			case "external current", "aliased version":
				current := filepath.Join(root, "current")
				if err := os.Remove(current); err != nil {
					t.Fatal(err)
				}
				target := outside
				if mode == "aliased version" {
					target = "2.0.0"
					if err := os.Symlink(outside, filepath.Join(root, target)); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Symlink(target, current); err != nil {
					t.Fatal(err)
				}
			}
			var stdout, stderr bytes.Buffer
			code := RunWithOptions([]string{"client", "run", "codex"}, &stdout, &stderr, Options{
				Home: home, Client: core.ClientRuntime{Run: func(path string, args []string) error {
					cmd := exec.Command(path, args...)
					cmd.Stdout, cmd.Stderr = &stdout, &stderr
					return cmd.Run()
				}},
			})
			if mode == "normal chain" && (code != 0 || stdout.String() != "fixture client 1.0.0\n") ||
				mode != "normal chain" && (code == 0 || stdout.Len() != 0) {
				t.Fatalf("client run: %d, %q, %q", code, stdout.String(), stderr.String())
			}
			for _, path := range []string{"/usr/bin:/bin", bin + ":/usr/bin:/bin"} {
				cmd := exec.Command(shim)
				cmd.Env = append(os.Environ(), "PATH="+path, "ACM_FIXTURE_CLIENT_CLI=1")
				var errors bytes.Buffer
				cmd.Stderr = &errors
				out, err := cmd.Output()
				if mode == "normal chain" && (err != nil || string(out) != "fixture client 1.0.0\n") ||
					mode != "normal chain" && (err == nil || len(out) != 0 || !strings.Contains(errors.String(), "acm: error:")) {
					t.Fatalf("shim result: %v, %q, %q", err, out, errors.String())
				}
			}
		})
	}
}

func TestClientUpdateReportsBadPinAndContinuesBatch(t *testing.T) {
	home := t.TempDir()
	for _, id := range []string{"codex", "claude", "gemini"} {
		if _, err := core.InstallManagedClient(home, id, "1.0.0", core.ClientRuntime{Probe: fixtureVersionProbe, Fetch: writeFixtureClient}); err != nil {
			t.Fatal(err)
		}
	}
	mustWriteFile(t, filepath.Join(home, ".acm", "clients", "claude", "pin"), "latest\n", 0o600)
	fetch := latestFixtureFetch(t, "2.0.0")
	options := Options{Home: home, Client: core.ClientRuntime{
		Probe:  fixtureVersionProbe,
		Latest: func(string) (string, error) { return "2.0.0", nil },
		Fetch: func(id, version, dest string) error {
			if id == "codex" {
				return errors.New("fixture publication failure")
			}
			return fetch(id, version, dest)
		},
	}}
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"client", "update", "--json"}, &stdout, &stderr, options)
	var result clientUpdateListJSON
	if err := json.Unmarshal(stdout.Bytes(), &result); code != 1 || err != nil || len(result.Clients) != 4 ||
		result.Clients[0].State != "update failed" || result.Clients[1].State != "invalid pin" ||
		result.Clients[1].Current != "1.0.0" || result.Clients[2].State != "updated" ||
		!strings.Contains(stderr.String(), "fixture publication failure") ||
		!strings.Contains(stderr.String(), "'acm client unpin claude'") {
		t.Fatalf("batch: %d, %q, %q", code, stdout.String(), stderr.String())
	}
}

func TestClientUpdateSelectsStableAfterUnpinningPrerelease(t *testing.T) {
	home := t.TempDir()
	options := Options{Home: home, Client: core.ClientRuntime{
		Probe:  fixtureVersionProbe,
		Latest: func(string) (string, error) { return "1.2.3", nil }, Fetch: latestFixtureFetch(t, "1.2.3"),
	}}
	if _, err := core.InstallManagedClient(home, "codex", "1.2.3-rc.1", options.Client); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string) {
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(append([]string{"client"}, args...), &stdout, &stderr, options)
		return code, stdout.String() + stderr.String()
	}
	for _, version := range []string{"latest", "1.2"} {
		if code, output := run("pin", "codex", version); code != 1 || !strings.Contains(output, "exact SemVer") {
			t.Fatalf("pin %s: %d, %q", version, code, output)
		}
	}
	if code, output := run("pin", "codex", "1.2.3-rc.1"); code != 0 || !strings.Contains(output, "Pinned codex to 1.2.3-rc.1.") {
		t.Fatalf("pin: %d, %q", code, output)
	}
	if code, output := run("update", "codex", "--check", "--json"); code != 0 ||
		!strings.Contains(output, `"state": "pinned"`) || !strings.Contains(output, `"current": "1.2.3-rc.1"`) {
		t.Fatalf("check: %d, %q", code, output)
	}
	if code, output := run("unpin", "codex"); code != 0 {
		t.Fatalf("unpin: %d, %q", code, output)
	}
	if code, output := run("update", "codex", "--json"); code != 0 ||
		!strings.Contains(output, `"state": "updated"`) || !strings.Contains(output, `"target": "1.2.3"`) {
		t.Fatalf("update: %d, %q", code, output)
	}
	if code, output := run("list", "--json"); code != 0 || !strings.Contains(output, `"version": "1.2.3"`) {
		t.Fatalf("list: %d, %q", code, output)
	}
}

func TestClientUpdateRejectsSelectorFromRegistry(t *testing.T) {
	home := t.TempDir()
	installClientUpdateFixture(t, home)
	for _, selector := range []string{"latest", "1.2"} {
		options := Options{Home: home, Client: core.ClientRuntime{
			Probe:  fixtureVersionProbe,
			Latest: func(string) (string, error) { return selector, nil },
			Fetch:  func(string, string, string) error { t.Fatal("invalid registry target reached fetch"); return nil },
		}}
		var stdout, stderr bytes.Buffer
		code := RunWithOptions([]string{"client", "update", "codex", "--json"}, &stdout, &stderr, options)
		if code != 1 || !strings.Contains(stdout.String(), `"state": "latest unreadable"`) ||
			!strings.Contains(stdout.String(), `"current": "1.0.0"`) {
			t.Fatalf("update with %q: %d, %q, %q", selector, code, stdout.String(), stderr.String())
		}
	}
}

func latestFixtureFetch(t *testing.T, latest string) func(string, string, string) error {
	t.Helper()
	bin := t.TempDir()
	mustWriteFile(t, filepath.Join(bin, "node"), "#!/bin/sh\necho v24.0.0\n", 0o755)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	return func(id, version, dest string) error {
		if version == "" {
			version = latest
			args, err := core.NPMPrefixArgs(id, version, dest)
			if err != nil {
				return err
			}
			pkg := strings.TrimSuffix(args[len(args)-1], "@"+version)
			mustWriteFile(t, filepath.Join(dest, "node_modules", pkg, "package.json"), `{"version":"`+version+`"}`, 0o600)
		}
		return writeFixtureClient(id, version, dest)
	}
}

func writeFixtureClient(id, version, dest string) error {
	return os.WriteFile(filepath.Join(dest, id), []byte("#!/bin/sh\nprintf '"+id+" "+version+"\\n'\n"), 0o755)
}

func assertOldClientActive(t *testing.T, home string) {
	t.Helper()
	link := filepath.Join(home, ".acm", "clients", "codex", "current")
	if active, err := os.Readlink(link); err != nil || active != "1.0.0" {
		t.Fatalf("current = %q, %v", active, err)
	}
	shim := filepath.Join(home, ".acm", "bin", "codex")
	// Keep any acm installed on the host off PATH so the shim runs the fixture.
	cmd := exec.Command(shim)
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != "fixture client 1.0.0\n" {
		t.Fatalf("active shim output %q, error %v", out, err)
	}
}
