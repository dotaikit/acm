package cli

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"acm/internal/core"
)

func TestConfigOutputRedactsURLsInDescriptionsAndArrays(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "grok")
	const marker = "fixture-secret"
	const path = "/bot12345:botfixture-secret-path"
	const url = "https://relay.example" + path + "#fixture-secret-fragment,https://fixture-secret-user@second.example/?key=fixture-secret-query;https://third.example/#fixture-secret-third"
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "grok", "work", "meta.json"), `{"description":"Docs at `+url+` for support"}`, 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "grok", "work", "config.toml"), "model = 'fixture'\n", 0o600)
	options := Options{Home: home}
	for _, args := range [][]string{
		{"config", "show", "grok", "work"}, {"config", "show", "grok", "work", "--json"},
		{"config", "list"}, {"config", "list", "--json"}, {"config", "use", "grok", "work"},
	} {
		var stdout, stderr bytes.Buffer
		if code := RunWithOptions(args, &stdout, &stderr, options); code != 0 || strings.Contains(stdout.String()+stderr.String(), marker) {
			t.Fatalf("%v exited %d with %q %q", args, code, &stdout, &stderr)
		}
		if args[1] == "show" {
			for _, host := range []string{"relay.example", "second.example", "third.example"} {
				if !strings.Contains(stdout.String(), host) {
					t.Fatalf("%v lost redacted URL for %s", args, host)
				}
			}
		}
	}
	// A tracked Claude JSON field can contain arrays with nested objects.
	markInstalled(t, home, "claude")
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "claude", "work", "settings.json"), `{"model":"fixture","env":{"FIXTURE":["old"]}}`, 0o600)
	var stdout, stderr bytes.Buffer
	if code := RunWithOptions([]string{"config", "use", "claude", "work"}, &stdout, &stderr, options); code != 0 {
		t.Fatalf("claude fixture setup exited %d with %q %q", code, &stdout, &stderr)
	}
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), `{"model":"fixture","env":{"FIXTURE":[{"nested":["`+url+`"]}]}}`, 0o600)
	for _, flags := range [][]string{nil, {"--json"}} {
		stdout.Reset()
		stderr.Reset()
		if code := RunWithOptions(append([]string{"config", "diff", "claude"}, flags...), &stdout, &stderr, options); code != 0 ||
			strings.Contains(stdout.String()+stderr.String(), marker) || !strings.Contains(stdout.String(), "relay.example") {
			t.Fatalf("diff exited %d with %q %q", code, &stdout, &stderr)
		}
	}
	const label = "https://fixture-secret-label@label.example/#fixture-secret-label-fragment"
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), `{"model":"fixture","env":{"FIXTURE":[{"`+label+`":["`+url+`"]}]},"`+label+`":"new"}`, 0o600)
	for _, args := range [][]string{
		{"config", "diff", "claude"}, {"config", "diff", "claude", "--json"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := RunWithOptions(args, &stdout, &stderr, options); code != 0 ||
			strings.Contains(stdout.String()+stderr.String(), marker) || !strings.Contains(stdout.String(), "relay.example") {
			t.Fatalf("%v = %d %q %q", args, code, &stdout, &stderr)
		}
		if !strings.Contains(stdout.String(), "label.example") {
			t.Fatalf("%v lost the redacted label", args)
		}
	}
}

func TestDiffUsageUsesParsedJSONFlag(t *testing.T) {
	for _, flag := range []string{"--json", "--json=true", "--json=1", "--json=TRUE", "--json=false", "--json=0"} {
		var stdout, stderr bytes.Buffer
		code := RunWithOptions([]string{"config", "diff", "--unknown", flag}, &stdout, &stderr, Options{Home: t.TempDir()})
		wantJSON := flag != "--json=false" && flag != "--json=0"
		if code != 2 || strings.Contains(stdout.String(), "invalid arguments") != wantJSON {
			t.Fatalf("%s exited %d with %q %q", flag, code, &stdout, &stderr)
		}
	}
}

func TestPinnedUpdateWithMissingNPMOnlyNamesInstallRemedy(t *testing.T) {
	home := t.TempDir()
	runtime := cliFixtureClientRuntime()
	if _, err := core.InstallManagedClient(home, "gemini", "1.0.0", runtime); err != nil {
		t.Fatal(err)
	}
	if err := core.PinManagedClient(home, "gemini", "2.0.0"); err != nil {
		t.Fatal(err)
	}
	runtime.Fetch = func(string, string, string) error { return &exec.Error{Name: "npm", Err: exec.ErrNotFound} }
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"client", "update", "gemini"}, &stdout, &stderr, Options{Home: home, Client: runtime})
	if code != 1 || !strings.Contains(stderr.String(), "Install npm") ||
		strings.Contains(stderr.String(), "client pin") || strings.Contains(stderr.String(), "unpin") {
		t.Fatalf("update exited %d with %q %q", code, &stdout, &stderr)
	}
}

