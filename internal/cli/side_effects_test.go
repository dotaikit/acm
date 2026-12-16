package cli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"acm/internal/core"
)

// run3 runs one command. tty sets whether acm may prompt.
func run3(t *testing.T, home string, tty bool, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := RunWithOptions(args, &stdout, &stderr, Options{
		Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return tty },
		Client: stubRuntime(),
	})
	return code, stdout.String(), stderr.String()
}

func switchBackups(t *testing.T, home, client string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(home, ".acm", "backups", "switch", client))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// TestSwitchBacksUpOnlyWhatTheRecordCannotRebuild covers the backup policy:
// the first switch (no record) and a discard over live edits back up; a
// switch over live files that match the record does not.
func TestSwitchBacksUpOnlyWhatTheRecordCannotRebuild(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	seedSwitchConfigs(t, home)
	live := filepath.Join(home, ".claude", "settings.json")
	mustWriteFile(t, live, "{\"theme\":\"dark\"}\n", 0o600)

	code, stdout, stderr := run3(t, home, false, "", "config", "use", "claude", "relay")
	if code != 0 || !strings.HasPrefix(stderr, "acm: note: backed up to ") || strings.Contains(stdout, "backed up") {
		t.Fatalf("first switch = %d %q %q", code, stdout, stderr)
	}
	if got := len(switchBackups(t, home, "claude")); got != 1 {
		t.Fatalf("first switch backups = %d", got)
	}

	// The live files match the record: no backup, no line.
	code, stdout, stderr = run3(t, home, false, "", "config", "use", "claude", "work")
	if code != 0 || strings.Contains(stderr, "backed up") || strings.Contains(stdout, "backed up") {
		t.Fatalf("matching switch = %d %q %q", code, stdout, stderr)
	}
	if got := len(switchBackups(t, home, "claude")); got != 1 {
		t.Fatalf("matching switch wrote a backup: %d", got)
	}

	// Discarding live edits backs them up.
	mustWriteFile(t, live, strings.Replace(string(mustReadCLI(t, live)), "dark", "light", 1), 0o600)
	code, stdout, stderr = run3(t, home, false, "", "config", "discard", "claude", "--yes")
	if code != 0 || !strings.HasPrefix(stderr, "acm: note: backed up to ") {
		t.Fatalf("discard = %d %q %q", code, stdout, stderr)
	}
	if got := len(switchBackups(t, home, "claude")); got != 2 {
		t.Fatalf("discard backups = %d", got)
	}

	// Switching away with --discard backs the edits up once; the switch
	// itself then matches the record.
	mustWriteFile(t, live, strings.Replace(string(mustReadCLI(t, live)), "dark", "light", 1), 0o600)
	code, _, stderr = run3(t, home, false, "", "config", "use", "claude", "relay", "--discard")
	if code != 0 || strings.Count(stderr, "acm: note: backed up to ") != 1 {
		t.Fatalf("discard and switch = %d %q", code, stderr)
	}
	if got := len(switchBackups(t, home, "claude")); got != 3 {
		t.Fatalf("discard and switch backups = %d", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "backups")); !os.IsNotExist(err) {
		t.Fatalf("a backup was written into ~/.claude: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "active.json")); !os.IsNotExist(err) {
		t.Fatalf("active.json was written: %v", err)
	}
}

func TestNamedConfigListLeavesOtherClientUntouched(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	for _, args := range [][]string{{"config", "list", "codex"}, {"config", "list", "codex", "--json"}} {
		if code, _, stderr := run3(t, home, false, "", args...); code != 0 {
			t.Fatalf("%v = %d %q", args, code, stderr)
		}
		// Reading an installed client's status creates its lock directory.
		if _, err := os.Stat(filepath.Join(home, ".acm", "applied", "claude")); !os.IsNotExist(err) {
			t.Fatalf("%v touched Claude state: %v", args, err)
		}
	}
}

func TestStatusSkipsBackupForRejectedGrokRefresh(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "grok")
	live := filepath.Join(home, ".grok", "auth.json")
	mustWriteFile(t, live, `{"user_id":"base"}`, 0o600)
	src := t.TempDir()
	mustWriteFile(t, filepath.Join(src, "auth.json"), `{"user_id":"one","token":"t1"}`, 0o600)
	if code, _, stderr := run3(t, home, false, "", "config", "import", "grok", "work", "--from", src); code != 0 {
		t.Fatalf("import = %d %q", code, stderr)
	}
	if code, _, stderr := run3(t, home, false, "", "config", "use", "grok", "work"); code != 0 {
		t.Fatalf("use = %d %q", code, stderr)
	}
	before := switchBackups(t, home, "grok")
	if len(before) != 1 {
		t.Fatalf("first switch backups = %v", before)
	}
	saved := filepath.Join(home, ".acm", "configs", "grok", "work", "auth.json")
	const draft = `{"user_id":"one","token":"t1","extra":true}`
	mustWriteFile(t, saved, draft, 0o600)
	mustWriteFile(t, live, `{"user_id":"one","token":"t2"}`, 0o600)
	for i := range 20 {
		code, stdout, stderr := run3(t, home, false, "", "config", "status", "grok")
		if code != 0 || !strings.Contains(stdout, "work (edited)") {
			t.Fatalf("status %d = %d %q %q", i, code, stdout, stderr)
		}
	}
	if got := switchBackups(t, home, "grok"); len(got) != 1 || got[0] != before[0] {
		t.Errorf("status left %d backups, want only the original", len(got))
	}
	if string(mustReadCLI(t, saved)) != draft {
		t.Error("status overwrote the saved auth file")
	}
}

