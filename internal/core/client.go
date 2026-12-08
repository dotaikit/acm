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
		return "", unknownClient(id)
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

// ClientUpdate is one client's result from 'acm client update'.
type ClientUpdate struct {
	Client string
	// State is "not installed", "current", "pinned", "unknown" (the latest
	// version could not be read), "update" (check only), or "updated".
	State   string
	Current string
	Target  string
}

// Line is the human form of an update result.
func (u ClientUpdate) Line() string {
	switch u.State {
	case "not installed":
		return u.Client + "\tnot installed"
	case "unknown":
		return fmt.Sprintf("%s\t%s\t-\tunknown", u.Client, u.Current)
	case "update":
		return fmt.Sprintf("%s\t%s\t%s\tupdate", u.Client, u.Current, u.Target)
	case "updated":
		return fmt.Sprintf("updated %s %s", u.Client, u.Target)
	default:
		return fmt.Sprintf("%s\t%s\t%s", u.Client, u.Current, u.State)
	}
}

func UpdateManagedClients(home string, checkOnly bool, runtime ClientRuntime) ([]string, error) {
	updates, err := UpdateClients(home, "", checkOnly, runtime)
	return updateLines(updates), err
}

func UpdateManagedClient(home, id string, checkOnly bool, runtime ClientRuntime) ([]string, error) {
	updates, err := UpdateClients(home, id, checkOnly, runtime)
	return updateLines(updates), err
}

func updateLines(updates []ClientUpdate) []string {
	var lines []string
	for _, update := range updates {
		lines = append(lines, update.Line())
	}
	return lines
}

