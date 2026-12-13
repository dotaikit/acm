package cli

import (
	"acm/internal/releasetest"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"acm/internal/cliout"
	"acm/internal/core"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (transport fixtureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func fixtureReleaseClient(asset string) *http.Client {
	return &http.Client{Transport: fixtureTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/repos/dotaikit/acm/releases/latest" {
			return nil, fmt.Errorf("unexpected release request %s", request.URL.Path)
		}
		body := fmt.Sprintf(`{"tag_name":"v0.2.0","draft":false,"prerelease":false,"assets":[
		  {"name":%q,"browser_download_url":"https://github.com/v1/opaque7"},
		  {"name":"checksums.txt","browser_download_url":"https://github.com/v1/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"https://github.com/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]}`, asset)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

func TestEveryCommandOutputContract(t *testing.T) {
	cases := map[string]struct {
		args, input, shape, stdout, stderr string
		code                               int
	}{
		"":                        {shape: "special", stdout: "Usage:"},
		"help":                    {args: "config use", shape: "special", stdout: "Usage:"},
		"version":                 {shape: "special", stdout: "acm "},
		"completion":              {args: "bash", shape: "special", stdout: "__complete"},
		"doctor":                  {shape: "record", stdout: "Codex config:"},
		"upgrade":                 {args: "--check", shape: "record", stdout: "New version:"},
		"upgrade channel":         {shape: "record", stdout: "Channel:"},
		"client":                  {shape: "special", stdout: "client"},
		"client list":             {shape: "table", stdout: "managed"},
		"client install":          {args: "codex --version 2.0.0", shape: "outcome", stdout: "Installed codex 2.0.0.", stderr: "Activating"},
		"client update":           {args: "--check", shape: "table", stdout: "2.0.0", stderr: "Checking latest versions"},
		"client remove":           {args: "codex 0.9.0", shape: "outcome", stdout: "Removed inactive package codex 0.9.0."},
		"client pin":              {args: "codex 1.0.0", shape: "outcome", stdout: "Pinned codex to 1.0.0."},
		"client unpin":            {args: "codex", shape: "outcome", stdout: "Unpinned codex."},
		"client run":              {args: "codex", shape: "special", stdout: "stub output\n", code: 7},
		"client shell":            {shape: "special", stdout: "export PATH="},
		"client migrate":          {args: "--yes", shape: "table", stdout: "work", stderr: "acm: hint:"},
		"client prompt":           {args: "gemini", shape: "silent"},
		"client npm-upgrade":      {shape: "silent", code: 10},
		"client __refresh-notice": {args: "gemini", shape: "silent"},
		"config":                  {shape: "special", stdout: "config"},
		"config list":             {shape: "grouped", stdout: "https://relay.example/v1/[redacted]/models"},
		"config status":           {shape: "table", stdout: "work"},
		"config use":              {args: "codex other", shape: "outcome", stdout: "Switched to other.", stderr: "Restart Codex"},
		"config show":             {args: "codex work", shape: "record", stdout: "https://relay.example/v1/[redacted]/models"},
		"config create":           {args: "codex new --api-key-stdin", input: "fixture-private-key\n", shape: "outcome", stdout: "Created codex/new.", stderr: "Run 'acm config use"},
		"config import":           {args: "codex new", shape: "outcome", stdout: "Imported codex/new."},
		"config edit":             {args: "codex other --description edited", shape: "outcome", stdout: "Updated codex/other."},
		"config rename":           {args: "codex other new", shape: "outcome", stdout: "Renamed codex/other to new."},
		"config remove":           {args: "codex other", shape: "outcome", stdout: "Removed codex/other."},
		"config diff":             {args: "codex", shape: "diff", stdout: "https://relay.example/v1/[redacted]/models"},
		"config save":             {args: "codex --to config --yes", shape: "outcome", stdout: "Saved codex/work."},
		"config discard":          {args: "codex --yes", shape: "outcome", stdout: "Discarded changes to codex/work.", stderr: "acm: note: backed up to"},
		"config backups":          {shape: "table", stdout: "removed"},
		"config field":            {shape: "special", stdout: "field"},
		"config field list":       {args: "codex", shape: "table", stdout: "config.toml"},
		"config field add":        {args: "codex config.toml timeout", shape: "outcome", stdout: "Updated codex field", stderr: "not present yet"},
		"config field remove":     {args: "codex config.toml timeout", shape: "outcome", stdout: "Updated codex field"},
		"schema":                  {shape: "special", stdout: "schema"},
		"schema list":             {shape: "table", stdout: "https://relay.example/v1/[redacted]/models"},
		"schema show":             {args: "claude", shape: "record", stdout: "https://relay.example/v1/[redacted]/models"},
		"schema update":           {args: "claude", shape: "outcome", stdout: "Updated the claude schema"},
		"schema source":           {args: "claude --url https://relay.example/v1/opaque7/models", shape: "outcome", stdout: "Set claude schema source to url."},
		"schema import":           {args: "claude --file SCHEMA", shape: "outcome", stdout: "Imported claude v1."},
		"__prompt":                {args: "gemini", shape: "silent"},
		"__npm-guard":             {shape: "silent", code: 10},
		"__refresh-notice":        {args: "gemini", shape: "silent"},
		"__refresh-shims":         {shape: "silent"},
		"__audit-client-packages": {shape: "silent"},
		"__prepare-rollback":      {shape: "silent"},
		"__install-lock":          {args: "-h", shape: "special", stdout: "Usage:"},
		"__complete":              {args: "version -", shape: "special", stdout: "-j\tPrint the result as JSON."},
	}

	var walk func(*cmdNode)
	walk = func(node *cmdNode) {
		path := strings.Join(node.path, " ")
		test, found := cases[path]
		if !found {
			t.Errorf("missing output fixture for %s", node.commandPath())
		} else {
			delete(cases, path)
			for _, format := range []string{"", "--json", "-j"} {
				if format != "" && node.rawArgs {
					continue
				}
				t.Run(strings.TrimSpace(node.commandPath()+" "+format), func(t *testing.T) {
					var stdout, stderr bytes.Buffer
					home, options := outputContractHome(t, path, test.input, &stdout)
					args := append(strings.Fields(path), strings.Fields(test.args)...)
					for i, arg := range args {
						if arg == "SCHEMA" {
							args[i] = filepath.Join(home, "schema.json")
						}
					}
					if format != "" {
						args = append(args, format)
					}
					code := RunWithOptions(args, &stdout, &stderr, options)
					out, diagnostic := stdout.String(), stderr.String()
					for _, marker := range []string{"opaque7", "fixture-private-key", "\x1b", "\u009b", "\u202e"} {
						if strings.Contains(out+diagnostic, marker) {
							t.Fatalf("terminal output leaked marker %q", marker)
						}
					}
					if format != "" && node.flagSpec("json") == nil {
						if code != 2 || out != "" || !strings.Contains(diagnostic, "acm: error:") {
							t.Fatalf("unsupported format = %d, %q, %q", code, out, diagnostic)
						}
						return
					}
					if code != test.code || !strings.Contains(diagnostic, test.stderr) || test.stderr == "" && diagnostic != "" {
						t.Fatalf("exit or stderr = %d, stdout %q, stderr %q", code, out, diagnostic)
					}
					if format != "" {
						if !json.Valid(stdout.Bytes()) || !strings.HasPrefix(out, "{\n  \"") {
							t.Fatalf("stdout did not contain one indented object: %q", out)
						}
						if strings.Contains(test.stdout, "[redacted]") && !strings.Contains(out, test.stdout) {
							t.Fatalf("redacted URL was missing from %q", out)
						}
						return
					}
					if !strings.Contains(out, test.stdout) || json.Valid(stdout.Bytes()) {
						t.Fatalf("unexpected text stdout %q", out)
					}
					checkTextOutput(t, test.shape, out)
				})
			}
		}
		for _, child := range node.children {
			walk(child)
		}
	}
	walk(commands())
	for path := range cases {
		t.Errorf("output fixture for unknown command %q", path)
	}
}

func checkTextOutput(t *testing.T, shape, out string) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	switch shape {
	case "grouped":
		for _, section := range strings.Split(strings.TrimSuffix(out, "\n"), "\n\n") {
			heading, configs, _ := strings.Cut(section, "\n")
			client, _, _ := strings.Cut(heading, "  ")
			if !core.KnownSwitchClient(client) {
				t.Fatalf("invalid client heading %q", heading)
			}
			for _, line := range strings.Split(configs, "\n") {
				if line != "" && !strings.HasPrefix(line, "  -> ") && !strings.HasPrefix(line, "     ") {
					t.Fatalf("config row is not indented: %q", line)
				}
			}
		}
	case "table", "record":
		if shape == "record" && len(lines) == 1 && strings.Contains(lines[0], ": ") {
			return
		}
		separator := regexp.MustCompile(` {2,}`)
		want := -1
		for _, line := range lines {
			match := separator.FindStringIndex(line)
			if match == nil || strings.ContainsRune(line, '\t') {
				t.Fatalf("unaligned row %q", line)
			}
			start := cliout.Width(line[:match[1]])
			if want >= 0 && (shape == "record" && start != want || shape == "table" && start < want) {
				t.Fatalf("value begins in column %d, want %d in %q", start, want, line)
			}
			if want < 0 {
				want = start
			}
		}
	case "outcome":
		if len(lines) != 1 || !regexp.MustCompile(`^[A-Z].*\.$`).MatchString(lines[0]) {
			t.Fatalf("not a sentence-case outcome: %q", out)
		}
	case "silent":
		if out != "" {
			t.Fatalf("unexpected stdout %q", out)
		}
	case "diff":
		if !strings.Contains(out, "Current config changes:\n") || !strings.Contains(out, "Base changes:\n") {
			t.Fatalf("unexpected diff shape %q", out)
		}
	}
}

func outputContractHome(t *testing.T, path, input string, stdout io.Writer) (string, Options) {
	t.Helper()
	home := t.TempDir()
	markInstalled(t, home, "codex")
	mustWriteFile(t, filepath.Join(home, ".acm", "clients", "codex", "1.0.0", "codex"),
		"#!/bin/sh\nprintf 'stub output\\n'\nexit 7\n", 0o755)
	mustWriteFile(t, filepath.Join(home, ".acm", "clients", "codex", "0.9.0", "codex"),
		"#!/bin/sh\nexit 0\n", 0o755)
	const endpoint = "https://relay.example/v1/opaque7/models?token=fixture-private-key"
	codexConfig := func(model string) string {
		return fmt.Sprintf("model = %q\nmodel_provider = \"work\"\n[model_providers.work]\nbase_url = %q\n", model, endpoint)
	}
	files := map[string]string{"auth.json": `{"OPENAI_API_KEY":"fixture-private-key"}` + "\n", "config.toml": codexConfig("fixture")}
	seedSwitchAccount(t, home, "codex", "work", "測試 👩‍💻\x1b\u009b\u202e "+endpoint, files)
	seedSwitchAccount(t, home, "codex", "other", "", map[string]string{"auth.json": files["auth.json"], "config.toml": "model = \"other\"\n"})
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), files["auth.json"], 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), files["config.toml"], 0o600)
	if _, err := core.ApplySwitch(home, "codex", "work"); err != nil {
		t.Fatal(err)
	}
	if path == "config diff" {
		live := strings.Replace(codexConfig("fixture"), "/opaque7/", "/openai/", 1)
		mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), live, 0o600)
	}
	if slices.Contains([]string{"config save", "config discard"}, path) {
		mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), codexConfig("edited"), 0o600)
	}
	if path == "config field remove" {
		if _, err := core.AddSwitchField(home, "codex", "config.toml", "timeout"); err != nil {
			t.Fatal(err)
		}
	}
	mustWriteFile(t, filepath.Join(home, ".acm", "backups", "configs", "codex", "old", "20260101T000000Z-removed", "config.toml"), "model = \"fixture\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, "schema.json"), `{"version":"v1"}`, 0o600)
	if err := core.SchemaSetSource(home, "claude", "url", endpoint); err != nil {
		t.Fatal(err)
	}
	return home, Options{
		Home: home, Env: []string{}, IsTerminal: func() bool { return false }, Stdin: strings.NewReader(input),
		ShellAliases: func([]string) (map[string]string, error) { return nil, nil },
		Client: core.ClientRuntime{
			Probe:  fixtureVersionProbe,
			Latest: func(string) (string, error) { return "2.0.0", nil },
			Fetch:  writeFixtureClient,
			Run: func(path string, args []string) error {
				command := exec.Command(path, args...)
				command.Stdout = stdout
				return command.Run()
			},
		},
		Upgrade: UpgradeOptions{withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(), APIBaseURL: "https://release.example", GOOS: "linux", GOARCH: "amd64", Client: fixtureReleaseClient("acm_0.2.0_linux_amd64.tar.gz"),
			install: func(context.Context, core.UpgradeOptions, core.UpgradeResult) (core.UpgradeResult, error) {
				t.Error("the output contract must not download or replace acm")
				return core.UpgradeResult{}, fmt.Errorf("unexpected install")
			}},
		Schema: core.SchemaRuntime{Get: func(string) ([]byte, string, error) { return []byte(`{"version":"v1"}`), "", nil }},
	}
}