func TestPinnedUpdateHintRequiresRequestedPackageVersion(t *testing.T) {
	home := t.TempDir()
	if _, err := core.InstallManagedClient(home, "gemini", "1.0.0", cliFixtureClientRuntime()); err != nil {
		t.Fatal(err)
	}
	if err := core.PinManagedClient(home, "gemini", "2.0.0"); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	for _, fixture := range []struct {
		name, output string
		wantHint     bool
	}{
		{"dependency 404", "npm error code E404\nnpm error 404  'dependency@2.0.0' is not in this registry.", false},
		{"registry 404", "npm error code E404\nnpm error 404 Not Found - GET https://registry.example/@google%2fgemini-cli", false},
		{"dependency target", "npm error code ETARGET\nnpm error notarget No matching version found for dependency@2.0.0.", false},
		{"top-level target", "npm error code ETARGET\nnpm error notarget No matching version found for @google/gemini-cli@2.0.0.", true},
		{"top-level 404", "npm ERR! code E404\nnpm ERR! 404  '@google/gemini-cli@2.0.0' is not in this registry.", true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			mustWriteFile(t, filepath.Join(bin, "npm"), "#!/bin/sh\ncat >&2 <<'EOF'\n"+fixture.output+"\nEOF\nexit 1\n", 0o755)
			var stdout, stderr bytes.Buffer
			code := RunWithOptions([]string{"client", "update", "gemini"}, &stdout, &stderr, Options{Home: home})
			if code != 1 || strings.Contains(stderr.String(), "client unpin gemini") != fixture.wantHint {
				t.Fatalf("update = %d %q %q", code, &stdout, &stderr)
			}
		})
	}
}

func TestLaunchRefusesUnsafeSharedPaths(t *testing.T) {
	for _, fixture := range []struct {
		name, path string
		breakPath  func(*testing.T, string)
	}{
		{"libexec symlink", "libexec", func(t *testing.T, path string) {
			if err := os.Rename(path, path+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(path+".old", path); err != nil {
				t.Fatal(err)
			}
		}},
		{"writable ancestor", "clients", func(t *testing.T, path string) {
			if err := os.Chmod(path, 0o775); err != nil {
				t.Fatal(err)
			}
		}},
		{"unsafe wrapper", "libexec/npm", func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("/bin/true", path); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			home := t.TempDir()
			root := filepath.Join(home, ".acm")
			marker := filepath.Join(home, "launched")
			t.Setenv("ACM_TEST_LAUNCHED", marker)
			runtime := core.ClientRuntime{Probe: fixtureVersionProbe, Fetch: func(id, _, dest string) error {
				return os.WriteFile(filepath.Join(dest, id), []byte("#!/bin/sh\n: > \"$ACM_TEST_LAUNCHED\"\n"), 0o755)
			}}
			if _, err := core.InstallManagedClient(home, "gemini", "1.0.0", runtime); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, fixture.path)
			fixture.breakPath(t, path)
			var stdout, stderr bytes.Buffer
			code := RunWithOptions([]string{"client", "run", "gemini"}, &stdout, &stderr, Options{Home: home})
			if code != 126 || !strings.Contains(stderr.String(), path) || !strings.Contains(stderr.String(), "acm client install gemini --reinstall") {
				t.Fatalf("client run = %d %s", code, &stderr)
			}
			shim := exec.Command(filepath.Join(root, "bin", "gemini"))
			shim.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "ACM_TEST_LAUNCHED=" + marker}
			if out, err := shim.CombinedOutput(); err == nil || !strings.Contains(string(out), path) ||
				!strings.Contains(string(out), "acm client install gemini --reinstall") {
				t.Fatalf("fallback shim = %s, %v", out, err)
			}
			if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("stub launcher was reached: %v", err)
			}
		})
	}
}