// UpdateClients checks or updates one client (id) or every client (id "").
// A failed install is joined into the error; the other clients still run.
func UpdateClients(home, id string, checkOnly bool, runtime ClientRuntime) ([]ClientUpdate, error) {
	if id != "" {
		if _, ok := knownManagedClient(id); !ok {
			return nil, unknownClient(id)
		}
	}
	var out []ClientUpdate
	var failed error
	for _, spec := range managedClientSpecs() {
		if id != "" && spec.ID != id {
			continue
		}
		current, err := currentManagedVersion(home, spec.ID)
		if err != nil {
			return out, err
		}
		if current == "" {
			out = append(out, ClientUpdate{Client: spec.ID, State: "not installed"})
			continue
		}
		pinned, pinErr := pinnedVersion(home, spec.ID)
		if pinErr != nil {
			return out, pinErr
		}
		target := pinned
		if target == "" && runtime.Latest != nil {
			target, err = runtime.Latest(spec.ID)
			if err != nil {
				out = append(out, ClientUpdate{Client: spec.ID, State: "unknown", Current: current})
				continue
			}
		}
		shouldMove := target != "" && target != current && (pinned != "" || versionLess(current, target))
		if !shouldMove {
			state := "current"
			if pinned != "" && pinned == current {
				state = "pinned"
			}
			out = append(out, ClientUpdate{Client: spec.ID, State: state, Current: current, Target: current})
			continue
		}
		if checkOnly {
			out = append(out, ClientUpdate{Client: spec.ID, State: "update", Current: current, Target: target})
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
		out = append(out, ClientUpdate{Client: spec.ID, State: "updated", Current: current, Target: target})
	}
	return out, failed
}

// ClientInfo is one row of 'acm client list'.
type ClientInfo struct {
	Client    string
	Installed bool
	Version   string
	// Path is another binary of the same name found on PATH, if any.
	Path string
}

func ListManagedClients(home string, runtime ClientRuntime) ([]string, error) {
	infos, err := ManagedClientInfos(home, runtime)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, info := range infos {
		lines = append(lines, info.Lines()...)
	}
	return lines, nil
}

// Lines is the human form of a client row.
func (info ClientInfo) Lines() []string {
	version := info.Version
	if !info.Installed {
		version = "not installed"
	}
	lines := []string{fmt.Sprintf("%s\tmanaged\t%s", info.Client, version)}
	if info.Path != "" {
		lines = append(lines, fmt.Sprintf("%s\tpath\t%s", info.Client, info.Path))
	}
	return lines
}

func ManagedClientInfos(home string, runtime ClientRuntime) ([]ClientInfo, error) {
	var out []ClientInfo
	for _, spec := range managedClientSpecs() {
		current, err := currentManagedVersion(home, spec.ID)
		if err != nil {
			return nil, err
		}
		info := ClientInfo{Client: spec.ID, Installed: current != "", Version: current}
		if runtime.LookPath != nil {
			path, err := runtime.LookPath(spec.Binary)
			if err == nil && path != "" && !clientPathsEqual(path, shimPath(home, spec.ID)) {
				info.Path = path
			}
		}
		out = append(out, info)
	}
	return out, nil
}

func PinManagedClient(home, id, version string) error {
	if _, ok := knownManagedClient(id); !ok {
		return unknownClient(id)
	}
	if version == "" || strings.Contains(version, "/") || strings.Contains(version, "..") {
		return fmt.Errorf("invalid version %q", version)
	}
	return writePrivateFile(pinPath(home, id), []byte(version+"\n"))
}

func UnpinManagedClient(home, id string) error {
	if _, ok := knownManagedClient(id); !ok {
		return unknownClient(id)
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
		return "", unknownClient(id)
	}
	version, err := currentManagedVersion(home, id)
	if err != nil {
		return "", err
	}
	if version == "" {
		return "", fail(1, spec.ID+" is not installed", nothingChanged, "Run 'acm client install "+spec.ID+"'")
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
	if err := writeNpmWrapper(home); err != nil {
		return err
	}
	return writeGeneratedFile(shimPath(home, spec.ID), clientShim(spec))
}

// ClientShimNoticeEnv requests the update notice as part of the managed launch.
const ClientShimNoticeEnv = "ACM_CLIENT_SHIM_NOTICE"

// ShimProtocol is how the shims and the npm wrapper call acm. Raise it when
// that changes.
const ShimProtocol = 2

// generatedLine heads every file acm generates (R20).
func generatedLine() string {
	return fmt.Sprintf("# generated by acm %s; protocol %d\n", Version, ShimProtocol)
}

// writeGeneratedFile replaces path atomically, so a shell running the old
// script keeps reading the old file.
func writeGeneratedFile(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(path, []byte(body), 0o755)
}

// RefreshShims rewrites each managed shim, and the npm wrapper, whose
// content differs from what this acm generates. A shim is managed when its
// client is installed. It returns the paths it rewrote.
func RefreshShims(home string) ([]string, error) {
	var wrote []string
	installed := false
	for _, spec := range managedClientSpecs() {
		current, err := currentManagedVersion(home, spec.ID)
		if err != nil {
			return wrote, err
		}
		if current == "" {
			continue
		}
		installed = true
		path := shimPath(home, spec.ID)
		changed, err := refreshGeneratedFile(path, clientShim(spec))
		if err != nil {
			return wrote, err
		}
		if changed {
			wrote = append(wrote, path)
		}
	}
	if !installed {
		return wrote, nil
	}
	path := npmWrapperPath(home)
	changed, err := refreshGeneratedFile(path, npmWrapper())
	if err != nil {
		return wrote, err
	}
	if changed {
		wrote = append(wrote, path)
	}
	return wrote, nil
}

func refreshGeneratedFile(path, body string) (bool, error) {
	data, err := os.ReadFile(path)
	if err == nil && string(data) == body {
		return false, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return true, writeGeneratedFile(path, body)
}

// clientShim is the launcher in ~/.acm/bin. When acm is on PATH it always
// hands over to 'acm client run', which applies the update block, the
// notice, and the client flags. Only without acm does it run the client
// directly.
func clientShim(spec ManagedClient) string {
	target := fmt.Sprintf("$here/../clients/%s/current/%s", spec.ID, spec.Binary)
	head := "#!/bin/sh\n" + generatedLine() + `set -eu
here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
export PATH="$here/../libexec:$PATH"
`
	delegate := fmt.Sprintf(`if command -v acm >/dev/null 2>&1; then
  if [ -t 2 ]; then export %s=1; fi
  exec acm client run %s -- "$@"
fi
`, ClientShimNoticeEnv, spec.ID)
	block := shimBlock(spec)
	switch spec.ID {
	case "codex":
		return fmt.Sprintf("%s%s%sexec \"%s\" -c check_for_update_on_startup=false \"$@\"\n", head, delegate, block, target)
	case "claude":
		return fmt.Sprintf("%s%s%sexport DISABLE_AUTOUPDATER=1\nexec \"%s\" \"$@\"\n", head, delegate, block, target)
	default:
		return fmt.Sprintf("%s%s%sexec \"%s\" \"$@\"\n", head, delegate, block, target)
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
				warnings = append(warnings, "acm: warning: "+key+" is set, so the client may not use the current config.")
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

func npmWrapperPath(home string) string {
	return filepath.Join(home, ".acm", "libexec", "npm")
}

func writeNpmWrapper(home string) error {
	return writeGeneratedFile(npmWrapperPath(home), npmWrapper())
}

// npmWrapper is ~/.acm/libexec/npm. It asks 'acm __npm-guard' whether npm
// may run (exit 10 means "run the real npm"), then runs the next npm on PATH.
func npmWrapper() string {
	return "#!/bin/sh\n" + generatedLine() + `set -eu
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
  echo "acm: error: npm was not found on PATH. Install npm, then retry." >&2
  exit 127
fi
if command -v acm >/dev/null 2>&1; then
  set +e
  acm __npm-guard -- "$@"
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
