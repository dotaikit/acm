package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var versionPattern = regexp.MustCompile(`[0-9]+\.[0-9]+\.[0-9]+`)

type ClientRuntime struct {
	LookPath func(string) (string, error)
	Alias    func(string) (string, bool)
	Latest   func(id string) (string, error)
	Fetch    func(id, version, dest string) error
	Run      func(path string, args []string) error
}

type ManagedClient struct {
	ID     string
	Binary string
}

func managedClientSpecs() []ManagedClient {
	return []ManagedClient{
		{ID: "codex", Binary: "codex"},
		{ID: "claude", Binary: "claude"},
		{ID: "gemini", Binary: "gemini"},
		{ID: "grok", Binary: "grok"},
	}
}

func knownManagedClient(id string) (ManagedClient, bool) {
	for _, spec := range managedClientSpecs() {
		if spec.ID == id {
			return spec, true
		}
	}
	return ManagedClient{}, false
}

func ManagedClientInstalled(home, id string) (bool, error) {
	if _, ok := knownManagedClient(id); !ok {
		return false, nil
	}
	version, err := currentManagedVersion(home, id)
	return version != "", err
}

func InstallManagedClient(home, id, version string, runtime ClientRuntime) (string, error) {
	spec, ok := knownManagedClient(id)
	if !ok {
		return "", &SwitchFailure{Code: 2, Text: "usage: acm client install <codex|claude|gemini|grok>"}
	}
	if version == "" {
		if runtime.Latest == nil {
			return "", errors.New("latest version lookup is unavailable")
		}
		latest, err := runtime.Latest(id)
		if err != nil {
			return "", err
		}
		version = latest
	}
	if version == "" || strings.Contains(version, "/") || strings.Contains(version, "..") {
		return "", fmt.Errorf("invalid version %q", version)
	}
	if err := installManagedVersion(home, spec, version, runtime); err != nil {
		return "", err
	}
	if err := activateManagedVersion(home, spec, version); err != nil {
		return "", err
	}
	return fmt.Sprintf("installed %s %s", spec.ID, version), nil
}

func UpdateManagedClients(home string, checkOnly bool, runtime ClientRuntime) ([]string, error) {
	return updateManagedClients(home, "", checkOnly, runtime)
}

func updateManagedClients(home, onlyID string, checkOnly bool, runtime ClientRuntime) ([]string, error) {
	var lines []string
	var failed error
	for _, spec := range managedClientSpecs() {
		if onlyID != "" && spec.ID != onlyID {
			continue
		}
		current, err := currentManagedVersion(home, spec.ID)
		if err != nil {
			return lines, err
		}
		if current == "" {
			lines = append(lines, spec.ID+"\tmissing")
			continue
		}
		pinned, pinErr := pinnedVersion(home, spec.ID)
		if pinErr != nil {
			return lines, pinErr
		}
		target := pinned
		if target == "" && runtime.Latest != nil {
			target, err = runtime.Latest(spec.ID)
			if err != nil {
				lines = append(lines, fmt.Sprintf("%s\t%s\t-\tunknown", spec.ID, current))
				continue
			}
		}
		shouldMove := target != "" && target != current && (pinned != "" || versionLess(current, target))
		if !shouldMove {
			state := "current"
			if pinned != "" && pinned == current {
				state = "pinned"
			}
			lines = append(lines, fmt.Sprintf("%s\t%s\t%s", spec.ID, current, state))
			continue
		}
		if checkOnly {
			lines = append(lines, fmt.Sprintf("%s\t%s\t%s\tupdate", spec.ID, current, target))
			continue
		}
		if err := installManagedVersion(home, spec, target, runtime); err != nil {
			failed = errors.Join(failed, fmt.Errorf("update %s: %w", spec.ID, err))
			continue
		}
		if err := activateManagedVersion(home, spec, target); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		lines = append(lines, fmt.Sprintf("updated %s %s", spec.ID, target))
	}
	return lines, failed
}

func ListManagedClients(home string, runtime ClientRuntime) ([]string, error) {
	var lines []string
	for _, spec := range managedClientSpecs() {
		current, err := currentManagedVersion(home, spec.ID)
		if err != nil {
			return nil, err
		}
		if current == "" {
			lines = append(lines, spec.ID+"\tmanaged\tmissing")
		} else {
			lines = append(lines, fmt.Sprintf("%s\tmanaged\t%s", spec.ID, current))
		}
		if runtime.LookPath != nil {
			path, err := runtime.LookPath(spec.Binary)
			if err == nil && path != "" && !clientPathsEqual(path, shimPath(home, spec.ID)) {
				lines = append(lines, fmt.Sprintf("%s\tpath\t%s", spec.ID, path))
			}
		}
		if runtime.Alias != nil {
			if alias, ok := runtime.Alias(spec.Binary); ok && alias != "" {
				lines = append(lines, fmt.Sprintf("%s\talias\t%s", spec.ID, alias))
			}
		}
	}
	return lines, nil
}

