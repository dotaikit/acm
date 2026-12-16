package cli

import (
	"strings"
	"testing"
)

func TestCommandTableMeetsGrammar(t *testing.T) {
	forbidden := map[string]bool{
		"rm": true, "mv": true, "ls": true, "del": true, "upd": true,
		"cfg": true, "env": true, "new": true, "acct": true, "imp": true,
		"exp": true, "stat": true,
	}
	allowedShort := map[string]bool{"diff": true, "pre": true, "to": true, "h": true, "y": true, "v": true, "j": true}
	var walk func(*cmdNode)
	walk = func(node *cmdNode) {
		t.Helper()
		if node.rawArgs {
			return
		}
		if node.name != "" {
			if forbidden[node.name] {
				t.Errorf("abbreviation %q is not an allowed command word", node.name)
			}
			if len(node.name) < 3 && !allowedShort[node.name] {
				t.Errorf("command %q is shorter than a full word", node.name)
			}
		}
		index := map[string]int{}
		for i, pos := range node.positionals {
			index[pos.name] = i
		}
		if clientAt, ok := index["client"]; ok {
			for _, later := range []string{"name", "old", "new", "file", "key", "version"} {
				if at, found := index[later]; found && at < clientAt {
					t.Errorf("%s puts <%s> before <client>", node.commandPath(), later)
				}
			}
		}
		for _, flag := range node.flags {
			if forbidden[flag.name] || (len(flag.name) < 3 && !allowedShort[flag.name]) {
				t.Errorf("%s flag %q is not a full word", node.commandPath(), flag.name)
			}
			if flag.alias != "" && !allowedShort[flag.alias] {
				t.Errorf("%s alias -%s is not an allowed short flag", node.commandPath(), flag.alias)
			}
		}
		args := append([]string{}, node.path...)
		code, stdout, stderr := runAt(t, append(args, "-h")...)
		if code != 0 || stdout == "" || stderr != "" {
			t.Errorf("%s -h = %d stdout %q stderr %q", node.commandPath(), code, stdout, stderr)
		}
		code, stdout, stderr = runAt(t, append(args, "--help")...)
		if code != 0 || stdout == "" || stderr != "" {
			t.Errorf("%s --help = %d stdout %q stderr %q", node.commandPath(), code, stdout, stderr)
		}
		code, stdout, stderr = runAt(t, append(args, "EXTRA")...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "acm: error:") {
			t.Errorf("%s EXTRA = %d stdout %q stderr %q", node.commandPath(), code, stdout, stderr)
		}
		for _, child := range node.children {
			if child.hidden && strings.Contains(helpText(node), child.name) {
				t.Errorf("%s help lists hidden %s", node.commandPath(), child.name)
			}
			walk(child)
		}
	}
	walk(commands())

	for _, args := range [][]string{
		{"schema", "list", "extra"},
		{"help", "extra"},
		{"version", "extra"},
	} {
		code, stdout, stderr := runAt(t, args...)
		if code != 2 || stdout != "" {
			t.Fatalf("%v = %d %q %q", args, code, stdout, stderr)
		}
	}
	code, _, stderr := runAt(t, "schema", "source", "codex", "--url", "https://example.test/schema.json", "--command", "true")
	if code != 2 || !strings.Contains(stderr, "--url") || !strings.Contains(stderr, "--command") {
		t.Fatalf("source conflict = %d %q", code, stderr)
	}
	code, _, stderr = runAt(t, "config", "create", "codex", "demo", "--model=demo")
	if strings.Contains(stderr, "unknown flag") {
		t.Fatalf("--model=demo: %q", stderr)
	}
	code, _, stderr = runAt(t, "client", "prompt", "codex")
	if strings.Contains(stderr, "was removed") {
		t.Fatalf("hidden alias removed: %q", stderr)
	}
	code, _, stderr = runAt(t, "__prompt", "codex")
	if code == 2 && strings.Contains(stderr, "unknown command") {
		t.Fatalf("__prompt unknown: %q", stderr)
	}
}

func runAt(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	return runCLIHome(t, args...)
}

func runCLIHome(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr strings.Builder
	code := RunWithOptions(args, &stdout, &stderr, Options{Home: t.TempDir()})
	return code, stdout.String(), stderr.String()
}