func TestFirstSwitchToImportedLiveConfigWritesNoBackup(t *testing.T) {
	for _, tc := range []struct{ client, file, original string }{
		{"gemini", ".env", "GEMINI_API_KEY=fixture\nGOOGLE_GEMINI_BASE_URL=https://relay.example\n"},
		{"claude", "settings.json", `{"model":"\u0066ixture"}` + "\n"},
	} {
		t.Run(tc.client, func(t *testing.T) {
			home := t.TempDir()
			markInstalled(t, home, tc.client)
			live := filepath.Join(home, "."+tc.client, tc.file)
			mustWriteFile(t, live, tc.original, 0o600)
			if code, _, stderr := run3(t, home, false, "", "config", "import", tc.client, "work"); code != 0 {
				t.Fatalf("import = %d %q", code, stderr)
			}
			code, stdout, stderr := run3(t, home, false, "", "config", "use", tc.client, "work")
			if code != 0 || strings.Contains(stderr, "backed up") || !strings.Contains(stdout, "Switched to work") {
				t.Fatalf("switch = %d %q %q", code, stdout, stderr)
			}
			if backups := switchBackups(t, home, tc.client); len(backups) != 0 {
				t.Fatalf("matching first switch wrote backups: %v", backups)
			}
			if got := string(mustReadCLI(t, live)); got != tc.original {
				t.Fatalf("live bytes = %q, want %q", got, tc.original)
			}
			if code, stdout, stderr := run3(t, home, false, "", "config", "status", tc.client); code != 0 || stdout != "Current config: work\n" {
				t.Fatalf("status = %d %q %q", code, stdout, stderr)
			}
		})
	}
}

