package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var ErrNoClientVersionChecked = errors.New("could not read the latest version for any installed client")
var ErrNoInstalledClientToCheck = errors.New("no installed clients were available to check")

var ErrClientUpdateChanged = errors.New("client state changed during update")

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
	var expectedPin *string
	if version == "" {
		pin, err := pinnedVersion(home, id)
		if err != nil {
			return "", err
		}
		expectedPin = &pin
		version = pin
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
	alreadyInstalled, err := installManagedVersion(home, spec, version, runtime, "", expectedPin)
	if err != nil {
		return "", err
	}
	if alreadyInstalled {
		return fmt.Sprintf("%s %s is already installed", spec.ID, version), nil
	}
	return fmt.Sprintf("installed %s %s", spec.ID, version), nil
}

// ClientUpdate is one client's result from 'acm client update'.
type ClientUpdate struct {
	Client string
	// State is "not installed", "current", "pinned", "latest unreadable",
	// "invalid pin", "update" (check only), "updated", or "update failed".
	State   string
	Current string
	Target  string
}

// Line is the human form of an update result.
func (u ClientUpdate) Line() string {
	switch u.State {
	case "not installed":
		return u.Client + "\tnot installed"
	case "latest unreadable":
		return fmt.Sprintf("%s\t%s\t-\t%s", u.Client, u.Current, u.State)
	case "update":
		return fmt.Sprintf("%s\t%s\t%s\tupdate", u.Client, u.Current, u.Target)
	case "updated":
		return fmt.Sprintf("updated %s %s", u.Client, u.Target)
	case "update failed":
		return fmt.Sprintf("%s\t%s\t%s\t%s", u.Client, u.Current, u.Target, u.State)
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
	checked := 0
	unreadable := 0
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
			state := "update failed"
			if errors.Is(pinErr, errInvalidStoredPin) {
				state = "invalid pin"
			}
			out = append(out, ClientUpdate{Client: spec.ID, State: state, Current: current})
			failed = errors.Join(failed, pinErr)
			continue
		}
		target := pinned
		if target == "" {
			if runtime.Latest != nil {
				target, err = runtime.Latest(spec.ID)
			}
			if err != nil || validateManagedVersion(target) != nil {
				out = append(out, ClientUpdate{Client: spec.ID, State: "latest unreadable", Current: current})
				unreadable++
				continue
			}
		}
		checked++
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
		if _, err := installManagedVersion(home, spec, target, runtime, current, &pinned); err != nil {
			if active, readErr := currentManagedVersion(home, spec.ID); readErr == nil {
				current = active
			}
			out = append(out, ClientUpdate{Client: spec.ID, State: "update failed", Current: current, Target: target})
			err = fmt.Errorf("update %s: %w", spec.ID, err)
			if pinned != "" && !errors.Is(err, ErrClientUpdateChanged) && !errors.Is(err, context.Canceled) {
				err = fmt.Errorf("%w. The active version was kept. Run 'acm client pin %s <version>' or 'acm client unpin %s', then retry", err, spec.ID, spec.ID)
			}
			failed = errors.Join(failed, err)
			if errors.Is(err, context.Canceled) {
				break
			}
			continue
		}
		out = append(out, ClientUpdate{Client: spec.ID, State: "updated", Current: current, Target: target})
	}
	if checked == 0 && failed == nil {
		if unreadable != 0 {
			return out, ErrNoClientVersionChecked
		}
		return out, ErrNoInstalledClientToCheck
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
	if err := validateManagedVersion(version); err != nil {
		return err
	}
	lock, err := lockClientVersion(home, id)
	if err != nil {
		return err
	}
	defer lock.Close()
	return writePrivateFile(pinPath(home, id), []byte(version+"\n"))
}

func UnpinManagedClient(home, id string) error {
	if _, ok := knownManagedClient(id); !ok {
		return unknownClient(id)
	}
	if _, err := os.Stat(filepath.Dir(pinPath(home, id))); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	lock, err := lockClientVersion(home, id)
	if err != nil {
		return err
	}
	defer lock.Close()
	err = os.Remove(pinPath(home, id))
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
	// Legacy installations may still have a selector as their version name.
	// Accept a safe local component here so they can run until reinstalled.
	if !safeManagedVersionDir(version) {
		return "", fmt.Errorf("%s: current does not name a managed version directory", id)
	}
	dir := versionDir(home, spec.ID, version)
	path, err := managedLauncher(dir, spec.Binary)
	if err != nil {
		return filepath.Join(dir, spec.Binary), err
	}
	return path, nil
}

