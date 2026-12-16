package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"acm/internal/core"
)

func TestSwitchCreateRequiresInstalledClient(t *testing.T) {
	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "create", "gemini", "studio"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-test\n"),
		IsTerminal: func() bool { return false },
	})
	if code != 1 || stdout.String() != "" || !strings.Contains(stderr.String(), "gemini is not installed") || !strings.Contains(stderr.String(), "acm client install gemini") {
		t.Fatalf("create = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "gemini")); !os.IsNotExist(err) {
		t.Fatal("create wrote a config before the client was installed")
	}
}

func TestSwitchImportRequiresName(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "api-auth\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "api-config\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}\n", 0o600)

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "import"}, &stdout, &stderr, Options{Home: home})
	if code != 2 || !strings.Contains(stderr.String(), "missing <client>") || !strings.Contains(stderr.String(), "acm config import") {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	if stdout.String() != "" {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs")); !os.IsNotExist(err) {
		t.Fatal("import without a name wrote a config")
	}
	auth, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
	if err != nil || string(auth) != "api-auth\n" {
		t.Fatalf("live auth changed: %q %v", auth, err)
	}
}

func TestSwitchOverviewDoesNotImport(t *testing.T) {
	home := t.TempDir()
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "sandbox_mode = \"read-only\"\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "status"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	if stdout.String() != "Client  Current config\ncodex   not installed\nclaude  not installed\ngemini  not installed\ngrok    not installed\n" {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs")); !os.IsNotExist(err) {
		t.Fatal("overview imported configs")
	}
}

func TestSwitchCodexCopiesFilesAndWritesMode(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	seedSwitchConfigs(t, home)
	target := filepath.Join(home, "other-auth.json")
	configTarget := filepath.Join(home, "other-config.toml")
	mustWriteFile(t, target, `{"token":"old-target"}`, 0o600)
	mustWriteFile(t, configTarget, "model = 'old-target'\n", 0o600)
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	makeTestSymlink(t, target, filepath.Join(home, ".codex", "auth.json"))
	makeTestSymlink(t, configTarget, filepath.Join(home, ".codex", "config.toml"))

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "use", "codex", "apikey"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	if !strings.HasPrefix(stderr.String(), "acm: note: backed up to ") || stdout.String() != "Switched to apikey (relay.example).\n" {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "api-auth") {
		t.Fatalf("exit %d field stdout", code)
	}
	assertRegularFile(t, filepath.Join(home, ".codex", "auth.json"), `{"token":"api-auth"}`)
	assertRegularFile(t, filepath.Join(home, ".codex", "config.toml"), "model = 'api-config'\n")
	assertRegularFile(t, target, `{"token":"old-target"}`)
	assertRegularFile(t, configTarget, "model = 'old-target'\n")
	mode, err := os.ReadFile(filepath.Join(home, ".codex", ".mode"))
	if err != nil || string(mode) != "apikey\n" {
		t.Fatalf("mode = %q %v", mode, err)
	}
	assertActive(t, home, "codex", "apikey")
	if _, err := os.Stat(filepath.Join(home, ".codex", "meta.json")); !os.IsNotExist(err) {
		t.Fatal("meta.json was copied onto the live directory")
	}

	// The live files match the record now, so this switch writes no backup.
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "use", "codex", "chatgpt"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stderr.String() != "acm: hint: Restart Codex if it is running.\n" || stdout.String() != "Switched to chatgpt (ChatGPT account).\n" {
		t.Fatalf("chatgpt stdout = %q, exit = %d, stderr = %q", stdout.String(), code, stderr.String())
	}
}

func TestSwitchStatusDetectsMatchDriftAndMissing(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	seedSwitchConfigs(t, home)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "status", "codex"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Current config: not configured\n" {
		t.Fatalf("missing stdout = %q, exit = %d", stdout.String(), code)
	}

	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), `{"token":"api-auth"}`, 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = 'other'\n", 0o600)
	stdout.Reset()
	code = RunWithOptions([]string{"config", "status", "codex"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Current config: unknown\n" {
		t.Fatalf("drift stdout = %q", stdout.String())
	}

	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = 'api-config'\n", 0o600)
	stdout.Reset()
	code = RunWithOptions([]string{"config", "status", "codex"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Current config: unknown\n" {
		t.Fatalf("match stdout = %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "api-auth") {
		t.Fatalf("exit %d field stdout", code)
	}
}

func TestSwitchClaudeBackupSymlinkAndInvalidJSON(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	seedSwitchConfigs(t, home)
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://old\",\"BASH_DEFAULT_TIMEOUT_MS\":\"1\"},\"permissions\":{\"allow\":[\"Bash(dotai:*)\"]}}\n", 0o600)

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "use", "claude", "relay"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	// The first switch has no record, so the live files are backed up under
	// ~/.acm, never into the client directory.
	if !strings.HasPrefix(stderr.String(), "acm: note: backed up to ") || stdout.String() != "Switched to relay (relay.example).\n" {
		t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "backups")); !os.IsNotExist(err) {
		t.Fatalf("a backup was written into the client directory: %v", err)
	}
	backups, err := filepath.Glob(filepath.Join(home, ".acm", "backups", "switch", "claude", "*", "settings.json"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, err = %v", backups, err)
	}
	backup, err := os.ReadFile(backups[0])
	if err != nil || !strings.Contains(string(backup), "https://old") || !strings.Contains(string(backup), "Bash(dotai:*)") {
		t.Fatal("backup field mismatch")
	}
	info, err := os.Stat(backups[0])
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("backup perm = %v %v", info, err)
	}
	assertJSONFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\",\"BASH_DEFAULT_TIMEOUT_MS\":\"1\"},\"permissions\":{\"allow\":[\"Bash(dotai:*)\"]}}")

	stdout.Reset()
	code = RunWithOptions([]string{"config", "use", "claude", "relay"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Already on relay.\n" {
		t.Fatalf("already stdout = %q, exit = %d", stdout.String(), code)
	}
	backups, _ = filepath.Glob(filepath.Join(home, ".acm", "backups", "switch", "claude", "*", "settings.json"))
	if len(backups) != 1 {
		t.Fatalf("already-active created another backup: %v", backups)
	}

	live := filepath.Join(home, ".claude", "settings.json")
	if err := os.Remove(live); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.relay.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}\n", 0o600)
	makeTestSymlink(t, filepath.Join(home, ".claude", "settings.relay.json"), live)
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "use", "claude", "claude"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || !strings.HasSuffix(stderr.String(), live+" is a symlink or not a regular file. Nothing was changed. Check what it is, replace it with a regular file, then retry.\n") {
		t.Fatalf("symlink exit = %d, stderr = %q, stdout = %q", code, stderr.String(), stdout.String())
	}
	link, err := os.Readlink(live)
	if err != nil || !strings.HasSuffix(link, "settings.relay.json") {
		t.Fatalf("symlink changed: %q %v", link, err)
	}

	canonical := filepath.Join(home, ".acm", "configs", "claude", "work", "settings.json")
	mustWriteFile(t, canonical, "not-json\n", 0o600)
	if err := os.Remove(live); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, live, "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}\n", 0o600)
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "use", "claude", "work"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || !strings.Contains(stderr.String(), "must contain one JSON object. The current config was not changed.") {
		t.Fatalf("json exit = %d, stderr = %q", code, stderr.String())
	}
	assertJSONFile(t, live, "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}")
}

