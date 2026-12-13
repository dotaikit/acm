//go:build linux

package cli

import (
	"acm/internal/releasetest"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"acm/internal/cliout"
	"acm/internal/core"
)

type firstRead struct {
	reader io.Reader
	check  func()
}

func (r *firstRead) Read(p []byte) (int, error) {
	if r.check != nil {
		r.check()
		r.check = nil
	}
	return r.reader.Read(p)
}

func TestR23LoopbackSchemaDialsDirectly(t *testing.T) {
	var proxies, fixtures atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proxies.Add(1) }))
	defer proxy.Close()
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixtures.Add(1)
		fmt.Fprint(w, `{"version":"v2"}`)
	}))
	defer fixture.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	options := Options{Home: t.TempDir(), schemaClient: &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}}
	for _, location := range []string{fixture.URL + "/api/v1/opaque.fixture", strings.Replace(fixture.URL, "127.0.0.1", "localhost.", 1) + "/schema.json"} {
		source := filepath.Join(options.Home, ".acm", "schema", "claude", "source.json")
		mustWriteFile(t, source, fmt.Sprintf(`{"kind":"url","location":%q}`, location), 0o600)
		var stderr bytes.Buffer
		code := RunWithOptions([]string{"schema", "update", "claude"}, io.Discard, &stderr, options)
		if code != 1 || !strings.Contains(stderr.String(), "require HTTPS") {
			t.Fatalf("invalid source exit %d, %q", code, &stderr)
		}
	}
	if err := core.SchemaSetSource(options.Home, "claude", "url", strings.Replace(fixture.URL, "127.0.0.1", "localhost", 1)+"/schema.json"); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	code := RunWithOptions([]string{"schema", "update", "claude"}, io.Discard, &stderr, options)
	if code != 0 || proxies.Load() != 0 || fixtures.Load() != 1 {
		t.Fatalf("schema exit %d, proxy requests %d, fixture requests %d, %q", code, proxies.Load(), fixtures.Load(), &stderr)
	}
}

func TestR23CredentialSlotRedactionAcrossOutput(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	const endpoint = "https://relay.example/v1/token/models/responses"
	seedSwitchAccount(t, home, "claude", "work", endpoint,
		map[string]string{"settings.json": fmt.Sprintf(`{"env":{"ANTHROPIC_BASE_URL":%q}}`, endpoint)})
	if _, err := core.ApplySwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"),
		`{"env":{"ANTHROPIC_BASE_URL":"https://relay.example/v2/key/chat/responses"}}`, 0o600)
	if err := core.SchemaSetSource(home, "claude", "url", endpoint); err != nil {
		t.Fatal(err)
	}
	for _, command := range [][]string{
		{"config", "show", "claude", "work"}, {"config", "diff", "claude"}, {"config", "list", "claude"}, {"schema", "show", "claude"},
	} {
		for _, flag := range []string{"", "-j"} {
			args := append([]string{}, command...)
			if flag != "" {
				args = append(args, flag)
			}
			code, stdout, stderr := run3(t, home, false, "", args...)
			if code != 0 || strings.Contains(stdout+stderr, "/models/responses") ||
				strings.Contains(stdout+stderr, "/chat/responses") || !strings.Contains(stdout, "/[redacted]/[redacted]/responses") {
				t.Fatalf("%v exposed a credential slot or lost its redacted endpoint: %d %q %q", args, code, stdout, stderr)
			}
		}
	}
}

