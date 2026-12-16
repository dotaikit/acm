package cli

import (
	"acm/internal/releasetest"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"acm/internal/core"
)

// jsonShape lists every key path in a JSON document, sorted. A list of
// objects contributes "key[].child" paths, so an empty list hides only its
// element keys, never its own key.
func jsonShape(t *testing.T, text string) []string {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("not one JSON value: %v\n%s", err, text)
	}
	seen := map[string]bool{}
	var walk func(prefix string, value any)
	walk = func(prefix string, value any) {
		switch v := value.(type) {
		case map[string]any:
			for key, child := range v {
				path := key
				if prefix != "" {
					path = prefix + "." + key
				}
				seen[path] = true
				walk(path, child)
			}
		case []any:
			for _, child := range v {
				walk(prefix+"[]", child)
			}
		}
	}
	walk("", value)
	var out []string
	for path := range seen {
		out = append(out, path)
	}
	sort.Strings(out)
	return out
}

func stubRuntime() core.ClientRuntime {
	return core.ClientRuntime{
		Probe:    fixtureVersionProbe,
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
		Latest:   func(string) (string, error) { return "1.0.0", nil },
	}
}

// TestJSONShapesArePinned pins the keys of every --json command. Every key
// is present even when empty, and lists are [] rather than null.
func TestJSONShapesArePinned(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	seedSwitchConfigs(t, home)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-old\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\n", 0o600)
	seedSwitchAccount(t, home, "codex", "work", "work relay", map[string]string{
		"auth.json":   "{\"OPENAI_API_KEY\":\"sk-old\"}\n",
		"config.toml": "model = \"a\"\n",
	})
	server := newCLIUpgradeServer(t, "0.2.0", []byte("new-binary"))
	defer server.Close()
	options := Options{
		Home:       home,
		IsTerminal: func() bool { return false },
		Client:     stubRuntime(),
		Upgrade:    UpgradeOptions{ReleaseKey: releasetest.PublicKey(), APIBaseURL: server.URL, GOOS: "linux", GOARCH: "amd64", Client: server.Client()},
	}
	setup := func(args ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := RunWithOptions(args, &stdout, &stderr, options); code != 0 {
			t.Fatalf("%v exit %d stderr %q", args, code, stderr.String())
		}
	}
	run := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(args, &stdout, &stderr, options)
		if code != 0 {
			t.Fatalf("%v exit %d stderr %q", args, code, stderr.String())
		}
		if strings.Contains(stdout.String(), "\x1b[") || strings.Contains(stdout.String(), "->") || strings.Contains(stdout.String(), "->") {
			t.Fatalf("%v JSON has color or arrows: %q", args, stdout.String())
		}
		if strings.Contains(stdout.String(), "null") {
			t.Fatalf("%v JSON has null: %q", args, stdout.String())
		}
		return stdout.String()
	}
	setup("config", "use", "codex", "work")
	mustWriteFile(t, filepath.Join(home, ".acm", "clients", "codex", "1.0.0", "codex"), "#!/bin/sh\n", 0o755)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"b\"\n", 0o600)
	// A removed config gives 'config backups' a row.
	setup("config", "remove", "codex", "chatgpt")

	status := []string{"client", "state", "config", "edited", "base_edited", "problem"}
	prefixed := func(prefix string, keys ...string) []string {
		var out []string
		for _, key := range keys {
			out = append(out, prefix+key)
		}
		return out
	}
	change := []string{"file", "key", "label", "from", "to", "secret"}
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"version", "--json"}, []string{"version", "commit", "build_date"}},
		{[]string{"doctor", "--json"}, append([]string{"checks"}, prefixed("checks[].", "name", "status", "detail")...)},
		{[]string{"upgrade", "--check", "--json"}, append([]string{"current", "channel", "latest", "status", "asset", "managed_by", "upgrade_command", "executable", "shims", "rollback", "recovery", "timings_ms"},
			prefixed("timings_ms.", "release_lookup", "download", "verification", "replacement", "post_upgrade")...)},
		{[]string{"client", "list", "--json"}, append([]string{"clients"}, prefixed("clients[].", "client", "installed", "version", "path")...)},
		{[]string{"client", "update", "--check", "--json"}, append([]string{"clients"}, prefixed("clients[].", "client", "state", "current", "target")...)},
		{[]string{"config", "status", "--json"}, append([]string{"clients"}, prefixed("clients[].", status...)...)},
		{[]string{"config", "status", "codex", "--json"}, append([]string{"clients"}, prefixed("clients[].", status...)...)},
		{[]string{"config", "list", "--json"}, append(append([]string{"clients", "clients[].configs"}, prefixed("clients[].", status...)...), prefixed("clients[].configs[].", "name", "description", "current")...)},
		{[]string{"config", "show", "codex", "work", "--json"}, []string{"client", "name", "description", "login", "identity", "endpoint", "model", "key_set", "credentials", "current"}},
		{[]string{"config", "export", "codex", "work", "--to", filepath.Join(home, "export"), "--json"}, []string{"client", "name", "dir", "files"}},
		{[]string{"config", "diff", "--json"}, append(append([]string{"clients"}, prefixed("clients[].", "client", "config", "busy", "config_changes", "base_changes", "warnings")...), prefixed("clients[].config_changes[].", change...)...)},
		{[]string{"config", "diff", "codex", "--json"}, append(append([]string{"clients"}, prefixed("clients[].", "client", "config", "busy", "config_changes", "base_changes", "warnings")...), prefixed("clients[].config_changes[].", change...)...)},
		{[]string{"config", "backups", "--json"}, append([]string{"backups"}, prefixed("backups[].", "client", "time", "reason", "path")...)},
		{[]string{"config", "field", "list", "codex", "--json"}, append([]string{"client", "fields"}, prefixed("fields[].", "file", "key", "scope", "custom")...)},
		{[]string{"schema", "list", "--json"}, append([]string{"schemas"}, prefixed("schemas[].", "client", "kind", "location", "version", "fetched_at", "error")...)},
		{[]string{"schema", "show", "codex", "--json"}, []string{"client", "kind", "location", "version", "fetched_at", "error"}},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			got := jsonShape(t, run(c.args...))
			want := slices.Clone(c.want)
			sort.Strings(want)
			if !slices.Equal(got, want) {
				t.Fatalf("shape\n got %q\nwant %q", got, want)
			}
		})
	}
}

