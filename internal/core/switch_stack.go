package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	stackStateFile  = "stack.json"
	stackJournalDir = "journal"
	stackWholeKey   = "*"
)

type stackState struct {
	Name     string                     `json:"name"`
	Covered  map[string]string          `json:"covered"`
	Seen     map[string]string          `json:"seen"`
	Custom   []string                   `json:"custom"`
	Released []string                   `json:"released,omitempty"`
	EnvLines map[string]envLinePosition `json:"envLines,omitempty"`
	// JSONPaths marks records that quote literal separators in member names.
	JSONPaths bool `json:"jsonPaths,omitempty"`
	// TOMLArrays marks records that track each array of tables as one field.
	TOMLArrays bool `json:"tomlArrays,omitempty"`
	// Adoption starts with synthetic absence markers. Later edits can cover
	// real base values, which must be restored even on removal.
	Adopted bool `json:"adopted,omitempty"`
	// Extra lists account fields the saved config does not set that were
	// already on the live files at adoption. They are unsaved edits of the
	// current config until saved or discarded.
	Extra []string `json:"extra,omitempty"`
}

type stackJournal struct {
	Preimage map[string]string `json:"preimage"`
	Next     stackState        `json:"next"`
	Files    map[string]string `json:"files"`
	Remove   string            `json:"remove,omitempty"`
	Inactive bool              `json:"inactive,omitempty"`
	// RemovalAccepted records the hashes of conflicting files backed up
	// and approved for replacement by config discard.
	RemovalAccepted map[string]string `json:"removalAccepted,omitempty"`
	// KeepLive leaves the adopted login detached after restoring real base
	// values. Files contains only the projections needed for that restoration.
	KeepLive bool `json:"keepLive,omitempty"`
	// Config is the hash of the directory being removed, so a later config
	// of the same name is not deleted when the journal is replayed.
	Config string `json:"config,omitempty"`
	// Backup is where the removed config directory is kept.
	Backup string `json:"backup,omitempty"`
	// Before holds the files as they were before the switch, so restore can
	// put the directory back when the switch stopped halfway.
	Before map[string]string `json:"before,omitempty"`
	// Previous is the applied record to restore with Before on explicit recovery.
	Previous *stackState `json:"previous,omitempty"`
	Rollback bool        `json:"rollback,omitempty"`
	// RenameFrom and RenameTo name a saved config directory that is being
	// renamed. Current is set when that config is the applied one.
	RenameFrom string `json:"renameFrom,omitempty"`
	RenameTo   string `json:"renameTo,omitempty"`
	Current    bool   `json:"current,omitempty"`
}

func newStackState(client string) stackState {
	return stackState{
		Covered:    map[string]string{},
		Seen:       map[string]string{},
		JSONPaths:  client == "claude" || client == "gemini",
		TOMLArrays: client == "codex" || client == "grok",
	}
}

func (state stackState) customSet() map[string]bool {
	out := map[string]bool{}
	for _, id := range state.Custom {
		out[id] = true
	}
	return out
}

func stackWholeFile(client, file string) bool {
	switch client {
	case "codex", "grok":
		return file == "auth.json"
	case "gemini":
		return file == "oauth_creds.json"
	default:
		return false
	}
}

func stackListedKey(client, file, key string, custom map[string]bool) bool {
	if key == opaqueKey || clientStateKey(client, file, key) || frameworkAccountKey(client, file, key) {
		return false
	}
	if custom[accountKeyID(file, key)] {
		return true
	}
	patterns, all := builtinFieldPatterns(client, file)
	if all {
		return true
	}
	for _, pattern := range patterns {
		if prefix, ok := strings.CutSuffix(pattern, "*"); ok {
			if strings.HasPrefix(key, prefix) {
				return true
			}
		} else if key == pattern {
			return true
		}
	}
	return false
}

// codexAccountFields are the config.toml keys that belong to a Codex account:
// the model and everything that picks or tunes it (model_*, including the
// model_providers tables, and review_model), the login settings, and the
// endpoint key acm itself writes (openai_base_url).
// MCP servers, features, profiles, hooks, approval and sandbox settings,
// project trust, UI state, and sqlite_home (where Codex keeps local data, not
// part of an account) stay on the live file.
var codexAccountFields = []string{
	"model",
	"model_*",
	"review_model",
	"preferred_auth_method",
	"forced_login_method",
	"forced_chatgpt_workspace_id",
	"chatgpt_base_url",
	"disable_response_storage",
	"openai_base_url",
}

// codexAccountOnly drops every config.toml key that is not a Codex account
// field (or a custom field), so a saved config holds only what switching
// applies.
func codexAccountOnly(data []byte, custom map[string]bool) ([]byte, error) {
	keys := parseTomlDoc(data)
	if _, opaque := keys[opaqueKey]; opaque {
		return data, nil
	}
	var drop []string
	for key := range keys {
		if !stackListedKey("codex", "config.toml", key, custom) {
			drop = append(drop, key)
		}
	}
	if len(drop) == 0 {
		return data, nil
	}
	rendered, err := renderTomlDoc(data, nil, drop)
	if err != nil {
		return nil, err
	}
	out := strings.TrimRight(string(rendered), "\n")
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	return []byte(out + "\n"), nil
}

// builtinFieldPatterns names the account fields tracked for each file. A
// trailing * matches any key with that prefix; all means every key.
func builtinFieldPatterns(client, file string) (patterns []string, all bool) {
	switch client {
	case "codex":
		if file == "config.toml" {
			return append([]string{}, codexAccountFields...), false
		}
	case "grok":
		return nil, file == "config.toml"
	case "claude":
		if file == "settings.json" {
			return []string{"model", "apiKeyHelper", "env.ANTHROPIC_*", "env.CLAUDE_CODE_OAUTH*"}, false
		}
	case "gemini":
		switch file {
		case ".env":
			return append([]string{}, geminiAccountEnvKeys...), false
		case "settings.json":
			return []string{"security.auth.selectedType", "security.auth.useExternal", "model.name"}, false
		}
	}
	return nil, false
}

// builtinFieldOverlaps reports whether key is a tracked field, lies inside
// one, or contains one.
func builtinFieldOverlaps(client, file, key string) bool {
	patterns, all := builtinFieldPatterns(client, file)
	if all {
		return true
	}
	for _, pattern := range patterns {
		prefix, star := strings.CutSuffix(pattern, "*")
		if !star {
			if fieldsOverlap(file, key, file, pattern) {
				return true
			}
			continue
		}
		// env.ANTHROPIC_* contains env.ANTHROPIC_BASE_URL and lies in env.
		if strings.HasPrefix(key, prefix) || strings.HasPrefix(prefix, key+".") {
			return true
		}
	}
	return false
}

func clientStateKey(client, file, key string) bool {
	if client != "codex" || file != "config.toml" {
		return false
	}
	// Match a whole table or a nested key, including projects."/path".
	table, _, _ := strings.Cut(key, ".")
	return table == "projects" || table == "tui" || table == "notice"
}

func loadStackState(home, client string) (stackState, error) {
	data, err := os.ReadFile(filepath.Join(switchAppliedDir(home, client), stackStateFile))
	if err != nil {
		return stackState{}, err
	}
	var state stackState
	if err := json.Unmarshal(data, &state); err != nil {
		return state, err
	}
	if state.Covered == nil || state.Seen == nil {
		return state, noStackRecord()
	}
	state.Name = strings.TrimSpace(state.Name)
	normalizeStackTOML(&state)
	return state, nil
}

func (state *stackState) UnmarshalJSON(data []byte) error {
	type record stackState
	var decoded record
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	normalizeEnvPositions(decoded.EnvLines)
	*state = stackState(decoded)
	return nil
}

// Older stacks recorded each TOML table as one entry. If the overlay
// introduced a key absent from the old covered table, it must still be removed
// when the stack is popped.
func normalizeStackTOML(state *stackState) {
	for id, value := range state.Seen {
		if fileOf(id) != "config.toml" {
			continue
		}
		if keyOf(id) == stackWholeKey && value != deletedAccountKey && len(parseTomlDoc([]byte(value))) == 0 {
			delete(state.Seen, id)
			if state.Covered[id] == deletedAccountKey {
				delete(state.Covered, id)
			}
			continue
		}
		if !tomlTableRaw(value) {
			continue
		}
		covered, wasCovered := state.Covered[id]
		coveredKeys := parseTomlDoc([]byte(covered))
		for key := range parseTomlDoc([]byte(value)) {
			if _, ok := coveredKeys[key]; wasCovered && !ok {
				state.Covered[accountKeyID("config.toml", key)] = deletedAccountKey
			}
		}
		if covered == deletedAccountKey {
			delete(state.Covered, id)
		}
	}
	for _, values := range []map[string]string{state.Covered, state.Seen} {
		for id, value := range values {
			if fileOf(id) != "config.toml" || keyOf(id) == stackWholeKey || value == deletedAccountKey || tomlArrayRaw(value) {
				continue
			}
			if tomlTableRaw(value) {
				delete(values, id)
				for key, assignment := range parseTomlDoc([]byte(value)) {
					values[accountKeyID("config.toml", key)] = assignment
				}
			} else if equals := tomlKeyDelimiter(value, '='); equals >= 0 {
				values[id] = strings.TrimSpace(value[:tomlValueEnd(value, equals+1)])
			}
		}
	}
}

func noStackRecord() error {
	return fail(1, "there is no record of the last applied values", nothingChanged, "Run 'acm config use <client> <name>' to apply a config first")
}

func requireAppliedStack(home, client, name string) (stackState, error) {
	state, err := loadStackState(home, client)
	if err != nil || strings.TrimSpace(state.Name) == "" {
		return stackState{}, noStackRecord()
	}
	if state.Name != name {
		return stackState{}, notCurrentConfig(client, name)
	}
	if journal, err := readStackJournal(home, client); err == nil && journal.Remove == name {
		return stackState{}, fail(1, "the last removal of "+client+"/"+name+" did not finish", nothingChanged, "Run 'acm config remove "+client+" "+name+"' again")
	}
	return state, nil
}

func stackStateForFields(home string, spec switchClientSpec) (stackState, error) {
	if err := stackEnter(home, spec); err != nil {
		return stackState{}, err
	}
	client := spec.id
	state, err := loadStackState(home, client)
	if errors.Is(err, os.ErrNotExist) && readBaselineName(home, client) == "" && readActiveName(home, client) == "" {
		return newStackState(client), nil
	}
	if err != nil || (state.Name == "" && (readBaselineName(home, client) != "" || readActiveName(home, client) != "")) {
		return stackState{}, noStackRecord()
	}
	return state, nil
}

func saveStackState(home, client string, state stackState) error {
	return writeStackState(home, client, state)
}

func writeStackState(home, client string, state stackState) error {
	if state.Covered == nil {
		state.Covered = map[string]string{}
	}
	if state.Seen == nil {
		state.Seen = map[string]string{}
	}
	dir := switchAppliedDir(home, client)
	if err := makeAcmDir(home, dir); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := publishStackRecord(dir, append(data, '\n'), state.Name); err != nil {
		return err
	}
	if err := retireActiveFile(home, client); err != nil {
		return err
	}
	if state.Name != "" {
		path := filepath.Join(dir, stackDetachedFile)
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return removeSwitchPath(path)
		}
	}
	return nil
}

