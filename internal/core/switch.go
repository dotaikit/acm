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
	id          string
	liveDir     string
	files       []string
	order       []string
	nameWidth   int
	statusName  string
	missingLine string
	promptVerb  string
	promptTail  string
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
		id:          "gemini",
		liveDir:     ".gemini",
		files:       []string{"settings.json", ".env", "oauth_creds.json"},
		statusName:  "current config: ",
		missingLine: "current config: not configured",
		promptVerb:  "Choose a config",
		promptTail:  ", Enter cancels",
	}
}

func grokSwitchSpec() switchClientSpec {
	return switchClientSpec{
		id:          "grok",
		liveDir:     ".grok",
		files:       []string{"auth.json", "config.toml"},
		statusName:  "current config: ",
		missingLine: "current config: not configured",
		promptVerb:  "Choose a config",
		promptTail:  ", Enter cancels",
	}
}

func switchCommandUsage() string {
	return "usage: acm switch [" + strings.Join(SwitchClientIDs(), "|") + "|import|create|add|rm|show|edit|diff|apply|restore|field|mv]"
}

func switchMoveUsage() string {
	return "usage: acm switch mv <" + strings.Join(SwitchClientIDs(), "|") + "> <old> <new>"
}

func switchCreateUsage() string {
	return "usage: acm switch create <" + strings.Join(SwitchClientIDs(), "|") + "> <name> [--description <text>] [--endpoint <url>] [--model <name>]"
}

func switchAddUsage() string {
	return "usage: acm switch add <" + strings.Join(SwitchClientIDs(), "|") + "> <name> [--description <text>] [--from <dir>]"
}

func switchRemoveUsage() string {
	return "usage: acm switch rm <" + strings.Join(SwitchClientIDs(), "|") + "> <name>"
}

func optionalAccountFiles(id string) bool {
	return id == "gemini" || id == "grok"
}

func jsonAccountFile(id, file string) bool {
	return (id == "claude" || id == "gemini") && file == "settings.json" || id == "grok" && file == "auth.json"
}

func codexSwitchSpec() switchClientSpec {
	return switchClientSpec{
		id:          "codex",
		liveDir:     ".codex",
		files:       []string{"auth.json", "config.toml"},
		order:       []string{"apikey", "chatgpt"},
		nameWidth:   9,
		statusName:  "current config: ",
		missingLine: "current config: not configured",
		promptVerb:  "Choose a config",
		promptTail:  "",
	}
}

func claudeSwitchSpec() switchClientSpec {
	return switchClientSpec{
		id:          "claude",
		liveDir:     ".claude",
		files:       []string{"settings.json"},
		nameWidth:   10,
		statusName:  "current config: ",
		missingLine: "current config: not configured (settings.json is missing)",
		promptVerb:  "Choose a config",
		promptTail:  ", Enter cancels",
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

func SwitchUsageNames(client string) []string {
	spec, ok := switchSpec(client)
	if !ok {
		return nil
	}
	return append([]string(nil), spec.order...)
}

func SwitchConfigs(home, client string) ([]SwitchConfig, error) {
	spec, ok := switchSpec(client)
	if !ok {
		return nil, switchUsageFailure(client)
	}
	return listSwitchConfigs(home, spec)
}

func SwitchOverview(home string) (string, error) {
	var lines []string
	for _, spec := range switchClients() {
		installed, err := ManagedClientInstalled(home, spec.id)
		if err != nil {
			lines = append(lines, spec.id+"\t"+switchListProblem(home, spec.id, err))
			continue
		}
		if !installed {
			lines = append(lines, spec.id+"\tnot installed")
			continue
		}
		token, err := lockedSwitchToken(home, spec)
		if isUnfinishedSwitch(err) {
			token, err = "last switch did not finish (run acm switch restore "+spec.id+")", nil
		}
		if isLegacyConfigMissing(err) {
			token, err = "config "+readLegacyName(home, spec.id)+" recorded by an older version is gone (run acm switch "+spec.id+")", nil
		}
		if err != nil {
			token = switchListProblem(home, spec.id, err)
		}
		lines = append(lines, spec.id+"\t"+token)
	}
	return strings.Join(lines, "\n"), nil
}

func switchListProblem(home, client string, err error) string {
	text := err.Error()
	if !strings.Contains(text, "run ") && !strings.Contains(text, "Run ") && !strings.Contains(text, "retry") {
		text = strings.TrimSuffix(text, ".") + ". Check " + filepath.Join(home, ".acm", "applied", client) + " and retry."
	}
	return text
}

func SwitchStatusLine(home, client string) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return "", switchUsageFailure(client)
	}
	return switchStatusLine(home, spec)
}