func TestClientInstallReportsAlreadyInstalled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("managed client installation requires Unix launch shims")
	}
	for _, pinned := range []bool{false, true} {
		name := "latest"
		if pinned {
			name = "pinned"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			fixture := core.ClientRuntime{Probe: fixtureVersionProbe, Fetch: func(id, version, dest string) error {
				return os.WriteFile(filepath.Join(dest, id), []byte("#!/bin/sh\n"), 0o755)
			}}
			if _, err := core.InstallManagedClient(home, "gemini", "1.2.3", fixture); err != nil {
				t.Fatal(err)
			}
			if pinned {
				if err := core.PinManagedClient(home, "gemini", "1.2.3"); err != nil {
					t.Fatal(err)
				}
			}
			fixture.Latest = func(string) (string, error) {
				if pinned {
					t.Fatal("pinned install looked up the latest version")
				}
				return "1.2.3", nil
			}
			fixture.Fetch = func(string, string, string) error {
				t.Fatal("install fetched an already installed version")
				return nil
			}
			var stdout, stderr bytes.Buffer
			code := RunWithOptions([]string{"client", "install", "gemini"}, &stdout, &stderr, Options{Home: home, Client: fixture})
			if code != 0 || stdout.String() != "Gemini 1.2.3 is already installed.\n" ||
				stderr.String() != "Checking latest versions\nVerifying gemini 1.2.3\n" {
				t.Fatalf("install = %d %q %q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func mustReadCLI(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestSwitchBackupsArePrunedToTwenty keeps the newest 20 switch backups per
// client and never prunes removed configs.
func TestSwitchBackupsArePrunedToTwenty(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	seedSwitchConfigs(t, home)
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{}\n", 0o600)
	root := filepath.Join(home, ".acm", "backups", "switch", "claude")
	for i := 0; i < 25; i++ {
		mustWriteFile(t, filepath.Join(root, fmt.Sprintf("20200101T0000%02d.000000000Z", i), "settings.json"), "{}\n", 0o600)
	}
	removed := filepath.Join(home, ".acm", "backups", "configs", "claude", "old", "20200101T000000.000000000Z-removed", "settings.json")
	mustWriteFile(t, removed, "{}\n", 0o600)

	if code, _, stderr := run3(t, home, false, "", "config", "use", "claude", "relay"); code != 0 || !strings.HasPrefix(stderr, "acm: note: backed up to ") {
		t.Fatalf("switch = %d %q", code, stderr)
	}
	names := switchBackups(t, home, "claude")
	if len(names) != 20 {
		t.Fatalf("kept %d backups: %v", len(names), names)
	}
	// The oldest six went; the new one is kept.
	if names[0] != "20200101T000006.000000000Z" || !strings.HasPrefix(names[19], time.Now().UTC().Format("2006")) {
		t.Fatalf("kept = %v", names)
	}
	if _, err := os.Stat(removed); err != nil {
		t.Fatalf("a removed config was pruned: %v", err)
	}
	code, stdout, _ := run3(t, home, false, "", "config", "backups", "claude")
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if code != 0 || len(lines) != 22 || !strings.Contains(lines[1], "  switch  ") || !strings.Contains(stdout, "  removed  "+filepath.Dir(removed)) {
		t.Fatalf("backups = %d %q", code, stdout)
	}
}

// holdLock holds a client's lock from another process until the test ends.
func holdLock(t *testing.T, home, client string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the lock fixture uses Unix flock and a shell")
	}
	if _, err := exec.LookPath("flock"); err != nil {
		t.Skip("flock is not installed")
	}
	path := filepath.Join(home, ".acm", "applied", client, "lock")
	mustWriteFile(t, path, "", 0o600)
	command := exec.Command("flock", "-x", path, "-c", "echo ready; sleep 30")
	out, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = command.Process.Kill()
		_ = command.Wait()
	})
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("lock holder = %q %v", line, err)
	}
}