func TestTableUsesTerminalColumnWidths(t *testing.T) {
	var out bytes.Buffer
	cliout.Rows(&out, [][]string{{"Name", "Status"}, {"測試", "Ready"}, {"👩‍💻", "Ready"}, {"🇦🇺", "Ready"}, {"e\u0301", "Ready"}}, nil)
	want := "Name  Status\n測試  Ready\n👩‍💻    Ready\n🇦🇺    Ready\ne\u0301     Ready\n"
	if out.String() != want {
		t.Fatalf("table = %q, want %q", out.String(), want)
	}
}

func TestR21UpgradeJSONExitPaths(t *testing.T) {
	for _, test := range []struct {
		name, platform, asset, args, status, diagnostic string
		interactive                                     bool
		code                                            int
	}{
		{"windows", "windows", "acm_0.2.0_windows_amd64.zip", "", "failed", "not supported on Windows", false, 1},
		{"noninteractive", "linux", "acm_0.2.0_linux_amd64.tar.gz", "", "confirmation required", "--yes", false, 2},
		{"cancelled", "linux", "acm_0.2.0_linux_amd64.tar.gz", "", "cancelled", cancelledLine, true, 0},
		{"invalid", "linux", "", "--bogus", "failed", "unknown flag", false, 2},
		{"help", "linux", "", "--help", "help", "", false, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			home := t.TempDir()
			executable := filepath.Join(home, "acm")
			mustWriteFile(t, executable, "fixture-old-binary", 0o755)
			args := append([]string{"upgrade"}, strings.Fields(test.args)...)
			code := RunWithOptions(append(args, "--json"), &stdout, &stderr, Options{
				Home: home, IsTerminal: func() bool { return test.interactive }, Stdin: strings.NewReader("n\n"),
				Upgrade: UpgradeOptions{withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(), GOOS: test.platform, GOARCH: "amd64", APIBaseURL: "https://release.example",
					Executable: executable, Client: fixtureReleaseClient(test.asset)},
			})
			var report upgradeJSON
			if err := json.Unmarshal(stdout.Bytes(), &report); err != nil || report.Status != test.status ||
				code != test.code || !strings.Contains(stderr.String(), test.diagnostic) {
				t.Fatalf("exit %d, stdout %q, stderr %q, decode %v", code, &stdout, &stderr, err)
			}
			assertRegularFile(t, executable, "fixture-old-binary")
		})
	}
}

