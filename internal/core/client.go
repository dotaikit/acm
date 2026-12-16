package core

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var ErrNoClientVersionChecked = errors.New("could not read the latest version for any installed client")
var ErrNoInstalledClientToCheck = errors.New("no installed clients were available to check")

var ErrClientUpdateChanged = errors.New("client state changed during update")
var ErrClientVersionResolution = errors.New("npm could not resolve the requested version")

type ClientRuntime struct {
	LookPath    func(string) (string, error)
	Latest      func(id string) (string, error)
	Fetch       func(id, version, dest string) error
	Run         func(path string, args []string) error
	Probe       func(id, version, path string) error
	Progress    func(step, id, version string)
	publishStep func(string)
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
	return installClient(home, id, version, runtime, false)
}

func ReinstallManagedClient(home, id, version string, runtime ClientRuntime) (string, error) {
	return installClient(home, id, version, runtime, true)
}

func installClient(home, id, version string, runtime ClientRuntime, reinstall bool) (string, error) {
	result, err := InstallManagedClientResult(home, id, version, runtime, reinstall)
	if err != nil {
		return "", err
	}
	if result.State == "current" {
		return fmt.Sprintf("%s %s is already installed", id, result.Target), nil
	}
	return fmt.Sprintf("installed %s %s", id, result.Target), nil
}

func InstallManagedClientResult(home, id, version string, runtime ClientRuntime, reinstall bool) (ClientUpdate, error) {
	result := ClientUpdate{Client: id, State: "install failed", Target: version}
	spec, ok := knownManagedClient(id)
	if !ok {
		return result, unknownClient(id)
	}
	runtime.report("Checking latest versions", "", "")
	current, err := currentManagedVersion(home, id)
	if err != nil {
		return result, err
	}
	result.Current = current
	var expectedPin *string
	if version == "" {
		pin, err := pinnedVersion(home, id)
		if err != nil {
			return result, err
		}
		expectedPin = &pin
		version = pin
	}
	if version == "" {
		if runtime.Latest == nil {
			return result, errors.New("latest version lookup is unavailable")
		}
		latest, err := runtime.Latest(id)
		if err != nil {
			return result, fmt.Errorf("%w. To use a known version, run 'acm client install %s --version <version>'", err, id)
		}
		version = latest
	}
	result.Target = version
	alreadyInstalled, err := installManagedVersion(home, spec, version, runtime, "", expectedPin, reinstall)
	if err != nil {
		return result, err
	}
	result.State = "installed"
	if alreadyInstalled {
		result.State = "current"
	}
	return result, nil
}