func TestSwitchClaudeDriftedStatusUsesScriptSentence(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	seedSwitchConfigs(t, home)
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"A\":\"custom\"}}\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "status", "claude"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Current config: unknown\n" {
		t.Fatalf("stdout = %q, exit = %d, stderr = %q", stdout.String(), code, stderr.String())
	}
}

func TestSwitchNonTerminalUsageAndInteractiveChoice(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "use", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		IsTerminal: func() bool { return false },
	})
	if code != 2 || !strings.Contains(stderr.String(), "missing <name>") || !strings.Contains(stderr.String(), "acm config use <client> [name]") {
		t.Fatalf("usage exit = %d, stderr = %q", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs")); !os.IsNotExist(err) {
		t.Fatal("non-terminal switch wrote a config")
	}

	home = t.TempDir()
	markInstalled(t, home, "codex", "claude")
	seedSwitchConfigs(t, home)
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "use", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 0 || stdout.String() != "" || !strings.Contains(stderr.String(), "Cancelled. Nothing was changed.") ||
		!strings.Contains(stderr.String(), "  1)  apikey   relay.example") ||
		!strings.Contains(stderr.String(), "  2)  chatgpt  ChatGPT account") ||
		!strings.Contains(stderr.String(), "Switch to which config? Enter cancels. [1/2] ") {
		t.Fatalf("cancel stdout = %q, stderr = %q, exit = %d", stdout.String(), stderr.String(), code)
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "use", "claude"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("2\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 0 {
		t.Fatalf("interactive exit = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "  1)  claude") || !strings.Contains(stderr.String(), "Official Claude account") ||
		!strings.Contains(stderr.String(), "  2)  relay") ||
		!strings.Contains(stderr.String(), "Switch to which config? Enter cancels. [1/2/3] ") ||
		stdout.String() != "Switched to relay (relay.example).\n" {
		t.Fatalf("interactive stdout = %q stderr = %q", stdout.String(), stderr.String())
	}
	assertJSONFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}")
}

func TestListContinuesWhenOneClientFails(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "claude", "relay", "settings.json"), "{\"model\":\"opus\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"model\":\"opus\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "applied", "codex", "journal.json"), "{not json\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "runtime", "codex", "work", "config.toml"), "model = \"gpt-5\"\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "list"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("exit %d stderr %q stdout %q", code, stderr.String(), stdout.String())
	}
	output := stdout.String()
	if !strings.Contains(output, "error:") || !strings.Contains(output, "relay") {
		t.Fatalf("stdout = %q", output)
	}
	if strings.Contains(output, "\n     work\n") || strings.Contains(output, "-> work") {
		t.Fatalf("listed a runtime directory: %q", output)
	}
	if strings.Contains(output, "Old profiles") {
		t.Fatalf("stdout = %q", output)
	}
	got, err := os.ReadFile(filepath.Join(home, ".acm", "runtime", "codex", "work", "config.toml"))
	if err != nil || string(got) != "model = \"gpt-5\"\n" {
		t.Fatalf("legacy runtime changed: %q %v", got, err)
	}
}

func TestSwitchStatusWhenNothingImported(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json.profile.apikey"), "api-auth\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml.profile.apikey"), "api-config\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "status", "codex"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Current config: not imported\n" {
		t.Fatalf("status = %q exit = %d stderr = %q", stdout.String(), code, stderr.String())
	}
	if stderr.String() != "" {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs")); !os.IsNotExist(err) {
		t.Fatal("status wrote a config")
	}
}

func TestSwitchUsageListsSavedAccounts(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "create", "codex", "one", "--api-key-stdin"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-one\n"),
		IsTerminal: func() bool { return false },
	})
	if code != 0 {
		t.Fatalf("create exit = %d, stderr = %q", code, stderr.String())
	}
	stderr.Reset()
	code = RunWithOptions([]string{"config", "use", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		IsTerminal: func() bool { return false },
	})
	if code != 2 || !strings.Contains(stderr.String(), "missing <name>") || !strings.Contains(stderr.String(), "acm config use <client> [name]") {
		t.Fatalf("usage = %q, exit = %d", stderr.String(), code)
	}
}