func ClientEnvLine(home string) string {
	return fmt.Sprintf("export PATH=\"%s/.acm/bin:$PATH\"", home)
}

var managedVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

func safeManagedVersionDir(version string) bool {
	name := strings.ToLower(version)
	return filepath.IsLocal(version) && managedVersionPattern.MatchString(version) && !strings.Contains(version, "..") &&
		!strings.HasSuffix(version, ".") && name != "current" && name != "current.tmp" && name != "pin"
}

func installManagedVersion(home string, spec ManagedClient, version string, runtime ClientRuntime, expectedCurrent string, expectedPin *string) (bool, error) {
	if err := validateManagedVersion(version); err != nil {
		return false, err
	}
	dest := versionDir(home, spec.ID, version)
	parent := filepath.Dir(dest)
	if err := makeAcmDir(home, parent); err != nil {
		return false, err
	}
	var candidate string
	keepStage := false
	if _, err := managedLauncher(dest, spec.Binary); errors.Is(err, os.ErrNotExist) {
		if runtime.Fetch == nil {
			return false, fmt.Errorf("%s: no release package can be written into the acm prefix", spec.ID)
		}
		stage, err := os.MkdirTemp(parent, ".install-")
		if err != nil {
			return false, err
		}
		defer func() {
			if !keepStage {
				_ = os.RemoveAll(stage)
			}
		}()
		candidate = filepath.Join(stage, "version")
		if err := os.Mkdir(candidate, 0o700); err != nil {
			return false, err
		}
		if err := runtime.Fetch(spec.ID, version, candidate); err != nil {
			return false, err
		}
		if _, err := managedLauncher(candidate, spec.Binary); err != nil {
			return false, fmt.Errorf("%s: invalid staged launcher: %w", spec.ID, err)
		}
		if err := repairManagedVersion(candidate); err != nil {
			return false, err
		}
	} else if err != nil {
		return false, err
	}

	lock, err := lockClientVersion(home, spec.ID)
	if err != nil {
		return false, err
	}
	defer lock.Close()
	current, err := currentManagedVersion(home, spec.ID)
	if err != nil {
		return false, err
	}
	if expectedCurrent != "" && current != expectedCurrent && current != version {
		return false, fmt.Errorf("%w: %s version changed", ErrClientUpdateChanged, spec.ID)
	}
	if expectedPin != nil {
		pin, err := pinnedVersion(home, spec.ID)
		if err != nil {
			return false, err
		}
		if pin != *expectedPin {
			action := "install"
			if expectedCurrent != "" {
				action = "update"
			}
			return false, fmt.Errorf("%w: %s pin changed during %s", ErrClientUpdateChanged, spec.ID, action)
		}
	}
	binary, err := managedLauncher(dest, spec.Binary)
	alreadyInstalled := err == nil && current == version
	if errors.Is(err, os.ErrNotExist) && candidate != "" {
		// Move an incomplete directory made by an older acm aside so it can
		// be restored if publication fails.
		previous := filepath.Join(filepath.Dir(candidate), "incomplete")
		if err := os.Rename(dest, previous); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		publishErr := os.Rename(candidate, dest)
		if publishErr == nil {
			binary, publishErr = managedLauncher(dest, spec.Binary)
			if publishErr != nil {
				if moveErr := os.Rename(dest, candidate); moveErr != nil {
					keepStage = true
					return false, fmt.Errorf("could not move the invalid publication aside; inspect %q: %w", previous, errors.Join(publishErr, moveErr))
				}
			}
		}
		if publishErr != nil {
			if restoreErr := os.Rename(previous, dest); restoreErr != nil && !errors.Is(restoreErr, os.ErrNotExist) {
				keepStage = true
				return false, fmt.Errorf("could not publish staged version or restore the incomplete version saved in %q: %w", previous, errors.Join(publishErr, restoreErr))
			}
			return false, publishErr
		}
	} else if err != nil {
		return false, err
	}
	if err := repairManagedVersion(dest); err != nil {
		return false, err
	}
	if err := os.Chmod(binary, 0o755); err != nil {
		return false, err
	}
	return alreadyInstalled, activateManagedVersion(home, spec, version)
}