func TestShimChecksSharedPathsOnlyForManagedDelegateOrFallback(t *testing.T) {
	home := t.TempDir()
	if _, err := core.InstallManagedClient(home, "gemini", "1.0.0", cliFixtureClientRuntime()); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, ".acm")
	managedDir := filepath.Join(root, "bin")
	shim := filepath.Join(managedDir, "gemini")
	if err := os.Chmod(managedDir, 0o775); err != nil {
		t.Fatal(err)
	}
	const delegate = "#!/bin/sh\nprintf '<%s>\\n' \"$@\"\n"
	managedACM := filepath.Join(managedDir, "acm")
	mustWriteFile(t, managedACM, delegate, 0o755)
	mustWriteFile(t, filepath.Join(home, "external", "acm"), delegate, 0o755)
	alias := filepath.Join(home, "alias")
	if err := os.Symlink(managedDir, alias); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(home, "linked")
	if err := os.Mkdir(linked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(managedACM, filepath.Join(linked, "acm")); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		name, path string
		wantExit   int
	}{
		{"external", "external", 0},
		{"managed bin", managedDir, 126},
		{"managed directory alias", alias, 126},
		{"linked executable", linked, 126},
		{"fallback", filepath.Join(home, "absent"), 126},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			command := exec.Command(shim, "with spaces", "--flag")
			command.Dir = home
			command.Env = []string{"HOME=" + home, "PATH=" + fixture.path}
			out, err := command.CombinedOutput()
			if fixture.wantExit == 0 {
				if err != nil || string(out) != "<client>\n<run>\n<gemini>\n<-->\n<with spaces>\n<--flag>\n" {
					t.Fatalf("delegation = %q, %v", out, err)
				}
				return
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != fixture.wantExit || !strings.Contains(string(out), "invalid managed path "+managedDir) {
				t.Fatalf("unsafe tree = %q, %v", out, err)
			}
		})
	}
	t.Run("linked shim directory", func(t *testing.T) {
		command := exec.Command(filepath.Join(alias, "gemini"))
		command.Env = []string{"HOME=" + home, "PATH=" + filepath.Join(home, "external")}
		out, err := command.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 126 || !strings.Contains(string(out), "invalid managed path "+alias) {
			t.Fatalf("linked shim directory = %q, %v", out, err)
		}
	})
}

func TestRunAndShimRejectUnsafeSelectedTree(t *testing.T) {
	for _, kind := range []string{"outside", "cycle", "special", "writable"} {
		t.Run(kind, func(t *testing.T) {
			home := t.TempDir()
			runtime := cliFixtureClientRuntime()
			for _, id := range []string{"gemini", "codex"} {
				if _, err := core.InstallManagedClient(home, id, "1.0.0", runtime); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(home, ".acm", "clients", "gemini", "1.0.0", "dependency")
			var err error
			switch kind {
			case "outside":
				err = os.Symlink(home, path)
			case "cycle":
				err = os.Symlink(filepath.Base(path), path)
			case "special":
				err = syscall.Mkfifo(path, 0o600)
			case "writable":
				mustWriteFile(t, path, "fixture", 0o755)
				err = os.Chmod(path, 0o775)
			}
			if err != nil {
				t.Fatal(err)
			}
			runtime.Run = func(launcher string, _ []string) error {
				if filepath.Base(launcher) != "codex" {
					return errors.New("unsafe fixture ran")
				}
				return nil
			}
			var stdout, stderr bytes.Buffer
			options := Options{Home: home, Client: runtime}
			if code := RunWithOptions([]string{"client", "run", "gemini"}, &stdout, &stderr, options); code == 0 ||
				!strings.Contains(stderr.String(), path) || !strings.Contains(stderr.String(), "client install gemini --reinstall") {
				t.Fatalf("gemini run exited %d with %q %q", code, &stdout, &stderr)
			}
			if code := RunWithOptions([]string{"client", "run", "codex"}, &stdout, &stderr, options); code != 0 {
				t.Fatalf("healthy client exited %d with %q %q", code, &stdout, &stderr)
			}
			stdout.Reset()
			stderr.Reset()
			if code := RunWithOptions([]string{"client", "list", "codex"}, &stdout, &stderr, options); code != 0 ||
				strings.Contains(stdout.String()+stderr.String(), "gemini") {
				t.Fatalf("selected list exited %d with %q %q", code, &stdout, &stderr)
			}
			shim := exec.Command(filepath.Join(home, ".acm", "bin", "gemini"))
			shim.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home}
			resolvedPath := filepath.Join(resolvedTestPath(t, filepath.Dir(path)), filepath.Base(path))
			if output, err := shim.CombinedOutput(); err == nil || !strings.Contains(string(output), resolvedPath) ||
				!strings.Contains(string(output), "client install gemini --reinstall") {
				t.Fatalf("shim = %s, %v", output, err)
			}
		})
	}
}
