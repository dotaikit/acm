package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"acm/internal/cliout"
	"time"
)

const (
	switchConfigRoot = "configs"
	switchActiveFile = "active.json"
	switchMetaFile   = "meta.json"
)

type SwitchFailure struct {
	Code int
	Text string
}

func (e *SwitchFailure) Error() string {
	if e == nil {
		return ""
	}
	return e.Text
}

type SwitchConfig struct {
	Name        string
	Description string
	Dir         string
}

type switchClientSpec struct {
	id      string
	liveDir string
	files   []string
	order   []string
}

// switchMeta is the config's meta.json. Success is accepted from older
// files and ignored: the switch line is built at run time.
type switchMeta struct {
	Description string `json:"description,omitempty"`
	Success     string `json:"success,omitempty"`
}

func switchClients() []switchClientSpec {
	return []switchClientSpec{codexSwitchSpec(), claudeSwitchSpec(), geminiSwitchSpec(), grokSwitchSpec()}
}

func geminiSwitchSpec() switchClientSpec {
	return switchClientSpec{
		id:      "gemini",
		liveDir: ".gemini",
		files:   []string{"settings.json", ".env", "oauth_creds.json"},
	}
}

func grokSwitchSpec() switchClientSpec {
	return switchClientSpec{
		id:      "grok",
		liveDir: ".grok",
		files:   []string{"auth.json", "config.toml"},
	}
}

func optionalAccountFiles(id string) bool {
	return id == "gemini" || id == "grok"
}

func jsonAccountFile(id, file string) bool {
	return (id == "claude" || id == "gemini") && file == "settings.json" || id == "grok" && file == "auth.json"
}

func codexSwitchSpec() switchClientSpec {
	return switchClientSpec{
		id:      "codex",
		liveDir: ".codex",
		files:   []string{"auth.json", "config.toml"},
		order:   []string{"apikey", "chatgpt"},
	}
}

func claudeSwitchSpec() switchClientSpec {
	return switchClientSpec{
		id:      "claude",
		liveDir: ".claude",
		files:   []string{"settings.json"},
	}
}

func KnownSwitchClient(client string) bool {
	_, ok := switchSpec(client)
	return ok
}

func SwitchClientIDs() []string {
	specs := switchClients()
	ids := make([]string, 0, len(specs))
	for _, spec := range specs {
		ids = append(ids, spec.id)
	}
	return ids
}

func SwitchConfigs(home, client string) ([]SwitchConfig, error) {
	spec, ok := switchSpec(client)
	if !ok {
		return nil, unknownClient(client)
	}
	return listSwitchConfigs(home, spec)
}

func switchListProblem(home, client string, err error) string {
	text := RedactURLs(err.Error())
	if !strings.Contains(text, "run ") && !strings.Contains(text, "Run ") && !strings.Contains(text, "retry") {
		text = strings.TrimSuffix(text, ".") + ". Check " + filepath.Join(home, ".acm", "applied", client) + " and retry."
	}
	return text
}

func SwitchSelect(home, client, choice string) (string, error) {
	spec, ok := switchSpec(client)
	if !ok {
		return "", unknownClient(client)
	}
	configs, err := listSwitchConfigs(home, spec)
	if err != nil {
		return "", err
	}
	choice = strings.TrimSpace(choice)
	if choice == "" {
		return "", errSwitchCancelled
	}
	for i, config := range configs {
		if choice == fmt.Sprintf("%d", i+1) || choice == config.Name {
			return config.Name, nil
		}
	}
	return "", errSwitchCancelled
}

var errSwitchCancelled = errors.New("switch cancelled")

func SwitchCancelled(err error) bool {
	return errors.Is(err, errSwitchCancelled)
}