func SwitchPrompt(home, client string) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return "", switchUsageFailure(client)
	}
	configs, err := listSwitchConfigs(home, spec)
	if err != nil {
		return "", err
	}
	if len(configs) == 0 {
		return "", &SwitchFailure{Code: 1, Text: fmt.Sprintf("no %s config imported", spec.id)}
	}
	status, err := switchStatusLine(home, spec)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n", status)
	numbers := make([]string, 0, len(configs))
	for i, config := range configs {
		numbers = append(numbers, fmt.Sprintf("%d", i+1))
		label := fmt.Sprintf("  %d) %-*s", i+1, spec.nameWidth, config.Name)
		if config.Description != "" {
			label += " (" + config.Description + ")"
		}
		fmt.Fprintln(&b, label)
	}
	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "%s [%s%s]: ", spec.promptVerb, strings.Join(numbers, "/"), spec.promptTail)
	return b.String(), nil
}

func SwitchSelect(home, client, choice string) (string, error) {
	spec, ok := switchSpec(client)
	if !ok {
		return "", switchUsageFailure(client)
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

func reservedSwitchName(name string) bool {
	switch name {
	case "status", "import", "add", "rm", "show", "edit", "create", "diff", "apply", "restore", "field", "mv":
		return true
	default:
		return false
	}
}

// ignoredSwitchConfigName reports a directory that is not a config. field and
// mv joined the reserved list later; a directory that already uses one of
// those names is still a config and can be switched, shown, or removed.
func ignoredSwitchConfigName(name string) bool {
	return reservedSwitchName(name) && name != "field" && name != "mv"
}

func SwitchAdd(home, client, name, description, fromDir string) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return "", &SwitchFailure{Code: 2, Text: switchAddUsage()}
	}
	if err := ValidateScopedName("config", name); err != nil || reservedSwitchName(name) {
		return "", &SwitchFailure{Code: 2, Text: switchAddUsage()}
	}
	if err := stackEnter(home, spec); err != nil {
		return "", err
	}
	destDir := switchConfigDir(home, spec.id, name)
	if _, err := os.Stat(destDir); err == nil {
		return "", &SwitchFailure{Code: 1, Text: "error: config already exists: " + destDir}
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
				return "", &SwitchFailure{Code: 1, Text: "error: config file not found: " + path}
			}
			return "", err
		}
		if jsonAccountFile(spec.id, file) {
			if err := requireJSONObject(data); err != nil {
				return "", &SwitchFailure{Code: 1, Text: fmt.Sprintf("error: %s must contain one JSON object", path)}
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
		return "", &SwitchFailure{Code: 1, Text: "error: config file not found: " + sourceDir}
	}
	if err := os.MkdirAll(filepath.Dir(destDir), 0o700); err != nil {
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
	if err := os.Rename(tmp, destDir); err != nil {
		return "", err
	}
	return fmt.Sprintf("added %s/%s", spec.id, name), nil
}

func SwitchRemove(home, client, name string) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok || ignoredSwitchConfigName(name) {
		return "", &SwitchFailure{Code: 2, Text: switchRemoveUsage()}
	}
	if err := ValidateScopedName("config", name); err != nil {
		return "", &SwitchFailure{Code: 2, Text: switchRemoveUsage()}
	}
	removed := fmt.Sprintf("removed %s/%s", spec.id, name)
	journal, journalErr := readStackJournal(home, spec.id)
	// Finish an interrupted switch first: its target may be the config
	// being removed, and the record must not end up naming a deleted config.
	if err := stackEnter(home, spec); err != nil {
		return "", err
	}
	if journalErr == nil && journal.Remove == name {
		return removed, nil
	}
	destDir := switchConfigDir(home, spec.id, name)
	info, err := os.Stat(destDir)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !info.IsDir()) {
		return "", &SwitchFailure{Code: 1, Text: "error: config file not found: " + destDir}
	}
	if err != nil {
		return "", err
	}
	state, err := loadStackState(home, spec.id)
	if state.Name == name {
		if err != nil {
			return "", noStackRecord()
		}
		if err := stackRemove(home, spec, SwitchConfig{Name: name, Dir: destDir}, state); err != nil {
			return "", err
		}
		return removed, nil
	}
	if (err != nil || state.Name == "") && (readBaselineName(home, spec.id) == name || readActiveName(home, spec.id) == name) {
		return "", noStackRecord()
	}
	if err := os.RemoveAll(destDir); err != nil {
		return "", err
	}
	if err := clearActive(home, spec.id, name); err != nil {
		return "", err
	}
	return removed, nil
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
		return "", &SwitchFailure{Code: 2, Text: switchMoveUsage()}
	}
	if err := stackEnter(home, spec); err != nil {
		return "", err
	}
	installed, err := ManagedClientInstalled(home, spec.id)
	if err != nil {
		return "", err
	}
	if !installed {
		return "", &SwitchFailure{Code: 1, Text: fmt.Sprintf("error: %s is not installed. Run acm client install %s", spec.id, spec.id)}
	}
	if ValidateScopedName("config", oldName) != nil || ValidateScopedName("config", newName) != nil || reservedSwitchName(newName) {
		return "", &SwitchFailure{Code: 2, Text: switchMoveUsage()}
	}
	config, ok := findSwitchConfig(home, spec, oldName)
	if !ok {
		return "", &SwitchFailure{Code: 1, Text: "error: config file not found: " + switchConfigDir(home, spec.id, oldName)}
	}
	newDir := switchConfigDir(home, spec.id, newName)
	if _, err := os.Lstat(newDir); err == nil {
		return "", &SwitchFailure{Code: 1, Text: "error: config already exists: " + newDir}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	state, err := loadStackState(home, spec.id)
	current := err == nil && state.Name == oldName
	journal := stackJournal{RenameFrom: oldName, RenameTo: newName, Current: current}
	if err := writeStackJournal(home, spec.id, journal); err != nil {
		return "", err
	}
	if err := os.Rename(config.Dir, newDir); err != nil {
		return "", errors.Join(err, removeStackJournal(home, spec.id))
	}
	if renameBeforeRecord != nil {
		if err := renameBeforeRecord(); err != nil {
			return "", err
		}
	}
	if err := finishStackRename(home, spec, journal); err != nil {
		return "", err
	}
	return fmt.Sprintf("renamed %s/%s %s", spec.id, oldName, newName), nil
}

