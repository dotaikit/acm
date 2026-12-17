package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"acm/internal/core"
)

// Exercise the CLI's actual npm subprocess, version probe, and activation path.
func registryFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("ACM_NPM_REGISTRY", "")
	t.Setenv("npm_config_registry", "https://configured.example")
	t.Setenv("NPM_CONFIG_USERCONFIG", filepath.Join(home, ".npmrc"))
	t.Setenv("FIXTURE_VIEW", "2.0.0")
	t.Setenv("FIXTURE_INSTALL", "2.0.1")
	t.Setenv("FIXTURE_FAILURE", "")
	mustWriteFile(t, filepath.Join(home, ".npmrc"), "audit=false\n", 0o600)
	mustWriteFile(t, filepath.Join(bin, "node"), "#!/bin/sh\necho v24.0.0\n", 0o755)
	mustWriteFile(t, filepath.Join(bin, "npm"), `#!/bin/sh
set -eu
echo "$*" >> "$HOME/calls"
[ "$npm_config_registry" = https://configured.example ]
[ "$NPM_CONFIG_USERCONFIG" = "$HOME/.npmrc" ]
case "$1" in
  view)
    [ "$3" = version ]
    [ "$2" = "${2%@latest}@latest" ]
    shift 3
    if [ -n "$ACM_NPM_REGISTRY" ]; then
      [ "$#" = 2 ] && [ "$1" = --registry ] && [ "$2" = "$ACM_NPM_REGISTRY" ] || exit 41
    else
      [ "$#" = 0 ]
    fi
    echo "$FIXTURE_VIEW"
    exit 0 ;;
  install)
    [ "$2" = --prefix ]
    [ "$4" = --no-fund ]
    [ "$5" = --no-audit ]
    prefix=$3
    spec=$6
    shift 6 ;;
  *) exit 42 ;;
esac
if [ -n "$ACM_NPM_REGISTRY" ]; then
  [ "$#" = 2 ] && [ "$1" = --registry ] && [ "$2" = "$ACM_NPM_REGISTRY" ] || exit 43
else
  [ "$#" = 0 ]
fi
if [ -n "$FIXTURE_FAILURE" ]; then
  echo "npm error code $FIXTURE_FAILURE" >&2
  echo "npm error 404  '$spec' is not in this registry." >&2
  echo "https://registry.example/secret?token=fixture" >&2
  exit 1
fi
pkg=${spec%@*}
version=${spec##*@}
case "$pkg" in
  @openai/codex) id=codex ;;
  @xai-official/grok) id=grok ;;
  *) exit 44 ;;
esac
if [ "$version" = latest ]; then version=$FIXTURE_INSTALL; fi
mkdir -p "$prefix/node_modules/$pkg" "$prefix/node_modules/.bin"
printf '{"version":"%s"}\n' "$version" > "$prefix/node_modules/$pkg/package.json"
printf '#!/bin/sh\necho "%s"\n' "$version" > "$prefix/node_modules/.bin/$id"
`, 0o755)
	t.Cleanup(func() {
		if got := string(mustReadCLI(t, filepath.Join(home, ".npmrc"))); got != "audit=false\n" {
			t.Errorf("npm configuration changed: %q", got)
		}
	})
	return home
}

func registryRun(t *testing.T, home string, want int, args ...string) (string, string) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	code := RunWithOptions(append([]string{"client"}, args...), &out, &diagnostic, Options{Home: home})
	if code != want || strings.Contains(out.String()+diagnostic.String(), "secret") || strings.Contains(out.String()+diagnostic.String(), "token=") {
		t.Fatalf("%v exited %d, stdout %q, stderr %q", args, code, &out, &diagnostic)
	}
	return out.String(), diagnostic.String()
}

func registryRow(t *testing.T, out, registry string) clientUpdateJSON {
	t.Helper()
	var result clientUpdateListJSON
	if err := json.Unmarshal([]byte(out), &result); err != nil || len(result.Clients) != 1 || result.Registry != registry {
		t.Fatalf("result %q, registry %q, decode %v", out, registry, err)
	}
	return result.Clients[0]
}