func SwitchAdd(home, client, name, description, fromDir string) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return "", unknownClient(client)
	}
	if err := ValidateScopedName("config", name); err != nil {
		return "", invalidConfigName(name)
	}
	destDir := switchConfigDir(home, spec.id, name)
	if _, err := os.Stat(destDir); err == nil {
		return "", configExists(spec.id, name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	sourceDir := fromDir
	if sourceDir == "" {
		sourceDir = filepath.Join(home, spec.liveDir)
	}
	payloads := make([][]byte, len(spec.files))
	present := make([]bool, len(spec.files))
	found := 0
	for i, file := range spec.files {
		path := filepath.Join(sourceDir, file)
		data, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) && optionalAccountFiles(spec.id) {
				continue
			}
			if errors.Is(err, os.ErrNotExist) {
				return "", fail(1, path+" was not found", nothingChanged, "Check the directory, or import from another one with --from <dir>")
			}
			return "", err
		}
		if jsonAccountFile(spec.id, file) {
			if err := requireJSONObject(data); err != nil {
				return "", fail(1, path+" must contain one JSON object", nothingChanged, "Fix the file, then retry")
			}
		}
		if file == ".env" {
			state, _ := loadStackState(home, spec.id)
			if err := validateEnvDoc(path, data, func(key string) bool {
				return stackListedKey(spec.id, file, key, state.customSet())
			}); err != nil {
				return "", err
			}
		}
		if spec.id == "codex" && file == "config.toml" {
			state, _ := loadStackState(home, spec.id)
			if data, err = codexAccountOnly(data, state.customSet()); err != nil {
				return "", tomlWriteFailure(path, err)
			}
		}
		payloads[i] = data
		present[i] = true
		found++
	}
	if found == 0 {
		return "", fail(1, "no "+spec.id+" config files were found in "+sourceDir, nothingChanged, "Check the directory, or import from another one with --from <dir>")
	}
	if err := stackEnter(home, spec); err != nil {
		return "", err
	}
	if _, err := os.Lstat(destDir); err == nil {
		return "", configExists(spec.id, name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := makeAcmDir(home, filepath.Dir(destDir)); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(destDir), ".add-"+name+"-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := os.Chmod(tmp, 0o700); err != nil {
		return "", err
	}
	for i, file := range spec.files {
		if !present[i] {
			continue
		}
		if err := writePrivateFile(filepath.Join(tmp, file), payloads[i]); err != nil {
			return "", err
		}
	}
	meta, err := json.MarshalIndent(switchMeta{Description: description}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := writePrivateFile(filepath.Join(tmp, switchMetaFile), append(meta, '\n')); err != nil {
		return "", err
	}
	if err := syncSwitchDirChain(home, tmp); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, destDir); err != nil {
		return "", err
	}
	if err := syncSwitchParent(destDir); err != nil {
		return "", err
	}
	return fmt.Sprintf("added %s/%s", spec.id, name), nil
}

// SwitchRemove removes a saved config. The config directory is moved to
// RemovedConfigDir, never deleted.
func SwitchRemove(home, client, name string) (string, error) {
	return SwitchRemoveAt(home, client, name, time.Now())
}

func PrepareSwitchRemoval(home, client, name string, at time.Time) (SwitchReview, error) {
	unlock, err := lockSwitchClient(home, client)
	if err != nil {
		return SwitchReview{}, err
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return SwitchReview{}, unknownClient(client)
	}
	if ValidateScopedName("config", name) != nil {
		return SwitchReview{}, invalidConfigName(name)
	}
	if journal, err := readStackJournal(home, client); err == nil && journal.Remove == name {
		result, err := SwitchRemoveAt(home, client, name, at)
		return SwitchReview{Apply: func() (string, error) { return result, nil }}, err
	}
	if err := stackEnter(home, spec); err != nil {
		return SwitchReview{}, err
	}
	apply, err := bindSwitchReview(home, spec, name, func() (string, error) {
		return SwitchRemoveAt(home, client, name, at)
	})
	if err != nil {
		return SwitchReview{}, err
	}
	review := SwitchReview{Apply: apply}
	if ConfigIsCurrent(home, client, name) {
		if _, tracked, untracked, err := SwitchDiffCounts(home, client, name); err == nil && tracked+untracked > 0 {
			return SwitchReview{}, UnsavedChanges(client)
		}
		review.Preview = RemovedConfigDir(home, client, name, at)
	}
	return review, nil
}