func TestClientRunExitCodes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("managed launch tests a POSIX executable bit and runs a shell script")
	}
	home := t.TempDir()
	markInstalled(t, home, "codex")
	binary := filepath.Join(home, ".acm", "clients", "codex", "1.0.0", "codex")
	run := func() (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions([]string{"client", "run", "codex", "--", "--version"}, &stdout, &stderr, Options{Home: home, Env: []string{}})
		return code, stdout.String(), stderr.String()
	}
	if code, stdout, stderr := run(); code != 127 || stdout != "" || !strings.HasPrefix(stderr, "acm: error: ") || !strings.Contains(stderr, "is missing. Nothing was run. Reinstall the client with 'acm client install codex'.") {
		t.Fatalf("missing binary = %d %q %q", code, stdout, stderr)
	}
	mustWriteFile(t, binary, "#!/bin/sh\nexit 3\n", 0o644)
	if code, _, stderr := run(); code != 126 || !strings.Contains(stderr, "is not executable. Nothing was run. Reinstall the client with 'acm client install codex'.") {
		t.Fatalf("not executable = %d %q", code, stderr)
	}
	if err := os.Chmod(binary, 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := run(); code != 3 || stderr != "" {
		t.Fatalf("child exit = %d %q, want 3", code, stderr)
	}

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"client", "run", "gemini"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || !strings.Contains(stderr.String(), "gemini is not installed") || !strings.Contains(stderr.String(), "acm client install gemini") {
		t.Fatalf("not installed = %d %q", code, stderr.String())
	}
}

func TestDoctorExitCodeFollowsErrorRows(t *testing.T) {
	home := t.TempDir()
	run := func() (int, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions([]string{"doctor"}, &stdout, &stderr, Options{Home: home})
		return code, stdout.String()
	}
	if code, out := run(); code != 0 || !strings.Contains(out, "Codex config:   missing") {
		t.Fatalf("missing paths = %d %q", code, out)
	}
	// A file where a directory belongs is an error row.
	mustWriteFile(t, filepath.Join(home, ".codex"), "not a directory\n", 0o600)
	if code, out := run(); code != 1 || !strings.Contains(out, "Codex config:   error") {
		t.Fatalf("error row = %d %q", code, out)
	}
	var stdout, stderr bytes.Buffer
	if code := RunWithOptions([]string{"doctor", "--json"}, &stdout, &stderr, Options{Home: home}); code != 1 || !strings.Contains(stdout.String(), `"status": "error"`) {
		t.Fatalf("doctor --json = %d %q", code, stdout.String())
	}
}