func TestNPMRegistryInstallAndUpdateUseStagedVersion(t *testing.T) {
	for _, override := range []string{"", "https://registry.example", "http://secret@registry.example?token=secret"} {
		home := registryFixture(t)
		t.Setenv("ACM_NPM_REGISTRY", override)
		label := override
		if label == "" {
			label = "npm configured registry"
		} else if strings.HasPrefix(label, "http:") {
			label = "http://registry.example"
		}
		t.Setenv("FIXTURE_INSTALL", "1.0.0")
		out, _ := registryRun(t, home, 0, "install", "codex", "--json")
		if row := registryRow(t, out, label); row.State != "installed" || row.Target != "1.0.0" {
			t.Fatalf("install result %+v", row)
		}
		root := filepath.Join(home, ".acm", "clients", "codex")
		before, err := os.Stat(filepath.Join(root, "1.0.0", "codex"))
		if err != nil {
			t.Fatal(err)
		}
		out, _ = registryRun(t, home, 0, "install", "codex")
		after, err := os.Stat(filepath.Join(root, "1.0.0", "codex"))
		if err != nil || !os.SameFile(before, after) || !strings.Contains(out, "up to date") || !strings.Contains(out, label) {
			t.Fatalf("already installed: %q, %v", out, err)
		}
		out, _ = registryRun(t, home, 0, "update", "codex", "--check")
		if !strings.Contains(out, "2.0.0") || !strings.Contains(out, label) {
			t.Fatal(out)
		}
		t.Setenv("FIXTURE_INSTALL", "2.0.1")
		out, _ = registryRun(t, home, 0, "update", "codex", "--json")
		if row := registryRow(t, out, label); row.State != "updated" || row.Target != "2.0.1" {
			t.Fatal(out)
		}
		if current, err := os.Readlink(filepath.Join(root, "current")); err != nil || current != "2.0.1" {
			t.Fatalf("active version %q, %v", current, err)
		}
		calls := string(mustReadCLI(t, filepath.Join(home, "calls")))
		if strings.Count(calls, "view @openai/codex@latest version") != 2 || strings.Count(calls, "--no-fund --no-audit @openai/codex@latest") != 3 || strings.Count(calls, "\n") != 5 {
			t.Fatalf("unexpected npm requests")
		}
		assertNoClientStaging(t, root)
	}
}

func TestNPMRegistryOlderLatestKeepsActiveVersion(t *testing.T) {
	home := registryFixture(t)
	t.Setenv("ACM_NPM_REGISTRY", "https://registry.example")
	registryRun(t, home, 0, "install", "grok", "--version", "1.0.0")
	registryRun(t, home, 0, "install", "codex", "--version", "0.0.1")
	t.Setenv("FIXTURE_VIEW", "0.1.4")
	t.Setenv("FIXTURE_INSTALL", "0.1.4")
	out, _ := registryRun(t, home, 0, "update")
	if !strings.Contains(out, "older than the installed version") || !strings.Contains(out, "updated") || !strings.Contains(out, "https://registry.example") {
		t.Fatal(out)
	}
	// Even a newer preview must not override a stale result from install.
	t.Setenv("FIXTURE_VIEW", "2.0.0")
	for _, args := range [][]string{{"update", "grok"}, {"install", "grok", "--reinstall"}} {
		out, _ = registryRun(t, home, 0, append(args, "--json")...)
		row := registryRow(t, out, "https://registry.example")
		if row.State != core.ClientRegistryOlder || row.Current != "1.0.0" || row.Target != "0.1.4" {
			t.Fatal(out)
		}
	}
	root := filepath.Join(home, ".acm", "clients", "grok")
	if target, err := os.Readlink(filepath.Join(root, "current")); err != nil || target != "1.0.0" {
		t.Fatalf("current %q, %v", target, err)
	}
	if _, err := os.Stat(filepath.Join(root, "0.1.4")); !os.IsNotExist(err) {
		t.Fatal("published the stale package")
	}
	assertNoClientStaging(t, root)
}