// TestReadCommandsDoNotWaitOnALock shows a held lock as busy at once; a
// named client exits 1.
func TestReadCommandsDoNotWaitOnALock(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	seedSwitchConfigs(t, home)
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{}\n", 0o600)
	if code, _, stderr := run3(t, home, false, "", "config", "use", "claude", "relay"); code != 0 {
		t.Fatalf("switch = %d %q", code, stderr)
	}
	holdLock(t, home, "claude")

	start := time.Now()
	cases := []struct {
		args []string
		code int
		want string
	}{
		{[]string{"config", "status"}, 0, "claude  busy\n"},
		{[]string{"config", "status", "claude"}, 1, "Current config: busy\n"},
		{[]string{"config", "status", "claude", "--json"}, 1, `"state": "busy"`},
		{[]string{"config", "list"}, 0, "claude  busy\n     claude"},
		{[]string{"config", "list", "claude"}, 1, "claude  busy\n     claude"},
		{[]string{"config", "diff"}, 0, "claude\n  busy\n"},
		{[]string{"config", "diff", "--json"}, 0, `"busy": true`},
	}
	for _, c := range cases {
		code, stdout, stderr := run3(t, home, false, "", c.args...)
		if code != c.code || !strings.Contains(stdout, c.want) {
			t.Errorf("%v = %d %q %q", c.args, code, stdout, stderr)
		}
	}
	for _, args := range [][]string{{"config", "show", "claude", "relay"}, {"config", "diff", "claude"}} {
		code, stdout, stderr := run3(t, home, false, "", args...)
		if code != 1 || stdout != "" || stderr != "acm: error: claude is busy: another acm command is using it. Nothing was changed. Retry shortly.\n" {
			t.Errorf("%v = %d %q %q", args, code, stdout, stderr)
		}
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("read commands waited on the lock: %v", elapsed)
	}
	// The other client is not affected.
	if code, stdout, _ := run3(t, home, false, "", "config", "status", "codex"); code != 0 || stdout != "Current config: not configured\n" {
		t.Fatalf("codex status = %d %q", code, stdout)
	}
}

// TestMigrateRecordsLiveAsCurrent: a second migrate reports the saved live
// config instead of saving the same files again as live-2.
func TestMigrateRecordsLiveAsCurrent(t *testing.T) {
	for _, state := range []string{"unknown", "detached"} {
		t.Run(state, func(t *testing.T) {
			home := t.TempDir()
			markInstalled(t, home, "claude")
			mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"model\":\"live\"}\n", 0o600)
			mustWriteFile(t, filepath.Join(home, ".acm", "configs", "claude", "a", "settings.json"), "{\"model\":\"ma\"}\n", 0o600)
			if state == "detached" {
				// The current config was removed and its values stayed live.
				mustWriteFile(t, filepath.Join(home, ".acm", "applied", "claude", "detached"), "1\n", 0o600)
			}
			if code, stdout, _ := run3(t, home, false, "", "config", "status", "claude"); code != 0 || stdout != "Current config: "+state+"\n" {
				t.Fatalf("setup status = %d %q", code, stdout)
			}
			code, stdout, stderr := run3(t, home, false, "", "client", "migrate", "--yes")
			if code != 0 || !strings.Contains(stdout, "claude  saved          live\n") {
				t.Fatalf("first migrate = %d %q %q", code, stdout, stderr)
			}
			if code, stdout, _ := run3(t, home, false, "", "config", "status", "claude"); code != 0 || stdout != "Current config: live\n" {
				t.Fatalf("after migrate = %d %q", code, stdout)
			}
			code, stdout, stderr = run3(t, home, false, "", "client", "migrate", "--yes")
			if code != 0 || !strings.Contains(stdout, "claude  saved          live\n") {
				t.Fatalf("second migrate = %d %q %q", code, stdout, stderr)
			}
			if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "claude", "live-2")); !os.IsNotExist(err) {
				t.Fatal("second migrate created live-2")
			}
			// Switching away from the migrated config keeps a copy: the
			// record was adopted, not written by a switch.
			if code, _, stderr := run3(t, home, false, "", "config", "use", "claude", "a"); code != 0 || !strings.HasPrefix(stderr, "acm: note: backed up to ") {
				t.Fatalf("switch away = %d %q", code, stderr)
			}
		})
	}
}