func publishStackRecord(dir string, state []byte, name string) (err error) {
	path := filepath.Join(dir, stackStateFile)
	if err := replaceFileAtomic(path, state, 0o600); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, syncSwitchParent(path)) }()
	return replaceFileAtomic(filepath.Join(dir, switchBaselineName), []byte(name+"\n"), 0o600)
}

func stackCurrentName(home, client string) string {
	state, err := loadStackState(home, client)
	if err != nil {
		return ""
	}
	return state.Name
}

func stackLive(home string, spec switchClientSpec, custom map[string]bool) (map[string]string, error) {
	return stackReadDir(filepath.Join(home, spec.liveDir), spec, custom, false)
}

func stackConfigFields(dir string, spec switchClientSpec, custom map[string]bool) (map[string]string, error) {
	return stackReadDir(dir, spec, custom, true)
}

var codexBaseURLID = accountKeyID("config.toml", "openai_base_url")

// Only application includes the implicit deletion. A URL added in the live
// file still counts as a base edit when the saved config omits it.
func stackOverlayFields(dir string, spec switchClientSpec, custom map[string]bool) (map[string]string, error) {
	fields, err := stackConfigFields(dir, spec, custom)
	if err != nil {
		return nil, err
	}
	if spec.id == "codex" {
		if _, set := fields[codexBaseURLID]; !set {
			fields[codexBaseURLID] = deletedAccountKey
		}
	}
	return fields, nil
}

func stackReadDir(dir string, spec switchClientSpec, custom map[string]bool, listedOnly bool) (map[string]string, error) {
	out := map[string]string{}
	for _, file := range spec.files {
		path := filepath.Join(dir, file)
		data, err := readAccountFile(path, jsonAccountFile(spec.id, file))
		if err != nil {
			return nil, err
		}
		if stackWholeFile(spec.id, file) {
			if len(data) == 0 {
				continue
			}
			out[accountKeyID(file, stackWholeKey)] = string(data)
			continue
		}
		if len(data) == 0 {
			continue
		}
		if file == "config.toml" {
			if err := validateTomlKeys(path, data); err != nil {
				return nil, err
			}
		}
		if file == ".env" {
			if err := validateEnvDoc(path, data, func(key string) bool {
				return stackListedKey(spec.id, file, key, custom)
			}); err != nil {
				return nil, err
			}
		}
		parsed := parseAccountDoc(file, data)
		if raw, ok := parsed[opaqueKey]; ok && len(parsed) == 1 {
			if !listedOnly || file == "config.toml" {
				out[accountKeyID(file, stackWholeKey)] = raw
			}
			continue
		}
		for key, value := range parsed {
			if clientStateKey(spec.id, file, key) {
				continue
			}
			if listedOnly && !stackListedKey(spec.id, file, key, custom) {
				continue
			}
			out[accountKeyID(file, key)] = value
		}
	}
	return out, nil
}

func stackChanges(before, after map[string]string) []accountChange {
	keys := map[string]bool{}
	for key := range before {
		keys[key] = true
	}
	for key := range after {
		keys[key] = true
	}
	var changes []accountChange
	for _, id := range sortedKeys(keys) {
		from, had := before[id]
		to, has := after[id]
		if !had {
			from = deletedAccountKey
		}
		if !has {
			to = deletedAccountKey
		}
		if from == to {
			continue
		}
		file, key, _ := strings.Cut(id, "\x00")
		secret := key == stackWholeKey || secretAccountKey(key)
		changes = append(changes, accountChange{File: file, Key: key, From: from, To: to, Secret: secret})
	}
	return changes
}

func stackPending(home string, spec switchClientSpec, state stackState, config SwitchConfig) (configChanges, baseChanges []accountChange, err error) {
	if state.Name == "" || state.Name != config.Name {
		return nil, nil, nil
	}
	live, err := stackLive(home, spec, state.customSet())
	if err != nil {
		return nil, nil, err
	}
	set, err := stackConfigFields(config.Dir, spec, state.customSet())
	if err != nil {
		return nil, nil, err
	}
	for _, change := range stackChanges(state.Seen, live) {
		if slices.Contains(state.Released, change.id()) {
			continue
		}
		if _, ok := set[change.id()]; ok || slices.Contains(state.Extra, change.id()) {
			configChanges = append(configChanges, change)
			continue
		}
		baseChanges = append(baseChanges, change)
	}
	return configChanges, baseChanges, nil
}

func stackStatus(home string, spec switchClientSpec, name string) (SwitchStatus, error) {
	status := SwitchStatus{Client: spec.id, State: StateUnknown}
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return status, nil
	}
	state, err := requireAppliedStack(home, spec.id, name)
	if err != nil {
		return status, err
	}
	configChanges, baseChanges, err := stackPending(home, spec, state, config)
	if err != nil {
		return status, err
	}
	status.State = StateCurrent
	status.Name = name
	status.Edited = len(configChanges) > 0
	status.BaseEdited = len(baseChanges) > 0
	return status, nil
}

func stackSwitch(home string, spec switchClientSpec, config SwitchConfig) (string, error) {
	if spec.id == "claude" {
		if err := refuseNonRegular(filepath.Join(home, spec.liveDir, "settings.json")); err != nil {
			return "", err
		}
	}
	// Entry can refresh credentials and a review can save or discard edits.
	// Reject an unreadable target before either can change any files.
	if err := validateAccountDir(config.Dir, spec); err != nil {
		return "", err
	}
	if err := validateAccountDir(filepath.Join(home, spec.liveDir), spec); err != nil {
		return "", err
	}
	if err := stackEnter(home, spec); err != nil {
		return "", err
	}
	if _, err := os.Stat(config.Dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", missingConfig(spec.id, config.Name)
		}
		return "", err
	}
	if err := refuseGrokRunning(home, spec); err != nil {
		return "", err
	}
	state, err := loadStackState(home, spec.id)
	if err != nil && (!errors.Is(err, os.ErrNotExist) || readBaselineName(home, spec.id) != "") {
		return "", noStackRecord()
	}
	if state.Name == "" && readBaselineName(home, spec.id) != "" {
		return "", noStackRecord()
	}
	if state.Name == config.Name {
		configChanges, baseChanges, err := stackPending(home, spec, state, config)
		if err != nil {
			return "", err
		}
		if len(configChanges)+len(baseChanges) > 0 {
			return "", &SwitchAction{Kind: "review", Client: spec.id, Name: config.Name}
		}
		if err := stackSyncConfig(home, spec, config, &state); err != nil {
			return "", err
		}
		if err := repairSwitchCredentialModes(spec, filepath.Join(home, spec.liveDir)); err != nil {
			return "", err
		}
		return "Already on " + config.Name + "." + linkedCredentialWarnings(spec, filepath.Join(home, spec.liveDir)), nil
	}
	if state.Name != "" {
		current, ok := findSwitchConfig(home, spec, state.Name)
		if !ok {
			// The saved config was deleted by hand. Its fields still count
			// as written, so edits on top of them still need a decision.
			current = SwitchConfig{Name: state.Name, Dir: switchConfigDir(home, spec.id, state.Name)}
		}
		configChanges, baseChanges, err := stackPending(home, spec, state, current)
		if err != nil {
			return "", err
		}
		if len(configChanges)+len(baseChanges) > 0 {
			if !ok {
				return "", fail(1, "config "+state.Name+" is gone, and the live directory has unsaved changes", nothingChanged, "Run 'acm config discard "+spec.id+"' to drop those changes (the live files are backed up first), then switch")
			}
			return "", &SwitchAction{Kind: "review", Client: spec.id, Name: state.Name, Target: config.Name}
		}
	}
	return stackPush(home, spec, config, state)
}

func stackSyncConfig(home string, spec switchClientSpec, config SwitchConfig, state *stackState) error {
	fields, err := stackOverlayFields(config.Dir, spec, state.customSet())
	if err != nil {
		return err
	}
	liveDir := filepath.Join(home, spec.liveDir)
	changed := false
	var items []stackValueWrite
	for id, value := range state.Covered {
		if _, ok := fields[id]; ok {
			continue
		}
		items = append(items, stackValueWrite{filepath.Join(liveDir, fileOf(id)), fileOf(id), keyOf(id), value})
		state.Seen[id] = value
		delete(state.Covered, id)
		changed = true
	}
	for id, value := range fields {
		current, ok := state.Seen[id]
		if !ok {
			current = deletedAccountKey
		}
		if current == value {
			continue
		}
		if _, covered := state.Covered[id]; !covered {
			state.Covered[id] = current
		}
		items = append(items, stackValueWrite{filepath.Join(liveDir, fileOf(id)), fileOf(id), keyOf(id), value})
		state.Seen[id] = value
		changed = true
	}
	if err := stackWriteValues(items); err != nil {
		return err
	}
	if changed {
		return saveStackState(home, spec.id, *state)
	}
	return nil
}

func fileOf(id string) string {
	file, _, _ := strings.Cut(id, "\x00")
	return file
}

func keyOf(id string) string {
	_, key, _ := strings.Cut(id, "\x00")
	return key
}