func TestR21UpgradeReportsNativeSameVersionInBothFormats(t *testing.T) {
	current := core.Version
	core.Version = "0.2.0"
	t.Cleanup(func() { core.Version = current })
	architecture := "arm64"
	if runtime.GOARCH == "arm64" {
		architecture = "amd64"
	}
	asset := "acm_0.2.0_darwin_" + architecture + ".tar.gz"
	for _, format := range []string{"", "-j"} {
		args := []string{"upgrade", "--check"}
		if format != "" {
			args = append(args, format)
		}
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(args, &stdout, &stderr, Options{Home: t.TempDir(), Upgrade: UpgradeOptions{
			withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
			APIBaseURL: "https://release.example", GOOS: "darwin", GOARCH: architecture, Client: fixtureReleaseClient(asset),
		}})
		if code != 0 || stderr.Len() != 0 || format == "" && !strings.Contains(stdout.String(), "(native build)") ||
			format != "" && (!strings.Contains(stdout.String(), "native reinstall available") || !strings.Contains(stdout.String(), asset)) {
			t.Fatalf("%v = %d, %q, %q", args, code, &stdout, &stderr)
		}
	}
}

func TestR21EndpointErrorsNameInputFlag(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	seedSwitchConfigs(t, home)
	path := filepath.Join(home, "endpoint")
	const invalid = "invalid endpoint"
	mustWriteFile(t, path, invalid+"\n", 0o600)
	for _, test := range []struct {
		name  string
		value string
	}{
		{"--endpoint", invalid}, {"--endpoint-file", path}, {"--endpoint-stdin", ""},
	} {
		args := []string{"config", "edit", "codex", "apikey", test.name}
		if test.value != "" {
			args = append(args, test.value)
		}
		code, stdout, stderr := run3(t, home, false, invalid+"\n", args...)
		if code != 1 || stdout != "" || !strings.Contains(stderr, "using "+test.name+".") {
			t.Fatalf("%v = %d, %q, %q", args, code, stdout, stderr)
		}
	}
}