// TestRemoveCurrentChecksUnsavedChangesFirst refuses before the question.
func TestRemoveCurrentChecksUnsavedChangesFirst(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	seedSwitchConfigs(t, home)
	live := filepath.Join(home, ".claude", "settings.json")
	mustWriteFile(t, live, "{}\n", 0o600)
	if code, _, stderr := run3(t, home, false, "", "config", "use", "claude", "relay"); code != 0 {
		t.Fatalf("switch = %d %q", code, stderr)
	}
	mustWriteFile(t, live, "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://edited.example\"}}\n", 0o600)
	code, stdout, stderr := run3(t, home, true, "y\n", "config", "remove", "claude", "relay")
	if code != 1 || stdout != "" || strings.Contains(stderr, "[y/N]") || stderr != "acm: error: claude has unsaved changes. Nothing was changed. Run 'acm config save claude' or 'acm config discard claude' first.\n" {
		t.Fatalf("remove = %d %q %q", code, stdout, stderr)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "claude", "relay")); err != nil {
		t.Fatal("the config was removed")
	}
}

// TestDoctorChecksAliasesOnce: client list starts no shell; doctor probes
// once for every client and reports a failed probe as skipped.
func TestDoctorChecksAliasesOnce(t *testing.T) {
	home := t.TempDir()
	calls := 0
	probe := func(names []string) (map[string]string, error) {
		calls++
		if strings.Join(names, " ") != "codex claude gemini grok" {
			t.Errorf("names = %v", names)
		}
		return map[string]string{"claude": "claude --safe"}, nil
	}
	var stdout, stderr bytes.Buffer
	start := time.Now()
	if code := RunWithOptions([]string{"client", "list"}, &stdout, &stderr, Options{Home: home, ShellAliases: probe, Client: core.ClientRuntime{LookPath: exec.LookPath}}); code != 0 || calls != 0 || strings.Contains(stdout.String(), "alias") {
		t.Fatalf("client list = %d calls=%d %q", code, calls, stdout.String())
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("client list took %v", elapsed)
	}
	stdout.Reset()
	code := RunWithOptions([]string{"doctor"}, &stdout, &stderr, Options{Home: home, ShellAliases: probe})
	if code != 0 || calls != 1 || !strings.Contains(stdout.String(), "Claude alias:   warning  alias for claude --safe") || !strings.Contains(stdout.String(), "Codex alias:    ok  none") {
		t.Fatalf("doctor = %d calls=%d %q", code, calls, stdout.String())
	}
	stdout.Reset()
	failing := func([]string) (map[string]string, error) { return nil, errors.New("zsh did not answer within 3s") }
	code = RunWithOptions([]string{"doctor"}, &stdout, &stderr, Options{Home: home, ShellAliases: failing})
	if code != 0 || !strings.Contains(stdout.String(), "Shell aliases:  skipped  zsh did not answer within 3s") || strings.Contains(stdout.String(), "Codex alias") {
		t.Fatalf("doctor skipped = %d %q", code, stdout.String())
	}
	if _, err := probeShellAliases("/bin/fish", nil); err == nil || err.Error() != "fish is not a supported shell (bash or zsh)" {
		t.Fatalf("fish = %v", err)
	}
	if _, err := probeShellAliases("", nil); err == nil {
		t.Fatal("empty SHELL was probed")
	}
	got := parseShellAliases("alias codex='codex --yolo'\nclaude=claude-safe\nls='ls -G'\n", []string{"codex", "claude"})
	if got["codex"] != "codex --yolo" || got["claude"] != "claude-safe" || len(got) != 2 {
		t.Fatalf("parse = %v", got)
	}
}

