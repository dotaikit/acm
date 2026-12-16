package cli

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCompletionCommandTable(t *testing.T) {
	options := Options{Home: t.TempDir()}
	var walk func(*cmdNode)
	walk = func(node *cmdNode) {
		if node.hidden {
			return
		}
		root := append(slices.Clone(node.path), "")
		names, _ := completionNames(t, options, root...)
		helpNames, _ := completionNames(t, options, append([]string{"help"}, root...)...)
		for _, child := range node.children {
			if slices.Contains(names, child.name) == child.hidden || slices.Contains(helpNames, child.name) == child.hidden {
				t.Errorf("%s visibility for %s: candidates %q, help %q", node.commandPath(), child.name, names, helpNames)
			}
			if child.hidden {
				hidden, _ := completionNames(t, options, append(slices.Clone(child.path), "-")...)
				if len(hidden) != 0 {
					t.Errorf("hidden command %s completes %q", child.commandPath(), hidden)
				}
			}
			walk(child)
		}
		flags, _ := completionNames(t, options, append(slices.Clone(node.path), "-")...)
		for _, flag := range node.flags {
			if !slices.Contains(flags, "--"+flag.name) || flag.alias != "" && !slices.Contains(flags, "-"+flag.alias) {
				t.Errorf("%s is missing flag %s (alias %s) from %q", node.commandPath(), flag.name, flag.alias, flags)
			}
		}
	}
	walk(commands())
}

func TestCompletionExclusiveFlags(t *testing.T) {
	options := Options{Home: t.TempDir()}
	for _, group := range []struct{ command, flags string }{
		{"config create codex work", "--endpoint=value --endpoint-stdin --endpoint-file=path"},
		{"config edit codex work", "--endpoint=value --endpoint-stdin --endpoint-file=path"},
		{"config edit codex work", "--keep-live --take-config"},
		{"config use codex work", "--save --discard"},
		{"schema source codex", "--url=value --command=value --url-file=path --url-stdin"},
	} {
		words := strings.Fields(group.command)
		for _, used := range strings.Fields(group.flags) {
			args := append(slices.Clone(words), used)
			got, _ := completionNames(t, options, append(args, "-")...)
			if !slices.Contains(got, "--help") {
				t.Errorf("%q lost unrelated completions: %q", args, got)
			}
			for _, other := range strings.Fields(group.flags) {
				name, value, _ := strings.Cut(other, "=")
				if slices.Contains(got, name) {
					t.Errorf("%q still suggests %s", args, name)
				}
				if value == "path" {
					if _, files := completionNames(t, options, append(args, name+"=")...); files {
						t.Errorf("%q still completes %s=", args, name)
					}
				}
			}
		}
	}
	for _, words := range [][]string{
		{"config", "create", "codex", "work", "--endpoint-file", "path", "--endpoint-stdin"},
		{"config", "edit", "codex", "work", "--endpoint-stdin", "--endpoint-file", ""},
		{"config", "create", "codex", "work", "--", "--endpoint-file="},
		{"config", "list", "codex", "-j", "--json"},
		{"config", "list", "codex", "--json=true", "-j"},
	} {
		if got, files := completionNames(t, options, words...); len(got) != 0 || files {
			t.Errorf("%q returned %q, files %v", words, got, files)
		}
	}
}

func TestUseHidesEditFlagsButStillParsesThem(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	seedSwitchConfigs(t, home)
	if code, _, stderr := run3(t, home, false, "", "config", "use", "codex", "apikey"); code != 0 {
		t.Fatal(stderr)
	}
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = 'edited'\n", 0o600)
	use := commands().child("config").child("use")
	names, _ := completionNames(t, Options{Home: home}, "config", "use", "codex", "work", "-")
	if use.usageLine() != "acm config use <client> [name] [--save | --discard]" {
		t.Errorf("use usage = %q", use.usageLine())
	}
	for _, flag := range []string{"--keep-live", "--take-config"} {
		if slices.Contains(names, flag) || strings.Contains(helpText(use), flag) {
			t.Errorf("config use advertises %s", flag)
		}
		if _, err := parseCommand([]string{"config", "use", "codex", "work", "--save", flag}); err != nil {
			t.Errorf("config use --save %s: %v", flag, err)
		}
		code, stdout, stderr := run3(t, home, false, "", "config", "use", "codex", "chatgpt", flag)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "--save or --discard") {
			t.Errorf("config use %s with unsaved changes = %d %q %q", flag, code, stdout, stderr)
		}
	}
}