func TestSwitchUsageErrors(t *testing.T) {
	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "use", "gemini"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || !strings.Contains(stderr.String(), "gemini is not installed") {
		t.Fatalf("missing client exit = %d, stderr = %q", code, stderr.String())
	}
	markInstalled(t, home, "codex")
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "codex", "import"}, &stdout, &stderr, Options{Home: home})
	if code != 2 || !strings.Contains(stderr.String(), "was removed") || !strings.Contains(stderr.String(), "acm config import codex") {
		t.Fatalf("removed form exit = %d, stderr = %q", code, stderr.String())
	}
	stderr.Reset()
	code = RunWithOptions([]string{"config", "create", "gemini"}, &stdout, &stderr, Options{
		Home:       home,
		IsTerminal: func() bool { return false },
	})
	if code != 1 || !strings.Contains(stderr.String(), "gemini is not installed") {
		t.Fatalf("create without client = %q exit %d", stderr.String(), code)
	}
	markInstalled(t, home, "gemini")
	stderr.Reset()
	code = RunWithOptions([]string{"config", "create", "gemini"}, &stdout, &stderr, Options{
		Home:       home,
		IsTerminal: func() bool { return false },
	})
	if code != 2 || strings.Contains(stderr.String(), "config file not found") || !strings.Contains(stderr.String(), "acm config create <client>") {
		t.Fatalf("create usage = %q exit %d", stderr.String(), code)
	}
	stderr.Reset()
	code = RunWithOptions([]string{"config", "use", "codex", "nope"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || stderr.String() != "acm: error: no codex config named \"nope\". Run 'acm config list codex'.\n" {
		t.Fatalf("unknown mode exit = %d, stderr = %q", code, stderr.String())
	}
}

func TestSwitchImportLiveAndCreateAPIAccount(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "gemini", "claude", "codex", "grok")
	mustWriteFile(t, filepath.Join(home, ".gemini", ".env"), "GEMINI_API_KEY=live\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "import", "gemini", "live"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Imported gemini/live.\n" {
		t.Fatalf("import live = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	assertRegularFile(t, filepath.Join(home, ".acm", "configs", "gemini", "live", ".env"), "GEMINI_API_KEY=live\n")
	assertRegularFile(t, filepath.Join(home, ".gemini", ".env"), "GEMINI_API_KEY=live\n")

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "create", "claude", "direct", "--api-key-stdin"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-direct\n"),
		IsTerminal: func() bool { return false },
	})
	if strings.Contains(stdout.String(), "sk-direct") {
		t.Fatalf("exit %d field stdout", code)
	}
	if code != 0 || !strings.Contains(stdout.String(), "Created claude/direct.") {
		t.Fatalf("create = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "claude", "direct", "settings.json"))
	if err != nil || !strings.Contains(string(saved), "sk-direct") || !strings.Contains(string(saved), "ANTHROPIC_API_KEY") {
		t.Fatal("saved claude field mismatch")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Fatal("create wrote a live settings file")
	}
}

func TestSwitchCreatePromptsForAccountFields(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude", "gemini", "grok")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "create", "claude", "relay"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("中转\nhttps://relay.example\nclaude-sonnet\nsk-prompt-secret\n"),
		IsTerminal: func() bool { return true },
	})
	if strings.Contains(stdout.String(), "sk-prompt-secret") {
		t.Fatalf("exit %d field stdout", code)
	}
	if code != 0 {
		t.Fatalf("create = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "Description: ") || !strings.Contains(stderr.String(), "Endpoint: ") || !strings.Contains(stderr.String(), "Model: ") || !strings.Contains(stderr.String(), "API key: ") {
		t.Fatalf("prompts = %q", stderr.String())
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "claude", "relay", "settings.json"))
	if err != nil || !strings.Contains(string(saved), "https://relay.example") || !strings.Contains(string(saved), "claude-sonnet") || !strings.Contains(string(saved), "sk-prompt-secret") || !strings.Contains(string(saved), "ANTHROPIC_AUTH_TOKEN") {
		t.Fatal("saved field mismatch")
	}
	meta, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "claude", "relay", "meta.json"))
	if err != nil || !strings.Contains(string(meta), "中转") {
		t.Fatal("meta field mismatch")
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "create", "gemini", "studio", "--api-key-stdin"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("\nhttps://gemini.example\ngemini-2.5-flash\nsk-gemini-prompt\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 0 || !strings.Contains(stderr.String(), "Endpoint: ") || !strings.Contains(stderr.String(), "Model: ") || !strings.Contains(stderr.String(), "Description: ") {
		t.Fatalf("gemini prompts = %q exit %d stdout %q", stderr.String(), code, stdout.String())
	}
	geminiSaved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "gemini", "studio", "settings.json"))
	if err != nil || !strings.Contains(string(geminiSaved), "gemini-2.5-flash") {
		t.Fatal("gemini settings field mismatch")
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "create", "grok", "build"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("\n\n\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 1 || !strings.Contains(stderr.String(), "Model is required") {
		t.Fatalf("grok prompts = %q exit %d", stderr.String(), code)
	}
}

func TestSwitchClientFirstCreatePromptsForName(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "gemini")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "create", "gemini"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("studio\n\nhttps://gemini.example\ngemini-2.5-flash\nsk-gemini-named\n"),
		IsTerminal: func() bool { return true },
	})
	if strings.Contains(stdout.String(), "sk-gemini-named") {
		t.Fatalf("exit %d field stdout", code)
	}
	if code != 0 || !strings.Contains(stdout.String(), "Created gemini/studio.") {
		t.Fatalf("create = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "Name: ") || !strings.Contains(stderr.String(), "Description: ") || !strings.Contains(stderr.String(), "Endpoint: ") || !strings.Contains(stderr.String(), "Model: ") {
		t.Fatalf("prompts = %q", stderr.String())
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "gemini", "studio", ".env"))
	if err != nil || !strings.Contains(string(saved), "sk-gemini-named") {
		t.Fatal("saved field mismatch")
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "settings.json")); !os.IsNotExist(err) {
		t.Fatal("create wrote a live settings file")
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "create", "gemini"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 0 || !strings.Contains(stderr.String(), "Cancelled. Nothing was changed.") {
		t.Fatalf("empty name = %q exit %d", stderr.String(), code)
	}
}

func TestShowCodexEndpoint(t *testing.T) {
	const top = `openai_base_url = "https://relay.example/v1"`
	for _, tc := range []struct{ name, config, want string }{
		{"default", top, "https://relay.example/v1"},
		{"redacted", `model_provider = "openai"
openai_base_url = "https://relay.example/v1?key=private"`, "https://relay.example/v1?[redacted]"},
		{"custom", top + `
model_provider = "work"
[model_providers.work]
base_url = "https://custom.example/v2"`, "https://custom.example/v2"},
		{"inline provider", top + `
model_provider = 'work'
model_providers.work = { base_url = 'https://custom.example/v1' }`, "https://custom.example/v1"},
		{"no provider URL", top + `
model_provider = "work"`, "https://relay.example/v1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			seedSwitchAccount(t, home, "codex", "work", "", map[string]string{
				"auth.json": `{"OPENAI_API_KEY":"fixture"}`, "config.toml": tc.config,
			})
			code, stdout, stderr := run3(t, home, false, "", "config", "show", "codex", "work")
			if code != 0 || !strings.Contains(strings.Join(strings.Fields(stdout), " "), "Endpoint: "+tc.want) || strings.Contains(stdout+stderr, "private") {
				t.Errorf("show = %d %q %q, want %q", code, stdout, stderr, tc.want)
			}
			code, stdout, stderr = run3(t, home, false, "", "config", "show", "codex", "work", "--json")
			var detail configShowJSON
			if code != 0 || json.Unmarshal([]byte(stdout), &detail) != nil || detail.Endpoint != tc.want || strings.Contains(stdout+stderr, "private") {
				t.Errorf("show --json = %d %q %q, want %q", code, stdout, stderr, tc.want)
			}
		})
	}
}