func stackPush(home string, spec switchClientSpec, config SwitchConfig, state stackState) (string, error) {
	custom := state.customSet()
	liveDir := filepath.Join(home, spec.liveDir)
	next := newStackState(spec.id)
	next.Name = config.Name
	next.Custom = append([]string{}, state.Custom...)
	if spec.id == "gemini" {
		next.EnvLines = make(map[string]envLinePosition)
		for key, position := range state.EnvLines {
			next.EnvLines[key] = position
		}
	}
	writes := map[string]map[string]string{}
	if state.Name != "" {
		for id, value := range state.Covered {
			file, key, _ := strings.Cut(id, "\x00")
			if writes[file] == nil {
				writes[file] = map[string]string{}
			}
			writes[file][key] = value
		}
	}
	fields, err := stackOverlayFields(config.Dir, spec, custom)
	if err != nil {
		return "", err
	}
	live, err := stackLive(home, spec, custom)
	if err != nil {
		return "", err
	}
	for id, value := range fields {
		file, key, _ := strings.Cut(id, "\x00")
		current, ok := live[id]
		if !ok {
			current = deletedAccountKey
		}
		if writes[file] != nil {
			if restored, ok := writes[file][key]; ok {
				current = restored
			}
		}
		if current == deletedAccountKey && value == deletedAccountKey {
			continue
		}
		next.Covered[id] = current
		if writes[file] == nil {
			writes[file] = map[string]string{}
		}
		writes[file][key] = value
	}
	paths := make([]string, 0, len(spec.files)+1)
	for _, file := range spec.files {
		paths = append(paths, filepath.Join(liveDir, file))
	}
	if spec.id == "codex" {
		paths = append(paths, filepath.Join(liveDir, ".mode"))
	}
	if err := writeBackRefreshedAccount(home, spec); err != nil {
		return "", err
	}
	preimage := map[string]string{}
	before := map[string]string{}
	for _, path := range paths {
		data, err := readAccountFile(path, false)
		if err != nil {
			return "", err
		}
		preimage[path] = stackBytesHash(data)
		before[path] = string(data)
	}
	projected := map[string][]byte{}
	for _, file := range spec.files {
		path := filepath.Join(liveDir, file)
		if len(writes[file]) == 0 {
			continue
		}
		if stackFileValuesMatch(live, file, writes[file]) {
			// Equal values can have different spellings in the saved config.
			// Preserve the live spelling while establishing the applied record.
			if before[path] != "" {
				projected[path] = []byte(before[path])
			}
			continue
		}
		if file == ".env" {
			next.EnvLines = rememberEnvLines(before[path], writes[file], next.EnvLines)
			projected[path] = projectEnvLines([]byte(before[path]), writes[file], next.EnvLines)
			if err := validateProjectedEnv(path, projected[path], custom); err != nil {
				return "", err
			}
		} else {
			data, err := projectStackFile(path, file, writes[file])
			if err != nil {
				return "", err
			}
			projected[path] = data
		}
	}
	mkdirErr := os.Mkdir(liveDir, 0o700)
	if mkdirErr != nil && !errors.Is(mkdirErr, os.ErrExist) {
		return "", mkdirErr
	}
	if mkdirErr == nil || state.Name == "" {
		// Also sync on a first switch retry, when the directory may be
		// present after a failed attempt to make its creation durable.
		if err := syncSwitchParent(liveDir); err != nil {
			return "", err
		}
	}
	snap, err := snapshotSwitchFiles(paths)
	if err != nil {
		return "", err
	}
	journal := stackJournal{Preimage: preimage, Next: next, Files: map[string]string{}, Before: before, Previous: &state}
	for _, file := range snap {
		if data, ok := projected[file.path]; ok {
			if file.existed && file.symlink == "" && bytes.Equal(file.data, data) {
				delete(projected, file.path)
				continue
			}
			journal.Files[file.path] = string(data)
		}
	}
	if spec.id == "codex" {
		journal.Files[filepath.Join(liveDir, ".mode")] = config.Name + "\n"
	}
	// A first or adopted switch needs a backup only if it would overwrite
	// something that has no prior applied record. An exact match can
	// establish a record without saving another copy of the live files.
	var backup string
	if (state.Name == "" || state.Adopted) && switchOverwritesLive(snap, journal.Files) {
		backup, err = backupLiveSwitchFiles(home, spec.id, paths)
		if err != nil {
			return "", err
		}
	}
	if err := writeStackJournal(home, spec.id, journal); err != nil {
		return "", err
	}
	if spec.id == "claude" {
		if err := refuseNonRegular(filepath.Join(liveDir, "settings.json")); err != nil {
			return "", err
		}
	}
	if err := writeStackLiveFiles(spec, liveDir, projected, config.Name); err != nil {
		var syncErr switchSyncError
		if errors.As(err, &syncErr) {
			return "", pendingStackRecovery(spec.id, err)
		}
		if restoreErr := restoreSwitchFiles(snap); restoreErr != nil {
			return "", restoreErr
		}
		return "", err
	}
	if err := repairSwitchCredentialModes(spec, liveDir); err != nil {
		return "", pendingStackRecovery(spec.id, err)
	}
	fresh, err := stackLive(home, spec, custom)
	if err != nil {
		return "", err
	}
	next.Seen = fresh
	// The live files above are durable before the record is replaced, so a
	// record never describes files a crash lost.
	if err := saveStackState(home, spec.id, next); err != nil {
		// stack.json may already describe the new live files. Keep them and
		// the journal so the next process can finish publishing the record.
		return "", pendingStackRecovery(spec.id, err)
	}
	if err := removeStackJournal(home, spec.id); err != nil {
		return "", pendingStackRecovery(spec.id, err)
	}
	return noteBackup(switchedLine(spec, config), backup) + linkedCredentialWarnings(spec, liveDir), nil
}

func linkedCredentialWarnings(spec switchClientSpec, liveDir string) string {
	var warnings strings.Builder
	for _, file := range spec.files {
		path := filepath.Join(liveDir, file)
		info, err := os.Lstat(path)
		if err != nil || !clientCredentialFile(path) || info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		target, err := os.Stat(path)
		if runtime.GOOS == "windows" {
			if err != nil || !target.Mode().IsRegular() {
				fmt.Fprintf(&warnings, "\nWarning: linked credential file %q needs a regular target.", path)
			}
		} else if err != nil || !target.Mode().IsRegular() || target.Mode().Perm() != 0o600 {
			fmt.Fprintf(&warnings, "\nWarning: linked credential file %q needs a regular target with mode 0600.", path)
		}
	}
	return warnings.String()
}

func stackFileValuesMatch(live map[string]string, file string, writes map[string]string) bool {
	for key, next := range writes {
		current, exists := live[accountKeyID(file, key)]
		if !exists {
			current = deletedAccountKey
		}
		if current != next {
			return false
		}
	}
	return true
}

func switchOverwritesLive(snap []switchFileSnapshot, files map[string]string) bool {
	for _, file := range snap {
		if next, written := files[file.path]; written && file.existed &&
			(file.symlink != "" || next == "" || !bytes.Equal(file.data, []byte(next))) {
			return true
		}
	}
	return false
}

func writeStackLiveFiles(spec switchClientSpec, liveDir string, projected map[string][]byte, name string) error {
	// Every mutation in this phase is in liveDir. Sync the directory even
	// after a partial write, before the caller can publish the applied record.
	if len(projected) == 0 && spec.id != "codex" {
		return nil
	}
	err := replaceStackLiveFiles(spec, liveDir, projected, name)
	return errors.Join(err, syncSwitchParent(filepath.Join(liveDir, spec.files[0])))
}

func repairSwitchCredentialModes(spec switchClientSpec, liveDir string) error {
	for _, file := range spec.files {
		path := filepath.Join(liveDir, file)
		if !clientFileNeedsModeRepair(path) {
			continue
		}
		data, err := readAccountFile(path, false)
		if err != nil {
			return err
		}
		if err := writeClientFile(path, data); err != nil {
			return err
		}
	}
	return nil
}

func replaceStackLiveFiles(spec switchClientSpec, liveDir string, projected map[string][]byte, name string) error {
	for _, file := range spec.files {
		path := filepath.Join(liveDir, file)
		data, ok := projected[path]
		if !ok {
			continue
		}
		if len(data) == 0 {
			if err := unlinkSwitchPath(path); err != nil {
				return err
			}
		} else if err := replaceFileAtomic(path, data, clientFileMode(path)); err != nil {
			return err
		}
	}
	if spec.id == "codex" {
		path := filepath.Join(liveDir, ".mode")
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			if current, err := os.ReadFile(path); err == nil && string(current) == name+"\n" {
				return nil
			}
		}
		return replaceFileAtomic(path, []byte(name+"\n"), 0o600)
	}
	return nil
}

func projectStackFile(path, file string, updates map[string]string) ([]byte, error) {
	if len(updates) == 0 {
		return readAccountFile(path, false)
	}
	if raw, ok := updates[stackWholeKey]; ok {
		whole, err := stackWholeBytes(path, raw)
		if err != nil {
			return nil, err
		}
		// TOML may have a whole-file preimage from an older stack alongside
		// keys set by the next profile.
		if file == "config.toml" && len(updates) > 1 {
			return projectStackKeys(path, file, whole, updates)
		}
		return whole, nil
	}
	live, err := readAccountFile(path, false)
	if err != nil {
		return nil, err
	}
	return projectStackKeys(path, file, live, updates)
}

func stackWholeBytes(path, raw string) ([]byte, error) {
	if raw == deletedAccountKey {
		return nil, nil
	}
	data := []byte(raw)
	return data, validateAccountFile(path, data)
}

func projectStackKeys(path, file string, live []byte, updates map[string]string) ([]byte, error) {
	writes := map[string]string{}
	var deletes []string
	for key, value := range updates {
		if key == stackWholeKey {
			continue
		}
		if value == deletedAccountKey {
			deletes = append(deletes, key)
			continue
		}
		writes[key] = value
	}
	data, err := renderAccountDoc(file, live, writes, deletes)
	if err != nil {
		return nil, tomlWriteFailure(path, err)
	}
	return data, nil
}

func writeStackBytes(path string, data []byte) error {
	if len(data) == 0 {
		return removeSwitchPath(path)
	}
	return writeClientFile(path, data)
}

func stackFileHash(path string) (string, error) {
	data, err := readAccountFile(path, false)
	if err != nil {
		return "", err
	}
	return stackBytesHash(data), nil
}

func stackBytesHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeStackJournal(home, client string, journal stackJournal) error {
	dir := switchAppliedDir(home, client)
	data, err := json.MarshalIndent(journal, "", "  ")
	if err != nil {
		return err
	}
	if err := makeAcmDir(home, dir); err != nil {
		return err
	}
	// A prior attempt may have created these directories without syncing
	// their entries. Make the hierarchy durable before publishing the
	// journal that protects the live writes.
	if err := syncSwitchDirChain(home, filepath.Dir(dir)); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, stackJournalDir+".json"), append(data, '\n'), 0o600)
}

func removeStackJournal(home, client string) error {
	path := filepath.Join(switchAppliedDir(home, client), stackJournalDir+".json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := removeSwitchPath(path); err != nil {
		var syncErr switchSyncError
		if errors.As(err, &syncErr) {
			return errors.Join(err, writePrivateFile(path, data))
		}
		return err
	}
	return nil
}

func pendingStackRecovery(client string, err error) error {
	return fail(1, "recovery is pending for "+client+": "+err.Error(),
		"The recovery journal was kept", "Fix the cause, then run 'acm config status "+client+"' to finish recovery")
}

func removalJournalError(client string, err error) error {
	var syncErr switchSyncError
	if errors.As(err, &syncErr) {
		return pendingStackRecovery(client, err)
	}
	return err
}

func readStackJournal(home, client string) (stackJournal, error) {
	path := filepath.Join(switchAppliedDir(home, client), stackJournalDir+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return stackJournal{}, err
	}
	var journal stackJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		return stackJournal{}, brokenJournalFailure(home, client, path)
	}
	return journal, nil
}

// brokenJournalFailure names the way out when the journal itself cannot be
// read: nothing can tell which files it was writing, so the user checks the
// directory, moves the journal aside, and restores the recorded state.
func brokenJournalFailure(home, client, path string) error {
	live := filepath.Join(home, "."+client)
	if spec, ok := switchSpec(client); ok {
		live = filepath.Join(home, spec.liveDir)
	}
	backups := filepath.Join(home, ".acm", "backups", "switch", client)
	return fail(1, "cannot read switch journal "+path+" (it may be damaged)", nothingChanged, "Check "+live+" (files from before the switch are in "+backups+"). Then move the journal aside: mv "+path+" "+path+".broken, and run 'acm config discard "+client+"' to return to the last recorded state (the live files are backed up first)")
}