// SwitchRemoveAt is SwitchRemove with the time that names the backup, so a
// caller can show the backup path before it removes anything.
func SwitchRemoveAt(home, client, name string, at time.Time) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return "", unknownClient(client)
	}
	if err := ValidateScopedName("config", name); err != nil {
		return "", invalidConfigName(name)
	}
	backup := RemovedConfigDir(home, spec.id, name, at)
	removed := fmt.Sprintf("removed %s/%s. The config is kept in %s.", spec.id, name, backup)
	journal, journalErr := readStackJournal(home, spec.id)
	// Finish an interrupted switch first: its target may be the config
	// being removed, and the record must not end up naming a removed config.
	if err := stackEnter(home, spec); err != nil {
		return "", err
	}
	if journalErr == nil && journal.Remove == name {
		if journal.Backup != "" {
			backup = journal.Backup
		}
		return fmt.Sprintf("removed %s/%s. The config is kept in %s.", spec.id, name, cliout.Text(backup)), nil
	}
	destDir := switchConfigDir(home, spec.id, name)
	info, err := os.Stat(destDir)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !info.IsDir()) {
		return "", missingConfig(spec.id, name)
	}
	if err != nil {
		return "", err
	}
	state, err := loadStackState(home, spec.id)
	if state.Name == name {
		if err != nil {
			return "", noStackRecord()
		}
		if err := stackRemove(home, spec, SwitchConfig{Name: name, Dir: destDir}, state, backup); err != nil {
			return "", err
		}
		return removed, nil
	}
	if (err != nil || state.Name == "") && (readBaselineName(home, spec.id) == name || readActiveName(home, spec.id) == name) {
		return "", noStackRecord()
	}
	hash, err := hashConfigDir(destDir)
	if err != nil {
		return "", err
	}
	journal = stackJournal{Remove: name, Inactive: true, Config: hash, Backup: backup}
	if err := writeStackJournal(home, spec.id, journal); err != nil {
		return "", removalJournalError(spec.id, err)
	}
	if err := finishInactiveRemoval(home, spec, journal); err != nil {
		return "", err
	}
	return removed, nil
}

// ConfigIsCurrent reports whether the applied record names this config.
func ConfigIsCurrent(home, client, name string) bool {
	return name != "" && stackCurrentName(home, client) == name
}

// renameBeforeRecord, when set, runs after the config directory has been
// renamed and before the applied record is updated. Tests stop the command
// there.
var renameBeforeRecord func() error

// SwitchMove renames a saved config. It does not read or write account files.
// The description in meta.json stays. The success line is not stored; switch
// builds it from the new name. When the config is current, the applied
// record, active.json (if that entry is still the old name), and Codex .mode
// take the new name.
func SwitchMove(home, client, oldName, newName string) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return "", unknownClient(client)
	}
	if err := stackEnter(home, spec); err != nil {
		return "", err
	}
	installed, err := ManagedClientInstalled(home, spec.id)
	if err != nil {
		return "", err
	}
	if !installed {
		return "", fail(1, spec.id+" is not installed", nothingChanged, "Run 'acm client install "+spec.id+"'")
	}
	if ValidateScopedName("config", oldName) != nil {
		return "", invalidConfigName(oldName)
	}
	if ValidateScopedName("config", newName) != nil {
		return "", invalidConfigName(newName)
	}
	config, ok := findSwitchConfig(home, spec, oldName)
	if !ok {
		return "", missingConfig(spec.id, oldName)
	}
	newDir := switchConfigDir(home, spec.id, newName)
	if _, err := os.Lstat(newDir); err == nil {
		return "", configExists(spec.id, newName)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	state, err := loadStackState(home, spec.id)
	current := err == nil && state.Name == oldName
	if err := makeAcmDir(home, config.Dir); err != nil {
		return "", err
	}
	journal := stackJournal{RenameFrom: oldName, RenameTo: newName, Current: current}
	if err := writeStackJournal(home, spec.id, journal); err != nil {
		return "", err
	}
	if err := os.Rename(config.Dir, newDir); err != nil {
		return "", errors.Join(err, removeStackJournal(home, spec.id))
	}
	if renameBeforeRecord != nil {
		if err := renameBeforeRecord(); err != nil {
			return "", pendingStackRecovery(spec.id, err)
		}
	}
	if err := finishStackRename(home, spec, journal); err != nil {
		return "", pendingStackRecovery(spec.id, err)
	}
	return fmt.Sprintf("renamed %s/%s to %s", spec.id, oldName, newName), nil
}