func TestR23PreviewMasksCredentialValues(t *testing.T) {
	for _, client := range []string{"codex", "claude"} {
		t.Run(client, func(t *testing.T) {
			home := t.TempDir()
			markInstalled(t, home, client)
			file, initial, changed := "config.toml", "model = 'fixture'\n",
				"model = 'fixture'\n[mcp_servers.fixture]\nhttp_headers = { Authorization = 'credential-canary', Accept = 'application/json' }\n"
			dir := ".codex"
			if client == "claude" {
				dir, file = ".claude", "settings.json"
				initial = `{"model":"fixture"}`
				changed = `{"model":"fixture","fixture":[{"headers":{"X-Fixture":"credential-canary"}},{"apiKey":"credential-canary"},["Authorization","credential-canary"]]}`
			}
			files := map[string]string{file: initial}
			if client == "codex" {
				files["auth.json"] = `{"OPENAI_API_KEY":"fixture-key"}`
			}
			seedSwitchAccount(t, home, client, "work", "", files)
			if _, err := core.ApplySwitch(home, client, "work"); err != nil {
				t.Fatal(err)
			}
			mustWriteFile(t, filepath.Join(home, dir, file), changed, 0o600)
			for _, args := range [][]string{
				{"config", "diff", client}, {"config", "diff", client, "-j"},
				{"config", "save", client, "--to", "all"}, {"config", "discard", client},
			} {
				code, stdout, stderr := run3(t, home, true, "n\n", args...)
				if code != 0 || strings.Contains(stdout+stderr, "credential-canary") || !strings.Contains(stdout+stderr, "[redacted]") {
					t.Fatalf("credential preview %v = %d %q %q", args, code, stdout, stderr)
				}
			}
		})
	}
}

func TestR23DiscardRefusesAnEditMadeDuringConfirmation(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	seedR23CodexAccount(t, home)
	if _, err := core.ApplySwitch(home, "codex", "work"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".codex", "config.toml")
	mustWriteFile(t, path, "model = 'preview'\n", 0o600)
	var stdout, stderr bytes.Buffer
	in := &firstRead{reader: strings.NewReader("y\n"), check: func() {
		mustWriteFile(t, path, "model = 'after-preview'\n", 0o600)
	}}
	code := RunWithOptions([]string{"config", "discard", "codex"}, &stdout, &stderr, Options{
		Home: home, Stdin: in, IsTerminal: func() bool { return true },
	})
	if code != 1 || !strings.Contains(stderr.String(), "state changed while reviewing") ||
		string(mustReadCLI(t, path)) != "model = 'after-preview'\n" || stdout.Len() != 0 {
		t.Fatalf("discard after edit = %d %q %q", code, &stdout, &stderr)
	}
}

func TestR23SaveReportsOnlyTheActualDestination(t *testing.T) {
	for _, pending := range []string{"base", "config"} {
		for _, target := range []string{"base", "config"} {
			t.Run(pending+"-to-"+target, func(t *testing.T) {
				home := t.TempDir()
				markInstalled(t, home, "codex")
				seedR23CodexAccount(t, home)
				if _, err := core.ApplySwitch(home, "codex", "work"); err != nil {
					t.Fatal(err)
				}
				live := "model = 'new'\n"
				if pending == "base" {
					live = "model = 'work'\nsandbox_mode = 'read-only'\n"
				}
				mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), live, 0o600)
				code, stdout, stderr := run3(t, home, false, "", "config", "save", "codex", "--to", target, "--yes")
				if code != 0 {
					t.Fatalf("save exit %d: %s", code, stderr)
				}
				if target == pending && !strings.HasPrefix(stdout, "Saved ") ||
					target != pending && (!strings.HasPrefix(stdout, "Nothing to save") || !strings.Contains(stdout, "--to "+pending)) {
					t.Fatalf("%s to %s = %q", pending, target, stdout)
				}
				_, config, base, err := core.SwitchDiffCounts(home, "codex", "")
				if err != nil || (config+base == 0) != (target == pending) {
					t.Fatalf("remaining changes = %d + %d, %v", config, base, err)
				}
			})
		}
	}
}

func TestR23MissingConfigIsJSONInBothSpellings(t *testing.T) {
	for _, flag := range []string{"--json", "-j"} {
		code, stdout, _ := run3(t, t.TempDir(), false, "", "config", "show", "codex", "missing", flag)
		var result commandFailureJSON
		if code != 1 || json.Unmarshal([]byte(stdout), &result) != nil || !strings.Contains(result.Error, "missing") {
			t.Fatalf("missing config = %d %q", code, stdout)
		}
	}
}