// unfinishedSwitch is the one way out named by every command that finds an
// interrupted switch it cannot finish: restore puts the directory back to the
// state recorded before the switch.
func unfinishedSwitch(client string) error {
	return fail(1, "the last switch did not finish, and the directory does not match the record", "Nothing was overwritten", "Run 'acm config discard "+client+"' to return to the state before that switch (the live files are backed up first)")
}

const (
	journalSame = iota
	journalReached
	journalBroken
)

// classifyStackJournal judges whether the live bytes match the preimage,
// the projected switch, or an intervening edit.
func classifyStackJournal(journal stackJournal) (int, error) {
	same := true
	for filePath, sum := range journal.Preimage {
		got, err := stackFileHash(filePath)
		if err != nil {
			return 0, err
		}
		if got == sum {
			continue
		}
		same = false
		data, ok := journal.Files[filePath]
		if !ok || got != stackBytesHash([]byte(data)) {
			return journalBroken, nil
		}
	}
	if same {
		return journalSame, nil
	}
	return journalReached, nil
}

// stackEnter runs before any command reads or writes the applied record: it
// finishes an interrupted switch or removal, then takes in credentials the
// client refreshed for the same account.
func stackEnter(home string, spec switchClientSpec) error {
	if err := settleStackJournal(home, spec); err != nil {
		return err
	}
	return stackAfterRecovery(home, spec)
}

func stackAfterRecovery(home string, spec switchClientSpec) error {
	state, err := loadStackState(home, spec.id)
	if spec.id == "gemini" {
		if err := validateGeminiEnv(filepath.Join(home, spec.liveDir), state.customSet()); err != nil {
			return err
		}
	}
	if err == nil {
		if state.Name != "" {
			if err := checkActiveTomlKeys(home, spec, state.Name); err != nil {
				return err
			}
		}
		if err := upgradeAppliedStack(home, spec, &state); err != nil {
			return err
		}
	}
	if err := removeSwitchTemps(home, spec); err != nil {
		return err
	}
	if err := stackAdoptLegacy(home, spec); err != nil {
		return err
	}
	return stackAbsorbRefresh(home, spec)
}

// An automatic refresh can write credentials before the command gets to
// stackPending. Check both tracked TOML files before allowing that write.
func checkActiveTomlKeys(home string, spec switchClientSpec, name string) error {
	if !slices.Contains(spec.files, "config.toml") {
		return nil
	}
	dirs := []string{filepath.Join(home, spec.liveDir)}
	if config, ok := findSwitchConfig(home, spec, name); ok {
		dirs = append(dirs, config.Dir)
	}
	for _, dir := range dirs {
		path := filepath.Join(dir, "config.toml")
		data, err := readAccountFile(path, false)
		if err != nil {
			return err
		}
		if err := validateTomlKeys(path, data); err != nil {
			return err
		}
	}
	return nil
}

// Older records joined member names with dots. If a literal name in either
// copy could have produced a recorded path, the old record cannot say which
// member to restore. Never reinterpret it as a nested path.
func checkLegacyJSONPaths(home string, spec switchClientSpec, state stackState, projected map[string]string) error {
	const file = "settings.json"
	dirs := []string{filepath.Join(home, spec.liveDir)}
	if config, ok := findSwitchConfig(home, spec, state.Name); ok {
		dirs = append(dirs, config.Dir)
	}
	ambiguous := func(key string) error {
		return fail(1, "ambiguous legacy JSON path "+key+" in "+file, nothingChanged, "Check the saved and live member names and restore the intended path before retrying")
	}
	known := state.customSet()
	var copies [][]byte
	for _, dir := range dirs {
		path := filepath.Join(dir, file)
		data, err := readAccountFile(path, false)
		if err != nil {
			return err
		}
		copies = append(copies, data)
		if next, ok := projected[path]; ok {
			copies = append(copies, []byte(next))
		}
	}
	for _, data := range copies {
		for key := range parseAccountDoc(file, data) {
			if !strings.Contains(key, `"`) {
				known[accountKeyID(file, key)] = true
				continue
			}
			parts := jsonPathSegments(key)
			for len(parts) > 1 && parts[0] == "" {
				parts = parts[1:]
			}
			old := strings.Join(parts, ".")
			id := accountKeyID(file, old)
			_, seen := state.Seen[id]
			_, covered := state.Covered[id]
			if seen || covered || slices.Contains(state.Custom, id) || slices.Contains(state.Released, id) {
				return ambiguous(old)
			}
		}
	}
	// Deleted base members may have no surviving copy. Only a registered
	// or built-in path still establishes the segment boundaries in that case.
	for _, values := range []map[string]string{state.Seen, state.Covered} {
		for id, value := range values {
			key := keyOf(id)
			if fileOf(id) == file && value != deletedAccountKey && strings.Contains(key, ".") &&
				!known[id] && !stackListedKey(spec.id, file, key, nil) {
				return ambiguous(key)
			}
		}
	}
	return nil
}

// stackAdoptLegacy builds the record for a client last switched by a version
// that kept only active.json (or the name file). That version replaced the
// account files with the config's, so every field the config sets is recorded
// as covering nothing: switching away deletes it, as the old full replacement
// did, instead of keeping it as base. A field whose live value differs from
// the saved config, either way, is an unsaved edit of that config.
func stackAdoptLegacy(home string, spec switchClientSpec) error {
	_, err := os.Stat(filepath.Join(switchAppliedDir(home, spec.id), stackStateFile))
	if err == nil {
		// A record written by an earlier acm: active.json is no longer
		// needed for this client.
		return retireActiveFile(home, spec.id)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	name := readBaselineName(home, spec.id)
	if name == "" {
		name = readActiveName(home, spec.id)
	}
	if name == "" {
		return nil
	}
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return legacyConfigMissing(home, spec.id, name)
	}
	if err := checkActiveTomlKeys(home, spec, name); err != nil {
		return err
	}
	if err := writeBackRefreshedAccount(home, spec); err != nil {
		return err
	}
	state, err := adoptedStackState(home, spec, config, nil)
	if err != nil {
		return err
	}
	dir := switchAppliedDir(home, spec.id)
	if err := makeAcmDir(home, dir); err != nil {
		return err
	}
	if err := syncSwitchDirChain(home, filepath.Dir(dir)); err != nil {
		return err
	}
	return saveStackState(home, spec.id, state)
}

// adoptedStackState builds the record that makes config current over the
// live files as they are, the way adoption does (see stackAdoptLegacy).
// custom keeps the custom tracked fields of an earlier record.
func adoptedStackState(home string, spec switchClientSpec, config SwitchConfig, custom []string) (stackState, error) {
	set := stackState{Custom: custom}.customSet()
	fields, err := stackConfigFields(config.Dir, spec, set)
	if err != nil {
		return stackState{}, err
	}
	live, err := stackLive(home, spec, set)
	if err != nil {
		return stackState{}, err
	}
	state := newStackState(spec.id)
	state.Name, state.Custom, state.Adopted = config.Name, custom, true
	maps.Copy(state.Seen, live)
	for id, saved := range fields {
		state.Covered[id] = deletedAccountKey
		liveValue, ok := live[id]
		if !ok {
			liveValue = deletedAccountKey
		}
		if liveValue != saved {
			state.Seen[id] = saved
		}
	}
	for id := range live {
		if _, set := fields[id]; set || !adoptedAccountField(spec, id) {
			continue
		}
		state.Covered[id] = deletedAccountKey
		state.Seen[id] = deletedAccountKey
		state.Extra = append(state.Extra, id)
	}
	sort.Strings(state.Extra)
	return state, nil
}

// adoptedAccountField reports an account field or a whole tracked file.
func adoptedAccountField(spec switchClientSpec, id string) bool {
	file, key := fileOf(id), keyOf(id)
	if !slices.Contains(spec.files, file) {
		return false
	}
	if key == stackWholeKey {
		return stackWholeFile(spec.id, file)
	}
	return stackListedKey(spec.id, file, key, nil)
}

const legacyMissingPrefix = "config recorded by an older version"

func legacyConfigMissing(home, client, name string) error {
	return fail(1, legacyMissingPrefix+" "+name+" is gone, so which fields belong to it is unknown", nothingChanged, "If "+filepath.Join(home, ".acm", "configs", client, name)+" can be restored, put it back and retry. If the live files should stay as the base, delete the \""+client+"\" entry from "+filepath.Join(home, ".acm", switchActiveFile)+" and retry")
}

func isLegacyConfigMissing(err error) bool {
	var failure *SwitchFailure
	return errors.As(err, &failure) && strings.HasPrefix(failure.Text, legacyMissingPrefix)
}

func settleStackJournal(home string, spec switchClientSpec) error {
	journal, err := readStackJournal(home, spec.id)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := syncSwitchDirChain(home, switchAppliedDir(home, spec.id)); err != nil {
		return pendingStackRecovery(spec.id, err)
	}
	if journal.Remove != "" {
		return recoverStackRemoval(home, spec, journal)
	}
	if err := validateJournalFiles(home, spec, journal); err != nil {
		return err
	}
	if journal.RenameTo != "" {
		if err := recoverStackRename(home, spec, journal); err != nil {
			return pendingStackRecovery(spec.id, err)
		}
		return nil
	}
	if journal.Rollback {
		if err := finishStackRollback(home, spec, journal); err != nil {
			return pendingStackRecovery(spec.id, err)
		}
		return nil
	}
	kind, err := classifyStackJournal(journal)
	if err != nil {
		return err
	}
	switch kind {
	case journalSame:
		if journal.Next.Name == "" || stackCurrentName(home, spec.id) != journal.Next.Name {
			return removeStackJournal(home, spec.id)
		}
		// An identical switch can have reached stack.json without changing
		// any live bytes. Its name record still needs to be finished.
		fallthrough
	case journalReached:
		if journal.Next.Name != "" {
			config, ok := findSwitchConfig(home, spec, journal.Next.Name)
			if !ok {
				return unfinishedSwitch(spec.id)
			}
			if err := validateAccountDir(config.Dir, spec); err != nil {
				return err
			}
		}
		// The new Seen record also includes files the journal did not change.
		if err := validateAccountDir(filepath.Join(home, spec.liveDir), spec); err != nil {
			return err
		}
		// Check the legacy keys against the intended files before replay
		// replaces any live bytes or rebuilds Seen with segmented paths.
		if err := upgradeStackTracking(home, spec, &journal.Next, journal.Files); err != nil {
			return err
		}
		// Write the files the switch had not reached yet.
		for _, path := range sortedKeys(journal.Files) {
			data := []byte(journal.Files[path])
			got, err := stackFileHash(path)
			if err != nil {
				return err
			}
			if len(data) != 0 && got == stackBytesHash(data) && !clientFileNeedsModeRepair(path) {
				continue
			}
			if err := refuseGrokRunning(home, spec); err != nil {
				return pendingStackRecovery(spec.id, err)
			}
			if err := writeStackBytes(path, data); err != nil {
				return pendingStackRecovery(spec.id, err)
			}
		}
		if err := syncStackFileParents(journal.Files); err != nil {
			return pendingStackRecovery(spec.id, err)
		}
		if err := repairSwitchCredentialModes(spec, filepath.Join(home, spec.liveDir)); err != nil {
			return pendingStackRecovery(spec.id, err)
		}
		fresh, err := stackLive(home, spec, journal.Next.customSet())
		if err != nil {
			return err
		}
		journal.Next.Seen = fresh
		if err := saveStackState(home, spec.id, journal.Next); err != nil {
			return pendingStackRecovery(spec.id, err)
		}
		return removeStackJournal(home, spec.id)
	default:
		return unfinishedSwitch(spec.id)
	}
}