// TestSchemaFetchIsOnlySchemaUpdate: install does not fetch; a failed fetch
// writes nothing; a command source is announced on stderr first.
func TestSchemaFetchIsOnlySchemaUpdate(t *testing.T) {
	home := t.TempDir()
	fetched := 0
	options := Options{Home: home,
		Client: core.ClientRuntime{
			Probe:    fixtureVersionProbe,
			LookPath: func(string) (string, error) { return "", errors.New("not found") },
			Latest:   func(string) (string, error) { return "1.0.0", nil },
			Fetch: func(id, version, dest string) error {
				return os.WriteFile(filepath.Join(dest, id), []byte("#!/bin/sh\n"), 0o755)
			},
		},
		Schema: core.SchemaRuntime{
			Get: func(string) ([]byte, string, error) {
				fetched++
				return nil, "", errors.New("network request failed")
			},
			Command: func(string) (string, error) { return `{"title":"x"}`, nil },
		},
	}
	var stdout, stderr bytes.Buffer
	t.Run("managed install does not fetch", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("managed client installation requires Unix launch shims")
		}
		if code := RunWithOptions([]string{"client", "install", "codex"}, &stdout, &stderr, options); code != 0 || fetched != 0 || strings.Contains(stderr.String(), "schema") {
			t.Fatalf("install = %d fetched=%d %q", code, fetched, stderr.String())
		}
	})
	stderr.Reset()
	if code := RunWithOptions([]string{"schema", "update", "codex"}, &stdout, &stderr, options); code != 1 || fetched != 1 ||
		stderr.String() != "acm: error: the schema download failed: the network request failed. The stored schema and its source were not changed. Check the network connection, then retry 'acm schema update codex'.\n" {
		t.Fatalf("schema update = %d fetched=%d %q", code, fetched, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "schema", "codex", "source.json")); !os.IsNotExist(err) {
		t.Fatalf("a failed fetch wrote source.json: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := RunWithOptions([]string{"schema", "source", "claude", "--command", "cat schema.json"}, &stdout, &stderr, options); code != 0 {
		t.Fatalf("source = %d %q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := RunWithOptions([]string{"schema", "update", "claude"}, &stdout, &stderr, options); code != 0 || stderr.String() != "acm: running schema command\n" {
		t.Fatalf("command update = %d %q %q", code, stdout.String(), stderr.String())
	}
	stderr.Reset()
	if code := RunWithOptions([]string{"schema", "show", "nope"}, &stdout, &stderr, options); code != 2 || !strings.Contains(stderr.String(), `unknown client "nope"`) {
		t.Fatalf("show unknown = %d %q", code, stderr.String())
	}
}

func TestClientShellPreservesLiteralHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell")
	}
	home := filepath.Join(t.TempDir(), `team $ABCD's "notes" \work`)
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	code, line, stderr := run3(t, home, false, "", "client", "shell")
	if code != 0 {
		t.Fatalf("shell = %d %q", code, stderr)
	}
	cmd := exec.Command("sh", "-c", line+"\n"+`printf '%s' "$PATH"`)
	cmd.Env = []string{"HOME=" + home, "PATH=/bin:/usr/bin"}
	got, err := cmd.CombinedOutput()
	if want := home + "/.acm/bin:/bin:/usr/bin"; err != nil || string(got) != want {
		t.Fatalf("evaluated %q: got %q, %v, want %q", line, got, err, want)
	}
}