func PinManagedClient(home, id, version string) error {
	if _, ok := knownManagedClient(id); !ok {
		return &SwitchFailure{Code: 2, Text: "usage: acm client pin <codex|claude|gemini|grok> <version>"}
	}
	if version == "" || strings.Contains(version, "/") || strings.Contains(version, "..") {
		return fmt.Errorf("invalid version %q", version)
	}
	return writePrivateFile(pinPath(home, id), []byte(version+"\n"))
}

func UnpinManagedClient(home, id string) error {
	if _, ok := knownManagedClient(id); !ok {
		return &SwitchFailure{Code: 2, Text: "usage: acm client unpin <codex|claude|gemini|grok>"}
	}
	err := os.Remove(pinPath(home, id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func ManagedClientBinary(home, id string) (string, error) {
	spec, ok := knownManagedClient(id)
	if !ok {
		return "", &SwitchFailure{Code: 2, Text: "usage: acm client run <codex|claude|gemini|grok> -- [args]"}
	}
	version, err := currentManagedVersion(home, id)
	if err != nil {
		return "", err
	}
	if version == "" {
		return "", fmt.Errorf("%s is not installed in ~/.acm/clients", spec.ID)
	}
	return filepath.Join(versionDir(home, spec.ID, version), spec.Binary), nil
}

func ClientEnvLine(home string) string {
	return fmt.Sprintf("export PATH=\"%s/.acm/bin:$PATH\"", home)
}

func installManagedVersion(home string, spec ManagedClient, version string, runtime ClientRuntime) error {
	if runtime.Fetch == nil {
		return fmt.Errorf("%s: no release package can be written into the acm prefix", spec.ID)
	}
	dest := versionDir(home, spec.ID, version)
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return err
	}
	binary := filepath.Join(dest, spec.Binary)
	if _, err := os.Stat(binary); errors.Is(err, os.ErrNotExist) {
		if err := runtime.Fetch(spec.ID, version, dest); err != nil {
			os.RemoveAll(dest)
			return err
		}
	} else if err != nil {
		return err
	}
	if err := os.Chmod(binary, 0o755); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func activateManagedVersion(home string, spec ManagedClient, version string) error {
	link := currentLink(home, spec.ID)
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		return err
	}
	tmp := link + ".tmp"
	os.Remove(tmp)
	if err := os.Symlink(version, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, link); err != nil {
		os.Remove(tmp)
		return err
	}
	shim := shimPath(home, spec.ID)
	if err := writeNpmWrapper(home); err != nil {
		return err
	}
	body := clientShim(spec)
	if err := os.MkdirAll(filepath.Dir(shim), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(shim, []byte(body), 0o755); err != nil {
		return err
	}
	return os.Chmod(shim, 0o755)
}

// ClientShimNoticeEnv requests the update notice as part of the managed launch.
const ClientShimNoticeEnv = "ACM_CLIENT_SHIM_NOTICE"

func clientShim(spec ManagedClient) string {
	target := fmt.Sprintf("$here/../clients/%s/current/%s", spec.ID, spec.Binary)
	block := shimBlock(spec)
	prompt := fmt.Sprintf("if [ -z \"$blocked\" ] && [ -t 2 ]; then command -v acm >/dev/null 2>&1 && acm client prompt %s >&2 || true; fi\n", spec.ID)
	head := `#!/bin/sh
set -eu
here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
export PATH="$here/../libexec:$PATH"
`
	delegate := fmt.Sprintf(`if [ -t 0 ] && command -v acm >/dev/null 2>&1; then
  if [ -t 2 ]; then export %s=1; fi
  exec acm client run %s -- "$@"
fi
`, ClientShimNoticeEnv, spec.ID)
	switch spec.ID {
	case "codex":
		return fmt.Sprintf("%s%s%s%sexec \"%s\" -c check_for_update_on_startup=false \"$@\"\n", head, block, delegate, prompt, target)
	case "claude":
		return fmt.Sprintf("%s%sexport DISABLE_AUTOUPDATER=1\n%s%sexec \"%s\" \"$@\"\n", head, block, delegate, prompt, target)
	default:
		return fmt.Sprintf("%s%s%s%sexec \"%s\" \"$@\"\n", head, block, delegate, prompt, target)
	}
}

func shimBlock(spec ManagedClient) string {
	words := "update"
	if spec.ID == "claude" {
		words = "update|install|migrate-installer"
	}
	return fmt.Sprintf("blocked=\nfor arg in \"$@\"; do\n  case \"$arg\" in\n    -*) continue ;;\n    %s) blocked=1; break ;;\n    *) break ;;\n  esac\ndone\nif [ -n \"$blocked\" ]; then\n  echo \"%s\" >&2\n  exit 1\nfi\n", words, UpdateBlockedMessage(spec.ID))
}

func ManagedClientBlocked(id string, args []string) bool {
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if arg == "update" || (id == "claude" && (arg == "install" || arg == "migrate-installer")) {
			return true
		}
		return false
	}
	return false
}

func ManagedClientArgs(id string, args []string) []string {
	if id == "codex" && !ManagedClientBlocked(id, args) {
		return append([]string{"-c", "check_for_update_on_startup=false"}, args...)
	}
	return args
}

func PrependPath(env []string, dir string) []string {
	out := append([]string{}, env...)
	for i, entry := range out {
		if strings.HasPrefix(entry, "PATH=") {
			out[i] = "PATH=" + dir + ":" + strings.TrimPrefix(entry, "PATH=")
			return out
		}
	}
	return append(out, "PATH="+dir)
}

func AccountEnvShadow(id string, env []string) []string {
	keys := map[string][]string{
		"codex":  {"OPENAI_API_KEY"},
		"claude": {"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"},
		"gemini": {"GEMINI_API_KEY", "GOOGLE_API_KEY"},
		"grok":   {"XAI_API_KEY"},
	}
	var warnings []string
	for _, key := range keys[id] {
		for _, entry := range env {
			name, value, ok := strings.Cut(entry, "=")
			if ok && name == key && value != "" {
				warnings = append(warnings, "acm: "+key+" is set, so the client may not use the switched account.")
			}
		}
	}
	return warnings
}

func ManagedClientEnv(id string, env []string) []string {
	if id != "claude" {
		return env
	}
	return append(append([]string{}, env...), "DISABLE_AUTOUPDATER=1")
}

func writeNpmWrapper(home string) error {
	path := filepath.Join(home, ".acm", "libexec", "npm")
	body := `#!/bin/sh
set -eu
here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
real=""
IFS=:
for dir in $PATH; do
  if [ -z "$dir" ] || [ "$dir" = "$here" ] || [ "$dir/npm" -ef "$0" ]; then
    continue
  fi
  if [ -x "$dir/npm" ] && [ ! -d "$dir/npm" ]; then
    real=$dir/npm
    break
  fi
done
unset IFS
if [ -z "$real" ]; then
  echo "acm: npm not found" >&2
  exit 127
fi
if command -v acm >/dev/null 2>&1; then
  set +e
  acm client npm-upgrade -- "$@"
  status=$?
  set -e
  if [ "$status" -eq 0 ]; then
    exit 0
  fi
  if [ "$status" -ne 10 ]; then
    exit "$status"
  fi
fi
exec "$real" "$@"
`
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		return err
	}
	return os.Chmod(path, 0o755)
}

func currentManagedVersion(home, id string) (string, error) {
	target, err := os.Readlink(currentLink(home, id))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return target, nil
}

func pinnedVersion(home, id string) (string, error) {
	data, err := os.ReadFile(pinPath(home, id))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func versionDir(home, id, version string) string {
	return filepath.Join(home, ".acm", "clients", id, version)
}

func currentLink(home, id string) string {
	return filepath.Join(home, ".acm", "clients", id, "current")
}

func pinPath(home, id string) string {
	return filepath.Join(home, ".acm", "clients", id, "pin")
}

func shimPath(home, id string) string {
	return filepath.Join(home, ".acm", "bin", id)
}

func versionLess(current, latest string) bool {
	currentParts := splitVersion(current)
	latestParts := splitVersion(latest)
	if currentParts == nil || latestParts == nil {
		return normalizeVersion(current) != normalizeVersion(latest)
	}
	for i := 0; i < len(currentParts) || i < len(latestParts); i++ {
		var left, right int
		if i < len(currentParts) {
			left = currentParts[i]
		}
		if i < len(latestParts) {
			right = latestParts[i]
		}
		if left < right {
			return true
		}
		if left > right {
			return false
		}
	}
	return false
}

func splitVersion(version string) []int {
	version = normalizeVersion(versionPattern.FindString(version))
	if version == "" {
		return nil
	}
	parts := strings.Split(version, ".")
	numbers := make([]int, len(parts))
	for i, part := range parts {
		n, err := fmt.Sscanf(part, "%d", &numbers[i])
		if err != nil || n != 1 {
			return nil
		}
	}
	return numbers
}

func clientPathsEqual(left, right string) bool {
	leftAbs, errA := filepath.Abs(left)
	rightAbs, errB := filepath.Abs(right)
	if errA != nil || errB != nil {
		return left == right
	}
	return leftAbs == rightAbs
}