// brokenStackJournal returns the journal that settle refuses and any
// conflicting removal files that need to be backed up first.
func brokenStackJournal(home string, spec switchClientSpec) (*stackJournal, map[string]string, error) {
	journal, err := readStackJournal(home, spec.id)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if err := validateJournalFiles(home, spec, journal); err != nil {
		return nil, nil, err
	}
	if journal.Remove != "" {
		if journal.Inactive {
			return nil, nil, nil
		}
		_, conflicts, err := stackRemovalChanges(home, spec, journal)
		if err != nil || len(conflicts) == 0 {
			return nil, nil, err
		}
		return &journal, conflicts, nil
	}
	if journal.Rollback || journal.RenameTo != "" {
		return nil, nil, nil
	}
	kind, err := classifyStackJournal(journal)
	if err != nil {
		return nil, nil, err
	}
	if kind == journalSame || kind == journalReached && (journal.Next.Name == "" || stackConfigExists(home, spec, journal.Next.Name)) {
		return nil, nil, nil
	}
	return &journal, nil, nil
}

func validateJournalFiles(home string, spec switchClientSpec, journal stackJournal) error {
	files, state := journal.Files, journal.Next
	if journal.Rollback {
		files = journal.Before
		if journal.Previous != nil {
			state = *journal.Previous
		}
	}
	for _, path := range sortedKeys(files) {
		// An empty journal value removes the file.
		if files[path] == "" {
			continue
		}
		if err := validateAccountFile(path, []byte(files[path])); err != nil {
			journalPath := filepath.Join(switchAppliedDir(home, spec.id), stackJournalDir+".json")
			reason, _, _ := strings.Cut(err.Error(), ". "+nothingChanged)
			return fail(1, "cannot replay the switch journal because "+reason, nothingChanged,
				"Move "+journalPath+" aside to stop automatic recovery, then review the live files and saved config before switching again")
		}
	}
	if spec.id != "gemini" {
		return nil
	}
	path := filepath.Join(home, spec.liveDir, ".env")
	custom := state.customSet()
	if journal.Remove != "" {
		// Legacy removal journals did not copy custom fields into Next.
		if applied, err := loadStackState(home, spec.id); err == nil {
			for _, id := range applied.Custom {
				custom[id] = true
			}
		}
	}
	for file, data := range files {
		if filepath.Clean(file) != path {
			continue
		}
		if err := validateProjectedEnv(path, []byte(data), custom); err != nil {
			journalPath := filepath.Join(switchAppliedDir(home, spec.id), stackJournalDir+".json")
			var detail *SwitchFailure
			reason := err.Error()
			if errors.As(err, &detail) {
				reason, _, _ = strings.Cut(detail.Text, ". Nothing was changed")
			}
			return fail(1, "recovery would publish an unsafe .env ("+reason+")",
				"The live files and saved config were kept", "Move "+journalPath+" aside to stop automatic recovery, then review the live files and saved config before switching again")
		}
	}
	return nil
}

func stackConfigExists(home string, spec switchClientSpec, name string) bool {
	_, ok := findSwitchConfig(home, spec, name)
	return ok
}

// stackJournalFiles lists the files an interrupted switch would put back and
// whether each differs from the directory now.
func stackJournalRollback(journal stackJournal) (map[string][]byte, error) {
	out := map[string][]byte{}
	for path, before := range journal.Before {
		got, err := stackFileHash(path)
		if err != nil {
			return nil, err
		}
		if got != stackBytesHash([]byte(before)) {
			out[path] = []byte(before)
		}
	}
	return out, nil
}

// stackRecoverSwitch restores the pre-switch files and record before dropping
// the journal.
func stackRecoverSwitch(home string, spec switchClientSpec, journal stackJournal) (string, error) {
	if err := refuseGrokRunning(home, spec); err != nil {
		return "", err
	}
	if journal.Before == nil {
		// Journals written before the pre-switch copy was kept: put the
		// recorded values back key by key.
		state, err := loadStackState(home, spec.id)
		if err != nil || state.Name == "" {
			return "", fail(1, "the last switch did not finish, and there is no record from before it", nothingChanged, "Check "+filepath.Join(home, spec.liveDir)+", then delete "+filepath.Join(switchAppliedDir(home, spec.id), stackJournalDir+".json"))
		}
		if err := upgradeAppliedStack(home, spec, &state); err != nil {
			return "", err
		}
		backup, err := stackWriteSeen(home, spec, state)
		if err != nil {
			return "", err
		}
		return backup, removeStackJournal(home, spec.id)
	}
	journal.Rollback = true
	if err := validateJournalFiles(home, spec, journal); err != nil {
		return "", err
	}
	writes, err := stackJournalRollback(journal)
	if err != nil {
		return "", err
	}
	paths := sortedKeys(writes)
	backup, err := backupLiveSwitchFiles(home, spec.id, paths)
	if err != nil {
		return "", err
	}
	if err := writeStackJournal(home, spec.id, journal); err != nil {
		return "", err
	}
	if err := finishStackRollback(home, spec, journal); err != nil {
		return "", pendingStackRecovery(spec.id, err)
	}
	return backup, nil
}

func finishStackRollback(home string, spec switchClientSpec, journal stackJournal) error {
	if err := validateJournalFiles(home, spec, journal); err != nil {
		return err
	}
	if err := refuseGrokRunning(home, spec); err != nil {
		return err
	}
	writes, err := stackJournalRollback(journal)
	if err != nil {
		return err
	}
	for _, path := range sortedKeys(journal.Before) {
		if data, changed := writes[path]; changed || journal.Before[path] == "" {
			if err := writeStackBytes(path, data); err != nil {
				return err
			}
		}
	}
	if err := syncStackFileParents(journal.Before); err != nil {
		return err
	}
	if journal.Previous != nil {
		if err := saveStackState(home, spec.id, *journal.Previous); err != nil {
			return err
		}
	}
	return removeStackJournal(home, spec.id)
}

// A matching file may have been renamed by an earlier attempt that failed
// to sync its parent. Confirm durability before publishing the record.
func syncStackFileParents(files map[string]string) error {
	seen := map[string]bool{}
	for _, path := range sortedKeys(files) {
		dir := filepath.Dir(path)
		if !seen[dir] {
			if err := syncSwitchParent(path); err != nil {
				return err
			}
			seen[dir] = true
		}
	}
	return nil
}

// stackWriteSeen writes every recorded value whose live value differs.
func stackWriteSeen(home string, spec switchClientSpec, state stackState) (string, error) {
	live, err := stackLive(home, spec, state.customSet())
	if err != nil {
		return "", err
	}
	var changes []accountChange
	for _, change := range stackChanges(state.Seen, live) {
		if !slices.Contains(state.Released, change.id()) {
			changes = append(changes, change)
		}
	}
	return stackWriteChanges(home, spec, changes)
}

// stackWriteChanges puts each change's From value back on the live files,
// after copying the files it touches to backups/switch.
func stackWriteChanges(home string, spec switchClientSpec, changes []accountChange) (string, error) {
	if len(changes) == 0 {
		return "", nil
	}
	if err := refuseGrokRunning(home, spec); err != nil {
		return "", err
	}
	liveDir := filepath.Join(home, spec.liveDir)
	var items []stackValueWrite
	for _, change := range changes {
		items = append(items, stackValueWrite{filepath.Join(liveDir, change.File), change.File, change.Key, change.From})
	}
	// Publishing a backup also prunes older ones. Finish all projections
	// before a refused discard can consume a slot in the backup history.
	projected, err := projectStackValues(items)
	if err != nil {
		return "", err
	}
	backup, err := backupLiveSwitchFiles(home, spec.id, projected.paths)
	if err != nil {
		return "", err
	}
	if err := projected.write(); err != nil {
		return "", err
	}
	return backup, nil
}