func TestR21StatusHelpListsMissingConfigExit(t *testing.T) {
	code, stdout, stderr := run3(t, t.TempDir(), false, "", "config", "status", "--help")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "busy, missing config, or error state exits 1") {
		t.Fatalf("status help = %d, %q, %q", code, stdout, stderr)
	}
}

func TestR21ReadmeRollbackWithBrokenLiveExecutable(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	block := func(start string) string {
		t.Helper()
		_, rest, found := strings.Cut(string(data), "```sh\n"+start)
		script, _, closed := strings.Cut(rest, "\n```")
		if !found || !closed {
			t.Fatalf("README block beginning %q not found", start)
		}
		return start + script
	}
	helpers, rollback := block("acm_probe()")+"\n"+block("acm_with_install_lock()"), block("requested=0.1.0\nprepare_legacy_selector()")
	for _, test := range []struct {
		name                     string
		override, flock, prepare bool
		early, offline           bool
	}{
		{name: "default backup", flock: true},
		{name: "preset candidate without acm.old", override: true, prepare: true},
		{name: "legacy candidate with shared lock", override: true, flock: true, early: true},
		{name: "legacy candidate without flock stops", override: true, early: true},
		{name: "legacy candidate with explicit offline choice", override: true, early: true, offline: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			install := filepath.Join(home, "bin")
			client := filepath.Join(home, ".acm", "clients", "codex")
			live := filepath.Join(install, "acm")
			mustWriteFile(t, live, "#!/bin/sh\nexit 99\n", 0o755)
			mustWriteFile(t, filepath.Join(client, "pin"), "1.0.0\n", 0o600)
			mustWriteFile(t, filepath.Join(client, "1.0.0~1", "codex"), "#!/bin/sh\nprintf 'fixture launch\\n'\n", 0o755)
			if err := os.Symlink("1.0.0~1", filepath.Join(client, "current")); err != nil {
				t.Fatal(err)
			}
			candidate := filepath.Join(install, "acm.old")
			if test.override {
				candidate = filepath.Join(home, "saved")
			}
			prepare := "exit 2"
			lock := "exit 2"
			if test.prepare {
				prepare = `printf prepared > "$HOME/prepared"`
				lock = `printf 'locked\n'`
			}
			requested := "0.1.0-pre.7"
			launchCheck := ""
			if test.early {
				requested = "0.1.0-pre.6"
				launchCheck = `case "$selected" in *~*) exit 77 ;; esac;`
			}
			mustWriteFile(t, candidate, `#!/bin/sh
case "$1" in
  version) printf 'acm `+requested+`\n' ;;
  __install-lock) `+lock+` ;;
  __prepare-rollback) `+prepare+` ;;
  launch) dir="$HOME/.acm/clients/codex"; selected=$(readlink "$dir/current"); `+launchCheck+` exec "$dir/$selected/codex" ;;
  *) exit 2 ;;
esac
`, 0o755)
			policy := filepath.Join(home, "withdrawn-versions.txt")
			mustWriteFile(t, policy, "# fixture withdrawal policy\n", 0o600)
			env := []string{"HOME=" + home, "ACM_INSTALL_DIR=" + install, "PATH=/usr/bin:/bin", "ACM_OFFLINE_POLICY=" + policy}
			if test.override {
				env = append(env, "candidate="+candidate)
			}
			if test.offline {
				env = append(env, "ACM_ALLOW_LEGACY_UNLOCKED=1")
			}
			var noFlock string
			if !test.flock {
				noFlock = `command() { if [ "$*" = "-v flock" ]; then return 1; fi; builtin command "$@"; }` + "\n"
			}
			script := strings.Replace(rollback, "requested=0.1.0\n", "requested="+requested+"\n", 1)
			command := exec.Command("/bin/bash", "-c", "set -e\n"+noFlock+helpers+"\n"+script+"\n\"$ACM_INSTALL_DIR/acm\" launch\n")
			command.Env = env
			out, err := command.CombinedOutput()
			if test.early && !test.flock && !test.offline {
				if err == nil || !strings.Contains(string(out), "ACM_ALLOW_LEGACY_UNLOCKED=1") ||
					string(mustReadCLI(t, live)) != "#!/bin/sh\nexit 99\n" {
					t.Fatalf("README unlocked refusal = %q, %v", out, err)
				}
				return
			}
			if err != nil || !strings.Contains(string(out), "acm "+requested+"\nfixture launch\n") {
				t.Fatalf("README rollback = %q, %v", out, err)
			}
			if test.prepare {
				assertRegularFile(t, filepath.Join(home, "prepared"), "prepared")
			}
			if test.override {
				if _, err := os.Lstat(filepath.Join(install, "acm.old")); !os.IsNotExist(err) {
					t.Fatalf("unexpected default backup: %v", err)
				}
			}
			assertRegularFile(t, filepath.Join(client, "pin"), "1.0.0\n")
		})
	}
}