func clearActive(home, client, name string) error {
	path := filepath.Join(home, ".acm", switchActiveFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	active := map[string]string{}
	if err := json.Unmarshal(data, &active); err != nil {
		return nil
	}
	if active[client] != name {
		return nil
	}
	delete(active, client)
	encoded, err := json.MarshalIndent(active, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(encoded, '\n'), 0o600)
}

func ApplySwitch(home, client, name string) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return "", switchUsageFailure(client)
	}
	if ignoredSwitchConfigName(name) {
		return "", switchUsageFailure(client)
	}
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		if spec.id == "codex" {
			return "", &SwitchFailure{Code: 1, Text: fmt.Sprintf("unknown config: %s", name)}
		}
		return "", &SwitchFailure{Code: 1, Text: fmt.Sprintf("error: config file not found: %s", switchConfigFile(home, spec.id, name, spec.files[0]))}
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

func switchUsageFailure(client string) error {
	if client == "" {
		return &SwitchFailure{Code: 2, Text: switchCommandUsage()}
	}
	spec, ok := switchSpec(client)
	if !ok {
		return &SwitchFailure{Code: 2, Text: switchCommandUsage()}
	}
	names := SwitchUsageNames(client)
	if len(names) == 0 {
		return &SwitchFailure{Code: 2, Text: fmt.Sprintf("usage: acm switch %s [name|status]", spec.id)}
	}
	return &SwitchFailure{Code: 2, Text: fmt.Sprintf("usage: acm switch %s [%s|status]", spec.id, strings.Join(names, "|"))}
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
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || ignoredSwitchConfigName(entry.Name()) {
			continue
		}
		config := SwitchConfig{Name: entry.Name(), Dir: filepath.Join(dir, entry.Name())}
		if meta, err := readSwitchMeta(filepath.Join(config.Dir, switchMetaFile)); err == nil {
			config.Description = meta.Description
		}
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
	configs, err := listSwitchConfigs(home, spec)
	if err != nil {
		return SwitchConfig{}, false
	}
	for _, config := range configs {
		if config.Name == name {
			return config, true
		}
	}
	return SwitchConfig{}, false
}