func ApplySwitch(home, client, name string) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return "", unknownClient(client)
	}
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return "", missingConfig(spec.id, name)
	}
	if spec.id == "gemini" {
		state, _ := loadStackState(home, client)
		if err := validateGeminiEnv(config.Dir, state.customSet()); err != nil {
			return "", err
		}
	}
	switch spec.id {
	case "claude":
		return applyClaudeSwitch(home, spec, config)
	case "codex":
		return applyCodexResolved(home, spec, config, nil, false)
	default:
		return applyResolvedSwitch(home, spec, config, nil, false)
	}
}

func switchSpec(client string) (switchClientSpec, bool) {
	for _, spec := range switchClients() {
		if spec.id == client {
			return spec, true
		}
	}
	return switchClientSpec{}, false
}

// unknownClient is the error for a client acm does not manage. The
// invocation is wrong, so it exits 2.
func unknownClient(client string) error {
	return fail(2, fmt.Sprintf("unknown client %q", client), nothingChanged, "Use codex, claude, gemini, or grok")
}

// invalidConfigName is the error for a config name that cannot be a
// directory name. The argument is wrong, so it exits 2.
func invalidConfigName(name string) error {
	return fail(2, fmt.Sprintf("invalid config name %q", name), nothingChanged, configNameRule)
}

// InvalidConfigNameText describes a config name ValidateScopedName rejects.
func InvalidConfigNameText(name string) string {
	return JoinSentences(fmt.Sprintf("invalid config name %q", name), nothingChanged, configNameRule)
}

func writePatch(dir string, patch AccountPatch) error {
	data, err := json.MarshalIndent(patch, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(filepath.Join(dir, "patch.json"), append(data, '\n'))
}

func claudePatchFromSettings(home, dir string, settings []byte) (AccountPatch, error) {
	overlay := LoadOverlay(home)
	fresh, err := extractClaudePatch(settings, overlay, "", nil)
	if err != nil {
		return AccountPatch{}, err
	}
	stored, ok := readPatch(dir)
	if !ok {
		return fresh, nil
	}
	fresh.SchemaVersion = stored.SchemaVersion
	if claudePatchConflicts(stored, fresh) {
		if err := makeAcmDir(home, dir); err != nil {
			return AccountPatch{}, err
		}
		if err := writePatch(dir, fresh); err != nil {
			return AccountPatch{}, err
		}
	}
	return fresh, nil
}

func claudePatchConflicts(stored, fresh AccountPatch) bool {
	if stored.HasModel != fresh.HasModel || !stringPtrEqual(stored.Model, fresh.Model) {
		return true
	}
	if stored.HasAPIKeyHelper != fresh.HasAPIKeyHelper || !stringPtrEqual(stored.APIKeyHelper, fresh.APIKeyHelper) {
		return true
	}
	if len(stored.Env) != len(fresh.Env) {
		return true
	}
	for key, value := range fresh.Env {
		if stored.Env[key] != value {
			return true
		}
	}
	return !sameStringSet(stored.KnownKeys, fresh.KnownKeys)
}

func stringPtrEqual(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	seen := map[string]int{}
	for _, value := range left {
		seen[value]++
	}
	for _, value := range right {
		seen[value]--
		if seen[value] < 0 {
			return false
		}
	}
	return true
}

func readPatch(dir string) (AccountPatch, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "patch.json"))
	if err != nil {
		return AccountPatch{}, false
	}
	var patch AccountPatch
	if json.Unmarshal(data, &patch) != nil {
		return AccountPatch{}, false
	}
	return patch, true
}

func listSwitchConfigs(home string, spec switchClientSpec) ([]SwitchConfig, error) {
	dir := switchClientDir(home, spec.id)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	byName := map[string]SwitchConfig{}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		config := readSwitchConfig(dir, entry.Name())
		byName[config.Name] = config
	}
	var ordered []SwitchConfig
	seen := map[string]bool{}
	for _, name := range spec.order {
		config, ok := byName[name]
		if !ok {
			continue
		}
		ordered = append(ordered, config)
		seen[name] = true
	}
	var rest []string
	for name := range byName {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		ordered = append(ordered, byName[name])
	}
	return ordered, nil
}