func TestNPMRegistryOlderPlatformIncompatibleTag(t *testing.T) {
	home := registryFixture(t)
	registryRun(t, home, 0, "install", "grok", "--version", "1.0.0")
	t.Setenv("FIXTURE_FAILURE", "EBADPLATFORM")
	t.Setenv("FIXTURE_VIEW", "0.1.4")
	out, _ := registryRun(t, home, 0, "install", "grok")
	if !strings.Contains(out, "older than the installed version") || !strings.Contains(out, "npm configured registry") {
		t.Fatal(out)
	}
	t.Setenv("FIXTURE_VIEW", "2.0.0")
	_, diagnostic := registryRun(t, home, 1, "install", "grok")
	if !strings.Contains(diagnostic, "EBADPLATFORM") {
		t.Fatal(diagnostic)
	}
	assertNoClientStaging(t, filepath.Join(home, ".acm", "clients", "grok"))
}

func TestNPMRegistryRejectsInvalidInputBeforeMutation(t *testing.T) {
	home := registryFixture(t)
	for _, value := range []string{"registry.example", "//registry.example", "file:///secret", "https://", "http://:1234", "https://registry.example:99999", "https://registry.example/ secret"} {
		t.Setenv("ACM_NPM_REGISTRY", value)
		for _, args := range [][]string{{"install", "codex"}, {"install", "codex", "--version", "1.0.0"}, {"update", "--check"}, {"update"}} {
			_, stderr := registryRun(t, home, 1, args...)
			if !strings.Contains(stderr, "ACM_NPM_REGISTRY") || !strings.Contains(stderr, "Nothing was changed") {
				t.Fatal(stderr)
			}
		}
		if _, err := core.ManagedClientLatestContext(t.Context(), "codex"); err == nil {
			t.Fatal("view accepted invalid registry")
		}
	}
	for _, path := range []string{"calls", ".acm"} {
		if _, err := os.Lstat(filepath.Join(home, path)); !os.IsNotExist(err) {
			t.Errorf("invalid override created %s", path)
		}
	}
}

func TestNPMRegistryExactPinAndMissingVersion(t *testing.T) {
	home := registryFixture(t)
	registryRun(t, home, 0, "install", "codex", "--version", "1.0.0")
	registryRun(t, home, 0, "pin", "codex", "0.9.0")
	registryRun(t, home, 0, "update", "codex")
	registryRun(t, home, 0, "pin", "codex", "2.0.0")
	t.Setenv("FIXTURE_FAILURE", "E404")
	for _, args := range [][]string{{"install", "codex", "--version", "3.0.0"}, {"install", "codex"}, {"update", "codex"}} {
		_, stderr := registryRun(t, home, 1, args...)
		if !strings.Contains(stderr, core.NPMRegistryLabel()) || !strings.Contains(stderr, "ACM_NPM_REGISTRY=<url>") {
			t.Fatal(stderr)
		}
		t.Setenv("ACM_NPM_REGISTRY", "https://registry.example")
	}
	calls := string(mustReadCLI(t, filepath.Join(home, "calls")))
	if strings.Contains(calls, "view ") || strings.Contains(calls, "@latest") || strings.Count(calls, "@openai/codex@2.0.0") != 2 ||
		!strings.Contains(calls, "@openai/codex@3.0.0") || !strings.Contains(calls, "@openai/codex@0.9.0") {
		t.Fatal(calls)
	}
	t.Setenv("FIXTURE_FAILURE", "EPROTO")
	_, stderr := registryRun(t, home, 1, "install", "codex")
	if !strings.Contains(stderr, "EPROTO") {
		t.Fatal(stderr)
	}
}

func TestNPMRejectsInvalidStagedVersion(t *testing.T) {
	home := registryFixture(t)
	registryRun(t, home, 0, "install", "codex", "--version", "1.0.0")
	for _, version := range []string{"", "latest", "1.2", "1.2.3-rc.01", "secret?token=secret"} {
		t.Setenv("FIXTURE_INSTALL", version)
		_, stderr := registryRun(t, home, 1, "update", "codex")
		if !strings.Contains(stderr, "staged package.json") {
			t.Fatal(stderr)
		}
	}
	root := filepath.Join(home, ".acm", "clients", "codex")
	if target, err := os.Readlink(filepath.Join(root, "current")); err != nil || target != "1.0.0" {
		t.Fatalf("current %q, %v", target, err)
	}
	assertNoClientStaging(t, root)
}