func switchToken(home string, spec switchClientSpec) (string, error) {
	configs, err := listSwitchConfigs(home, spec)
	if err != nil {
		return "", err
	}
	if err := stackEnter(home, spec); err != nil {
		return "", err
	}
	missing, err := switchLiveMissing(home, spec)
	if err != nil {
		return "", err
	}
	if len(configs) == 0 {
		if stackIsDetached(home, spec.id) && !missing {
			return detachedBaseToken, nil
		}
		return "not imported", nil
	}
	if missing {
		return "not configured", nil
	}
	for _, file := range spec.files {
		if !jsonAccountFile(spec.id, file) {
			continue
		}
		if _, err := readAccountFile(filepath.Join(home, spec.liveDir, file), true); err != nil {
			return "", err
		}
	}
	if name := stackCurrentName(home, spec.id); name != "" {
		if _, ok := findSwitchConfig(home, spec, name); ok {
			return stackStatusToken(home, spec, name)
		}
	}
	if name := readActiveName(home, spec.id); name != "" {
		if _, ok := findSwitchConfig(home, spec, name); ok {
			return name, nil
		}
	}
	if stackIsDetached(home, spec.id) {
		return detachedBaseToken, nil
	}
	return "current config is unknown", nil
}

// detachedBaseToken is the visible state after deleting the config that a
// pre-stack upgrade had adopted: the live account files are still there.
const detachedBaseToken = "custom or changed (base changed)"

func lockedSwitchToken(home string, spec switchClientSpec) (string, error) {
	unlock, err := lockSwitchClient(home, spec.id)
	if err != nil {
		return "", err
	}
	defer unlock()
	return switchToken(home, spec)
}

func switchStatusLine(home string, spec switchClientSpec) (string, error) {
	token, err := switchToken(home, spec)
	if err != nil {
		return "", err
	}
	if token == "not imported" {
		return spec.statusName + "not imported", nil
	}
	if token == "not configured" {
		return spec.missingLine, nil
	}
	if token == "current config is unknown" {
		return spec.statusName + "unknown", nil
	}
	return spec.statusName + token, nil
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
			return "", &SwitchFailure{Code: 1, Text: "error: config file not found: " + source}
		}
		return "", err
	}
	if err := requireJSONObject(data); err != nil {
		return "", &SwitchFailure{Code: 1, Text: fmt.Sprintf("error: %s must contain one JSON object. The current config was not changed.", source)}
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
		return fmt.Sprintf("→ Switched to %s (%s)", name, description)
	}
	return "→ Switched to " + name
}

func backupClaudeSettings(home string, current []byte) (string, error) {
	dir := filepath.Join(home, ".claude", "backups", "switch")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	pattern := fmt.Sprintf("settings.json.bak.%s.*", time.Now().Format("20060102-150405"))
	file, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	name := file.Name()
	if _, err := file.Write(current); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(name, 0o600); err != nil {
		return "", err
	}
	return name, nil
}

// writePrivateFile replaces path with a 0600 file atomically.
func writePrivateFile(path string, data []byte) error {
	return writeFileAtomic(path, data, 0o600)
}

func readLegacyName(home, client string) string {
	if name := readBaselineName(home, client); name != "" {
		return name
	}
	return readActiveName(home, client)
}

func readActiveName(home, client string) string {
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

func writeActive(home, client, name string) error {
	path := filepath.Join(home, ".acm", switchActiveFile)
	active := map[string]string{}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &active)
	}
	if active == nil {
		active = map[string]string{}
	}
	active[client] = name
	data, err := json.MarshalIndent(active, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writePrivateFile(path, data)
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

func switchConfigFile(home, client, name, file string) string {
	return filepath.Join(switchConfigDir(home, client, name), file)
}