func (runtime ClientRuntime) report(step, id, version string) {
	if runtime.Progress != nil {
		runtime.Progress(step, id, version)
	}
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
	runtime.report("Checking latest versions", "", "")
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
		if _, err := installManagedVersion(home, spec, target, runtime, current, &pinned, false); err != nil {
			if active, readErr := currentManagedVersion(home, spec.ID); readErr == nil {
				current = active
			}
			out = append(out, ClientUpdate{Client: spec.ID, State: "update failed", Current: current, Target: target})
			err = fmt.Errorf("update %s: %w", spec.ID, err)
			if pinned != "" && errors.Is(err, ErrClientVersionResolution) {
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
	Path    string
	Problem string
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
	if info.Problem != "" {
		lines = append(lines, info.Client+"\terror\t"+info.Problem)
	}
	return lines
}

func ManagedClientInfos(home string, runtime ClientRuntime) ([]ClientInfo, error) {
	return ManagedClientInfosFor(home, "", runtime)
}

func ManagedClientInfosFor(home, id string, runtime ClientRuntime) ([]ClientInfo, error) {
	var out []ClientInfo
	for _, spec := range managedClientSpecs() {
		if id != "" && spec.ID != id {
			continue
		}
		target, err := currentManagedTarget(home, spec.ID)
		if err != nil {
			out = append(out, ClientInfo{Client: spec.ID, Problem: managedTreeFailure(spec.ID, currentLink(home, spec.ID), err).Error()})
			continue
		}
		info := ClientInfo{Client: spec.ID, Installed: target != "", Version: managedVersionFromTarget(target)}
		if target != "" {
			_, err := managedActiveLauncher(home, spec, target)
			if err == nil && id != "" {
				err = checkManagedVersion(versionDir(home, id, target), nil)
			}
			if err != nil {
				info.Problem = managedTreeFailure(spec.ID, currentLink(home, spec.ID), err).Error()
			}
		}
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
	version, err := currentManagedTarget(home, id)
	if err != nil {
		return "", managedTreeFailure(id, currentLink(home, id), err)
	}
	if version == "" {
		return "", fail(1, spec.ID+" is not installed", nothingChanged, "Run 'acm client install "+spec.ID+"'")
	}
	dir := versionDir(home, spec.ID, version)
	path, err := managedActiveLauncher(home, spec, version)
	if err != nil {
		return filepath.Join(dir, spec.Binary), err
	}
	if err := checkManagedVersion(dir, nil); err != nil {
		return path, err
	}
	return path, nil
}

func managedActiveLauncher(home string, spec ManagedClient, version string) (string, error) {
	if !safeManagedVersionDir(version) {
		return "", errors.New("current does not name a managed version directory")
	}
	return managedLauncher(versionDir(home, spec.ID, version), spec.Binary)
}

func managedTreeFailure(id, path string, err error) error {
	return fail(1, fmt.Sprintf("could not validate managed path %q (%v)", path, err),
		"Nothing was run", "Repair the path or run 'acm client install "+id+" --reinstall'")
}

func ClientEnvLine(home string) string {
	// Only $PATH should expand inside the shell's double quotes.
	escape := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`")
	return fmt.Sprintf("export PATH=\"%s/.acm/bin:$PATH\"", escape.Replace(home))
}

var managedVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*(~[0-9]+)?$`)

// The underscore is outside SemVer, and older acm launchers accept it in
// directory names. Keep reading selectors written by pre.7.
const reinstallTargetSeparator = "._acm-"
const legacyReinstallTargetSeparator = "~"

func safeManagedVersionDir(version string) bool {
	name := strings.ToLower(version)
	return filepath.IsLocal(version) && managedVersionPattern.MatchString(version) && !strings.Contains(version, "..") &&
		!strings.HasSuffix(version, ".") && name != "current" && name != "current.tmp" && name != "pin"
}

func managedVersionFromTarget(target string) string {
	version, _, _ := strings.Cut(target, legacyReinstallTargetSeparator)
	if base, generation, found := strings.Cut(version, reinstallTargetSeparator); found && generation != "" && numericIdentifier(generation) {
		version = base
	}
	return version
}

func managedInstallTarget(home, id, version, current string) (string, error) {
	if managedVersionFromTarget(current) == version {
		return current, nil
	}
	entries, err := os.ReadDir(filepath.Dir(currentLink(home, id)))
	if err != nil {
		return "", err
	}
	// ReadDir sorts by name. The last published generation is preferred
	// over the original directory when selecting an inactive version.
	legacy := version
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		name := entry.Name()
		if entry.IsDir() && name != version && managedVersionFromTarget(name) == version && safeManagedVersionDir(name) {
			if !strings.Contains(name, legacyReinstallTargetSeparator) {
				return name, nil
			}
			if legacy == version {
				legacy = name
			}
		}
	}
	return legacy, nil
}

func installManagedVersion(home string, spec ManagedClient, version string, runtime ClientRuntime, expectedCurrent string, expectedPin *string, reinstall bool) (bool, error) {
	if err := validateManagedVersion(version); err != nil {
		return false, err
	}
	parent := filepath.Dir(currentLink(home, spec.ID))
	if err := makeAcmDir(home, parent); err != nil {
		return false, err
	}
	var candidate, candidateBinary string
	keepStage := false
	target, err := currentManagedTarget(home, spec.ID)
	if err != nil {
		return false, err
	}
	target, err = managedInstallTarget(home, spec.ID, version, target)
	if err != nil {
		return false, err
	}
	dest := versionDir(home, spec.ID, target)
	if _, err := managedLauncher(dest, spec.Binary); reinstall || errors.Is(err, os.ErrNotExist) {
		runtime.report("Installing", spec.ID, version)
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
		candidateBinary, err = managedLauncher(candidate, spec.Binary)
		if err != nil {
			return false, fmt.Errorf("%s: invalid staged launcher: %w", spec.ID, err)
		}
		if err := repairManagedVersion(candidate); err != nil {
			return false, err
		}
		if err := os.Chmod(candidateBinary, 0o755); err != nil {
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
	currentTarget, err := currentManagedTarget(home, spec.ID)
	if err != nil {
		return false, err
	}
	current := managedVersionFromTarget(currentTarget)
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
	target, err = managedInstallTarget(home, spec.ID, version, currentTarget)
	if err != nil {
		return false, err
	}
	dest = versionDir(home, spec.ID, target)
	binary, err := managedLauncher(dest, spec.Binary)
	alreadyInstalled := err == nil && current == version && !reinstall
	useCandidate := candidate != "" && (reinstall || errors.Is(err, os.ErrNotExist))
	probe := runtime.Probe
	if probe == nil {
		probe = probeClientVersion
	}
	if useCandidate {
		runtime.report("Verifying", spec.ID, version)
		if nodeErr := checkManagedNode(candidate, spec.ID, runtime.LookPath); nodeErr != nil {
			return false, nodeErr
		}
		if err := probe(spec.ID, version, candidateBinary); err != nil {
			return false, err
		}
	} else if err == nil {
		if !alreadyInstalled && candidate == "" {
			runtime.report("Installing", spec.ID, version)
		}
		runtime.report("Verifying", spec.ID, version)
		if nodeErr := checkManagedNode(dest, spec.ID, runtime.LookPath); nodeErr != nil {
			return false, nodeErr
		}
		if err := repairManagedVersion(dest); err != nil {
			return false, err
		}
		if err := os.Chmod(binary, 0o755); err != nil {
			return false, err
		}
		if err := probe(spec.ID, version, binary); err != nil {
			return false, err
		}
	}
	if !alreadyInstalled {
		runtime.report("Activating", spec.ID, version)
	}
	if useCandidate && target == currentTarget {
		return false, publishActiveReinstall(home, spec, version, candidate, currentTarget, runtime.publishStep)
	}
	if useCandidate {
		if err := syncManagedPackage(candidate); err != nil {
			return false, err
		}
		// Move an incomplete directory made by an older acm aside so it can
		// be restored if publication fails.
		previous := filepath.Join(filepath.Dir(candidate), "incomplete")
		if err := os.Rename(dest, previous); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		publishErr := os.Rename(candidate, dest)
		if publishErr == nil {
			_, publishErr = managedLauncher(dest, spec.Binary)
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
	} else {
		if err != nil {
			return false, err
		}
		if !alreadyInstalled {
			if err := syncManagedPackage(dest); err != nil {
				return false, err
			}
		}
	}
	if !alreadyInstalled {
		if err := syncUpgradeDirectory(parent); err != nil {
			return false, err
		}
	}
	return alreadyInstalled, activateManagedVersion(home, spec, target, nil)
}

func publishActiveReinstall(home string, spec ManagedClient, version, candidate, previous string, step func(string)) error {
	binary, err := managedLauncher(candidate, spec.Binary)
	if err != nil {
		return err
	}
	if err := os.Chmod(binary, 0o755); err != nil {
		return err
	}
	target, err := publishManagedGeneration(home, spec, version, candidate, step)
	if err != nil {
		return err
	}
	if err := pruneOlderManagedCopies(home, spec, target, previous); err != nil {
		return fmt.Errorf("activated %s %s. Older package cleanup failed (%w)", spec.ID, version, err)
	}
	return nil
}

func publishManagedGeneration(home string, spec ManagedClient, version, candidate string, step func(string)) (string, error) {
	if err := syncManagedPackage(candidate); err != nil {
		return "", err
	}
	parent := filepath.Dir(currentLink(home, spec.ID))
	suffix := strings.TrimPrefix(filepath.Base(filepath.Dir(candidate)), ".install-")
	target := fmt.Sprintf("%s%s%019d%s", version, reinstallTargetSeparator, time.Now().UnixNano(), suffix)
	if step != nil {
		step("staged")
	}
	if err := os.Rename(candidate, filepath.Join(parent, target)); err != nil {
		return "", err
	}
	if step != nil {
		step("published")
	}
	if err := syncUpgradeDirectory(parent); err != nil {
		return "", err
	}
	return target, activateManagedVersion(home, spec, target, step)
}

// PrepareClientRollback makes pre.7's selected generation names readable
// by older launchers while preserving the selected package and pin.
func PrepareClientRollback(home string) error {
	for _, spec := range managedClientSpecs() {
		target, err := currentManagedTarget(home, spec.ID)
		if err != nil {
			return err
		}
		if strings.Contains(target, legacyReinstallTargetSeparator) {
			if err := normalizeRollbackSelector(home, spec); err != nil {
				return fmt.Errorf("could not prepare %s for binary rollback: %w", spec.ID, err)
			}
		}
	}
	return nil
}

func normalizeRollbackSelector(home string, spec ManagedClient) error {
	lock, err := lockClientVersion(home, spec.ID)
	if err != nil {
		return err
	}
	defer lock.Close()
	target, err := currentManagedTarget(home, spec.ID)
	if err != nil || !strings.Contains(target, legacyReinstallTargetSeparator) {
		return err
	}
	source := versionDir(home, spec.ID, target)
	if err := checkManagedVersion(source, nil); err != nil {
		return err
	}
	sourceRoot, err := filepath.EvalSymlinks(source)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(source), ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	candidate := filepath.Join(stage, "version")
	// npm trees are immutable once published. The original selector stays
	// on the complete tree until the new directory and link are durable.
	if err := filepath.WalkDir(sourceRoot, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(sourceRoot, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(candidate, rel)
		switch {
		case entry.IsDir():
			return os.Mkdir(dest, 0o700)
		case entry.Type()&os.ModeSymlink != 0:
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return err
			}
			target, err := filepath.Rel(sourceRoot, resolved)
			if err != nil || !filepath.IsLocal(target) {
				return fmt.Errorf("managed link %q resolves outside its package", path)
			}
			link, err := filepath.Rel(filepath.Dir(dest), filepath.Join(candidate, target))
			if err != nil {
				return err
			}
			return os.Symlink(link, dest)
		default:
			return os.Link(path, dest)
		}
	}); err != nil {
		return err
	}
	if err := checkManagedVersion(candidate, nil); err != nil {
		return err
	}
	if _, err := managedLauncher(candidate, spec.Binary); err != nil {
		return err
	}
	_, err = publishManagedGeneration(home, spec, managedVersionFromTarget(target), candidate, nil)
	return err
}

// The install lock covers activation and pruning. Keep the just-replaced
// directory for running clients and one selectable copy of each other version.
func pruneOlderManagedCopies(home string, spec ManagedClient, current, previous string) error {
	target, err := currentManagedTarget(home, spec.ID)
	if err != nil {
		return err
	}
	if target != current {
		return errors.New("the selected package changed before cleanup")
	}
	parent := filepath.Dir(currentLink(home, spec.ID))
	entries, err := os.ReadDir(parent)
	if err != nil {
		return err
	}
	// Match managedInstallTarget's preference for generations published
	// with the rollback-compatible spelling.
	generationRank := func(name string) int {
		if managedVersionFromTarget(name) == name {
			return 0
		}
		if strings.Contains(name, legacyReinstallTargetSeparator) {
			return 1
		}
		return 2
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return generationRank(entries[i].Name()) < generationRank(entries[j].Name())
	})
	retained := map[string]string{managedVersionFromTarget(current): current}
	var failures error
	removed := false
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		name := entry.Name()
		version := managedVersionFromTarget(name)
		if name == current || name == previous || !entry.IsDir() || !safeManagedVersionDir(name) || validateManagedVersion(version) != nil {
			continue
		}
		keep := retained[version]
		if keep == "" {
			retained[version] = name
			continue
		}
		// Leave older copies available if the preferred inactive tree is damaged.
		if keep != current {
			if _, err := managedLauncher(filepath.Join(parent, keep), spec.Binary); err != nil {
				continue
			}
		}
		failures = errors.Join(failures, os.RemoveAll(filepath.Join(parent, name)))
		removed = true
	}
	if removed {
		failures = errors.Join(failures, syncUpgradeDirectory(parent))
	}
	return failures
}

func syncManagedPackage(root string) error {
	var dirs []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		return errors.Join(file.Sync(), file.Close())
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := syncUpgradeDirectory(dirs[i]); err != nil {
			return err
		}
	}
	return nil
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

func activateManagedVersion(home string, spec ManagedClient, version string, step func(string)) error {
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
	if step != nil {
		step("selector staged")
	}
	if err := os.Rename(tmp, link); err != nil {
		return err
	}
	if step != nil {
		step("selector replaced")
	}
	return syncUpgradeDirectory(filepath.Dir(link))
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
	if filepath.Dir(path) == NpmWrapperDir(home) || filepath.Dir(path) == legacyNpmWrapperDir(home) {
		if err := replaceFileAtomicFrom(filepath.Dir(filepath.Dir(path)), path, []byte(body), 0o755); err != nil {
			return err
		}
		return syncSwitchParent(path)
	}
	return writeFileAtomic(path, []byte(body), 0o755)
}

// RefreshShims rewrites each managed shim, and the npm wrapper, whose
// content differs from what this acm generates. A shim is managed when its
// client is installed. It returns the paths it rewrote.
func RefreshShims(home string) ([]string, error) {
	return refreshShimsFor(home, "")
}

func RefreshClientShim(home, id string) ([]string, error) {
	return refreshShimsFor(home, id)
}

func PrepareClientLaunch(home, id string) error {
	for _, path := range managedLaunchDirs(home, id) {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			switch {
			case !info.IsDir():
				err = errors.New("must be a directory")
			case info.Mode().Perm()&0o022 != 0:
				err = errors.New("is group- or other-writable")
			default:
				err = checkManagedOwner(path, info)
			}
		}
		if err != nil {
			return managedTreeFailure(id, path, err)
		}
	}
	if err := cleanLegacyNpmStage(home); err != nil {
		return managedTreeFailure(id, legacyNpmWrapperDir(home), err)
	}
	for _, path := range []string{npmWrapperPath(home), filepath.Join(legacyNpmWrapperDir(home), "npm")} {
		info, err := generatedFileInfo(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil && info.Mode().Perm()&0o022 != 0 {
			err = errors.New("is group- or other-writable")
		}
		if err != nil {
			return managedTreeFailure(id, path, err)
		}
	}
	dir := NpmWrapperDir(home)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		if version, lookupErr := currentManagedVersion(home, id); lookupErr == nil && version == "" {
			return nil // The launcher lookup reports the missing client.
		}
		if _, refreshErr := RefreshClientShim(home, id); refreshErr != nil {
			return managedTreeFailure(id, dir, refreshErr)
		}
		entries, err = os.ReadDir(dir)
	}
	if err != nil {
		return managedTreeFailure(id, dir, err)
	}
	if len(entries) != 1 || entries[0].Name() != "npm" {
		return managedTreeFailure(id, NpmWrapperDir(home), errors.New("must contain only the managed npm wrapper"))
	}
	path := filepath.Join(dir, "npm")
	info, err := generatedFileInfo(path)
	if err == nil && (info.Mode()&0o100 == 0 || info.Mode()&0o022 != 0) {
		err = errors.New("must be executable by its owner and protected from group and other writes")
	}
	if err != nil {
		return managedTreeFailure(id, path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return managedTreeFailure(id, path, err)
	}
	if string(data) != npmWrapper() || info.Mode() != 0o755 {
		if _, err := refreshGeneratedFile(home, path, npmWrapper()); err != nil {
			return managedTreeFailure(id, path, err)
		}
	}
	return nil
}

func refreshShimsFor(home, id string) ([]string, error) {
	var wrote []string
	if err := repairManagedPaths(home, id); err != nil {
		return nil, err
	}
	var installed []ManagedClient
	var failures error
	for _, spec := range managedClientSpecs() {
		if id != "" && spec.ID != id {
			continue
		}
		current, err := currentManagedVersion(home, spec.ID)
		if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		if current == "" {
			continue
		}
		installed = append(installed, spec)
	}
	if len(installed) == 0 {
		return wrote, failures
	}
	if err := cleanLegacyNpmStage(home); err != nil {
		return nil, err
	}
	for _, path := range []string{filepath.Join(NpmWrapperDir(home), "npm")} {
		changed, err := refreshGeneratedFile(home, path, npmWrapper())
		if err != nil {
			return wrote, errors.Join(failures, err)
		}
		if changed {
			wrote = append(wrote, path)
		}
	}
	for _, spec := range installed {
		path := shimPath(home, spec.ID)
		changed, err := refreshGeneratedFile(home, path, clientShim(spec))
		if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		if changed {
			wrote = append(wrote, path)
		}
	}
	if failures == nil {
		if err := writeLegacyNpmWrappers(home, id == ""); err != nil {
			return wrote, err
		}
	}
	return wrote, failures
}

// Repair existing paths before looking at current links or reading shims.
func repairManagedPaths(home, id string) error {
	for _, path := range managedLaunchDirs(home, id) {
		if err := tightenManagedDir(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func managedLaunchDirs(home, id string) []string {
	root := filepath.Join(home, ".acm")
	paths := []string{root, filepath.Join(root, "bin"), filepath.Join(root, "libexec"), NpmWrapperDir(home), legacyNpmWrapperDir(home), filepath.Join(root, "clients")}
	if id != "" {
		paths = append(paths, filepath.Dir(currentLink(home, id)))
	}
	return paths
}

func repairManagedVersion(dir string) error {
	return checkManagedVersion(dir, func(path string, mode os.FileMode) error {
		return os.Chmod(path, mode&^0o022)
	})
}

// RepairClientPackages repairs installed versions and reports which
// trees had writable entries before repair.
func RepairClientPackages(ctx context.Context, home string) ([]string, error) {
	var warnings []string
	var failures error
	for _, spec := range managedClientSpecs() {
		if err := ctx.Err(); err != nil {
			return warnings, errors.Join(failures, err)
		}
		if err := repairManagedPaths(home, spec.ID); err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		parent := filepath.Dir(currentLink(home, spec.ID))
		if _, err := os.Lstat(parent); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		lock, acquired, err := tryLockFile(filepath.Join(parent, ".install.lock"))
		if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		if !acquired {
			failures = errors.Join(failures, fmt.Errorf("%s: another acm command is publishing a client version. Run 'acm upgrade' again to retry the package audit", spec.ID))
			continue
		}
		current, err := currentManagedTarget(home, spec.ID)
		if err != nil {
			failures = errors.Join(failures, managedTreeFailure(spec.ID, currentLink(home, spec.ID), err))
			_ = lock.Close()
			continue
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			failures = errors.Join(failures, err)
			_ = lock.Close()
			continue
		}
		for _, entry := range entries {
			target := entry.Name()
			if !safeManagedVersionDir(target) {
				continue
			}
			if !entry.IsDir() {
				if target != current && validateManagedVersion(managedVersionFromTarget(target)) != nil {
					continue
				}
				failures = errors.Join(failures, fmt.Errorf("managed package %q must be a directory", filepath.Join(parent, target)))
				continue
			}
			exposed := false
			err := checkManagedVersionContext(ctx, filepath.Join(parent, target), func(path string, mode os.FileMode) error {
				exposed = true
				return os.Chmod(path, mode&^0o022)
			})
			if exposed {
				remedy := "Remove the inactive copy with 'acm client remove " + spec.ID + " " + target + "'."
				if target == current {
					command := "acm client install " + spec.ID + " --reinstall"
					if version := managedVersionFromTarget(target); validateManagedVersion(version) == nil {
						command += " --version " + version
					}
					remedy = "Reinstall with '" + command + "'."
				}
				warnings = append(warnings, fmt.Sprintf("%s %s had group- or other-writable package entries. %s", spec.ID, target, remedy))
			}
			failures = errors.Join(failures, err)
		}
		_ = lock.Close()
	}
	return warnings, failures
}

// RemoveInactiveClientVersion deletes a package tree without changing the
// selected version or the pin.
func RemoveInactiveClientVersion(home, id, target string) error {
	if _, ok := knownManagedClient(id); !ok {
		return unknownClient(id)
	}
	if !safeManagedVersionDir(target) {
		return errors.New("invalid installed version directory")
	}
	lock, err := lockClientVersion(home, id)
	if err != nil {
		return err
	}
	defer lock.Close()
	current, err := currentManagedTarget(home, id)
	if err != nil {
		return err
	}
	if target == current {
		return fail(1, id+" "+target+" is active", nothingChanged, "Reinstall it with 'acm client install "+id+" --reinstall --version "+managedVersionFromTarget(target)+"'")
	}
	path := versionDir(home, id, target)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return fail(1, id+" "+target+" is not installed", nothingChanged, "Check the selected package with 'acm client list "+id+"'")
	} else if err != nil {
		return err
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	return syncUpgradeDirectory(filepath.Dir(path))
}

func checkManagedVersion(dir string, repair func(string, os.FileMode) error) error {
	return checkManagedVersionContext(context.Background(), dir, repair)
}

func checkManagedVersionContext(ctx context.Context, dir string, repair func(string, os.FileMode) error) error {
	return filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if cancelErr := ctx.Err(); cancelErr != nil {
			return cancelErr
		}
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
				if repair != nil {
					return repair(path, info.Mode())
				}
				return fmt.Errorf("managed path %q is group- or other-writable", path)
			}
		case info.Mode()&os.ModeSymlink != 0:
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return fmt.Errorf("managed symlink %q: %w", path, err)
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
	head := "#!/bin/sh\n" + generatedLine() + "set -eu\n" + fmt.Sprintf(`refuse() {
  escaped=$(printf '%%s' "$1" | LC_ALL=C od -An -v -tu1 | LC_ALL=C awk '
    { for (i = 1; i <= NF; i++) if ($i >= 32 && $i < 127) printf "%%c", $i; else printf "\\x%%02x", $i }
  ')
  printf '%%s\n' "acm: error: invalid managed path $escaped. Repair it or run 'acm client install %s --reinstall'." >&2
  exit 126
}
`, spec.ID) + `saved_path=$PATH
case "$0" in */*) shim_dir=${0%/*} ;; *) shim_dir=. ;; esac
safe_dir() {
  [ -d "$1" ] && [ ! -L "$1" ] && [ -O "$1" ] || refuse "$1"
}
safe_modes() {
  writable=$(find "$@" -prune \( -perm -0020 -o -perm -0002 \) -print) || refuse "$1"
  [ -z "$writable" ] || refuse "$writable"
}
check_shim_paths() {
  PATH=/usr/bin:/bin
  here=$(CDPATH= cd -- "$shim_dir" && pwd -L)
  managed=${here%/*}
  set -- "$managed" "$here" "$managed/libexec" "$managed/clients"
  for path do
    safe_dir "$path"
  done
  for wrapper in "$managed/libexec/npm" "$managed/libexec/npm-bin/npm"; do
    [ -e "$wrapper" ] || [ -L "$wrapper" ] || continue
    [ -f "$wrapper" ] && [ ! -L "$wrapper" ] && [ -O "$wrapper" ] || refuse "$wrapper"
    set -- "$@" "$wrapper"
  done
  safe_modes "$@"
  PATH=$saved_path
}
`
	delegate := fmt.Sprintf(`# Check shared paths if acm is in this tree or either path is ambiguous.
check_delegate_path() {
  if [ -L "$1" ] || [ -L "$shim_dir" ]; then
    check_shim_paths
    return
  fi
  dir=${1%%/*}/.
  while [ -d "$dir" ]; do
    if [ "$dir" -ef "$shim_dir/.." ]; then
      check_shim_paths
      return
    fi
    [ "$dir" -ef / ] && break
    dir=$dir/..
  done
}
if acm=$(command -v acm); then
  case "$acm" in /*) ;; *) acm=./$acm ;; esac
  check_delegate_path "$acm"
  if [ -t 2 ]; then export %s=1; fi
  exec "$acm" client run %s -- "$@"
fi
check_shim_paths
`, ClientShimNoticeEnv, spec.ID)
	fallback := fmt.Sprintf(`PATH=/usr/bin:/bin
client="$managed/clients/%s"
safe_dir "$client"
safe_modes "$client"
version=$(readlink "$client/current") || refuse "$client/current"
case "$version" in
  ""|[!A-Za-z0-9]*|*[!A-Za-z0-9._+~-]*|*..*|*.|[Cc][Uu][Rr][Rr][Ee][Nn][Tt]|[Cc][Uu][Rr][Rr][Ee][Nn][Tt].[Tt][Mm][Pp]|[Pp][Ii][Nn]) refuse "$client/current" ;;
esac
case "$version" in
  *~) refuse "$client/current" ;;
  *~*) case "${version#*~}" in *[!0-9]*) refuse "$client/current" ;; esac ;;
esac
[ -L "$client/current" ] && [ -O "$client/current" ] || refuse "$client/current"
safe_dir "$client/$version"
root=$(CDPATH= cd -P -- "$client/$version" && pwd -P) || refuse "$client/$version"
bad=$(find "$root" \( ! -user "$(id -u)" -o -perm -0020 -o -perm -0002 -o ! \( -type f -o -type d \) \) \
  -exec sh -c '
    root=$1
    shift
    for path do
      if [ -L "$path" ] && [ -O "$path" ]; then
        if resolved=$(realpath "$path" 2>/dev/null) && [ -e "$resolved" ]; then
          case "$resolved" in "$root"|"$root/"*) continue ;; esac
        fi
      fi
      printf "%%s\n" "$path"
    done
  ' sh "$root" {} +) || refuse "$root"
[ -z "$bad" ] || refuse "$bad"
target="$root/%s"
[ -f "$target" ] && [ -x "$target" ] || refuse "$target"
PATH=$saved_path
wrapper_dir="$managed/libexec/%s"
safe_dir "$wrapper_dir"
legacy="$managed/libexec/npm-bin"
if [ -e "$legacy" ] || [ -L "$legacy" ]; then
  safe_dir "$legacy"
  safe_modes "$legacy"
fi
for dir in "$wrapper_dir" "$legacy"; do
  for entry in "$dir"/* "$dir"/.[!.]* "$dir"/..?*; do
    [ -e "$entry" ] || [ -L "$entry" ] || continue
    [ "$entry" = "$dir/npm" ] || refuse "$entry"
  done
done
[ -f "$wrapper_dir/npm" ] && [ ! -L "$wrapper_dir/npm" ] && [ -O "$wrapper_dir/npm" ] && [ -x "$wrapper_dir/npm" ] || refuse "$wrapper_dir/npm"
PATH=/usr/bin:/bin
safe_modes "$wrapper_dir" "$wrapper_dir/npm"
cmp -s "$wrapper_dir/npm" - <<'ACM_GENERATED_NPM' || refuse "$wrapper_dir/npm"
%sACM_GENERATED_NPM
export PATH="$wrapper_dir:$saved_path"
`, spec.ID, spec.Binary, npmWrapperDirName(), npmWrapper())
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

func NpmWrapperDir(home string) string {
	return filepath.Join(home, ".acm", "libexec", npmWrapperDirName())
}

func npmWrapperDirName() string {
	digest := sha256.Sum256([]byte(npmWrapper()))
	return fmt.Sprintf("npm-bin-%x", digest[:8])
}

func legacyNpmWrapperDir(home string) string {
	return filepath.Join(home, ".acm", "libexec", "npm-bin")
}

var legacyNpmStageName = regexp.MustCompile(`^\.acm-[0-9]{1,10}$`)

func cleanLegacyNpmStage(home string) error {
	dir := legacyNpmWrapperDir(home)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&0o022 != 0 || checkManagedOwner(dir, info) != nil {
		return fmt.Errorf("unsafe legacy npm directory %q", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == "npm" {
			continue
		}
		if legacyNpmStageName.MatchString(entry.Name()) {
			path := filepath.Join(dir, entry.Name())
			info, err := entry.Info()
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err == nil && info.Mode().IsRegular() && info.Mode()&0o022 == 0 && checkManagedOwner(path, info) == nil {
				if err := removeSwitchPath(path); err != nil {
					return err
				}
				continue
			}
		}
		return fmt.Errorf("unexpected entry %q in the legacy npm wrapper directory", entry.Name())
	}
	return nil
}

func writeNpmWrapper(home string) error {
	if err := makeAcmDir(home, NpmWrapperDir(home)); err != nil {
		return err
	}
	if _, err := refreshGeneratedFile(home, filepath.Join(NpmWrapperDir(home), "npm"), npmWrapper()); err != nil {
		return err
	}
	return writeLegacyNpmWrappers(home, false)
}

func writeLegacyNpmWrappers(home string, replace bool) error {
	for _, path := range []string{npmWrapperPath(home), filepath.Join(legacyNpmWrapperDir(home), "npm")} {
		if replace {
			if _, err := refreshGeneratedFile(home, path, npmWrapper()); err != nil {
				return err
			}
			continue
		}
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			if err := writeGeneratedFile(home, path, npmWrapper()); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}

// npmWrapper is ~/.acm/libexec/npm. It asks 'acm __npm-guard' whether npm
// may run (exit 10 means "run the real npm"), then runs the next npm on PATH.
func npmWrapper() string {
	return "#!/bin/sh\n" + generatedLine() + `set -eu
case "$0" in */*) launcher_dir=${0%/*} ;; *) launcher_dir=. ;; esac
here=$(CDPATH= cd -P -- "$launcher_dir" && pwd -P)
case "$here" in */npm-bin|*/npm-bin-*) libexec=${here%/*} ;; *) libexec=$here ;; esac
real=""
remaining=$PATH
clean_path=""
separator=""
while :; do
  dir=${remaining%%:*}
  case "$dir" in
    "$libexec"|"$libexec/npm-bin"|"$libexec"/npm-bin-*) ;;
    *)
      managed_dir=
      for wrapper_dir in "$libexec" "$libexec/npm-bin" "$libexec"/npm-bin-*; do
        if [ -n "$dir" ] && [ "$dir" -ef "$wrapper_dir" ]; then managed_dir=1; break; fi
      done
      if [ -z "$managed_dir" ]; then
        clean_path=$clean_path$separator$dir
        separator=:
        search=${dir:-.}
        if [ -z "$real" ] && [ -f "$search/npm" ] && [ -x "$search/npm" ] && [ ! "$search/npm" -ef "$0" ]; then
          real=$search/npm
        fi
      fi
      ;;
  esac
  case "$remaining" in *:*) remaining=${remaining#*:} ;; *) break ;; esac
done
export PATH=$clean_path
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
	target, err := currentManagedTarget(home, id)
	return managedVersionFromTarget(target), err
}

func currentManagedTarget(home, id string) (string, error) {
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
	target, err := os.Readlink(link)
	if err == nil && !safeManagedVersionDir(target) {
		err = errors.New("current does not name a managed version directory")
	}
	return target, err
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