func TestDescriptionEditRecoversJournal(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	seedSwitchAccount(t, home, "claude", "work", "original", map[string]string{"settings.json": `{"model":"test"}`})
	if code, _, stderr := run3(t, home, false, "", "config", "use", "claude", "work"); code != 0 {
		t.Fatalf("use = %d %q", code, stderr)
	}
	journal := filepath.Join(home, ".acm", "applied", "claude", "journal.json")
	configs := filepath.Join(home, ".acm", "configs", "claude")
	meta := filepath.Join(configs, "work", "meta.json")
	before := mustReadCLI(t, meta)
	mustWriteFile(t, journal, "{", 0o600)
	code, _, stderr := run3(t, home, false, "", "config", "edit", "claude", "work", "--description", "updated")
	if code != 1 || !strings.Contains(stderr, "cannot read switch journal") {
		t.Errorf("edit with broken journal = %d %q", code, stderr)
	}
	if !bytes.Equal(mustReadCLI(t, meta), before) || string(mustReadCLI(t, journal)) != "{" {
		t.Error("edit changed metadata or the broken journal")
	}
	mustWriteFile(t, journal, `{"renameFrom":"work","renameTo":"new","current":true}`, 0o600)
	code, _, stderr = run3(t, home, false, "", "config", "edit", "claude", "new", "--description", "renamed")
	if code != 0 {
		t.Fatalf("edit with pending rename = %d %q", code, stderr)
	}
	assertJSONFile(t, filepath.Join(configs, "new", "meta.json"), `{"description":"renamed"}`)
	if _, err := os.Stat(journal); !os.IsNotExist(err) {
		t.Fatalf("journal after rename = %v", err)
	}
}

func TestSwitchShowAndEditCommands(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "gemini")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "show"}, &stdout, &stderr, Options{Home: home})
	if code != 2 || !strings.Contains(stderr.String(), "acm config show <client> <name>") {
		t.Fatalf("show usage = %q exit %d", stderr.String(), code)
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "create", "gemini", "studio", "--api-key-stdin"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-edit-secret\n"),
		IsTerminal: func() bool { return false },
	})
	if code != 0 {
		t.Fatalf("create = %q %q", stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "show", "gemini", "studio"}, &stdout, &stderr, Options{Home: home})
	if strings.Contains(stdout.String(), "sk-edit-secret") {
		t.Fatalf("exit %d field stdout", code)
	}
	if code != 0 || !strings.Contains(stdout.String(), "Key:      set") {
		t.Fatalf("show = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "edit", "gemini", "studio", "--api-key-stdin"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-next-secret\n"),
		IsTerminal: func() bool { return false },
	})
	if strings.Contains(stdout.String(), "sk-next-secret") {
		t.Fatalf("exit %d field stdout", code)
	}
	if code != 0 || !strings.Contains(stdout.String(), "Updated gemini/studio.") {
		t.Fatalf("edit = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "gemini", "studio", ".env"))
	if err != nil || !strings.Contains(string(saved), "sk-next-secret") || strings.Contains(string(saved), "sk-edit-secret") {
		t.Fatal("edited env field mismatch")
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini")); !os.IsNotExist(err) {
		t.Fatal("edit wrote a live gemini directory")
	}
}

func TestSwitchMoveCommand(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"saved\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk\"}\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "import", "codex", "work", "--description", "Kept"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatal(stderr.String())
	}
	stdout.Reset()
	code = RunWithOptions([]string{"config", "use", "codex", "work"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatal(stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "rename", "codex", "work", "desk"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Renamed codex/work to desk.\n" || stderr.String() != "" {
		t.Fatalf("mv = %d %q %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "rename", "codex", "desk", "work"}, &stdout, &stderr, Options{Home: home})
	if code != 2 || !strings.Contains(stderr.String(), "was removed") {
		t.Fatalf("rename = %d %q", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "codex", "desk")); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyDriftRefusesNonInteractiveSwitch(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	const saved = "model = \"gpt-test-a\"\nmodel_reasoning_effort = \"xhigh\"\n"
	const live = "model = \"gpt-test-b\"\nmodel_reasoning_effort = \"high\"\n"
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), saved, 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-old\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "config.toml"), "model = \"gpt-5\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-chat\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), live, 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-old\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "active.json"), "{\"codex\":\"apikey\"}\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "use", "codex", "chatgpt"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader(""),
		IsTerminal: func() bool { return false },
	})
	if code != 2 || stdout.String() != "" || !strings.Contains(stderr.String(), "--save or --discard") {
		t.Fatalf("switch = %d %q %q", code, stdout.String(), stderr.String())
	}
	if got, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml")); err != nil || string(got) != live {
		t.Fatalf("config.toml = %q %v", got, err)
	}
}

func TestSwitchHelpListsCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"help"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "acm config list") || strings.Contains(stdout.String(), "acm switch") {
		t.Fatalf("help = %q", stdout.String())
	}
	code = Run([]string{"config", "field", "-h"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "acm config field add") || !strings.Contains(stdout.String(), "acm config field remove") {
		t.Fatalf("field help = %q", stdout.String())
	}
}

func TestSwitchDiscardWithoutChangesNeedsNoConfirmation(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	seedSwitchConfigs(t, home)
	if code, _, stderr := run3(t, home, false, "", "config", "use", "codex", "apikey"); code != 0 {
		t.Fatal(stderr)
	}
	code, stdout, stderr := run3(t, home, false, "", "config", "discard", "codex")
	if code != 0 || stdout != "Nothing to discard.\n" || stderr != "" {
		t.Fatalf("discard = %d %q %q", code, stdout, stderr)
	}
}

func TestSwitchRestoreWithoutAppliedRecord(t *testing.T) {
	for _, scenario := range []string{"missing", "corrupt", "empty name", "never applied"} {
		t.Run(scenario, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, ".claude", "settings.json")
			const edited = "{\"model\":\"edited\"}\n"
			mustWriteFile(t, live, edited, 0o600)
			args := []string{"config", "discard", "claude", "--yes"}
			if scenario != "never applied" {
				mustWriteFile(t, filepath.Join(home, ".acm", "configs", "claude", "a", "settings.json"), "{\"model\":\"saved\"}\n", 0o600)
				mustWriteFile(t, filepath.Join(home, ".acm", "active.json"), "{\"claude\":\"a\"}\n", 0o600)
				applied := filepath.Join(home, ".acm", "applied", "claude")
				mustWriteFile(t, filepath.Join(applied, "name"), "a\n", 0o600)
				switch scenario {
				case "corrupt":
					mustWriteFile(t, filepath.Join(applied, "stack.json"), "{", 0o600)
				case "empty name":
					mustWriteFile(t, filepath.Join(applied, "stack.json"), `{"name":"","covered":{},"seen":{}}`, 0o600)
				}
			}
			var stdout, stderr bytes.Buffer
			code := RunWithOptions(args, &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader("y\n")})
			if scenario == "missing" {
				// No stack.json next to a name is a pre-stack install. A live
				// account field that differs from the saved config is an
				// unsaved edit, and confirming restore puts the saved value back.
				if code != 0 || !strings.Contains(stdout.String(), "Discarded changes to claude/a.") {
					t.Errorf("restore exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
				}
				assertRegularFile(t, live, "{\"model\":\"saved\"}\n")
				return
			}
			if code != 1 || !strings.Contains(stderr.String(), "no record of the last applied values") {
				t.Errorf("restore exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
			}
			assertRegularFile(t, live, edited)
		})
	}
}

