package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

var exportFixtures = map[string]map[string]string{
	"codex": {
		"auth.json":   "{\"OPENAI_API_KEY\":\"sk-export\"}\n",
		"config.toml": "model = \"demo\"\n",
	},
	"claude": {
		"settings.json": "{\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"tok\",\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}\n",
	},
	"gemini": {
		"settings.json":    "{\"security\":{\"auth\":{\"selectedType\":\"gemini-api-key\"}}}\n",
		".env":             "GEMINI_API_KEY=k\n",
		"oauth_creds.json": "{\"refresh_token\":\"r\"}\n",
	},
	"grok": {
		"auth.json":   "{\"api_key\":\"xai-k\"}\n",
		"config.toml": "model = \"demo\"\n",
	},
}

func TestConfigExportRoundTripsEveryClient(t *testing.T) {
	for client, files := range exportFixtures {
		t.Run(client, func(t *testing.T) {
			home := t.TempDir()
			seedSwitchAccount(t, home, client, "work", "desk", files)
			out := filepath.Join(t.TempDir(), "work-"+client)
			code, stdout, stderr := run3(t, home, false, "", "config", "export", client, "work", "--to", out)
			if code != 0 {
				t.Fatalf("export = %d %q", code, stderr)
			}
			if !strings.Contains(stdout, "Exported "+client+"/work to "+out+".") || !strings.Contains(stderr, "acm: warning: "+out+" holds credentials") || strings.Contains(stderr, "field add") {
				t.Fatalf("output %q %q", stdout, stderr)
			}
			entries, err := os.ReadDir(out)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			var want []string
			for name := range files {
				want = append(want, name)
			}
			slices.Sort(names)
			slices.Sort(want)
			if !slices.Equal(names, want) {
				t.Fatalf("exported %q, want %q", names, want)
			}
			if runtime.GOOS != "windows" {
				assertMode(t, out, 0o700)
				for _, name := range names {
					assertMode(t, filepath.Join(out, name), 0o600)
				}
			}

			fresh := t.TempDir()
			markInstalled(t, fresh, client)
			if code, _, stderr := run3(t, fresh, false, "", "config", "import", client, "work", "--from", out); code != 0 {
				t.Fatalf("import = %d %q", code, stderr)
			}
			for name, body := range files {
				got, err := os.ReadFile(filepath.Join(fresh, ".acm", "configs", client, "work", name))
				if err != nil || string(got) != body {
					t.Fatalf("%s after round trip = %q %v, want %q", name, got, err, body)
				}
			}
		})
	}
}

func TestConfigExportCustomFieldsBeforeImport(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	run := func(home string, args ...string) (string, string) {
		t.Helper()
		code, stdout, stderr := run3(t, home, false, "", args...)
		if code != 0 {
			t.Fatalf("%q = %d %q %q", args, code, stdout, stderr)
		}
		return stdout, stderr
	}
	keys := []string{"custom_mode", "extra_mode"}
	for _, key := range keys {
		run(home, "config", "field", "add", "codex", "config.toml", key)
	}
	source := t.TempDir()
	const config = "model = \"demo\"\ncustom_mode = \"on\"\nextra_mode = \"off\"\n"
	mustWriteFile(t, filepath.Join(source, "config.toml"), config, 0o600)
	mustWriteFile(t, filepath.Join(source, "auth.json"), exportFixtures["codex"]["auth.json"], 0o600)
	run(home, "config", "import", "codex", "work", "--from", source)

	for _, asJSON := range []bool{false, true} {
		out := filepath.Join(t.TempDir(), "out")
		args := []string{"config", "export", "codex", "work", "--to", out}
		if asJSON {
			args = append(args, "--json")
		}
		stdout, stderr := run(home, args...)
		if !strings.Contains(stderr, "holds credentials") || !strings.Contains(stderr, "before importing") ||
			strings.Contains(stdout, "custom_mode") || (asJSON && !json.Valid([]byte(stdout))) {
			t.Fatalf("export stdout %q, stderr %q", stdout, stderr)
		}
		fresh := t.TempDir()
		markInstalled(t, fresh, "codex")
		var registered []string
		for line := range strings.Lines(stderr) {
			line = strings.TrimSpace(line)
			if key, ok := strings.CutPrefix(line, "acm config field add codex config.toml "); ok {
				run(fresh, strings.Fields(line)[1:]...)
				registered = append(registered, key)
			}
		}
		if !slices.Equal(registered, keys) {
			t.Fatalf("registered %q from %q, want %q", registered, stderr, keys)
		}
		run(fresh, "config", "import", "codex", "work", "--from", out)
		saved := filepath.Join(fresh, ".acm", "configs", "codex", "work", "config.toml")
		if got, err := os.ReadFile(saved); err != nil || string(got) != config {
			t.Fatalf("imported custom fields = %q, %v", got, err)
		}
		run(fresh, "config", "use", "codex", "work")
		got, err := os.ReadFile(filepath.Join(fresh, ".codex", "config.toml"))
		if err != nil || !strings.Contains(string(got), "custom_mode = \"on\"") || !strings.Contains(string(got), "extra_mode = \"off\"") {
			t.Fatalf("applied custom fields = %q, %v", got, err)
		}
	}
}