// TestClientCommandsRewriteOldShims: an 'acm client' command rewrites a
// managed shim that differs from what this acm generates.
func TestClientCommandsRewriteOldShims(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("checks generated POSIX shell shims and their executable mode")
	}
	home := t.TempDir()
	markInstalled(t, home, "codex")
	shim := filepath.Join(home, ".acm", "bin", "codex")
	npm := filepath.Join(home, ".acm", "libexec", "npm")
	old := "#!/bin/sh\nset -eu\nif [ -t 0 ] && command -v acm >/dev/null 2>&1; then\n  exec acm client run codex -- \"$@\"\nfi\nacm client prompt codex >&2 || true\n"
	mustWriteFile(t, shim, old, 0o755)
	mustWriteFile(t, npm, "#!/bin/sh\nacm client npm-upgrade -- \"$@\"\n", 0o755)
	// A client that is not installed has no managed shim to rewrite.
	other := filepath.Join(home, ".acm", "bin", "gemini")
	mustWriteFile(t, other, "user script\n", 0o755)

	if code, _, stderr := run3(t, home, false, "", "client", "list"); code != 0 || stderr != "" {
		t.Fatalf("client list = %d %q", code, stderr)
	}
	body := string(mustReadCLI(t, shim))
	head := fmt.Sprintf("#!/bin/sh\n# generated by acm %s; protocol %d\n", core.Version, core.ShimProtocol)
	if !strings.HasPrefix(body, head) || strings.Contains(body, "[ -t 0 ]") || !strings.Contains(body, "exec \"$acm\" client run codex -- \"$@\"") {
		t.Fatalf("shim = %s", body)
	}
	if wrapper := string(mustReadCLI(t, npm)); !strings.HasPrefix(wrapper, head) || !strings.Contains(wrapper, "acm __npm-guard -- \"$@\"") {
		t.Fatalf("npm wrapper = %s", wrapper)
	}
	if info, err := os.Stat(shim); err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("shim mode = %v %v", info, err)
	}
	if string(mustReadCLI(t, other)) != "user script\n" {
		t.Fatal("a shim for a client that is not installed was rewritten")
	}
	// A shim that already matches is left alone.
	stamp := time.Now().Add(-time.Hour)
	if err := os.Chtimes(shim, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run3(t, home, false, "", "client", "shell"); code != 0 {
		t.Fatal("client shell failed")
	}
	if info, _ := os.Stat(shim); !info.ModTime().Equal(stamp) {
		t.Fatal("a matching shim was rewritten")
	}
	// The hidden command the new binary runs after an upgrade.
	mustWriteFile(t, shim, old, 0o755)
	if code, _, stderr := run3(t, home, false, "", "__refresh-shims"); code != 0 || stderr != "" || !strings.HasPrefix(string(mustReadCLI(t, shim)), head) {
		t.Fatalf("__refresh-shims = %d %q", code, stderr)
	}
}

func TestRemovedSwitchFormsNameTheFullReplacement(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"switch", "codex", "mv", "a", "b"}, "acm config rename codex a b"},
		{[]string{"switch", "codex", "rm", "a"}, "acm config remove codex a"},
		{[]string{"switch", "codex", "add", "a"}, "acm config import codex a"},
		{[]string{"switch", "codex", "import"}, "acm config import codex <name>"},
		{[]string{"switch", "codex", "apply"}, "acm config save codex"},
		{[]string{"switch", "codex", "restore"}, "acm config discard codex"},
		{[]string{"switch", "codex", "status"}, "acm config status codex"},
		{[]string{"switch", "codex", "work"}, "acm config use codex work"},
		{[]string{"switch", "codex", "field", "add", "config.toml", "x"}, "acm config field add codex config.toml x"},
		{[]string{"switch", "field", "codex", "rm", "config.toml", "x"}, "acm config field remove codex config.toml x"},
		{[]string{"switch", "mv", "codex", "a", "b"}, "acm config rename codex a b"},
		{[]string{"switch", "create", "codex", "a"}, "acm config create codex a"},
		{[]string{"switch", "create"}, "acm config create <client> [name]"},
		{[]string{"switch", "diff"}, "acm config diff [client]"},
		{[]string{"switch", "status"}, "acm config status [client]"},
		{[]string{"switch"}, "acm config status"},
	} {
		code, stdout, stderr := runAt(t, c.args...)
		want := "Run '" + c.want + "'.\n"
		if code != 2 || stdout != "" || !strings.HasSuffix(stderr, want) || strings.Count(stderr, "\n") != 1 {
			t.Errorf("%v = %d stdout %q stderr %q, want suffix %q", c.args, code, stdout, stderr, want)
		}
	}
}