func TestSwitchPromptWarnsOnceAboutMissingCredentialKeys(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	seedSwitchConfigs(t, home)
	if code, _, stderr := run3(t, home, false, "", "config", "use", "codex", "apikey"); code != 0 {
		t.Fatal(stderr)
	}
	live := filepath.Join(home, ".codex", "auth.json")
	const edited = `{"other":"replacement-secret"}`
	mustWriteFile(t, live, edited, 0o600)
	const warning = "auth.json is replaced as a whole file. Fields the live copy is missing will be dropped from the current config."
	for _, target := range []string{"apikey", "chatgpt"} {
		code, stdout, stderr := run3(t, home, true, "\n", "config", "use", "codex", target)
		if code != 0 || stdout != "" || strings.Count(stderr, warning) != 1 || !strings.Contains(stderr, "Save, discard, or cancel?") || strings.Contains(stderr, "replacement-secret") {
			t.Errorf("switch to %s = %d %q %q", target, code, stdout, stderr)
		}
		assertRegularFile(t, live, edited)
	}
	code, stdout, stderr := run3(t, home, false, "", "config", "diff", "codex")
	if code != 0 || stderr != "acm: warning: "+warning+"\n" || strings.Contains(stdout, warning) || strings.Contains(stdout, "replacement-secret") {
		t.Errorf("diff = %d %q %q", code, stdout, stderr)
	}
	code, stdout, stderr = run3(t, home, false, "", "config", "diff", "codex", "--json")
	var result diffListJSON
	if code != 0 || stderr != "" || strings.Contains(stdout, "replacement-secret") || json.Unmarshal([]byte(stdout), &result) != nil ||
		len(result.Clients) != 1 || len(result.Clients[0].Warnings) != 1 || result.Clients[0].Warnings[0] != "note: "+warning {
		t.Errorf("diff --json = %d %q %q", code, stdout, stderr)
	}
}

func TestSwitchSaveWarnsAboutReplacingAuthFiles(t *testing.T) {
	for _, scenario := range []struct{ client, file, settings string }{
		{"codex", "auth.json", "config.toml"},
		{"grok", "auth.json", "config.toml"},
		{"gemini", "oauth_creds.json", "settings.json"},
	} {
		t.Run(scenario.client, func(t *testing.T) {
			home := t.TempDir()
			markInstalled(t, home, scenario.client)
			configs := filepath.Join(home, ".acm", "configs", scenario.client)
			saved := filepath.Join(configs, "a", scenario.file)
			live := filepath.Join(home, "."+scenario.client, scenario.file)
			const before = "{\"tokens\":{\"access_token\":\"original\",\"refresh_token\":\"never-print-this\"}}\n"
			const after = "{\"tokens\":{\"access_token\":\"replacement-secret\"}}\n"
			content := "model = \"saved\"\n"
			if scenario.client == "gemini" {
				content = "{\"model\":{\"name\":\"saved\"}}\n"
			}
			for _, name := range []string{"a", "b"} {
				mustWriteFile(t, filepath.Join(configs, name, scenario.settings), content, 0o600)
				mustWriteFile(t, filepath.Join(configs, name, scenario.file), before, 0o600)
			}
			var stdout, stderr bytes.Buffer
			run := func(stdin string, args ...string) int {
				stdout.Reset()
				stderr.Reset()
				return RunWithOptions(rewriteLegacySwitch(args), &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return true }})
			}
			if code := run("", scenario.client, "a"); code != 0 {
				t.Fatalf("switch exit = %d, stderr = %q", code, stderr.String())
			}
			mustWriteFile(t, live, after, 0o600)
			checkWarning := func(output string) {
				t.Helper()
				if !strings.Contains(output, scenario.file+" is replaced as a whole file") || strings.Contains(output, "never-print-this") || strings.Contains(output, "replacement-secret") {
					t.Errorf("auth warning = %q", output)
				}
			}
			if code := run("", "diff", scenario.client, "a"); code != 0 {
				t.Fatal(stderr.String())
			}
			checkWarning(stderr.String())
			if code := run("\n", "apply", scenario.client, "a"); code != 0 {
				t.Fatal(stderr.String())
			}
			checkWarning(stderr.String())
			assertRegularFile(t, saved, before)
			if code := run("\n", scenario.client, "b"); code != 0 {
				t.Fatal(stderr.String())
			}
			checkWarning(stderr.String())
			assertRegularFile(t, saved, before)
			if code := run("y\n", "apply", scenario.client, "a"); code != 0 {
				t.Fatal(stderr.String())
			}
			checkWarning(stderr.String())
			assertRegularFile(t, saved, after)
		})
	}
}