func managedLauncher(dir, name string) (string, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("managed version path must be a directory")
	}
	if err := checkManagedOwner(dir, info); err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	launcher, err := filepath.EvalSymlinks(filepath.Join(root, name))
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(launcher, root+string(os.PathSeparator)) {
		return "", errors.New("managed launcher resolves outside its version directory")
	}
	info, err = os.Stat(launcher)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("managed launcher is not a regular file")
	}
	if err := checkManagedOwner(launcher, info); err != nil {
		return "", err
	}
	return launcher, nil
}

func lockClientVersion(home, id string) (io.Closer, error) {
	dir := filepath.Dir(currentLink(home, id))
	if err := makeAcmDir(home, dir); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(switchLockWait)
	for {
		lock, acquired, err := tryLockFile(filepath.Join(dir, ".install.lock"))
		if err != nil || acquired {
			return lock, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%s: another acm command is publishing a client version", id)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func activateManagedVersion(home string, spec ManagedClient, version string) error {
	if err := writeNpmWrapper(home); err != nil {
		return err
	}
	if err := writeGeneratedFile(home, shimPath(home, spec.ID), clientShim(spec)); err != nil {
		return err
	}
	link := currentLink(home, spec.ID)
	tmp := link + ".tmp"
	os.Remove(tmp)
	if err := os.Symlink(version, tmp); err != nil {
		return err
	}
	defer os.Remove(tmp)
	return os.Rename(tmp, link)
}

// ClientShimNoticeEnv requests the update notice as part of the managed launch.
const ClientShimNoticeEnv = "ACM_CLIENT_SHIM_NOTICE"

// ShimProtocol is how the shims and the npm wrapper call acm. Raise it when
// that changes.
const ShimProtocol = 3

// generatedLine heads every file acm generates (R20).
func generatedLine() string {
	return fmt.Sprintf("# generated by acm %s; protocol %d\n", Version, ShimProtocol)
}

// writeGeneratedFile replaces path atomically, so a shell running the old
// script keeps reading the old file.
func writeGeneratedFile(home, path, body string) error {
	if err := makeAcmDir(home, filepath.Dir(path)); err != nil {
		return err
	}
	if _, err := generatedFileInfo(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeFileAtomic(path, []byte(body), 0o755)
}

// RefreshShims rewrites each managed shim, and the npm wrapper, whose
// content differs from what this acm generates. A shim is managed when its
// client is installed. It returns the paths it rewrote.
func RefreshShims(home string) ([]string, error) {
	var wrote []string
	if err := repairManagedPaths(home); err != nil {
		return nil, err
	}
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
		changed, err := refreshGeneratedFile(home, path, clientShim(spec))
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
	changed, err := refreshGeneratedFile(home, path, npmWrapper())
	if err != nil {
		return wrote, err
	}
	if changed {
		wrote = append(wrote, path)
	}
	return wrote, nil
}

// Repair existing paths before looking at current links or reading shims.
func repairManagedPaths(home string) error {
	root := filepath.Join(home, ".acm")
	paths := []string{root, filepath.Join(root, "bin"), filepath.Join(root, "libexec"), filepath.Join(root, "clients")}
	for _, spec := range managedClientSpecs() {
		paths = append(paths, filepath.Dir(currentLink(home, spec.ID)))
	}
	for _, path := range paths {
		if err := tightenManagedDir(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, spec := range managedClientSpecs() {
		current, err := currentManagedVersion(home, spec.ID)
		if err != nil {
			return err
		}
		if current == "" {
			continue
		}
		if !safeManagedVersionDir(current) {
			return fmt.Errorf("%s: current does not name a managed version directory", spec.ID)
		}
		dir := versionDir(home, spec.ID, current)
		if err := repairManagedVersion(dir); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		if _, err := managedLauncher(dir, spec.Binary); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func repairManagedVersion(dir string) error {
	return filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if err := checkManagedOwner(path, info); err != nil {
			return err
		}
		switch {
		case info.IsDir(), info.Mode().IsRegular():
			if info.Mode()&0o022 != 0 {
				return os.Chmod(path, info.Mode()&^0o022)
			}
		case info.Mode()&os.ModeSymlink != 0:
			resolved, err := filepath.EvalSymlinks(path)
			if errors.Is(err, os.ErrNotExist) {
				// An optional package entry may be absent.
				return nil
			}
			if err != nil {
				return err
			}
			root, err := filepath.EvalSymlinks(dir)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, resolved)
			if err != nil || !filepath.IsLocal(rel) {
				return fmt.Errorf("managed path %q resolves outside its version directory", path)
			}
		default:
			return fmt.Errorf("managed path %q must be a regular file, directory, or symlink", path)
		}
		return nil
	})
}

func generatedFileInfo(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if err := checkManagedOwner(path, info); err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("managed executable %q must be a regular file", path)
	}
	return info, nil
}

func refreshGeneratedFile(home, path, body string) (bool, error) {
	info, err := generatedFileInfo(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, writeGeneratedFile(home, path, body)
	}
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if string(data) == body {
		if info.Mode() != 0o755 {
			return false, os.Chmod(path, 0o755)
		}
		return false, nil
	}
	return true, writeGeneratedFile(home, path, body)
}

// clientShim is the launcher in ~/.acm/bin. When acm is on PATH it always
// hands over to 'acm client run', which applies the update block, the
// notice, and the client flags. Only without acm does it run the client
// directly.
func clientShim(spec ManagedClient) string {
	head := "#!/bin/sh\n" + generatedLine() + `set -eu
here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
export PATH="$here/../libexec:$PATH"
`
	delegate := fmt.Sprintf(`if command -v acm >/dev/null 2>&1; then
  if [ -t 2 ]; then export %s=1; fi
  exec acm client run %s -- "$@"
fi
`, ClientShimNoticeEnv, spec.ID)
	fallback := fmt.Sprintf(`refuse() {
  echo "acm: error: invalid managed %s launcher. Reinstall with 'acm client install %s'." >&2
  exit 126
}
client="$here/../clients/%s"
version=$(readlink "$client/current") || refuse
case "$version" in
  ""|[!A-Za-z0-9]*|*[!A-Za-z0-9._+-]*|*..*|*.|[Cc][Uu][Rr][Rr][Ee][Nn][Tt]|[Cc][Uu][Rr][Rr][Ee][Nn][Tt].[Tt][Mm][Pp]|[Pp][Ii][Nn]) refuse ;;
esac
[ ! -L "$client/$version" ] || refuse
root=$(CDPATH= cd -P -- "$client/$version" && pwd -P) || refuse
target="$root/%s"
links=0
while :; do
  parent=$(CDPATH= cd -P -- "${target%%/*}" && pwd -P) || refuse
  case "$parent" in "$root"|"$root/"*) ;; *) refuse ;; esac
  target="$parent/${target##*/}"
  [ -L "$target" ] || break
  links=$((links + 1))
  [ "$links" -le 40 ] || refuse
  next=$(readlink "$target") || refuse
  case "$next" in /*) target="$next" ;; *) target="$parent/$next" ;; esac
done
[ -f "$target" ] && [ -x "$target" ] || refuse
`, spec.ID, spec.ID, spec.ID, spec.Binary)
	block := shimBlock(spec)
	switch spec.ID {
	case "codex":
		return head + delegate + block + fallback + "exec \"$target\" -c check_for_update_on_startup=false \"$@\"\n"
	case "claude":
		return head + delegate + block + fallback + "export DISABLE_AUTOUPDATER=1\nexec \"$target\" \"$@\"\n"
	default:
		return head + delegate + block + fallback + "exec \"$target\" \"$@\"\n"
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
	return writeGeneratedFile(home, npmWrapperPath(home), npmWrapper())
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
	link := currentLink(home, id)
	clientDir := filepath.Dir(link)
	clients := filepath.Dir(clientDir)
	for _, path := range []string{filepath.Dir(clients), clients, clientDir} {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("managed path %q must be a directory", path)
		}
		if err := checkManagedOwner(path, info); err != nil {
			return "", err
		}
	}
	info, err := os.Lstat(link)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if err := checkManagedOwner(link, info); err != nil {
		return "", err
	}
	return os.Readlink(link)
}

var errInvalidStoredPin = errors.New("invalid stored pin")

func pinnedVersion(home, id string) (string, error) {
	data, err := os.ReadFile(pinPath(home, id))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read %s pin: %w", id, err)
	}
	version := strings.TrimSpace(string(data))
	if err := validateManagedVersion(version); err != nil {
		return "", fmt.Errorf("%w for %s: %v. The active version was kept. Run 'acm client unpin %s' or pin an exact version", errInvalidStoredPin, id, err, id)
	}
	return version, nil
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

func clientPathsEqual(left, right string) bool {
	leftAbs, errA := filepath.Abs(left)
	rightAbs, errB := filepath.Abs(right)
	if errA != nil || errB != nil {
		return left == right
	}
	return leftAbs == rightAbs
}