func TestCompletionCandidates(t *testing.T) {
	home := completionFixture(t)
	options := Options{Home: home}
	before := completionTree(t, home)
	for _, test := range []struct {
		name  string
		words []string
		want  []string
		files bool
	}{
		{"command", []string{"co"}, []string{"completion", "config"}, false},
		{"subcommand", []string{"config", "f"}, []string{"field"}, false},
		{"nested command", []string{"config", "field", "r"}, []string{"remove"}, false},
		{"help path", []string{"help", "config", "field", "r"}, []string{"remove"}, false},
		{"alias", []string{"upgrade", "-y"}, []string{"-y"}, false},
		{"seen alias", []string{"upgrade", "-y", "--y"}, nil, false},
		{"seen long", []string{"upgrade", "--yes", "-y"}, nil, false},
		{"seen help", []string{"config", "list", "-h", "--help"}, nil, false},
		{"save conflict", []string{"config", "use", "codex", "--save", "--discard"}, nil, false},
		{"discard conflict", []string{"config", "use", "codex", "--discard", "--save"}, nil, false},
		{"keep conflict", []string{"config", "use", "codex", "--keep-live", "--take-config"}, nil, false},
		{"take conflict", []string{"config", "edit", "codex", "work", "--take-config", "--keep-live"}, nil, false},
		{"source conflict", []string{"schema", "source", "codex", "--url=example.test", "--command"}, nil, false},
		{"command conflict", []string{"schema", "source", "codex", "--command", "example", "--url"}, nil, false},
		{"passthrough", []string{"client", "run", "codex", "--", "-"}, nil, false},
		{"client", []string{"client", "run", ""}, []string{"codex", "claude", "gemini", "grok"}, false},
		{"optional client", []string{"config", "status", "g"}, []string{"gemini", "grok"}, false},
		{"channel", []string{"upgrade", "channel", ""}, []string{"pre", "stable"}, false},
		{"shells", []string{"completion", ""}, []string{"bash", "zsh", "fish", "powershell"}, false},
		{"save target", []string{"config", "save", "claude", "--to", ""}, []string{"config", "base", "all"}, false},
		{"inline save target", []string{"config", "save", "claude", "--to=c"}, []string{"--to=config"}, false},
		{"rename target", []string{"config", "rename", "codex", "work", "w"}, nil, false},
		{"other client", []string{"config", "show", "gemini", "g"}, []string{"gemini-work"}, false},
		{"quoted name", []string{"config", "use", "codex", "work "}, []string{"work space"}, false},
		{"unicode name", []string{"config", "show", "codex", "ré"}, []string{"résumé"}, false},
		{"special name", []string{"config", "edit", "codex", "relay'"}, []string{"relay'$;&[x]"}, false},
		{"versions", []string{"client", "pin", "codex", ""}, []string{"1.2.3", "2.0.0-rc.1"}, false},
		{"field add", []string{"config", "field", "add", "claude", ""}, []string{"settings.json"}, false},
		{"tracked files", []string{"config", "field", "remove", "claude", ""}, []string{"settings.json"}, false},
		{"tracked keys", []string{"config", "field", "remove", "claude", "settings.json", ""}, []string{"env.work", "env.réseau"}, false},
		{"schema path", []string{"schema", "import", "codex", "--file", ""}, nil, true},
		{"inline schema path", []string{"schema", "import", "codex", "--file=sa"}, nil, true},
		{"config path", []string{"config", "import", "codex", "work", "--from", ""}, nil, true},
		{"text value", []string{"config", "edit", "codex", "work", "--description", ""}, nil, false},
		{"hidden path", []string{"help", "client", "prompt", ""}, nil, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, files := completionNames(t, options, test.words...)
			if !slices.Equal(got, test.want) || files != test.files {
				t.Fatalf("candidates %q, file fallback %v; want %q, %v", got, files, test.want, test.files)
			}
		})
	}
	for _, verb := range []string{"use", "show", "edit", "rename", "remove", "import", "export"} {
		got, _ := completionNames(t, options, "config", verb, "codex", "")
		if !slices.Equal(got, []string{"relay'$;&[x]", "résumé", "work", "work space"}) {
			t.Errorf("config %s candidates: %q", verb, got)
		}
	}
	if after := completionTree(t, home); !reflect.DeepEqual(before, after) {
		t.Fatal("completion changed the fixture home")
	}
}