func TestClientMigratePromptsAndFlags(t *testing.T) {
	setup := func(t *testing.T) string {
		home := t.TempDir()
		markInstalled(t, home, "claude")
		// Saved configs and live files with no record: the state is unknown.
		mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"model\":\"live\"}\n", 0o600)
		mustWriteFile(t, filepath.Join(home, ".acm", "configs", "claude", "a", "settings.json"), "{\"model\":\"ma\"}\n", 0o600)
		return home
	}
	run := func(home string, tty bool, stdin string, args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(append([]string{"client", "migrate"}, args...), &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return tty }})
		return code, stdout.String(), stderr.String()
	}
	livePath := func(home string) string {
		return filepath.Join(home, ".acm", "configs", "claude", "live", "settings.json")
	}

	t.Run("pipe needs --yes", func(t *testing.T) {
		home := setup(t)
		code, stdout, stderr := run(home, false, "y\n")
		if code != 2 || stdout != "" || !strings.Contains(stderr, "--yes") || strings.Contains(stderr, "[y/N]") {
			t.Fatalf("pipe = %d %q %q", code, stdout, stderr)
		}
		if _, err := os.Stat(livePath(home)); !os.IsNotExist(err) {
			t.Fatal("pipe migrate saved a config")
		}
	})
	t.Run("terminal cancel", func(t *testing.T) {
		home := setup(t)
		code, stdout, stderr := run(home, true, "n\n")
		if code != 0 || stdout != "" || !strings.Contains(stderr, "\nSave the live files as claude/live? [y/N] ") || !strings.Contains(stderr, "New configs:  claude/live\n") || !strings.HasSuffix(stderr, cancelledLine+"\n") {
			t.Fatalf("cancel = %d %q %q", code, stdout, stderr)
		}
		assertShortQuestion(t, stderr)
		if _, err := os.Stat(livePath(home)); !os.IsNotExist(err) {
			t.Fatal("cancelled migrate saved a config")
		}
	})
	t.Run("terminal yes", func(t *testing.T) {
		home := setup(t)
		code, stdout, stderr := run(home, true, "y\n")
		if code != 0 || !strings.Contains(stdout, "claude  saved          live\n") || strings.Contains(stdout, "[y/N]") || !strings.Contains(stderr, "acm: hint: ") {
			t.Fatalf("yes = %d %q %q", code, stdout, stderr)
		}
		assertRegularFile(t, livePath(home), "{\"model\":\"live\"}\n")
	})
	t.Run("flag yes", func(t *testing.T) {
		home := setup(t)
		code, stdout, stderr := run(home, false, "", "--yes")
		if code != 0 || !strings.Contains(stdout, "claude  saved          live\n") || strings.Contains(stderr, "[y/N]") {
			t.Fatalf("--yes = %d %q %q", code, stdout, stderr)
		}
		assertRegularFile(t, livePath(home), "{\"model\":\"live\"}\n")
	})
	t.Run("clean current is saved", func(t *testing.T) {
		home := setup(t)
		var stdout, stderr bytes.Buffer
		if code := RunWithOptions([]string{"config", "use", "claude", "a", "--take-config"}, &stdout, &stderr, Options{Home: home, IsTerminal: func() bool { return false }}); code != 0 {
			t.Fatalf("use = %d %q", code, stderr.String())
		}
		code, out, errText := run(home, false, "")
		if code != 0 || !strings.Contains(out, "claude  saved          a\n") || strings.Contains(errText, "[y/N]") {
			t.Fatalf("clean = %d %q %q", code, out, errText)
		}
		if _, err := os.Stat(livePath(home)); !os.IsNotExist(err) {
			t.Fatal("clean migrate saved a live config")
		}
	})
	t.Run("edited refuses", func(t *testing.T) {
		home := setup(t)
		var stdout, stderr bytes.Buffer
		if code := RunWithOptions([]string{"config", "use", "claude", "a", "--take-config"}, &stdout, &stderr, Options{Home: home, IsTerminal: func() bool { return false }}); code != 0 {
			t.Fatalf("use = %d %q", code, stderr.String())
		}
		mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"model\":\"edited\"}\n", 0o600)
		code, out, errText := run(home, false, "")
		if code != 1 || strings.Contains(out, "saved") || !strings.Contains(errText, "acm: error: claude has unsaved changes to a. Nothing was saved for claude. Run 'acm config save claude' or 'acm config discard claude', then retry.") {
			t.Fatalf("edited = %d %q %q", code, out, errText)
		}
		if _, err := os.Stat(livePath(home)); !os.IsNotExist(err) {
			t.Fatal("edited migrate saved a live config")
		}
	})
}