func TestSwitchAddAndRemoveConfig(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), `{"token":"proxy-auth"}`, 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = 'proxy-config'\n", 0o600)
	liveAuth := filepath.Join(home, ".codex", "auth.json")
	before, err := os.ReadFile(liveAuth)
	if err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "import", "codex", "proxy", "--description", "another API"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Imported codex/proxy.\n" {
		t.Fatalf("add exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
	after, err := os.ReadFile(liveAuth)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("add changed live auth: %q %v", after, err)
	}
	assertRegularFile(t, filepath.Join(home, ".acm", "configs", "codex", "proxy", "auth.json"), `{"token":"proxy-auth"}`)

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "import", "codex", "proxy"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || stderr.String() != "acm: error: a codex config named \"proxy\" already exists. Nothing was changed. Choose another name, or run 'acm config remove codex proxy' first.\n" {
		t.Fatalf("duplicate exit = %d, stderr = %q", code, stderr.String())
	}
	assertRegularFile(t, filepath.Join(home, ".acm", "configs", "codex", "proxy", "auth.json"), `{"token":"proxy-auth"}`)

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "use", "codex", "proxy"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || !strings.Contains(stdout.String(), "Switched to proxy") {
		t.Fatalf("switch added config stdout = %q, exit = %d, stderr = %q", stdout.String(), code, stderr.String())
	}

	source := t.TempDir()
	mustWriteFile(t, filepath.Join(source, "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://fourth\"}}\n", 0o600)
	stdout.Reset()
	code = RunWithOptions([]string{"config", "import", "claude", "fourth", "--from", source, "--description", "fourth API"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Imported claude/fourth.\n" {
		t.Fatalf("add from dir exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://custom\"}}\n", 0o600)
	stdout.Reset()
	code = RunWithOptions([]string{"config", "status", "claude"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Current config: unknown\n" {
		t.Fatalf("count stdout = %q, exit = %d", stdout.String(), code)
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "remove", "codex", "proxy"}, &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader("y\n"), IsTerminal: func() bool { return false }})
	if code != 2 || stdout.String() != "" || !strings.Contains(stderr.String(), "--yes") {
		t.Fatalf("rm current without --yes = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "remove", "codex", "proxy", "--yes"}, &stdout, &stderr, Options{Home: home})
	kept := filepath.Join(home, ".acm", "backups", "configs", "codex", "proxy")
	if code != 0 || !strings.HasPrefix(stdout.String(), "Removed codex/proxy. The config is kept in "+kept+string(os.PathSeparator)) {
		t.Fatalf("rm exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "codex", "proxy")); !os.IsNotExist(err) {
		t.Fatal("removed config directory still exists")
	}
	backup := strings.TrimSuffix(strings.TrimPrefix(stdout.String(), "Removed codex/proxy. The config is kept in "), ".\n")
	if !strings.HasSuffix(backup, "-removed") {
		t.Fatalf("backup = %q", backup)
	}
	assertRegularFile(t, filepath.Join(backup, "auth.json"), `{"token":"proxy-auth"}`)
	assertRegularFile(t, liveAuth, `{"token":"proxy-auth"}`)
	if _, err := os.Stat(filepath.Join(home, ".acm", "active.json")); !os.IsNotExist(err) {
		t.Fatalf("active.json was written: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "remove", "codex", "proxy"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || !strings.Contains(stderr.String(), "no codex config named \"proxy\"") {
		t.Fatalf("missing rm exit = %d, stderr = %q", code, stderr.String())
	}
	code = RunWithOptions([]string{"config", "import", "codex", "status"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("former verb name exit = %d, stderr = %q", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "codex", "status")); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchDiffApplyAndConflictConfirm(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"saved\"\nsandbox_mode = \"read-only\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{}", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), "model = \"saved\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "auth.json"), "{}", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "meta.json"), "{}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "other", "config.toml"), "model = \"other\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "other", "auth.json"), "{}", 0o600)

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "diff"}, &stdout, &stderr, Options{Home: home, IsTerminal: func() bool { return false }})
	if code != 0 || stdout.String() != "No current configs to compare.\n" || stderr.String() != "" {
		t.Fatalf("diff guess exit = %d stdout = %q stderr = %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "use", "codex", "apikey"}, &stdout, &stderr, Options{Home: home, IsTerminal: func() bool { return false }})
	if code != 0 {
		t.Fatalf("switch exit = %d stderr = %q", code, stderr.String())
	}
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"live\"\nsandbox_mode = \"workspace-write\"\n", 0o600)
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "use", "codex", "apikey"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 0 || stdout.String() != "" || !strings.Contains(stderr.String(), "codex/apikey has unsaved changes.") || !strings.Contains(stderr.String(), "saved -> live") || !strings.Contains(stderr.String(), "Base changes:") || !strings.Contains(stderr.String(), "Save, discard, or cancel? [s/d/C] ") || !strings.HasSuffix(stderr.String(), "Cancelled. Nothing was changed.\n") {
		t.Fatalf("review prompt = %d %q %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "save", "codex", "--to", "config", "--yes"}, &stdout, &stderr, Options{
		Home:       home,
		IsTerminal: func() bool { return false },
	})
	if code != 0 || !strings.Contains(stdout.String(), "Saved codex/apikey.") {
		t.Fatalf("apply = %q stderr = %q", stdout.String(), stderr.String())
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"))
	if err != nil || strings.Contains(string(saved), "sandbox_mode") || !strings.Contains(string(saved), "live") {
		t.Fatal("apply stored an untracked key")
	}
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"dirty\"\nsandbox_mode = \"workspace-write\"\n", 0o600)
	stdout.Reset()
	stderr.Reset()
	for _, answer := range []string{"\n", "n\n", "x\n"} {
		stdout.Reset()
		stderr.Reset()
		code = RunWithOptions([]string{"config", "use", "codex", "other"}, &stdout, &stderr, Options{
			Home:       home,
			Stdin:      strings.NewReader(answer),
			IsTerminal: func() bool { return true },
		})
		if code != 0 || stdout.String() != "" || !strings.HasSuffix(stderr.String(), "[s/d/C] Cancelled. Nothing was changed.\n") {
			t.Fatalf("switch away answer %q = %d %q %q", answer, code, stdout.String(), stderr.String())
		}
	}
	got, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(got), "model = \"dirty\"") {
		t.Fatal("cancelled conflict wrote the live file")
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "use", "codex", "other", "--discard"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader(""),
		IsTerminal: func() bool { return false },
	})
	if code != 0 || !strings.Contains(stdout.String(), "Switched to other") {
		t.Fatalf("conflict take = %q stderr = %q", stdout.String(), stderr.String())
	}
}

func rewriteLegacySwitch(args []string) []string {
	if len(args) == 0 {
		return []string{"config", "status"}
	}
	switch args[0] {
	case "diff":
		if len(args) >= 2 {
			return []string{"config", "diff", args[1]}
		}
		return []string{"config", "diff"}
	case "apply":
		if len(args) >= 2 {
			return []string{"config", "save", args[1]}
		}
		return []string{"config", "save"}
	case "restore":
		if len(args) >= 2 {
			return []string{"config", "discard", args[1]}
		}
		return []string{"config", "discard"}
	case "edit":
		return append([]string{"config", "edit"}, args[1:]...)
	default:
		return append([]string{"config", "use"}, args...)
	}
}

func markInstalled(t *testing.T, home string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		link := filepath.Join(home, ".acm", "clients", id, "current")
		if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(link)
		makeTestSymlink(t, "1.0.0", link)
	}
}

func seedSwitchConfigs(t *testing.T, home string) {
	t.Helper()
	seedSwitchAccount(t, home, "codex", "apikey", "relay.example", map[string]string{
		"auth.json":   `{"token":"api-auth"}`,
		"config.toml": "model = 'api-config'\n",
	})
	seedSwitchAccount(t, home, "codex", "chatgpt", "ChatGPT account", map[string]string{
		"auth.json":   `{"token":"chat-auth"}`,
		"config.toml": "model = 'chat-config'\n",
	})
	seedSwitchAccount(t, home, "claude", "claude", "Official Claude account", map[string]string{
		"settings.json": "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://claude.example\"}}\n",
	})
	seedSwitchAccount(t, home, "claude", "relay", "relay.example", map[string]string{
		"settings.json": "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}\n",
	})
	seedSwitchAccount(t, home, "claude", "work", "example provider", map[string]string{
		"settings.json": "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://work.example\"}}\n",
	})
}

func seedSwitchAccount(t *testing.T, home, client, name, description string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(home, ".acm", "configs", client, name)
	for file, body := range files {
		mustWriteFile(t, filepath.Join(dir, file), body, 0o600)
	}
	if description == "" {
		return
	}
	payload, err := json.Marshal(map[string]string{"description": description})
	if err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(dir, "meta.json"), string(payload)+"\n", 0o600)
}

