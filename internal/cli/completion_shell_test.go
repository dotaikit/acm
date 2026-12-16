package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCompletionShellScripts(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the shell fixtures run in the Linux test image")
	}
	home := completionFixture(t)
	dir := filepath.Join(home, "bin with 'quotes'")
	binary := filepath.Join(dir, "acm")
	build := exec.Command("go", "build", "-o", binary, "./cmd/acm")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build completion fixture: %v\n%s", err, out)
	}
	mustWriteFile(t, filepath.Join(home, "endpoint sample.json"), "{}", 0o600)
	for _, shell := range completionShells {
		t.Run(shell, func(t *testing.T) {
			run := func(script string, args ...string) string {
				return runCompletionFixture(t, home, binary, script, args...)
			}
			script := filepath.Join(home, "completion."+shell)
			generated := run(binary, "completion", shell)
			mustWriteFile(t, script, generated, 0o600)
			switch shell {
			case "bash":
				shell := requireCompletionTool(t, "bash")
				checkBash := `
if [[ $2 == package ]]; then
  source /usr/share/bash-completion/bash_completion
fi
source "$1"
complete -p acm | grep -q '_acm_complete' || exit 1
check() {
  local want=$1
  shift
  COMP_WORDS=(acm "$@")
  COMP_CWORD=$(("${#COMP_WORDS[@]}" - 1))
  _acm_complete
  if [[ ${#COMPREPLY[@]} != 1 || ${COMPREPLY[0]} != "$want" ]]; then
    printf 'expected %s; got <%s>\n' "$want" "${COMPREPLY[*]}"
    exit 1
  fi
}
check "work space" config use codex 'work\ s'
check "résumé" config show codex 'ré'
check "relay'\$;&[x]" config use codex "relay\\'"
check config config save codex --to = con
check 'endpoint sample.json' config create codex work --endpoint-file endpoint
check 'endpoint sample.json' config create codex work --endpoint-file = endpoint
COMP_WORDS=(acm client run codex -- "")
COMP_CWORD=5
_acm_complete
[[ ${#COMPREPLY[@]} == 0 ]]
`
				run(shell, "--noprofile", "--norc", "-c", checkBash, "bash", script, "standalone")
				if _, err := os.Stat("/usr/share/bash-completion/bash_completion"); err == nil {
					run(shell, "--noprofile", "--norc", "-c", checkBash, "bash", script, "package")
				}
			case "zsh":
				shell := requireCompletionTool(t, "zsh")
				run(shell, "-f", "-c", `
function compdef() { [[ "$*" == '_acm_complete acm' ]]; }
source "$1"
function compadd() {
  shift 3
  print -rl -- "$@"
  print -rl -- "${descriptions[@]}"
}
function compset() { return 0 }
function _files() { print NATIVE_FILES }
check() {
  local expected=$1
  shift
  words=(acm "$@")
  CURRENT=$#words
  PREFIX=$words[-1]
  local output=$(_acm_complete)
  if [[ "$output" != *"$expected"* ]]; then
    print -r -- "expected $expected; got $output"
    exit 1
  fi
}
check "work space" config use codex 'work\ s'
check "résumé" config show codex 'ré'
check "relay'\$;&[x]" config use codex "relay\\'"
check "Print a shell completion script." com
check NATIVE_FILES config create codex work --endpoint-file 'endpoint'
`, "zsh", script)
			case "fish":
				shell := requireCompletionTool(t, "fish")
				out := run(shell, "--no-config", "-c", `
source $argv[1]
complete -C 'acm config use codex work\ s'
complete -C 'acm config show codex ré'
complete -C "acm config use codex relay\\'"
complete -C 'acm com'
complete -C 'acm config create codex work --endpoint-file endpoint'
complete -C 'acm config create codex work --endpoint-file=endpoint'
`, script)
				for _, want := range []string{"work space", "résumé", "relay'\u0024;&[x]", "completion\tPrint a shell completion script.", "endpoint sample.json", "--endpoint-file=endpoint sample.json"} {
					if !strings.Contains(out, want) {
						t.Errorf("fish output %q lacks %q", out, want)
					}
				}
			case "powershell":
				if shell, err := exec.LookPath("pwsh"); err == nil {
					out := run(shell, "-NoProfile", "-Command", `
& $env:ACM_FIXTURE_BINARY completion powershell | Out-String | Invoke-Expression
foreach ($line in @('acm config use codex work', 'acm config show codex ré', 'acm config use codex rel', 'acm com', 'acm config create codex work --endpoint-file endpoint')) {
    (TabExpansion2 $line $line.Length).CompletionMatches | ForEach-Object { $_.CompletionText; $_.ToolTip }
}
$line = 'acm client run codex -- endpoint'
if ((TabExpansion2 $line $line.Length).CompletionMatches | Where-Object { $_.CompletionText }) {
    throw 'Completion supplied a candidate after --'
}`)
					for _, want := range []string{"'work space'", "résumé", "'relay''$;&[x]'", "Print a shell completion script.", "endpoint sample.json"} {
						if !strings.Contains(out, want) {
							t.Errorf("PowerShell output %q lacks %q", out, want)
						}
					}
					break
				}
				t.Log("pwsh is absent; checking the generated native callback and driving its backend with a stand-in")
				testPowerShellCompletionStandIn(t, generated, resolvedTestPath(t, binary), run)
			}
		})
	}
}