func TestCompletionUsesStaticCandidatesOnReadFailureOrTimeout(t *testing.T) {
	home := t.TempDir()
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex"), "not a directory", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "applied", "claude", "stack.json"), "{invalid", 0o600)
	before := completionTree(t, home)

	for _, words := range [][]string{
		{"config", "use", "codex", ""},
		{"config", "field", "remove", "claude", ""},
	} {
		got, files := completionNames(t, Options{Home: home}, words...)
		if !slices.Contains(got, "--help") || files {
			t.Fatalf("static fallback for %q: %q, files %v", words, got, files)
		}
	}

	slowHome := completionFixture(t)
	slowBefore := completionTree(t, slowHome)
	release := make(chan struct{})
	defer close(release)
	start := time.Now()
	got, files := completionNames(t, Options{
		Home: slowHome, completionRead: func() { <-release },
	}, "config", "use", "codex", "")
	if elapsed := time.Since(start); elapsed < 450*time.Millisecond || elapsed > 2*time.Second {
		t.Errorf("timeout took %s; expected about 500 ms", elapsed)
	}
	if !slices.Contains(got, "--save") || slices.Contains(got, "work") || files {
		t.Errorf("timeout fallback: %q, files %v", got, files)
	}
	if !reflect.DeepEqual(before, completionTree(t, home)) || !reflect.DeepEqual(slowBefore, completionTree(t, slowHome)) {
		t.Fatal("completion changed a fixture home")
	}
}

func TestCompletionHelpAndUsage(t *testing.T) {
	code, out, err := runAt(t, "help")
	if code != 0 || err != "" || !strings.Contains(out, "Print a shell completion script.") || strings.Contains(out, "__complete") {
		t.Fatalf("help: %d, %q, %q", code, out, err)
	}
	code, out, err = runAt(t, "help", "completion")
	for _, shell := range completionShells {
		if code != 0 || err != "" || !strings.Contains(out, "acm completion "+shell) {
			t.Errorf("help completion for %s: %d, %q, %q", shell, code, out, err)
		}
	}
	for _, args := range [][]string{{"completion"}, {"completion", "other"}} {
		code, out, err := runAt(t, args...)
		if code != 2 || out != "" || !strings.Contains(err, "Usage: acm completion bash|zsh|fish|powershell") {
			t.Errorf("%q: %d, %q, %q", args, code, out, err)
		}
	}
}

func completionFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"relay'$;&[x]", "résumé", "work", "work space", ".hidden"} {
		mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", name, "meta.json"), `{"description":"fixture only"}`, 0o600)
	}
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "gemini", "gemini-work", "meta.json"), "{}", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "ignored"), "not a directory", 0o600)
	for _, version := range []string{"1.2.3", "2.0.0-rc.1", "latest", ".staging"} {
		mustWriteFile(t, filepath.Join(home, ".acm", "clients", "codex", version, "codex"), "fixture, never executed", 0o600)
	}
	mustWriteFile(t, filepath.Join(home, ".acm", "applied", "claude", "stack.json"),
		`{"covered":{"settings.json\u0000env.KEY":"fixture-secret"},"seen":{"settings.json\u0000env.TOKEN":"fixture-secret"},"custom":["settings.json\u0000env.work","settings.json\u0000env.réseau"]}`, 0o600)
	return home
}

func completionNames(t *testing.T, options Options, words ...string) ([]string, bool) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if status := RunWithOptions(append([]string{"__complete"}, words...), &stdout, &stderr, options); status != 0 || stderr.Len() != 0 {
		t.Fatalf("completion %q returned status %d, stderr %q", words, status, stderr.String())
	}
	lines := strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n")
	directive := lines[len(lines)-1]
	if directive != ":0" && directive != ":4" {
		t.Fatalf("unexpected completion output %q", stdout.String())
	}
	names := lines[:len(lines)-1]
	for i, line := range names {
		names[i], _, _ = strings.Cut(line, "\t")
	}
	return names, directive == ":0"
}

func completionTree(t *testing.T, directory string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		tree[path] = info.Mode().String()
		if entry.Type().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			tree[path] += string(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}