func refuseGrokRunning(home string, spec switchClientSpec) error {
	if spec.id != "grok" {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(home, spec.liveDir, "auth.json.lock")); err == nil {
		return fail(1, "Grok is running (auth.json.lock)", nothingChanged, "Quit Grok and retry")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func stackRemove(home string, spec switchClientSpec, config SwitchConfig, state stackState, backup string) error {
	if err := refuseGrokRunning(home, spec); err != nil {
		return err
	}
	configChanges, baseChanges, err := stackPending(home, spec, state, config)
	if err != nil {
		return err
	}
	if len(configChanges)+len(baseChanges) > 0 {
		return unsavedStackChanges(spec.id)
	}

	staged := stagedStackConfig(config.Dir)
	if _, err := os.Lstat(staged); !errors.Is(err, os.ErrNotExist) {
		return fail(1, "an earlier removal of "+config.Name+" did not finish, so it cannot be staged again", nothingChanged, "Run 'acm config list "+spec.id+"' to finish it, then retry")
	}

	writes := map[string]map[string]string{}
	for id, value := range state.Covered {
		if state.Adopted && value == deletedAccountKey {
			continue
		}
		file, key := fileOf(id), keyOf(id)
		if key == "" || !slices.Contains(spec.files, file) {
			return noStackRecord()
		}
		if writes[file] == nil {
			writes[file] = map[string]string{}
		}
		writes[file][key] = value
	}
	configHash, err := hashConfigDir(config.Dir)
	if err != nil {
		return err
	}
	journal := stackJournal{Remove: config.Name, Preimage: map[string]string{}, Files: map[string]string{}, KeepLive: state.Adopted, Config: configHash, Backup: backup, Next: stackState{Custom: state.Custom}}
	var paths []string
	for _, file := range spec.files {
		if len(writes[file]) == 0 {
			continue
		}
		path := filepath.Join(home, spec.liveDir, file)
		var projected []byte
		var err error
		if file == ".env" {
			var live []byte
			live, err = readAccountFile(path, false)
			if err == nil {
				projected = projectEnvLines(live, writes[file], state.EnvLines)
				err = validateProjectedEnv(path, projected, state.customSet())
			}
		} else {
			projected, err = projectStackFile(path, file, writes[file])
		}
		if err != nil {
			return err
		}
		before, err := stackFileHash(path)
		if err != nil {
			return err
		}
		if before == stackBytesHash(projected) {
			continue
		}
		journal.Preimage[path] = before
		journal.Files[path] = string(projected)
		paths = append(paths, path)
	}
	snapshots, err := snapshotSwitchFiles(append(paths, stackRemovalMetadata(home, spec.id)...))
	if err != nil {
		return err
	}
	if err := writeStackJournal(home, spec.id, journal); err != nil {
		return removalJournalError(spec.id, err)
	}
	if err := applyStackRemoval(home, spec, journal); err != nil {
		var syncErr switchSyncError
		if !errors.As(err, &syncErr) {
			// Restore the original live state on a write or rename error.
			// Keep the journal so status can retry the intended removal.
			err = errors.Join(err, restoreSwitchFiles(snapshots))
		}
		return pendingStackRecovery(spec.id, err)
	}
	return finishStackRemoval(home, spec.id, staged, journal, journal.KeepLive)
}

func stackRemovalMetadata(home, client string) []string {
	dir := switchAppliedDir(home, client)
	return []string{
		filepath.Join(dir, stackStateFile),
		filepath.Join(dir, switchBaselineName),
	}
}

func stagedStackConfig(dir string) string {
	return filepath.Join(filepath.Dir(dir), ".remove-"+filepath.Base(dir))
}

func applyStackRemoval(home string, spec switchClientSpec, journal stackJournal) error {
	dir := switchConfigDir(home, spec.id, journal.Remove)
	if err := prepareRemovalBackup(home, journal.Backup); err != nil {
		return err
	}
	if pathIsDir(dir) {
		if err := makeAcmDir(home, dir); err != nil {
			return err
		}
	}
	for _, path := range sortedKeys(journal.Files) {
		data := []byte(journal.Files[path])
		if err := writeStackBytes(path, data); err != nil {
			return err
		}
	}
	metadata := stackRemovalMetadata(home, spec.id)
	for _, path := range metadata[:2] {
		if err := removeSwitchPath(path); err != nil {
			return err
		}
	}
	err := os.Rename(dir, stagedStackConfig(dir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncSwitchParent(dir)
}

const stackDetachedFile = "detached"

func markStackDetached(home, client string) error {
	return writeAcmFile(home, filepath.Join(switchAppliedDir(home, client), stackDetachedFile), []byte("1\n"), 0o600)
}

func stackIsDetached(home, client string) bool {
	_, err := os.Stat(filepath.Join(switchAppliedDir(home, client), stackDetachedFile))
	return err == nil
}

// removeSwitchTemps deletes leftover atomic-write files (.acm-*) in the client
// directory and its applied record. It does not recurse and does not touch
// other names.
func removeSwitchTemps(home string, spec switchClientSpec) error {
	dirs := []string{filepath.Join(home, spec.liveDir), switchAppliedDir(home, spec.id)}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), ".acm-") {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				continue
			}
			if err := removeSwitchPath(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// finishStackRemoval moves the staged config directory to its backup and
// clears the journal. A removed config is never deleted.
func finishStackRemoval(home, client, staged string, journal stackJournal, keepLive bool) (err error) {
	defer func() {
		if err != nil {
			err = pendingStackRecovery(client, err)
		}
	}()
	backup := journal.Backup
	if backup == "" {
		backup = RemovedConfigDir(home, client, journal.Remove, time.Now())
	}
	if err := keepRemovedConfig(home, staged, backup); err != nil {
		return err
	}
	if keepLive {
		if err := markStackDetached(home, client); err != nil {
			return err
		}
	}
	return removeStackJournal(home, client)
}

// RemovedConfigDir is where a config removed at the given time is kept.
func RemovedConfigDir(home, client, name string, at time.Time) string {
	return filepath.Join(home, ".acm", "backups", "configs", client, name, at.UTC().Format("20060102T150405.000000000Z")+"-removed")
}

// keepRemovedConfig moves a config directory to its backup path. A missing
// source means an earlier run already moved it.
func keepRemovedConfig(home, dir, backup string) error {
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return errors.Join(syncSwitchParent(dir), syncSwitchDirChain(home, filepath.Dir(backup)))
	} else if err != nil {
		return err
	}
	if err := makeAcmDir(home, dir); err != nil {
		return err
	}
	if err := prepareRemovalBackup(home, backup); err != nil {
		return err
	}
	if err := os.Rename(dir, backup); err != nil {
		return err
	}
	return errors.Join(syncSwitchParent(dir), syncSwitchParent(backup))
}

func prepareRemovalBackup(home, backup string) error {
	if backup == "" {
		return nil
	}
	parent := filepath.Dir(backup)
	if err := makeAcmDir(home, parent); err != nil {
		return err
	}
	return syncSwitchDirChain(home, parent)
}

func recoverStackRemoval(home string, spec switchClientSpec, journal stackJournal) error {
	if err := validateJournalFiles(home, spec, journal); err != nil {
		return err
	}
	if ValidateScopedName("config", journal.Remove) != nil {
		return invalidJournal(home, spec.id, "removal")
	}
	if journal.Inactive {
		return finishInactiveRemoval(home, spec, journal)
	}
	remaining, conflicts, err := stackRemovalChanges(home, spec, journal)
	if err != nil {
		return err
	}
	if len(conflicts) > 0 {
		return fail(1, "the last removal did not finish, and "+sortedKeys(conflicts)[0]+" matches neither the original nor the projected file",
			"Nothing was overwritten", "Run 'acm config discard "+spec.id+"' to back up the conflicting files and finish the removal")
	}
	if err := syncStackFileParents(journal.Files); err != nil {
		return pendingStackRecovery(spec.id, err)
	}
	if len(remaining) > 0 {
		if err := refuseGrokRunning(home, spec); err != nil {
			return err
		}
	}
	if journal.Backup == "" {
		journal.Backup = RemovedConfigDir(home, spec.id, journal.Remove, time.Now())
		if err := writeStackJournal(home, spec.id, journal); err != nil {
			return pendingStackRecovery(spec.id, err)
		}
	}
	dir := switchConfigDir(home, spec.id, journal.Remove)
	staged := stagedStackConfig(dir)
	stagedExists := pathIsDir(staged)
	nameExists := pathIsDir(dir)
	sameConfig := false
	if nameExists && !stagedExists {
		if journal.Config != "" {
			got, err := hashConfigDir(dir)
			if err != nil {
				return err
			}
			sameConfig = got == journal.Config
		} else {
			// A journal from before directories were hashed is still the
			// original removal while the applied record has not been cleared.
			// Once that record is gone, a same-named directory is a later config.
			_, err := os.Stat(filepath.Join(switchAppliedDir(home, spec.id), stackStateFile))
			sameConfig = err == nil
		}
	}
	// Older removals of adopted configs journaled no writes at all. If the
	// original record survives, rebuild the projection before clearing it.
	// stackRemove checks for intervening edits and journals the new files.
	if sameConfig && journal.KeepLive && len(journal.Files) == 0 {
		state, err := loadStackState(home, spec.id)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if state.Adopted && state.Name == journal.Remove {
			for _, value := range state.Covered {
				if value != deletedAccountKey {
					if err := upgradeStackTracking(home, spec, &state, nil); err != nil {
						return err
					}
					return stackRemove(home, spec, SwitchConfig{Name: state.Name, Dir: dir}, state, journal.Backup)
				}
			}
		}
	}
	journal.Files = remaining
	// The staged directory is the original config. A same-named directory next
	// to it was created later. A directory with no staged copy is the original
	// only when it matches the journal; otherwise it is a new config and the
	// journal is stale.
	if (stagedExists && nameExists) || (nameExists && !sameConfig) || (!stagedExists && !nameExists && !sameConfig) {
		if err := prepareRemovalBackup(home, journal.Backup); err != nil {
			return pendingStackRecovery(spec.id, err)
		}
		if err := writeRemovalFiles(journal); err != nil {
			return pendingStackRecovery(spec.id, err)
		}
		if err := syncSwitchParent(filepath.Join(switchAppliedDir(home, spec.id), stackStateFile)); err != nil {
			return pendingStackRecovery(spec.id, err)
		}
		// The removal itself went through. A removal that kept the live
		// account still leaves the client as base modified, unless a later
		// switch has written a new record since.
		keepLive := journal.KeepLive
		if _, err := os.Stat(filepath.Join(switchAppliedDir(home, spec.id), stackStateFile)); err == nil {
			keepLive = false
		}
		return finishStackRemoval(home, spec.id, staged, journal, keepLive)
	}
	if err := applyStackRemoval(home, spec, journal); err != nil {
		return pendingStackRecovery(spec.id, err)
	}
	return finishStackRemoval(home, spec.id, staged, journal, journal.KeepLive)
}

func finishInactiveRemoval(home string, spec switchClientSpec, journal stackJournal) error {
	dir := switchConfigDir(home, spec.id, journal.Remove)
	_, err := os.Lstat(journal.Backup)
	if errors.Is(err, os.ErrNotExist) {
		if pathIsDir(dir) {
			hash, err := hashConfigDir(dir)
			if err != nil {
				return pendingStackRecovery(spec.id, err)
			}
			if hash != journal.Config {
				return fail(1, dir+" changed after the removal started", nothingChanged,
					"Restore the original saved config, then run 'acm config status "+spec.id+"' to finish the removal")
			}
		}
		if err := keepRemovedConfig(home, dir, journal.Backup); err != nil {
			return pendingStackRecovery(spec.id, err)
		}
	} else if err != nil {
		return pendingStackRecovery(spec.id, err)
	} else if err := errors.Join(syncSwitchParent(dir), syncSwitchDirChain(home, filepath.Dir(journal.Backup))); err != nil {
		return pendingStackRecovery(spec.id, err)
	}
	if err := removeStackJournal(home, spec.id); err != nil {
		return pendingStackRecovery(spec.id, err)
	}
	return nil
}

func stackRemovalChanges(home string, spec switchClientSpec, journal stackJournal) (remaining, conflicts map[string]string, err error) {
	remaining, conflicts = map[string]string{}, map[string]string{}
	for _, path := range sortedKeys(journal.Files) {
		if filepath.Dir(path) != filepath.Join(home, spec.liveDir) || !slices.Contains(spec.files, filepath.Base(path)) {
			return nil, nil, invalidJournal(home, spec.id, "removal")
		}
		got, err := stackFileHash(path)
		if err != nil {
			return nil, nil, err
		}
		if got == stackBytesHash([]byte(journal.Files[path])) {
			continue
		}
		remaining[path] = journal.Files[path]
		if got != journal.Preimage[path] && got != journal.RemovalAccepted[path] {
			conflicts[path] = got
		}
	}
	return remaining, conflicts, nil
}

func writeRemovalFiles(journal stackJournal) error {
	for path, data := range journal.Files {
		if err := writeStackBytes(path, []byte(data)); err != nil {
			return err
		}
	}
	return nil
}

func pathIsDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

func recoverStackRename(home string, spec switchClientSpec, journal stackJournal) error {
	if ValidateScopedName("config", journal.RenameFrom) != nil || ValidateScopedName("config", journal.RenameTo) != nil {
		return invalidJournal(home, spec.id, "rename")
	}
	oldDir := switchConfigDir(home, spec.id, journal.RenameFrom)
	newDir := switchConfigDir(home, spec.id, journal.RenameTo)
	oldExists := pathIsDir(oldDir)
	newExists := pathIsDir(newDir)
	switch {
	case oldExists && !newExists:
		if err := makeAcmDir(home, oldDir); err != nil {
			return err
		}
		if err := os.Rename(oldDir, newDir); err != nil {
			return err
		}
	case newExists && !oldExists:
	default:
		return fail(1, "the last rename did not finish, and the directory does not match the record", "Nothing was overwritten", "Check "+filepath.Join(home, ".acm", "configs", spec.id)+", then delete "+filepath.Join(switchAppliedDir(home, spec.id), stackJournalDir+".json"))
	}
	return finishStackRename(home, spec, journal)
}

func finishStackRename(home string, spec switchClientSpec, journal stackJournal) error {
	if err := syncSwitchParent(switchConfigDir(home, spec.id, journal.RenameTo)); err != nil {
		return err
	}
	if journal.Current {
		state, err := loadStackState(home, spec.id)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		switch state.Name {
		case journal.RenameFrom, journal.RenameTo:
			state.Name = journal.RenameTo
			if err := writeStackState(home, spec.id, state); err != nil {
				return err
			}
		default:
			if state.Name != "" {
				return fail(1, "the last rename did not finish, and the directory does not match the record", "Nothing was overwritten", "Check "+filepath.Join(home, ".acm", "configs", spec.id)+", then delete "+filepath.Join(switchAppliedDir(home, spec.id), stackJournalDir+".json"))
			}
		}
		if spec.id == "codex" {
			mode := filepath.Join(home, spec.liveDir, ".mode")
			if _, err := os.Lstat(mode); err == nil || errors.Is(err, os.ErrNotExist) {
				if err := writeSwitchFile(mode, []byte(journal.RenameTo+"\n"), 0o600); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
	}
	return removeStackJournal(home, spec.id)
}

func hashConfigDir(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var names []string
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	hash := sha256.New()
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		hash.Write([]byte(name))
		hash.Write([]byte{0})
		hash.Write(data)
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func stackSave(home string, spec switchClientSpec, config SwitchConfig, saveConfig, saveBase bool) (string, error) {
	state, err := requireAppliedStack(home, spec.id, config.Name)
	if err != nil {
		return "", err
	}
	configChanges, baseChanges, err := stackPending(home, spec, state, config)
	if err != nil {
		return "", err
	}
	toConfig := saveConfig && len(configChanges) != 0
	toBase := saveBase && len(baseChanges) != 0
	if !toConfig && !toBase {
		return NoSaveResult(len(configChanges), len(baseChanges)), nil
	}
	if toConfig {
		for _, change := range configChanges {
			if _, covered := state.Covered[change.id()]; covered && change.To == deletedAccountKey {
				// Dropping a field from the config puts the base back live.
				if err := refuseGrokRunning(home, spec); err != nil {
					return "", err
				}
				break
			}
		}
		if err := stackCommitConfig(home, spec, config, state, configChanges); err != nil {
			return "", err
		}
		for _, change := range configChanges {
			state.Extra = removeStackFieldID(state.Extra, change.id())
		}
	}
	var endpointPath string
	var cleared []byte
	if toBase {
		for _, change := range baseChanges {
			id := change.id()
			if spec.id == "codex" && id == codexBaseURLID {
				if change.To == deletedAccountKey {
					delete(state.Covered, id)
					delete(state.Seen, id)
					continue
				}
				endpointPath = filepath.Join(home, spec.liveDir, change.File)
				if err := validateAccountFile(endpointPath, []byte(change.To)); err != nil {
					return "", err
				}
				cleared, err = projectStackFile(endpointPath, change.File, map[string]string{change.Key: deletedAccountKey})
				if err != nil {
					return "", err
				}
				state.Covered[id] = change.To
				delete(state.Seen, id)
				continue
			}
			state.Seen[id] = change.To
		}
	}
	if err := saveStackState(home, spec.id, state); err != nil {
		return "", err
	}
	// Keep the live copy until the new base is durable. If clearing fails,
	// the URL remains a pending base edit and the save can be retried.
	if endpointPath != "" {
		if err := writeStackBytes(endpointPath, cleared); err != nil {
			return "", err
		}
	}
	account := spec.id + "/" + config.Name
	switch {
	case toConfig && toBase:
		return "Saved " + account + " and the base.", nil
	case toConfig && len(baseChanges) != 0:
		return "Saved " + account + ". Base changes are pending. Use --to base.", nil
	case toConfig:
		return "Saved " + account + ".", nil
	case len(configChanges) != 0:
		return "Saved the base. Config changes are pending. Use --to config.", nil
	default:
		return "Saved the base.", nil
	}
}

// NoSaveResult describes which destination still holds the changes visible
// in a save preview whose selected destination is empty.
func NoSaveResult(configChanges, baseChanges int) string {
	switch {
	case configChanges != 0:
		return "Nothing to save to the base. Config changes are pending. Use --to config."
	case baseChanges != 0:
		return "Nothing to save to the config. Base changes are pending. Use --to base."
	default:
		return "Nothing to save."
	}
}

func stackSaveWarnings(spec switchClientSpec, config SwitchConfig, changes []accountChange) ([]string, error) {
	var warnings []string
	for _, change := range changes {
		if change.Key != stackWholeKey || !stackWholeFile(spec.id, change.File) {
			continue
		}
		data, err := readAccountFile(filepath.Join(config.Dir, change.File), false)
		if err != nil {
			return nil, err
		}
		saved, savedOK := jsonObject(data)
		live, liveOK := jsonObject([]byte(change.To))
		if len(data) > 0 && (!savedOK || !liveOK || missingJSONKeys(saved, live)) {
			warnings = append(warnings, change.File+" is replaced as a whole file. Fields the live copy is missing will be dropped from the current config.")
		}
	}
	return warnings, nil
}

func missingJSONKeys(saved, live map[string]any) bool {
	for key, value := range saved {
		current, ok := live[key]
		if !ok {
			return true
		}
		if nested, ok := value.(map[string]any); ok {
			liveNested, _ := current.(map[string]any)
			if missingJSONKeys(nested, liveNested) {
				return true
			}
		}
	}
	return false
}

func stackCommitConfig(home string, spec switchClientSpec, config SwitchConfig, state stackState, changes []accountChange) error {
	if len(changes) > 0 {
		if err := makeAcmDir(home, config.Dir); err != nil {
			return err
		}
	}
	var items []stackValueWrite
	for _, change := range changes {
		id := change.id()
		configPath := filepath.Join(config.Dir, change.File)
		if change.To == deletedAccountKey && !(spec.id == "codex" && id == codexBaseURLID) {
			if base, ok := state.Covered[id]; ok {
				items = append(items,
					stackValueWrite{configPath, change.File, change.Key, deletedAccountKey},
					stackValueWrite{filepath.Join(home, spec.liveDir, change.File), change.File, change.Key, base})
				delete(state.Covered, id)
				state.Seen[id] = base
				continue
			}
		}
		items = append(items, stackValueWrite{configPath, change.File, change.Key, change.To})
		state.Seen[id] = change.To
	}
	return stackWriteValues(items)
}

func stackRestore(home string, spec switchClientSpec, state stackState, changes []accountChange) (string, error) {
	backup, err := stackWriteChanges(home, spec, changes)
	if err != nil {
		return "", err
	}
	cleared := false
	for _, change := range changes {
		if slices.Contains(state.Extra, change.id()) {
			state.Extra = removeStackFieldID(state.Extra, change.id())
			cleared = true
		}
	}
	if cleared {
		if err := saveStackState(home, spec.id, state); err != nil {
			return "", err
		}
	}
	return backup, nil
}

type stackValueWrite struct {
	path, file, key, value string
}

type stackValueProjection struct {
	paths []string
	data  map[string][]byte
}

// stackWriteValues applies key writes in order, as stackWriteValue would one
// by one, but renders every file in memory first and writes each file once
// at the end. A refused TOML write leaves all files as they were.
func stackWriteValues(items []stackValueWrite) error {
	projected, err := projectStackValues(items)
	if err != nil {
		return err
	}
	return projected.write()
}

func projectStackValues(items []stackValueWrite) (stackValueProjection, error) {
	data := map[string][]byte{}
	var order []string
	for _, item := range items {
		if _, ok := data[item.path]; !ok {
			current, err := readAccountFile(item.path, false)
			if err != nil {
				return stackValueProjection{}, err
			}
			if current == nil {
				current = []byte{}
			}
			data[item.path] = current
			order = append(order, item.path)
		}
		if item.key == stackWholeKey {
			whole, err := stackWholeBytes(item.path, item.value)
			if err != nil {
				return stackValueProjection{}, err
			}
			data[item.path] = whole
			continue
		}
		out, err := projectStackKeys(item.path, item.file, data[item.path], map[string]string{item.key: item.value})
		if err != nil {
			return stackValueProjection{}, err
		}
		data[item.path] = append([]byte{}, out...)
	}
	for _, path := range order {
		if filepath.Base(path) == ".env" {
			if err := validateProjectedEnv(path, data[path], nil); err != nil {
				return stackValueProjection{}, err
			}
		} else if len(data[path]) > 0 {
			if err := validateAccountFile(path, data[path]); err != nil {
				return stackValueProjection{}, err
			}
		}
	}
	return stackValueProjection{paths: order, data: data}, nil
}

func (projected stackValueProjection) write() error {
	for _, path := range projected.paths {
		if err := writeStackBytes(path, projected.data[path]); err != nil {
			return err
		}
	}
	return nil
}

func stackWriteLiveValue(dir, file, key, value string) error {
	return stackWriteValue(filepath.Join(dir, file), file, key, value)
}

func stackWriteValue(path, file, key, value string) error {
	if key == stackWholeKey {
		if value == deletedAccountKey {
			return writeStackBytes(path, nil)
		}
		return writeStackBytes(path, []byte(value))
	}
	updates := map[string]string{key: value}
	data, err := projectStackFile(path, file, updates)
	if err != nil {
		return err
	}
	return writeStackBytes(path, data)
}

func stackEditCurrent(home string, spec switchClientSpec, config SwitchConfig, state stackState, before map[string]string, adopt bool) (string, error) {
	if state.Name != config.Name {
		return "updated " + spec.id + "/" + config.Name + "\nRun 'acm config use " + spec.id + " " + config.Name + "' to use it.", nil
	}
	after, err := stackConfigFields(config.Dir, spec, state.customSet())
	if err != nil {
		return "", err
	}
	live, err := stackLive(home, spec, state.customSet())
	if err != nil {
		return "", err
	}
	var changed []string
	for id, value := range after {
		if before[id] != value {
			changed = append(changed, id)
		}
	}
	for id := range before {
		if _, ok := after[id]; !ok {
			changed = append(changed, id)
		}
	}
	sort.Strings(changed)
	var conflicts []accountChange
	for _, id := range changed {
		newValue, ok := after[id]
		if !ok {
			newValue = deletedAccountKey
		}
		liveValue, ok := live[id]
		if !ok {
			liveValue = deletedAccountKey
		}
		seenValue, ok := state.Seen[id]
		if !ok {
			seenValue = liveValue
		}
		_, wasSet := before[id]
		if wasSet && liveValue != seenValue && liveValue != newValue && !adopt {
			file, key, _ := strings.Cut(id, "\x00")
			conflicts = append(conflicts, accountChange{File: file, Key: key, From: liveValue, To: newValue, Secret: secretAccountKey(key) || key == stackWholeKey})
		}
	}
	if len(conflicts) > 0 {
		return "", &SwitchAction{Kind: "edit", Client: spec.id, Name: config.Name, Groups: conflicts}
	}
	liveDir := filepath.Join(home, spec.liveDir)
	var items []stackValueWrite
	for _, id := range changed {
		newValue, ok := after[id]
		if !ok {
			newValue = deletedAccountKey
		}
		file, key, _ := strings.Cut(id, "\x00")
		liveValue, ok := live[id]
		if !ok {
			liveValue = deletedAccountKey
		}
		_, wasSet := before[id]
		if !wasSet && newValue != deletedAccountKey {
			state.Covered[id] = liveValue
		}
		if wasSet && newValue == deletedAccountKey {
			if base, ok := state.Covered[id]; ok {
				newValue = base
				delete(state.Covered, id)
			}
		}
		items = append(items, stackValueWrite{filepath.Join(liveDir, file), file, key, newValue})
		state.Seen[id] = newValue
	}
	if err := stackWriteValues(items); err != nil {
		return "", err
	}
	if err := saveStackState(home, spec.id, state); err != nil {
		return "", err
	}
	return "updated " + spec.id + "/" + config.Name + "\n" + switchedLine(spec, config), nil
}

func fieldsOverlap(fileA, keyA, fileB, keyB string) bool {
	if fileA != fileB || keyA == stackWholeKey || keyB == stackWholeKey {
		return fileA == fileB && (keyA == keyB || keyA == stackWholeKey || keyB == stackWholeKey)
	}
	return keyA == keyB || strings.HasPrefix(keyA, keyB+".") || strings.HasPrefix(keyB, keyA+".")
}

func AddSwitchField(home, client, file, key string) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return "", unknownClient(client)
	}
	if strings.TrimSpace(file) == "" || strings.TrimSpace(key) == "" {
		return "", fail(2, "the file and the key cannot be empty", nothingChanged, "Run 'acm config field list "+client+"' to see the files")
	}
	if frameworkAccountKey(client, file, key) {
		return "", fail(1, key+" is a framework field: it does not follow a config", nothingChanged, "Choose another field")
	}
	if clientStateKey(client, file, key) {
		return "", fail(1, key+" is maintained by "+client+" itself", nothingChanged, "Choose another field")
	}
	if !slices.Contains(spec.files, file) {
		return "", fail(1, file+" is not a tracked file for "+client+" ("+strings.Join(spec.files, ", ")+")", nothingChanged, "Use one of those files")
	}
	if stackWholeFile(client, file) {
		return "", fail(1, file+" is tracked as a whole file, so a single field cannot be added", nothingChanged, "Run 'acm config field list "+client+"' to see the tracked fields")
	}
	if stackListedKey(client, file, key, nil) {
		return "", fieldTracked(client, file, key)
	}
	if builtinFieldOverlaps(client, file, key) {
		return "", fieldOverlaps(client, file, key)
	}
	if err := refuseObjectField(home, spec, file, key); err != nil {
		return "", err
	}
	state, err := stackStateForFields(home, spec)
	if err != nil {
		return "", err
	}
	custom := state.customSet()
	for _, name := range spec.files {
		data, err := readAccountFile(filepath.Join(home, spec.liveDir, name), false)
		if err != nil {
			return "", err
		}
		for existing := range parseAccountDoc(name, data) {
			if stackListedKey(client, name, existing, custom) && fieldsOverlap(file, key, name, existing) && accountKeyID(file, key) != accountKeyID(name, existing) {
				return "", fieldOverlaps(client, file, key)
			}
		}
		if stackListedKey(client, name, key, nil) && name == file {
			return "", fieldTracked(client, file, key)
		}
	}
	id := accountKeyID(file, key)
	for _, existing := range state.Custom {
		otherFile, otherKey, _ := strings.Cut(existing, "\x00")
		if fieldsOverlap(file, key, otherFile, otherKey) {
			return "", fieldOverlaps(client, file, key)
		}
	}
	if state.Name != "" {
		config, ok := findSwitchConfig(home, spec, state.Name)
		if !ok {
			return "", noStackRecord()
		}
		// Check the draft with the prospective custom field enabled.
		custom[id] = true
		set, err := stackConfigFields(config.Dir, spec, custom)
		if err != nil {
			return "", err
		}
		if _, ok := set[id]; ok {
			return "", fail(1, "the current config already sets "+file+" "+key, nothingChanged, "Switch to another config, then add the field")
		}
		live, err := stackLive(home, spec, custom)
		if err != nil {
			return "", err
		}
		if stackFieldDirty(state, live, file, key) {
			return "", unsavedStackChanges(spec.id)
		}
		if value, ok := live[id]; ok {
			state.Seen[id] = value
		}
	}
	state.Custom = append(state.Custom, id)
	sort.Strings(state.Custom)
	state.Released = removeStackFieldID(state.Released, id)
	if err := saveStackState(home, client, state); err != nil {
		return "", err
	}
	if !switchFieldPresent(home, spec, file, key) {
		return "not present yet; if an object appears later, only a leaf can be tracked", nil
	}
	return "", nil
}

func switchFieldPresent(home string, spec switchClientSpec, file, key string) bool {
	dirs := []string{filepath.Join(home, spec.liveDir)}
	if configs, err := listSwitchConfigs(home, spec); err == nil {
		for _, config := range configs {
			dirs = append(dirs, config.Dir)
		}
	}
	for _, dir := range dirs {
		data, err := readAccountFile(filepath.Join(dir, file), false)
		if err != nil || len(data) == 0 {
			continue
		}
		if _, ok := parseAccountDoc(file, data)[key]; ok {
			return true
		}
	}
	return false
}

// refuseObjectField rejects a key that names an object (a JSON object or a
// TOML table) in the live file or a saved config. Fields are compared leaf by
// leaf, so only leaves can be tracked.
func refuseObjectField(home string, spec switchClientSpec, file, key string) error {
	dirs := []string{filepath.Join(home, spec.liveDir)}
	configs, err := listSwitchConfigs(home, spec)
	if err != nil {
		return err
	}
	for _, config := range configs {
		dirs = append(dirs, config.Dir)
	}
	for _, dir := range dirs {
		data, err := readAccountFile(filepath.Join(dir, file), false)
		if err != nil {
			return err
		}
		example, object := objectFieldExample(file, data, key)
		if !object {
			continue
		}
		text := key + " is an object. Only a leaf field can be added"
		hint := "Add a leaf field instead"
		if example != "" {
			text += " (for example " + example + ")"
			if file == "config.toml" && parseTomlDoc(data)[example] == "" {
				hint = "Use a standard TOML table with a separate assignment for each leaf, then add the leaf field"
			}
		}
		return fail(1, text, nothingChanged, hint)
	}
	return nil
}

func objectFieldExample(file string, data []byte, key string) (string, bool) {
	// The byte editor sees an inline table as one assignment. Look up
	// its parsed type to distinguish it from a leaf with the same name.
	if file == "config.toml" {
		if doc, err := decodeTomlTree(data); err == nil {
			path := tomlKeySegments(key)
			value, _ := tomlTreeValue(doc, path)
			table, ok := value.(map[string]any)
			if !ok {
				return "", false
			}
			leaves := map[string]tomlLeaf{}
			flattenTomlTree(path, table, leaves)
			for _, id := range sortedKeys(leaves) {
				if _, empty := leaves[id].value.(map[string]any); !empty {
					return tomlPathText(leaves[id].path), true
				}
			}
			return "", true
		}
	}
	parsed := parseAccountDoc(file, data)
	for _, existing := range sortedKeys(parsed) {
		if strings.HasPrefix(existing, key+".") {
			return existing, true
		}
	}
	return "", parsed[key] == "{}"
}

func RemoveSwitchField(home, client, file, key string) error {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return unknownClient(client)
	}
	state, err := stackStateForFields(home, spec)
	if err != nil {
		return err
	}
	id := accountKeyID(file, key)
	if !slices.Contains(state.Custom, id) {
		return fail(1, file+" "+key+" is not a custom tracked field of "+client, nothingChanged, "Run 'acm config field list "+client+"' to see the fields")
	}
	if state.Name != "" {
		live, err := stackLive(home, spec, state.customSet())
		if err != nil {
			return err
		}
		if stackFieldDirty(state, live, file, key) {
			return unsavedStackChanges(spec.id)
		}
		if base, covered := state.Covered[id]; covered {
			return stackReleaseCoveredField(home, spec, state, id, base)
		}
		// An absent Seen entry means an added field to diff and restore.
		// Suppress that interpretation until the next activation records the new base.
		state.Released = append(state.Released, id)
	}
	state.Custom = removeStackFieldID(state.Custom, id)
	delete(state.Covered, id)
	delete(state.Seen, id)
	return saveStackState(home, client, state)
}

// stackReleaseCoveredField stops tracking a custom field the current config
// sets. The base value it covers goes back on the live file first, so the
// field ends where it would after switching to a config that does not set it.
func stackReleaseCoveredField(home string, spec switchClientSpec, state stackState, id, base string) error {
	if err := refuseGrokRunning(home, spec); err != nil {
		return err
	}
	file, key := fileOf(id), keyOf(id)
	path := filepath.Join(home, spec.liveDir, file)
	snap, err := snapshotSwitchFiles([]string{path})
	if err != nil {
		return err
	}
	if err := stackWriteLiveValue(filepath.Join(home, spec.liveDir), file, key, base); err != nil {
		return errors.Join(err, restoreSwitchFiles(snap))
	}
	state.Custom = removeStackFieldID(state.Custom, id)
	delete(state.Covered, id)
	if base == deletedAccountKey {
		delete(state.Seen, id)
	} else {
		state.Seen[id] = base
	}
	if err := saveStackState(home, spec.id, state); err != nil {
		return errors.Join(err, restoreSwitchFiles(snap))
	}
	return nil
}

func removeStackFieldID(ids []string, id string) []string {
	for i, existing := range ids {
		if existing == id {
			return append(ids[:i], ids[i+1:]...)
		}
	}
	return ids
}

func stackFieldDirty(state stackState, live map[string]string, file, key string) bool {
	for _, change := range stackChanges(state.Seen, live) {
		if fieldsOverlap(file, key, change.File, change.Key) && !slices.Contains(state.Released, change.id()) {
			return true
		}
	}
	return false
}

// UnsavedChanges is the error for a command that needs the live files to
// match the current config first.
func UnsavedChanges(client string) error {
	return unsavedStackChanges(client)
}

func unsavedStackChanges(client string) error {
	return fail(1, client+" has unsaved changes", nothingChanged, "Run 'acm config save "+client+"' or 'acm config discard "+client+"' first")
}