func testPowerShellCompletionStandIn(t *testing.T, script, binary string, run func(string, ...string) string) {
	t.Helper()
	for _, statement := range []string{
		"Register-ArgumentCompleter -Native -CommandName acm, acm.exe",
		"$words = @('__complete')",
		"$words += [string]$value",
		"$start.FileName = '" + strings.ReplaceAll(binary, "'", "''") + "'",
		"$start.StandardOutputEncoding = [Text.Encoding]::UTF8",
		"[System.Management.Automation.CompletionCompleters]::CompleteFilename($value)",
		"::new($text, $name, 'ParameterValue', $description)",
	} {
		if !strings.Contains(script, statement) {
			t.Errorf("missing PowerShell callback statement %q", statement)
		}
	}
	quotePattern := regexp.MustCompile(`(?m)\$name -match '(\^\[.*\]\+\$)'`)
	match := quotePattern.FindStringSubmatch(script)
	if len(match) != 2 {
		t.Fatal("native callback has no quoting rule")
	}
	bare := regexp.MustCompile(match[1])
	for _, test := range []struct {
		words []string
		want  string
	}{
		{[]string{"config", "use", "codex", "work "}, "'work space'"},
		{[]string{"config", "show", "codex", "ré"}, "résumé"},
		{[]string{"config", "use", "codex", "relay'"}, "'relay''$;&[x]'"},
	} {
		lines := strings.Split(strings.TrimSpace(run(binary, append([]string{"__complete"}, test.words...)...)), "\n")
		if len(lines) != 2 || lines[1] != ":4" {
			t.Fatalf("unexpected native protocol for %q: %q", test.words, lines)
		}
		name, _, _ := strings.Cut(lines[0], "\t")
		if !bare.MatchString(name) {
			name = "'" + strings.ReplaceAll(name, "'", "''") + "'"
		}
		if name != test.want {
			t.Errorf("PowerShell callback for %q provides %q, want %q", test.words, name, test.want)
		}
	}
	root := strings.Split(strings.TrimSpace(run(binary, "__complete", "com")), "\n")
	if !slices.Contains(root, "completion\tPrint a shell completion script.") {
		t.Errorf("PowerShell callback root output lacks description: %q", root)
	}
	if out := run(binary, "__complete", "config", "create", "codex", "work", "--endpoint-file", ""); out != ":0\n" {
		t.Errorf("PowerShell callback did not request native file completion: %q", out)
	}
}

func requireCompletionTool(t *testing.T, name string) string {
	t.Helper()
	binary, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s is absent from the offline test image", name)
	}
	return binary
}

func runCompletionFixture(t *testing.T, home, binary, command string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	call := exec.CommandContext(ctx, command, args...)
	call.Env = []string{"HOME=" + home, "PATH=" + filepath.Dir(binary) + string(os.PathListSeparator) + os.Getenv("PATH"),
		"ACM_FIXTURE_BINARY=" + binary, "LANG=C.UTF-8", "TERM=dumb", "USERPROFILE=" + home,
		"LOCALAPPDATA=" + home, "APPDATA=" + home, "TMP=" + home, "TEMP=" + home}
	call.Dir = home
	out, err := call.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %q: %v\n%s", filepath.Base(command), args, err, out)
	}
	return string(out)
}