// TestErrorLinesHaveTheShape runs failing commands across the tree. Every
// "acm: error:" line says what failed, whether anything changed, and what to
// run next (R12). The exceptions are R8 usage errors, which are followed by
// their usage line, and the unknown-config text the plan fixes word for word.
func TestErrorLinesHaveTheShape(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "grok")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"gpt-base\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-base\"}\n", 0o600)
	if code, _, stderr := run3(t, home, false, "", "config", "import", "codex", "base"); code != 0 {
		t.Fatalf("import = %d %q", code, stderr)
	}
	if code, _, stderr := run3(t, home, false, "k\n", "config", "create", "codex", "work", "--model", "m", "--api-key-stdin"); code != 0 {
		t.Fatalf("create = %d %q", code, stderr)
	}
	for _, c := range []struct {
		stdin string
		args  []string
	}{
		{"", []string{"config", "discard", "codex", "--yes"}},
		{"", []string{"config", "save", "codex", "--to", "all", "--yes"}},
		{"k\n", []string{"config", "create", "codex", "work", "--model", "m", "--api-key-stdin"}},
		{"k\n", []string{"config", "create", "codex", "sp", "--endpoint", "a b", "--api-key-stdin"}},
		{"k\n", []string{"config", "create", "codex", "bad", "--model", "a b", "--api-key-stdin"}},
		{"k\n", []string{"config", "create", "grok", "g", "--api-key-stdin"}},
		{"\n", []string{"config", "create", "codex", "empty", "--api-key-stdin"}},
		{"", []string{"config", "create", "codex", "nokey"}},
		{"", []string{"config", "rename", "codex", "work", "base"}},
		{"", []string{"config", "import", "codex", "z", "--from", filepath.Join(home, "nowhere")}},
		{"", []string{"config", "show", "codex", "nope"}},
		{"", []string{"config", "use", "codex", "nope"}},
		{"", []string{"config", "use", "nope", "work"}},
		{"", []string{"config", "edit", "codex", "work", "--model", "a b"}},
		{"", []string{"config", "edit", "codex", "work", "--description", "x\ny"}},
		{"", []string{"config", "field", "add", "codex", "config.toml", "model"}},
		{"", []string{"config", "field", "add", "codex", "nope.json", "x"}},
		{"", []string{"config", "field", "add", "codex", "auth.json", "x"}},
		{"", []string{"config", "field", "remove", "codex", "config.toml", "nope"}},
		{"", []string{"config", "remove", "codex", "nope"}},
		{"", []string{"config", "use", "codex"}},
		{"", []string{"client", "run", "codex"}},
		{"", []string{"client", "migrate"}},
		{"", []string{"schema", "source", "codex", "--url", "u", "--command", "c"}},
		{"", []string{"config", "list", "--bogus"}},
		{"", []string{"switch", "codex", "apply"}},
	} {
		code, _, stderr := run3(t, home, false, c.stdin, c.args...)
		if code == 0 || !strings.Contains(stderr, "acm: error: ") {
			t.Errorf("%v = %d %q, want a failure", c.args, code, stderr)
			continue
		}
		lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
		for i, line := range lines {
			if !strings.HasPrefix(line, "acm: error: ") {
				continue
			}
			usage := i+1 < len(lines) && strings.HasPrefix(lines[i+1], "Usage: ")
			pinned := strings.HasPrefix(line, "acm: error: no codex config named ")
			if !usage && !pinned && !core.HasErrorShape(line) {
				t.Errorf("%v: %q lacks <what failed>. <whether anything changed>. <what to run next>.", c.args, line)
			}
		}
	}
	if want := "acm: error: " + core.MissingConfigText("codex", "nope") + "."; !strings.Contains(fmt.Sprint(runShow(t, home)), want) {
		t.Errorf("unknown config text changed; want %q", want)
	}
}

func runShow(t *testing.T, home string) string {
	_, _, stderr := run3(t, home, false, "", "config", "show", "codex", "nope")
	return stderr
}

func TestBareErrorsAreWrapped(t *testing.T) {
	var stderr bytes.Buffer
	code := printCLIError(&stderr, errors.New("open /x/y: permission denied"))
	want := "acm: error: open /x/y: permission denied. Files acm had not reached were not changed. Fix the cause, then retry; run 'acm config status' to see the result.\n"
	if code != 1 || stderr.String() != want {
		t.Fatalf("bare error = %d %q", code, stderr.String())
	}
}