func TestRemoveCurrentConfigNamesBackupDirectory(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	seedSwitchConfigs(t, home)
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"theme\":\"dark\"}\n", 0o600)
	var stdout, stderr bytes.Buffer
	if code := RunWithOptions([]string{"config", "use", "claude", "relay", "--take-config"}, &stdout, &stderr, Options{Home: home, IsTerminal: func() bool { return false }}); code != 0 {
		t.Fatalf("use = %d %q", code, stderr.String())
	}
	removed := filepath.Join(home, ".acm", "backups", "configs", "claude", "relay") + string(os.PathSeparator)
	run := func(stdin string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := RunWithOptions([]string{"config", "remove", "claude", "relay"}, &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return true }})
		return code, stdout.String(), stderr.String()
	}
	code, out, errText := run("\n")
	if code != 0 || out != "" || !strings.Contains(errText, "Live files:  back to the base\n") || !strings.Contains(errText, "Backup:      "+removed) || !strings.Contains(errText, "-removed\nRemove the current config claude/relay? [y/N] ") || !strings.HasSuffix(errText, cancelledLine+"\n") {
		t.Fatalf("cancel = %d %q %q", code, out, errText)
	}
	assertShortQuestion(t, errText)
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "claude", "relay")); err != nil {
		t.Fatal("cancelled remove moved the config")
	}
	code, out, errText = run("y\n")
	if code != 0 || !strings.HasPrefix(out, "Removed claude/relay. The config is kept in "+removed) || strings.Contains(out, "[y/N]") {
		t.Fatalf("confirm = %d %q %q", code, out, errText)
	}
	assertRegularFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"theme\":\"dark\"}\n")
	// The live files are back to the base and no config is current.
	stdout.Reset()
	if code := RunWithOptions([]string{"config", "status", "claude"}, &stdout, &stderr, Options{Home: home}); code != 0 || stdout.String() != "Current config: unknown\n" {
		t.Fatalf("status = %d %q", code, stdout.String())
	}
	stdout.Reset()
	if code := RunWithOptions([]string{"config", "list", "claude"}, &stdout, &stderr, Options{Home: home}); code != 0 || stdout.String() != "claude  unknown\n     claude  Official Claude account\n     work    example provider\n" {
		t.Fatalf("list = %d %q", code, stdout.String())
	}
}

func TestCreateKeyPromptIsOnStderrAndNotEchoed(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "gemini")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "create", "gemini", "studio", "--description", "d", "--endpoint", "https://gemini.example", "--model", "gemini-test"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-hidden-key\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 0 || !strings.HasPrefix(stderr.String(), "API key: ") || !strings.Contains(stderr.String(), "Run 'acm config use gemini studio'") {
		t.Fatalf("create = %d stdout %q stderr %q", code, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String()+stderr.String(), "sk-hidden-key") {
		t.Fatal("the API key was echoed")
	}
	// A pipe without --api-key-stdin reads nothing and names the flag.
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "create", "gemini", "other", "--description", "d", "--endpoint", "https://gemini.example", "--model", "gemini-test"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-piped\n"),
		IsTerminal: func() bool { return false },
	})
	if code != 2 || !strings.Contains(stderr.String(), "--api-key-stdin") || strings.Contains(stderr.String(), "API key:") {
		t.Fatalf("pipe = %d %q", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "gemini", "other")); !os.IsNotExist(err) {
		t.Fatal("piped create without the flag saved a config")
	}
}