func TestVerbHelpDescribesEveryFlag(t *testing.T) {
	var walk func(*cmdNode)
	walk = func(node *cmdNode) {
		for _, flag := range node.flags {
			if strings.TrimSpace(flag.help) == "" || strings.Contains(flag.help, "\n") {
				t.Errorf("%s --%s needs a one-line description", node.commandPath(), flag.name)
			}
		}
		if node.run != nil && len(node.path) > 0 {
			text := helpText(node)
			head := node.summary + "\n\n"
			if node.note != "" {
				head += node.note + "\n\n"
			}
			if !strings.HasPrefix(text, head+"Usage:\n") {
				t.Errorf("%s help does not start with the description, an optional note, then Usage:\n%s", node.commandPath(), text)
			}
			usage := strings.Index(text, "\nUsage:\n")
			flags := strings.Index(text, "\nFlags:\n")
			example := strings.Index(text, "\nExample:\n")
			if usage < 0 || flags < usage || example < flags {
				t.Errorf("%s help sections out of order:\n%s", node.commandPath(), text)
			}
			for _, flag := range node.flags {
				line := ""
				for _, candidate := range strings.Split(text, "\n") {
					if strings.Contains(candidate, "--"+flag.name+" ") && strings.HasPrefix(candidate, "  ") && !strings.HasPrefix(candidate, "  acm ") {
						line = candidate
					}
				}
				if !strings.HasSuffix(line, flag.help) {
					t.Errorf("%s help has no description line for --%s:\n%s", node.commandPath(), flag.name, text)
				}
			}
		}
		for _, child := range node.children {
			walk(child)
		}
	}
	walk(commands())
}

func TestExclusiveFlagUsage(t *testing.T) {
	const endpoint = "[--endpoint <url> | --endpoint-stdin | --endpoint-file <path>]"
	for _, tc := range []struct{ command, want string }{
		{"config create", "acm config create <client> [name] [--description <text>] " + endpoint + " [--model <name>] [--api-key-stdin]"},
		{"config edit", "acm config edit <client> <name> [--description <text>] " + endpoint + " [--model <name>] [--api-key-stdin] [--keep-live | --take-config]"},
		{"schema source", "acm schema source <client> --url <url> | --url-file <path> | --url-stdin | --command <command>"},
	} {
		code, stdout, stderr := runAt(t, strings.Fields(tc.command+" --help")...)
		if code != 0 || stderr != "" || !strings.Contains(stdout, "\n  "+tc.want+"\n") {
			t.Errorf("%s help = %d %q %q", tc.command, code, stdout, stderr)
		}
	}
}

func TestExclusiveFlagDiagnostics(t *testing.T) {
	for _, tc := range []struct{ args, want string }{
		{"config use codex work --take-config --keep-live", "conflicting flags --keep-live and --take-config"},
		{"config use codex work --take-config --keep-live --discard --save", "conflicting flags --save and --discard"},
		{"config edit codex work --take-config --keep-live --endpoint-file=path --endpoint-stdin", "conflicting flags --endpoint-stdin and --endpoint-file"},
		{"config create codex work --endpoint-file=path --endpoint-stdin --endpoint=value", "conflicting flags --endpoint and --endpoint-stdin and --endpoint-file"},
		{"schema source codex --url-stdin --url-file=path --command=value --url=value", "conflicting flags --url and --command and --url-file and --url-stdin"},
		{"schema source codex", "missing --url <url> | --command <command> | --url-file <path> | --url-stdin"},
	} {
		if _, err := parseCommand(strings.Fields(tc.args)); err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, want %q", tc.args, err, tc.want)
		}
	}
}

func TestArgumentErrorsNameTheArgument(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"config", "use", "codex", "../x"}, `invalid config name "../x"`},
		{[]string{"config", "show", "codex", ".hidden"}, `invalid config name ".hidden"`},
		{[]string{"config", "rename", "codex", "work", "-x"}, `unknown flag "-x"`},
		{[]string{"config", "rename", "codex", "work", "a..b"}, `invalid config name "a..b"`},
		{[]string{"config", "edit", "codex", "work"}, "nothing to change"},
		{[]string{"config", "remove", "nope", "work"}, `unknown client "nope"`},
		{[]string{"schema", "source", "codex", "--url="}, "flag --url needs a value"},
		{[]string{"upgrade", "channel", "beta"}, `invalid channel "beta"`},
	} {
		code, stdout, stderr := runAt(t, c.args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, c.want) || strings.Contains(stderr, "invalid arguments") {
			t.Errorf("%v = %d stdout %q stderr %q, want %q", c.args, code, stdout, stderr, c.want)
		}
		if strings.Contains(stderr, "usage: ") {
			t.Errorf("%v printed an old usage string: %q", c.args, stderr)
		}
	}
}