func findSwitchConfig(home string, spec switchClientSpec, name string) (SwitchConfig, bool) {
	dir := switchClientDir(home, spec.id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return SwitchConfig{}, false
	}
	for _, entry := range entries {
		if entry.Name() == name && entry.IsDir() && !strings.HasPrefix(name, ".") {
			return readSwitchConfig(dir, name), true
		}
	}
	return SwitchConfig{}, false
}

func readSwitchConfig(parent, name string) SwitchConfig {
	config := SwitchConfig{Name: name, Dir: filepath.Join(parent, name)}
	if meta, err := readSwitchMeta(filepath.Join(config.Dir, switchMetaFile)); err == nil {
		config.Description = RedactURLs(meta.Description)
	}
	return config
}

func switchLiveMissing(home string, spec switchClientSpec) (bool, error) {
	missingRequired := false
	sawFile := false
	for _, name := range spec.files {
		missing, err := liveAccountFileMissing(filepath.Join(home, spec.liveDir, name))
		if err != nil {
			return false, err
		}
		if missing {
			missingRequired = true
			continue
		}
		sawFile = true
	}
	if optionalAccountFiles(spec.id) {
		return !sawFile, nil
	}
	return missingRequired, nil
}

func liveAccountFileMissing(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, accountAccessError(path)
	}
	if info.IsDir() {
		return false, invalidAccountFile(path)
	}
	return false, nil
}

func applyClaudeSwitch(home string, spec switchClientSpec, config SwitchConfig) (string, error) {
	source := filepath.Join(config.Dir, "settings.json")
	data, err := os.ReadFile(source)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", savedFileMissing(source)
		}
		return "", err
	}
	if err := requireJSONObject(data); err != nil {
		return "", fail(1, source+" must contain one JSON object", "The current config was not changed", "Fix the saved file, then retry")
	}
	if _, err := claudePatchFromSettings(home, config.Dir, data); err != nil {
		return "", err
	}
	return applyResolvedSwitch(home, spec, config, nil, false)
}

// switchSuccessLine is the notice printed after a switch. It ignores any
// success text stored in meta.json.
func switchSuccessLine(name, description string) string {
	if description != "" {
		return fmt.Sprintf("Switched to %s (%s)", cliout.Text(name), cliout.Text(RedactURLs(description)))
	}
	return "Switched to " + cliout.Text(name)
}

// writePrivateFile replaces path with a 0600 file atomically.
// activeRetiredFile marks a client whose stack record replaced active.json.
const activeRetiredFile = "active-retired"

// retireActiveFile marks active.json as retired for the client, so a later
// missing stack record (after the current config is removed) is not rebuilt
// from a stale active.json entry.
func retireActiveFile(home, client string) error {
	path := filepath.Join(switchAppliedDir(home, client), activeRetiredFile)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	return writeAcmFile(home, path, nil, 0o600)
}

func writePrivateFile(path string, data []byte) error {
	return writeFileAtomic(path, data, 0o600)
}

func readLegacyName(home, client string) string {
	if name := readBaselineName(home, client); name != "" {
		return name
	}
	return readActiveName(home, client)
}

// readActiveName reads the client's entry in active.json, the record kept by
// versions before the applied stack. acm only reads it to build a missing
// stack record and never writes it. Once acm has written a stack record for
// the client, active.json is retired for that client and ignored.
func readActiveName(home, client string) string {
	if _, err := os.Stat(filepath.Join(switchAppliedDir(home, client), activeRetiredFile)); err == nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(home, ".acm", switchActiveFile))
	if err != nil {
		return ""
	}
	active := map[string]string{}
	if json.Unmarshal(data, &active) != nil {
		return ""
	}
	return active[client]
}

func readSwitchMeta(path string) (switchMeta, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return switchMeta{}, err
	}
	var meta switchMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return switchMeta{}, err
	}
	return meta, nil
}

func requireJSONObject(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	var value any
	if err := dec.Decode(&value); err != nil {
		return err
	}
	if _, ok := value.(map[string]any); !ok {
		return errors.New("json value is not an object")
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("json file must contain one object")
	}
	return nil
}

func switchClientDir(home, client string) string {
	return filepath.Join(home, ".acm", switchConfigRoot, client)
}

func switchConfigDir(home, client, name string) string {
	return filepath.Join(switchClientDir(home, client), name)
}