func TestStatusAndListWords(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude", "gemini")
	// codex: configs, no live files -> not configured.
	seedSwitchAccount(t, home, "codex", "work", "", map[string]string{"auth.json": "{}\n", "config.toml": "model = \"a\"\n"})
	// claude: configs and live files, no record -> unknown.
	seedSwitchAccount(t, home, "claude", "work", "", map[string]string{"settings.json": "{\"model\":\"a\"}\n"})
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"model\":\"live\"}\n", 0o600)
	// gemini: nothing saved -> not imported. grok: not installed.
	run := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := RunWithOptions(args, &stdout, &stderr, Options{Home: home}); code != 0 {
			t.Fatalf("%v = %d %q", args, code, stderr.String())
		}
		return stdout.String()
	}
	if got := run("config", "status"); got != "Client  Current config\ncodex   not configured\nclaude  unknown\ngemini  not imported\ngrok    not installed\n" {
		t.Fatalf("status = %q", got)
	}
	if got := run("config", "status", "claude"); got != "Current config: unknown\n" {
		t.Fatalf("status claude = %q", got)
	}
	want := "codex  not configured\n     work\n\nclaude  unknown\n     work\n\ngemini  not imported\n\ngrok  not installed\n"
	if got := run("config", "list"); got != want {
		t.Fatalf("list =\n%q\nwant\n%q", got, want)
	}
	// Detached: the record says the current config was removed and its
	// values stayed in the live files.
	markInstalled(t, home, "gemini")
	mustWriteFile(t, filepath.Join(home, ".gemini", "settings.json"), "{\"model\":\"kept\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "applied", "gemini", "detached"), "1\n", 0o600)
	if got := run("config", "status", "gemini"); got != "Current config: detached\n" {
		t.Fatalf("status detached = %q", got)
	}
	if got := run("config", "list", "gemini"); got != "gemini  detached\n" {
		t.Fatalf("list detached = %q", got)
	}
	// Once current, the heading carries no word and no repeated name.
	run("config", "use", "claude", "work", "--take-config")
	if got := run("config", "list", "claude"); got != "claude\n  -> work\n" {
		t.Fatalf("current list = %q", got)
	}
	if got := run("config", "status", "claude"); got != "Current config: work\n" {
		t.Fatalf("current status = %q", got)
	}
}

func TestConfigListGroupsAndStylesConfigs(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	files := map[string]string{"auth.json": `{"OPENAI_API_KEY":"fixture-key"}`, "config.toml": "model = 'saved'\n"}
	seedSwitchAccount(t, home, "codex", "work", "Work account", files)
	// Older saved directories can contain names that the create command
	// would reject today. Their display width still matters in the list.
	seedSwitchAccount(t, home, "codex", "✅", "Local\x1bprovider", files)
	seedSwitchAccount(t, home, "codex", "spare", "", files)
	if _, err := core.ApplySwitch(home, "codex", "work"); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = 'edited'\nsandbox_mode = 'read-only'\n", 0o600)

	run := func(terminal bool, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		options := Options{Home: home, Env: []string{}, StdoutTerminal: func() bool { return terminal }}
		if code := RunWithOptions(append([]string{"config", "list", "codex"}, args...), &stdout, &stderr, options); code != 0 || stderr.Len() != 0 {
			t.Fatalf("config list = %d %q", code, &stderr)
		}
		return stdout.String()
	}
	const marks = "  (edited, base edited)\n"
	wantPlain := "codex" + marks +
		"     spare\n" +
		"  -> work   Work account\n" +
		"     ✅     Local provider\n"
	if got := run(false); got != wantPlain {
		t.Fatalf("plain list = %q, want %q", got, wantPlain)
	}
	wantTerminal := ansiCyan + ansiBold + "codex" + ansiReset + marks +
		"     " + ansiDim + "spare" + ansiReset + "\n" +
		"  " + ansiGreen + ansiBold + "->" + ansiReset + " " + ansiGreen + ansiBold + "work" + ansiReset +
		"   " + ansiDim + "Work account" + ansiReset + "\n" +
		"     " + ansiDim + "✅" + ansiReset + "     " + ansiDim + "Local provider" + ansiReset + "\n"
	if got := run(true); got != wantTerminal {
		t.Fatalf("terminal list = %q, want %q", got, wantTerminal)
	}
	full, short := run(false, "--json"), run(true, "-j")
	var result configListJSON
	if full != short || json.Unmarshal([]byte(short), &result) != nil || len(result.Clients) != 1 {
		t.Fatalf("JSON list = %q, %q", full, short)
	}
	entry := result.Clients[0]
	if !entry.Edited || !entry.BaseEdited || len(entry.Configs) != 3 ||
		entry.Configs[1] != (configEntryJSON{Name: "work", Description: "Work account", Current: true}) {
		t.Fatalf("JSON list entry = %#v", entry)
	}
}

// assertShortQuestion checks that a confirmation is one short sentence; the
// facts it rests on belong in the record printed before it.
func assertShortQuestion(t *testing.T, stderr string) {
	t.Helper()
	at := strings.Index(stderr, " [y/N] ")
	if at < 0 {
		t.Fatalf("no confirmation in %q", stderr)
	}
	question := stderr[strings.LastIndex(stderr[:at], "\n")+1 : at]
	if len(question) > 60 || strings.Contains(question, ". ") || strings.Count(question, "?") != 1 {
		t.Fatalf("confirmation is not one short question: %q", question)
	}
}