func TestConfigExportUnreadableCustomFields(t *testing.T) {
	home := t.TempDir()
	seedSwitchAccount(t, home, "codex", "work", "", exportFixtures["codex"])
	record := filepath.Join(home, ".acm", "applied", "codex", "stack.json")
	mustWriteFile(t, record, "{invalid", 0o600)
	out := filepath.Join(t.TempDir(), "out")
	code, stdout, stderr := run3(t, home, false, "", "config", "export", "codex", "work", "--to", out, "--json")
	if code != 0 || !json.Valid([]byte(stdout)) || !strings.Contains(stderr, "Could not read custom field registrations") {
		t.Fatalf("export = %d %q %q", code, stdout, stderr)
	}
	if got, err := os.ReadFile(record); err != nil || string(got) != "{invalid" {
		t.Fatalf("applied record changed: %q, %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(out, "config.toml")); err != nil || string(got) != exportFixtures["codex"]["config.toml"] {
		t.Fatalf("exported config = %q, %v", got, err)
	}
}

func TestConfigExportFieldArguments(t *testing.T) {
	quoted := "'env.work'\\''s key'"
	if runtime.GOOS == "windows" {
		quoted = "'env.work''s key'"
	}
	for key, want := range map[string]string{
		"env.EXTRA":      "env.EXTRA",
		"env.work's key": quoted,
		"env.$EXTRA":     "'env.$EXTRA'",
		"--custom":       "-- --custom",
	} {
		if got := exportFieldArg(key); got != want {
			t.Errorf("field argument %q = %q, want %q", key, got, want)
		}
	}
}

func TestConfigExportFlagPaths(t *testing.T) {
	home := t.TempDir()
	seedSwitchAccount(t, home, "codex", "work", "", exportFixtures["codex"])
	export := []string{"config", "export", "codex", "work"}
	cwd := t.TempDir()
	t.Chdir(cwd)
	for _, flags := range [][]string{
		{"--to", "--json"},
		{"--json", "--to"},
		{"--to", "-j"},
		{"-j", "--to", "--unknown"},
		{"--json", "--to", "out", "--force"},
		{"--force", "--to", "out", "--json"},
	} {
		code, stdout, stderr := run3(t, home, false, "", append(export, flags...)...)
		var failure map[string]string
		if code != 2 || !strings.Contains(stderr, "Usage: acm config export") ||
			json.Unmarshal([]byte(stdout), &failure) != nil || len(failure) != 1 || failure["error"] == "" {
			t.Errorf("%q = %d, stdout %q, stderr %q", flags, code, stdout, stderr)
		}
	}
	if entries, err := os.ReadDir(cwd); err != nil || len(entries) != 0 {
		t.Fatalf("usage errors wrote files: %v, %v", entries, err)
	}
	for _, flags := range [][]string{{"--to=--json"}, {"--to", "./--json"}} {
		dir := t.TempDir()
		t.Chdir(dir)
		code, stdout, stderr := run3(t, home, false, "", append(export, flags...)...)
		if code != 0 || !strings.HasPrefix(stdout, "Exported ") {
			t.Fatalf("%q = %d, stdout %q, stderr %q", flags, code, stdout, stderr)
		}
		if _, err := os.Stat(filepath.Join(dir, "--json", "config.toml")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestConfigImportEmptyFromDoesNotReadLive(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	for file, data := range exportFixtures["codex"] {
		mustWriteFile(t, filepath.Join(home, ".codex", file), data, 0o600)
	}
	args := []string{"config", "import", "codex", "work"}
	for _, flags := range [][]string{
		{"--from", "", "--description", "desk"},
		{"--description", "desk", "--from", ""},
		{"--from="},
	} {
		code, stdout, stderr := run3(t, home, false, "", append(args, flags...)...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "flag --from") {
			t.Fatalf("%q = %d %q %q", flags, code, stdout, stderr)
		}
	}
	saved := filepath.Join(home, ".acm", "configs", "codex", "work")
	if _, err := os.Stat(saved); !os.IsNotExist(err) {
		t.Fatalf("empty --from created a config: %v", err)
	}
	if code, _, stderr := run3(t, home, false, "", args...); code != 0 {
		t.Fatalf("live import = %d %q", code, stderr)
	}
	if got, err := os.ReadFile(filepath.Join(saved, "config.toml")); err != nil || string(got) != exportFixtures["codex"]["config.toml"] {
		t.Fatalf("live import saved %q, %v", got, err)
	}
}

func TestConfigExportTargetRules(t *testing.T) {
	home := t.TempDir()
	seedSwitchAccount(t, home, "gemini", "full", "", exportFixtures["gemini"])
	seedSwitchAccount(t, home, "gemini", "key", "", map[string]string{
		"settings.json": exportFixtures["gemini"]["settings.json"],
		".env":          exportFixtures["gemini"][".env"],
	})

	// An empty directory is filled whole and ends up 0700.
	empty := t.TempDir()
	if err := os.Chmod(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := run3(t, home, false, "", "config", "export", "gemini", "full", "--to", empty); code != 0 {
		t.Fatalf("export into empty dir = %d %q", code, stderr)
	}
	if runtime.GOOS != "windows" {
		assertMode(t, empty, 0o700)
	}

	// A non-empty directory is refused and left alone; --force is gone.
	mustWriteFile(t, filepath.Join(empty, "notes.txt"), "keep\n", 0o600)
	code, _, stderr := run3(t, home, false, "", "config", "export", "gemini", "key", "--to", empty)
	if code != 1 || !strings.Contains(stderr, "is not empty. Nothing was changed. Choose a new or empty directory") {
		t.Fatalf("non-empty = %d %q", code, stderr)
	}
	if data, err := os.ReadFile(filepath.Join(empty, "oauth_creds.json")); err != nil || string(data) != exportFixtures["gemini"]["oauth_creds.json"] {
		t.Fatalf("refused export changed the directory: %q %v", data, err)
	}
	if code, _, _ := run3(t, home, false, "", "config", "export", "gemini", "key", "--to", empty, "--force"); code != 2 {
		t.Fatalf("--force = %d, want a usage error", code)
	}

	// A file or a symlink is not a directory.
	file := filepath.Join(t.TempDir(), "file")
	mustWriteFile(t, file, "x", 0o600)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{file, link} {
		code, _, stderr := run3(t, home, false, "", "config", "export", "gemini", "full", "--to", target)
		if code != 1 || !strings.Contains(stderr, "is not a directory. Nothing was changed.") {
			t.Fatalf("%s = %d %q", target, code, stderr)
		}
	}

	// Lookup and usage failures write nothing.
	missing := filepath.Join(t.TempDir(), "out")
	for _, c := range []struct {
		args []string
		code int
		text string
	}{
		{[]string{"config", "export", "gemini", "nope", "--to", missing}, 1, `no gemini config named "nope"`},
		{[]string{"config", "export", "nope", "full", "--to", missing}, 2, "acm: error:"},
		{[]string{"config", "export", "gemini", "full"}, 2, "--to <dir> is required"},
	} {
		code, _, stderr := run3(t, home, false, "", c.args...)
		if code != c.code || !strings.Contains(stderr, c.text) {
			t.Fatalf("%v = %d %q", c.args, code, stderr)
		}
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("failed export created %s: %v", missing, err)
	}
}

func TestConfigExportJSON(t *testing.T) {
	home := t.TempDir()
	seedSwitchAccount(t, home, "codex", "work", "", exportFixtures["codex"])
	out := filepath.Join(t.TempDir(), "out")
	code, stdout, stderr := run3(t, home, false, "", "config", "export", "codex", "work", "--to", out, "--json")
	if code != 0 || !strings.Contains(stderr, "holds credentials") {
		t.Fatalf("export = %d %q", code, stderr)
	}
	var got configExportJSON
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("json %q: %v", stdout, err)
	}
	if got.Client != "codex" || got.Name != "work" || got.Dir != out || !slices.Equal(got.Files, []string{"auth.json", "config.toml"}) {
		t.Fatalf("json = %+v", got)
	}
	code, stdout, _ = run3(t, home, false, "", "config", "export", "codex", "nope", "--to", out, "--json")
	if code != 1 || !strings.Contains(stdout, "\"error\": \"no codex config named") {
		t.Fatalf("failure json = %d %q", code, stdout)
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %o, want %o", path, got, want)
	}
}