func assertJSONFile(t *testing.T, path, want string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		t.Fatalf("%s is not a regular file", path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var left, right any
	if err := json.Unmarshal(got, &left); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &right); err != nil {
		t.Fatal(err)
	}
	var fields []string
	jsonDiffFields(left, right, "", &fields)
	if len(fields) > 0 {
		t.Fatalf("%s fields mismatch: %s", path, strings.Join(fields, ", "))
	}
}

func jsonDiffFields(left, right any, prefix string, out *[]string) {
	name := prefix
	if name == "" {
		name = "root"
	}
	switch got := left.(type) {
	case map[string]any:
		want, ok := right.(map[string]any)
		if !ok {
			*out = append(*out, name)
			return
		}
		seen := map[string]bool{}
		for key, value := range got {
			seen[key] = true
			next := key
			if prefix != "" {
				next = prefix + "." + key
			}
			jsonDiffFields(value, want[key], next, out)
		}
		for key := range want {
			if seen[key] {
				continue
			}
			next := key
			if prefix != "" {
				next = prefix + "." + key
			}
			*out = append(*out, next)
		}
	case []any:
		want, ok := right.([]any)
		if !ok || len(got) != len(want) {
			*out = append(*out, name)
			return
		}
		for i := range got {
			jsonDiffFields(got[i], want[i], fmt.Sprintf("%s[%d]", name, i), out)
		}
	default:
		if fmt.Sprint(left) != fmt.Sprint(right) {
			*out = append(*out, name)
		}
	}
}

func assertRegularFile(t *testing.T, path, want string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		t.Fatalf("%s is not a regular file: %v", path, info.Mode())
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s content mismatch", path)
	}
}

func assertActive(t *testing.T, home, client, name string) {
	t.Helper()
	status, err := core.SwitchStatusOf(home, client)
	if err != nil || status.State != core.StateCurrent || status.Name != name {
		t.Fatalf("%s status = %+v, %v", client, status, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "active.json")); !os.IsNotExist(err) {
		t.Fatalf("active.json was written: %v", err)
	}
}

func TestListStaysOverviewAndDiffReadsLikeValues(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"gpt-test-a\"\nmodel_reasoning_effort = \"high\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-test-old\"}\n", 0o600)
	config := filepath.Join(home, ".acm", "configs", "codex", "apikey")
	mustWriteFile(t, filepath.Join(config, "config.toml"), "model = \"gpt-test-a\"\nmodel_reasoning_effort = \"high\"\n", 0o600)
	mustWriteFile(t, filepath.Join(config, "auth.json"), "{\"OPENAI_API_KEY\":\"sk-test-old\"}\n", 0o600)
	runExit := func(want int, stdin string, args ...string) (string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(args, &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return stdin != "" }})
		if code != want {
			t.Fatalf("%v exit %d stderr %q", args, code, stderr.String())
		}
		return stdout.String(), stderr.String()
	}
	run := func(stdin string, args ...string) (string, string) {
		t.Helper()
		return runExit(0, stdin, args...)
	}
	run("", "config", "use", "codex", "apikey")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"gpt-test-b\"\nmodel_reasoning_effort = \"xhigh\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-test-new\"}\n", 0o600)

	list, _ := run("", "config", "list", "codex")
	if list != "codex  (edited)\n  -> apikey\n" {
		t.Fatalf("list = %q", list)
	}
	diff, _ := run("", "config", "diff", "codex")
	wantDiff := "Current config changes:\n" +
		"  auth.json         changed\n" +
		"  model             gpt-test-a -> gpt-test-b\n" +
		"  reasoning effort  high -> xhigh\n" +
		"Base changes:\n" +
		"  (none)\n"
	if diff != wantDiff {
		t.Fatalf("diff =\n%s\nwant\n%s", diff, wantDiff)
	}
	applyOut, apply := runExit(0, "\n", "config", "save", "codex")
	if applyOut != "" || apply != wantDiff+"Save these changes into codex/apikey? [y/N] Cancelled. Nothing was changed.\n" {
		t.Fatalf("apply preview =\n%s", apply)
	}
	restoreOut, restore := runExit(0, "\n", "config", "discard", "codex")
	wantRestore := "Restore codex/apikey. These live changes will be discarded (current value -> restored):\n" +
		"  auth.json         changed\n" +
		"  model             gpt-test-b -> gpt-test-a\n" +
		"  reasoning effort  xhigh -> high\n" +
		"The live files are backed up first.\n" +
		"Discard these changes? [y/N] Cancelled. Nothing was changed.\n"
	if restoreOut != "" || restore != wantRestore {
		t.Fatalf("restore preview =\n%s\nwant\n%s", restore, wantRestore)
	}
	for _, out := range []string{list, diff, apply, restore} {
		if strings.Contains(out, "sk-test") || strings.Contains(out, " = ") {
			t.Fatalf("output leaked a secret or raw TOML: %q", out)
		}
	}
}

func TestSwitchApplyOffersNoAdoptionForCodexClientState(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{}", 0o600)
	codex := filepath.Join(home, ".acm", "configs", "codex", "apikey")
	mustWriteFile(t, filepath.Join(codex, "config.toml"), "model = \"a\"\n", 0o600)
	mustWriteFile(t, filepath.Join(codex, "auth.json"), "{}", 0o600)
	run := func(stdin string, args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(args, &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return false }})
		return code, stdout.String(), stderr.String()
	}
	if code, _, stderr := run("", "config", "use", "codex", "apikey"); code != 0 {
		t.Fatalf("switch codex stderr %q", stderr)
	}
	state := "model = \"a\"\n\n[projects.\"/a\"]\ntrust_level = \"trusted\"\n\n[tui]\nshow_tooltips = false\n"
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), state, 0o600)
	want := "No unsaved changes.\n"
	code, stdout, stderr := run("", "config", "diff", "codex")
	if code != 0 || stdout != want || stderr != "" {
		t.Fatalf("diff = %d %q %q", code, stdout, stderr)
	}
	code, stdout, stderr = run("", "config", "save", "codex")
	if code != 0 || stdout != "Nothing to save.\n" || stderr != "" {
		t.Fatalf("apply = %d %q %q", code, stdout, stderr)
	}
	saved, err := os.ReadFile(filepath.Join(codex, "config.toml"))
	if err != nil || string(saved) != "model = \"a\"\n" {
		t.Fatalf("apply touched the saved config: %q", saved)
	}
	live, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || string(live) != state {
		t.Fatalf("apply touched the live file: %q", live)
	}
}