func TestR23WideCheckmarkParticipatesInRowAlignment(t *testing.T) {
	var out bytes.Buffer
	cliout.Rows(&out, [][]string{{"✅", "wide"}, {"a", "narrow"}}, nil)
	if out.String() != "✅  wide\na   narrow\n" {
		t.Fatalf("row widths = %q", &out)
	}
}

func TestR23MigrateDeclineLeavesShimsAlone(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	path := filepath.Join(home, ".acm", "bin", "codex")
	mustWriteFile(t, path, "#!/bin/sh\nexit 0\n", 0o755)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = 'fixture'\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), `{"OPENAI_API_KEY":"fixture-key"}`, 0o600)
	code, _, stderr := run3(t, home, true, "n\n", "client", "migrate")
	if code != 0 || !strings.Contains(stderr, "Cancelled") || string(mustReadCLI(t, path)) != "#!/bin/sh\nexit 0\n" {
		t.Fatalf("migrate = %d %q", code, stderr)
	}
}

func TestR23ClientInstallNamesExactVersionWorkaround(t *testing.T) {
	var stdout, stderr bytes.Buffer
	home := t.TempDir()
	options := Options{Home: home, Client: core.ClientRuntime{Latest: func(string) (string, error) {
		return "", errors.New("fixture public registry unavailable")
	}}}
	if code := RunWithOptions([]string{"client", "install", "gemini"}, &stdout, &stderr, options); code != 1 ||
		!strings.Contains(stderr.String(), "acm client install gemini --version <version>") {
		t.Fatalf("install diagnostic = %d %q", code, &stderr)
	}
	code, help, stderrText := run3(t, home, false, "", "client", "install", "-h")
	if code != 0 || stderrText != "" || !strings.Contains(help, "public npm registry") ||
		!strings.Contains(help, "configured registry") || !strings.Contains(help, "--version <version>") {
		t.Fatalf("install help = %d %q %q", code, help, stderrText)
	}
}

func TestR23LinkedCredentialModeHasNamedWarning(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	seedR23CodexAccount(t, home)
	if _, err := core.ApplySwitch(home, "codex", "work"); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(home, ".codex", "config.toml")
	target := filepath.Join(home, "linked-config.toml")
	mustWriteFile(t, target, string(mustReadCLI(t, live)), 0o644)
	if err := os.Remove(live); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, live); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := run3(t, home, false, "", "config", "use", "codex", "work")
	if code != 0 || !strings.Contains(stdout, "Already on work.") ||
		!strings.Contains(stderr, "acm: warning: linked credential file") || !strings.Contains(stderr, live) {
		t.Fatalf("linked credential = %d %q %q", code, stdout, stderr)
	}
}

func TestR23UpgradeConfirmationInJSONHasVersionRecordBeforeReading(t *testing.T) {
	old := core.Version
	t.Cleanup(func() { core.Version = old })
	for _, native := range []bool{false, true} {
		for _, flag := range []string{"-j", "--json", ""} {
			home := t.TempDir()
			var stdout, stderr bytes.Buffer
			core.Version = "0.1.0"
			goos, arch := "linux", "amd64"
			if native {
				core.Version, goos, arch = "0.2.0", "darwin", "arm64"
			}
			asset := fmt.Sprintf("acm_0.2.0_%s_%s.tar.gz", goos, arch)
			opts := Options{Home: home, IsTerminal: func() bool { return true }, Upgrade: UpgradeOptions{
				withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
				Client: fixtureReleaseClient(asset), GOOS: goos, GOARCH: arch, Executable: filepath.Join(home, "acm"),
			}}
			opts.Stdin = &firstRead{reader: strings.NewReader("n\n"), check: func() {
				text := stderr.String()
				if !strings.Contains(text, "Current version:") || !strings.Contains(text, core.Version) ||
					!strings.Contains(text, "0.2.0") || !strings.HasSuffix(text, "Upgrade now? [y/N] ") ||
					native && !strings.Contains(text, "(native build)") {
					t.Fatalf("confirmation facts = %q", text)
				}
			}}
			args := []string{"upgrade"}
			if flag != "" {
				args = append(args, flag)
			}
			if code := RunWithOptions(args, &stdout, &stderr, opts); code != 0 {
				t.Fatalf("decline exit %d: %s", code, &stderr)
			}
			if flag != "" {
				var result upgradeJSON
				if json.Unmarshal(stdout.Bytes(), &result) != nil || result.Status != "cancelled" {
					t.Fatalf("decline result = %q", &stdout)
				}
			}
		}
	}
}