func TestSwitchApplyOffersOnlyChangedGroupsAndClaudeLabelsCarrySource(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{}", 0o600)
	codex := filepath.Join(home, ".acm", "configs", "codex", "apikey")
	mustWriteFile(t, filepath.Join(codex, "config.toml"), "model = \"a\"\n", 0o600)
	mustWriteFile(t, filepath.Join(codex, "auth.json"), "{}", 0o600)
	claude := filepath.Join(home, ".acm", "configs", "claude", "work")
	mustWriteFile(t, filepath.Join(claude, "settings.json"), "{\"model\":\"opus\",\"env\":{\"ANTHROPIC_MODEL\":\"relay-a\"}}\n", 0o600)
	run := func(stdin string, args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(args, &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return stdin != "" }})
		return code, stdout.String(), stderr.String()
	}
	if code, _, stderr := run("", "config", "use", "codex", "apikey"); code != 0 {
		t.Fatalf("switch codex stderr %q", stderr)
	}

	code, stdout, stderr := run("\n", "config", "save", "codex")
	if code != 0 || stdout != "Nothing to save.\n" || stderr != "" {
		t.Fatalf("clean apply = %d %q %q", code, stdout, stderr)
	}

	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\nsandbox_mode = \"workspace-write\"\n", 0o600)
	wantUntracked := "Current config changes:\n  (none)\nBase changes:\n  sandbox  (none) -> workspace-write\n"
	for _, answer := range []string{"n\n", "c\n", "2\n"} {
		code, stdout, stderr = run(answer, "config", "save", "codex")
		if code != 0 || stdout != "" || stderr != wantUntracked+"Save these changes into the base? [y/N] Cancelled. Nothing was changed.\n" {
			t.Fatalf("answer %q = %d %q %q", answer, code, stdout, stderr)
		}
	}
	code, stdout, stderr = run("y\n", "config", "save", "codex")
	if code != 0 || stdout != "Saved the base.\n" {
		t.Fatalf("untracked apply = %d %q %q", code, stdout, stderr)
	}
	saved, err := os.ReadFile(filepath.Join(codex, "config.toml"))
	if err != nil || strings.Contains(string(saved), "sandbox_mode") {
		t.Fatalf("base change was saved into the config: %q", saved)
	}

	if code, _, stderr := run("", "config", "use", "claude", "work"); code != 0 {
		t.Fatalf("switch claude stderr %q", stderr)
	}
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"model\":\"sonnet\",\"env\":{\"ANTHROPIC_MODEL\":\"relay-b\"}}\n", 0o600)
	code, stdout, stderr = run("", "config", "diff", "claude")
	wantClaude := "Current config changes:\n" +
		"  model (env)       relay-a -> relay-b\n" +
		"  model (settings)  opus -> sonnet\n" +
		"Base changes:\n" +
		"  (none)\n"
	if code != 0 || stdout != wantClaude {
		t.Fatalf("claude diff = %d\n%s\nwant\n%s\nstderr %q", code, stdout, wantClaude, stderr)
	}
	code, stdout, stderr = run("\n", "config", "discard", "claude")
	wantRestore := "Restore claude/work. These live changes will be discarded (current value -> restored):\n" +
		"  model (env)       relay-b -> relay-a\n" +
		"  model (settings)  sonnet -> opus\n" +
		"The live files are backed up first.\n" +
		"Discard these changes? [y/N] Cancelled. Nothing was changed.\n"
	if code != 0 || stdout != "" || stderr != wantRestore {
		t.Fatalf("claude restore = %d\n%s\nwant\n%s", code, stdout, wantRestore)
	}
}

func TestSwitchCancelExitsZero(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	live := filepath.Join(home, ".claude", "settings.json")
	configs := filepath.Join(home, ".acm", "configs", "claude")
	mustWriteFile(t, live, "{\"theme\":\"dark\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(configs, "a", "settings.json"), "{\"model\":\"ma\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(configs, "b", "settings.json"), "{\"model\":\"mb\"}\n", 0o600)
	tty := true
	run := func(stdin string, args ...string) (int, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(rewriteLegacySwitch(args), &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return tty }})
		return code, stdout.String() + stderr.String()
	}
	if code, out := run("", "claude", "a"); code != 0 {
		t.Fatalf("switch = %d %q", code, out)
	}
	edited := "{\"theme\":\"dark\",\"model\":\"edited\"}\n"
	mustWriteFile(t, live, edited, 0o600)
	for _, c := range []struct {
		name  string
		stdin string
		args  []string
	}{
		{"switch without input", "", []string{"claude", "b"}},
		{"switch cancelled", "\n", []string{"claude", "b"}},
		{"switch n", "n\n", []string{"claude", "b"}},
		{"apply cancelled", "\n", []string{"apply", "claude"}},
		{"apply n", "n\n", []string{"apply", "claude"}},
		{"restore cancelled", "\n", []string{"restore", "claude"}},
		{"restore n", "n\n", []string{"restore", "claude"}},
		{"edit conflict cancelled", "\n", []string{"edit", "claude", "a", "--model", "new"}},
		{"edit conflict n", "n\n", []string{"edit", "claude", "a", "--model", "new"}},
		{"edit conflict kept live", "k\n", []string{"edit", "claude", "a", "--model", "new"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, out := run(c.stdin, c.args...)
			wantCode := 0
			if c.stdin == "k\n" {
				wantCode = 1
			}
			if code != wantCode || (!strings.Contains(out, "Nothing was changed") && !strings.Contains(out, "did not apply")) {
				t.Fatalf("exit = %d, output = %q", code, out)
			}
			assertRegularFile(t, live, edited)
		})
	}
	// Without a terminal, a prompt is never read from stdin: the command
	// exits 2 and names the flag that answers it.
	tty = false
	for _, c := range []struct {
		name string
		flag string
		args []string
	}{
		{"switch", "--save or --discard", []string{"claude", "b"}},
		{"apply", "--to config", []string{"apply", "claude"}},
		{"restore", "--yes", []string{"restore", "claude"}},
		{"edit conflict", "--keep-live or --take-config", []string{"edit", "claude", "a", "--model", "new"}},
	} {
		t.Run("pipe "+c.name, func(t *testing.T) {
			code, out := run("y\ns\nt\n", c.args...)
			if code != 2 || !strings.Contains(out, c.flag) || strings.Contains(out, "[") {
				t.Fatalf("exit = %d, output = %q", code, out)
			}
			assertRegularFile(t, live, edited)
		})
	}
}