func seedR23CodexAccount(t *testing.T, home string) {
	t.Helper()
	seedSwitchAccount(t, home, "codex", "work", "", map[string]string{
		"config.toml": "model = 'work'\n",
		"auth.json":   `{"OPENAI_API_KEY":"fixture-key"}`,
	})
}

func TestR23UpgradeJSONReportsShimErrorsOnBothBranches(t *testing.T) {
	old := core.Version
	t.Cleanup(func() { core.Version = old })
	for _, current := range []bool{false, true} {
		home := t.TempDir()
		core.Version = "0.1.0"
		if current {
			core.Version = "0.2.0"
			mustWriteFile(t, filepath.Join(home, ".acm", "bin"), "fixture blocks the shim directory", 0o600)
		}
		var stdout, stderr bytes.Buffer
		opts := Options{Home: home, Upgrade: UpgradeOptions{
			withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
			Client: fixtureReleaseClient("acm_0.2.0_linux_amd64.tar.gz"), GOOS: "linux", GOARCH: "amd64",
			Executable: filepath.Join(home, "acm"),
			install: func(_ context.Context, _ core.UpgradeOptions, result core.UpgradeResult) (core.UpgradeResult, error) {
				result.Updated = true
				return result, nil
			},
			RefreshShims: func(string) error { return errors.New("fixture shim refresh failure") },
		}}
		code := RunWithOptions([]string{"upgrade", "--yes", "-j"}, &stdout, &stderr, opts)
		var result upgradeJSON
		if err := json.Unmarshal(stdout.Bytes(), &result); code != 1 || err != nil ||
			result.Shims != "failed" || result.Error == "" || (!current && !strings.Contains(result.Error, "fixture shim refresh failure")) {
			t.Fatalf("current=%t exit %d: %q, %q", current, code, &stdout, &stderr)
		}
	}
}

func TestR23InstallAndUpdateProgressResults(t *testing.T) {
	for _, format := range []string{"", "-j"} {
		home := t.TempDir()
		var stdout, stderr bytes.Buffer
		options := Options{Home: home, Client: core.ClientRuntime{
			Latest: func(string) (string, error) { return "2.0.0", nil },
			Fetch: func(id, version, dest string) error {
				if !strings.Contains(stderr.String(), "Installing "+id+" "+version) {
					t.Error("install step did not precede the fetch")
				}
				return os.WriteFile(filepath.Join(dest, id), []byte(fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' %q\n", version)), 0o755)
			},
		}}
		for _, args := range [][]string{{"client", "install", "codex", "--version", "1.0.0"}, {"client", "update"}} {
			target := "2.0.0"
			if args[1] == "install" {
				target = "1.0.0"
			}
			if format != "" {
				args = append(args, format)
			}
			stdout.Reset()
			stderr.Reset()
			code := RunWithOptions(args, &stdout, &stderr, options)
			want := fmt.Sprintf("Checking latest versions\nInstalling codex %s\nVerifying codex %s\nActivating codex %s\n", target, target, target)
			if code != 0 || stderr.String() != want {
				t.Fatalf("progress for %v = %d %q", args, code, &stderr)
			}
			if format != "" {
				var result clientUpdateListJSON
				if json.Unmarshal(stdout.Bytes(), &result) != nil || len(result.Clients) == 0 || result.Clients[0].Target != target {
					t.Fatalf("progress JSON result = %q", &stdout)
				}
			} else if args[1] == "update" && (!strings.HasPrefix(stdout.String(), "Client") || !strings.Contains(stdout.String(), "updated") ||
				!strings.Contains(stdout.String(), "claude") || strings.Contains(stdout.String(), "Updated codex")) {
				t.Fatalf("mixed update table = %q", &stdout)
			}
		}
	}
}
