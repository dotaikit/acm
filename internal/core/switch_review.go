package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"acm/internal/cliout"
)

const (
	switchAppliedRoot  = "applied"
	switchBaselineName = "name"
)

type SwitchAction struct {
	Kind         string
	Client       string
	Name         string
	Groups       []accountChange
	Target       string
	SaveWarnings []string
}

var errNoSelectedSwitchConfig = fail(1, "no current config is recorded for this client", nothingChanged, "Run 'acm config use <client> <name>' first")

func (e *SwitchAction) Error() string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case "edit":
		return "The current config and the values in use differ. Nothing was written."
	default:
		return "The current config has changed. Show, save, or restore it first."
	}
}

func IsSwitchPrompt(err error) (*SwitchAction, bool) {
	prompt, ok := err.(*SwitchAction)
	return prompt, ok && prompt != nil
}

func (e *SwitchAction) ConflictText() string {
	const header = "The values in use differ from this edit. Nothing was written."
	if e == nil || len(e.Groups) == 0 {
		return header
	}
	var b strings.Builder
	b.WriteString(header + "\n")
	labels := make([]changeRow, 0, len(e.Groups))
	for _, group := range e.Groups {
		labels = append(labels, changeRow{label: group.label(), file: group.File, key: group.Key})
	}
	labels = qualifyChangeRows(labels)
	for i, group := range e.Groups {
		fmt.Fprintf(&b, "%d) %s\n", i+1, cliout.Text(labels[i].label))
		fmt.Fprintf(&b, "   live: %s\n   this config: %s\n", cliout.Text(group.displayValue(group.From)), cliout.Text(group.displayValue(group.To)))
	}
	return strings.TrimRight(b.String(), "\n")
}

func (e *SwitchAction) ChoiceIDs() []string {
	if e == nil {
		return nil
	}
	ids := make([]string, 0, len(e.Groups))
	for _, group := range e.Groups {
		ids = append(ids, group.id())
	}
	return ids
}

// clientStateGroup names a family of keys a client maintains on its own.
type clientStateGroup struct {
	file   string
	prefix string
	label  string
}

// clientStateGroups lists, per client, the keys the client writes for itself
// (project trust, UI notices). They are not account settings: diff folds them
// into one line and apply never offers to adopt them. Only prefixes confirmed
// from code or fixtures belong here.
var clientStateGroups = map[string][]clientStateGroup{
	"codex": {
		{file: "config.toml", prefix: "projects.", label: "project trust"},
		{file: "config.toml", prefix: "tui.", label: "UI notice"},
		{file: "config.toml", prefix: "notice.", label: "UI notice"},
	},
}

// clientStateGroupOf matches both table headers ([tui]) and nested keys
// ([projects."/path"], tui.foo).
func clientStateGroupOf(client, file, key string) (clientStateGroup, bool) {
	for _, group := range clientStateGroups[client] {
		if group.file != file {
			continue
		}
		if key == strings.TrimSuffix(group.prefix, ".") || strings.HasPrefix(key, group.prefix) {
			return group, true
		}
	}
	return clientStateGroup{}, false
}

func SwitchDiff(home, client, name string) (string, error) {
	text, _, _, err := SwitchDiffCounts(home, client, name)
	return text, err
}

// SwitchDiffCounts returns the diff text and how many changes each section
// holds, so callers can offer only the actions that have something to save.
func SwitchDiffCounts(home, client, name string) (text string, tracked, untracked int, err error) {
	unlock, lockErr := lockSwitchTarget(home, client)
	if lockErr != nil {
		return "", 0, 0, lockErr
	}
	defer unlock()
	return switchDiffCounts(home, client, name)
}

// ReadSwitchDiff is the diff text for 'acm config diff'. It does not wait
// for another acm process: a held lock is a busy failure (IsBusy).
func ReadSwitchDiff(home, client string) (string, error) {
	text, _, _, err := ReadSwitchDiffCounts(home, client)
	return text, err
}

func ReadSwitchDiffCounts(home, client string) (text string, config, base int, err error) {
	unlock, lockErr := lockSwitchClientNow(home, client)
	if lockErr != nil {
		return "", 0, 0, lockErr
	}
	defer unlock()
	return switchDiffCounts(home, client, "")
}

func switchDiffCounts(home, client, name string) (text string, tracked, untracked int, err error) {
	{
	}
	spec, config, err := resolveSwitchTarget(home, client, name)
	if err != nil {
		return "", 0, 0, err
	}
	state, err := requireAppliedStack(home, spec.id, config.Name)
	if err != nil {
		return "", 0, 0, err
	}
	trackedChanges, untrackedChanges, err := stackPending(home, spec, state, config)
	if err != nil {
		return "", 0, 0, err
	}
	warnings, err := stackSaveWarnings(spec, config, trackedChanges)
	if err != nil {
		return "", 0, 0, err
	}
	text = formatAccountSections(trackedChanges, untrackedChanges, "")
	if len(warnings) > 0 {
		text += "\n" + strings.Join(warnings, "\n")
	}
	return text, len(trackedChanges), len(untrackedChanges), nil
}

// FieldChange is one unsaved change. From and To are display values:
// secrets show as "changed", never their value.
type FieldChange struct {
	File   string
	Key    string
	Label  string
	From   string
	To     string
	Secret bool
}

// ConfigDiff is the unsaved state of a client's live files.
type ConfigDiff struct {
	Client        string
	Config        string
	ConfigChanges []FieldChange
	BaseChanges   []FieldChange
	Warnings      []string
}

// SwitchDiffDetail reads the unsaved changes of a client's current config.
// It does not wait for another acm process (IsBusy).
func SwitchDiffDetail(home, client string) (ConfigDiff, error) {
	unlock, lockErr := lockSwitchClientNow(home, client)
	if lockErr != nil {
		return ConfigDiff{}, lockErr
	}
	defer unlock()
	spec, config, err := resolveSwitchTarget(home, client, "")
	if err != nil {
		return ConfigDiff{}, err
	}
	state, err := requireAppliedStack(home, spec.id, config.Name)
	if err != nil {
		return ConfigDiff{}, err
	}
	trackedChanges, untrackedChanges, err := stackPending(home, spec, state, config)
	if err != nil {
		return ConfigDiff{}, err
	}
	warnings, err := stackSaveWarnings(spec, config, trackedChanges)
	if err != nil {
		return ConfigDiff{}, err
	}
	return ConfigDiff{
		Client:        spec.id,
		Config:        config.Name,
		ConfigChanges: fieldChanges(trackedChanges),
		BaseChanges:   fieldChanges(untrackedChanges),
		Warnings:      warnings,
	}, nil
}

// NoSelectedConfig reports the error a diff returns for a client with no
// current config.
func NoSelectedConfig(err error) bool {
	return errors.Is(err, errNoSelectedSwitchConfig)
}

func fieldChanges(changes []accountChange) []FieldChange {
	out := make([]FieldChange, 0, len(changes))
	for _, change := range changes {
		from := change.displayValue(change.From)
		if change.Untracked && change.Key != opaqueKey {
			from = ""
		}
		out = append(out, FieldChange{
			File:   change.File,
			Key:    change.Key,
			Label:  change.label(),
			From:   from,
			To:     change.displayValue(change.To),
			Secret: change.Secret,
		})
	}
	return out
}

func SwitchNeedsReview(home, client string) (bool, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return false, lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return false, nil
	}
	if err := stackEnter(home, spec); err != nil {
		return false, err
	}
	name := stackCurrentName(home, spec.id)
	if name == "" {
		return false, nil
	}
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return false, nil
	}
	state, err := requireAppliedStack(home, spec.id, config.Name)
	if err != nil {
		return false, err
	}
	tracked, untracked, err := stackPending(home, spec, state, config)
	if err != nil {
		return false, err
	}
	return len(tracked) > 0 || len(untracked) > 0, nil
}

func resolveSwitchClient(home, client string) (switchClientSpec, error) {
	if client == "" {
		return switchClientSpec{}, errNoSelectedSwitchConfig
	}
	spec, ok := switchSpec(client)
	if !ok {
		return switchClientSpec{}, unknownClient(client)
	}
	return spec, nil
}

func resolveSwitchTarget(home, client, name string) (switchClientSpec, SwitchConfig, error) {
	spec, err := resolveSwitchClient(home, client)
	if err != nil {
		return switchClientSpec{}, SwitchConfig{}, err
	}
	if err := stackEnter(home, spec); err != nil {
		return switchClientSpec{}, SwitchConfig{}, err
	}
	return resolveSwitchName(home, spec, name)
}

func resolveSwitchName(home string, spec switchClientSpec, name string) (switchClientSpec, SwitchConfig, error) {
	if name == "" {
		name = stackCurrentName(home, spec.id)
	}
	if name == "" {
		return switchClientSpec{}, SwitchConfig{}, errNoSelectedSwitchConfig
	}
	if ValidateScopedName("config", name) != nil {
		return switchClientSpec{}, SwitchConfig{}, invalidConfigName(name)
	}
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return switchClientSpec{}, SwitchConfig{}, missingConfig(spec.id, name)
	}
	return spec, config, nil
}

func isUnfinishedSwitch(err error) bool {
	var failure *SwitchFailure
	return errors.As(err, &failure) && strings.HasPrefix(failure.Text, "the last switch did not finish")
}

func SaveSwitch(home, client, name string, tracked, untracked bool) (string, error) {
	unlock, lockErr := lockSwitchTarget(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, config, err := resolveSwitchTarget(home, client, name)
	if err != nil {
		return "", err
	}
	if !tracked && !untracked {
		return "", fail(2, "no change was chosen", nothingChanged, "Run again and choose the tracked changes, the untracked ones, or both")
	}
	return stackSave(home, spec, config, tracked, untracked)
}

func changedAfterReview(path string) error {
	return fail(1, "state changed while reviewing "+cliout.Text(path), nothingChanged, "Run the command again to review the current state")
}

// SwitchReview binds a confirmation to the files and applied record read
// under the client lock. Apply takes the same lock and checks them again.
type SwitchReview struct {
	Preview string
	Apply   func() (string, error)
}

func bindSwitchReview(home string, spec switchClientSpec, name string, apply func() (string, error)) (func() (string, error), error) {
	var paths []string
	for _, file := range spec.files {
		paths = append(paths, filepath.Join(home, spec.liveDir, file))
		if name != "" {
			paths = append(paths, filepath.Join(switchConfigDir(home, spec.id, name), file))
		}
	}
	applied := switchAppliedDir(home, spec.id)
	paths = append(paths, filepath.Join(applied, "stack.json"), filepath.Join(applied, stackJournalDir+".json"), filepath.Join(applied, switchBaselineName))
	snapshot, err := switchReviewSnapshot(paths)
	if err != nil {
		return nil, err
	}
	return func() (string, error) {
		unlock, err := lockSwitchClient(home, spec.id)
		if err != nil {
			return "", err
		}
		defer unlock()
		now, err := switchReviewSnapshot(paths)
		if err != nil {
			return "", err
		}
		for i, path := range paths {
			if now[i] != snapshot[i] {
				return "", changedAfterReview(path)
			}
		}
		return apply()
	}, nil
}

func switchReviewSnapshot(paths []string) ([]string, error) {
	snapshot := make([]string, 0, len(paths))
	for _, path := range paths {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			snapshot = append(snapshot, "")
			continue
		}
		if err != nil {
			return nil, err
		}
		target := ""
		if info.Mode()&os.ModeSymlink != 0 {
			target, err = os.Readlink(path)
			if err != nil {
				return nil, err
			}
		}
		sum, err := stackFileHash(path)
		if err != nil {
			return nil, err
		}
		snapshot = append(snapshot, fmt.Sprintf("%v %s %s", info.Mode(), sum, target))
	}
	return snapshot, nil
}

const nothingToRestore = "Nothing to discard."

func PrepareRestore(home, client string) (SwitchReview, error) {
	unlock, err := lockSwitchTarget(home, client)
	if err != nil {
		return SwitchReview{}, err
	}
	defer unlock()
	spec, err := resolveRestoreClient(home, client)
	if err != nil {
		return SwitchReview{}, err
	}
	journal, broken, err := brokenStackJournal(home, spec)
	if err != nil {
		return SwitchReview{}, err
	}
	name := journal.Remove
	if !broken {
		_, config, err := resolveRestoreTarget(home, spec, "")
		if err != nil {
			return SwitchReview{}, err
		}
		name = config.Name
	}
	apply, err := bindSwitchReview(home, spec, name, func() (string, error) {
		return RestoreSwitch(home, spec.id, name)
	})
	if err != nil {
		return SwitchReview{}, err
	}
	preview, err := RestorePreview(home, spec.id, name)
	return SwitchReview{Preview: preview, Apply: apply}, err
}

func RestorePreview(home, client, name string) (string, error) {
	unlock, lockErr := lockSwitchTarget(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, err := resolveRestoreClient(home, client)
	if err != nil {
		return "", err
	}
	if journal, broken, err := brokenStackJournal(home, spec); err != nil {
		return "", err
	} else if broken {
		return unfinishedRestorePreview(home, spec, name, journal)
	}
	spec, config, err := resolveRestoreTarget(home, spec, name)
	if err != nil {
		return "", err
	}
	state, err := requireAppliedStack(home, spec.id, config.Name)
	if err != nil {
		return "", err
	}
	configChanges, baseChanges, err := stackPending(home, spec, state, config)
	if err != nil {
		return "", err
	}
	lost := append(append([]accountChange{}, configChanges...), baseChanges...)
	for i := range lost {
		lost[i].From, lost[i].To = lost[i].To, lost[i].From
	}
	if len(lost) == 0 {
		return nothingToRestore, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Restore %s/%s. These live changes will be discarded (current value -> restored):\n", spec.id, config.Name)
	for _, line := range changeLines(lost) {
		b.WriteString("  " + line + "\n")
	}
	b.WriteString("The live files are backed up first.")
	return b.String(), nil
}

func unfinishedRestorePreview(home string, spec switchClientSpec, name string, journal stackJournal) (string, error) {
	if journal.Remove != "" {
		if name != "" && name != journal.Remove {
			return "", notCurrentConfig(spec.id, name)
		}
		_, conflicts, err := stackRemovalChanges(home, spec, journal)
		if err != nil {
			return "", err
		}
		paths := sortedKeys(conflicts)
		for i, path := range paths {
			paths[i] = restorePreviewPath(path)
		}
		return "Finish the interrupted removal of " + spec.id + "/" + journal.Remove +
			". These live files will be backed up and replaced:\n  " + strings.Join(paths, "\n  "), nil
	}
	current := stackCurrentName(home, spec.id)
	if name != "" && name != current {
		return "", notCurrentConfig(spec.id, name)
	}
	target := spec.id
	if current != "" {
		target += "/" + current
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The last switch did not finish. Restoring the previous %s rewrites these files:\n", target)
	if journal.Before == nil {
		b.WriteString("  (restore each value from the record)\n")
	} else {
		writes, err := stackJournalRollback(journal)
		if err != nil {
			return "", err
		}
		for _, path := range sortedKeys(writes) {
			b.WriteString("  " + restorePreviewPath(path) + "\n")
		}
	}
	b.WriteString("The live files are backed up first.")
	return b.String(), nil
}

func restorePreviewPath(path string) string {
	if cliout.Text(path) != path {
		return fmt.Sprintf("%q", path)
	}
	return path
}

func RestoreSwitch(home, client, name string) (string, error) {
	unlock, lockErr := lockSwitchTarget(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, err := resolveRestoreClient(home, client)
	if err != nil {
		return "", err
	}
	if journal, broken, err := brokenStackJournal(home, spec); err != nil {
		return "", err
	} else if broken {
		if _, err := unfinishedRestorePreview(home, spec, name, journal); err != nil {
			return "", err
		}
		if journal.Remove != "" {
			_, conflicts, err := stackRemovalChanges(home, spec, journal)
			if err != nil {
				return "", err
			}
			backup, err := backupLiveSwitchFiles(home, spec.id, sortedKeys(conflicts))
			if err != nil {
				return "", err
			}
			if journal.RemovalAccepted == nil {
				journal.RemovalAccepted = conflicts
			} else {
				for path, hash := range conflicts {
					journal.RemovalAccepted[path] = hash
				}
			}
			if err := writeStackJournal(home, spec.id, journal); err != nil {
				return "", pendingStackRecovery(spec.id, err)
			}
			if err := recoverStackRemoval(home, spec, journal); err != nil {
				return "", err
			}
			return noteBackup("finished the interrupted removal of "+spec.id+"/"+journal.Remove, backup), nil
		}
		backup, err := stackRecoverSwitch(home, spec, journal)
		if err != nil {
			return "", err
		}
		return noteBackup("discarded the unfinished switch of "+spec.id+"; the live files are back to the state before it", backup), nil
	}
	preview, err := RestorePreview(home, spec.id, name)
	if err != nil {
		return "", err
	}
	if preview == nothingToRestore {
		return preview, nil
	}
	spec, config, err := resolveRestoreTarget(home, spec, name)
	if err != nil {
		return "", err
	}
	backup, err := stackRestore(home, spec, config)
	if err != nil {
		return "", err
	}
	return noteBackup("discarded changes to "+spec.id+"/"+config.Name, backup), nil
}

func resolveRestoreClient(home, client string) (switchClientSpec, error) {
	spec, err := resolveSwitchClient(home, client)
	if errors.Is(err, errNoSelectedSwitchConfig) {
		err = noStackRecord()
	}
	return spec, err
}

// resolveRestoreTarget also accepts a current config whose directory was
// deleted: restore only needs the recorded values.
func resolveRestoreTarget(home string, spec switchClientSpec, name string) (switchClientSpec, SwitchConfig, error) {
	if err := stackEnter(home, spec); err != nil {
		return switchClientSpec{}, SwitchConfig{}, err
	}
	current := stackCurrentName(home, spec.id)
	if name == "" {
		name = current
	}
	if name != "" && name == current && !stackConfigExists(home, spec, name) {
		return spec, SwitchConfig{Name: name, Dir: switchConfigDir(home, spec.id, name)}, nil
	}
	spec, config, err := resolveSwitchName(home, spec, name)
	if errors.Is(err, errNoSelectedSwitchConfig) {
		err = noStackRecord()
	}
	return spec, config, err
}

func readBaselineName(home, client string) string {
	data, err := os.ReadFile(filepath.Join(switchAppliedDir(home, client), switchBaselineName))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func switchAppliedDir(home, client string) string {
	return filepath.Join(home, ".acm", switchAppliedRoot, client)
}

func FinishSwitch(home, client, name string, choices map[string]bool) (string, error) {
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
	return applyResolvedSwitch(home, spec, config, choices, true)
}

func applyResolvedSwitch(home string, spec switchClientSpec, config SwitchConfig, choices map[string]bool, allowReview bool) (string, error) {
	if spec.id == "codex" {
		return applyCodexResolved(home, spec, config, choices, allowReview)
	}
	return stackSwitch(home, spec, config)
}

func switchedLine(spec switchClientSpec, config SwitchConfig) string {
	names := map[string]string{"claude": "Claude Code", "gemini": "Gemini", "grok": "Grok"}
	client, ok := names[spec.id]
	if !ok {
		client = "Codex"
	}
	return switchSuccessLine(config.Name, config.Description) + "\nRestart " + client + " if it is running."
}

func applyCodexResolved(home string, spec switchClientSpec, config SwitchConfig, choices map[string]bool, allowReview bool) (string, error) {
	for _, file := range spec.files {
		source := filepath.Join(config.Dir, file)
		if _, err := os.Stat(source); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return "", savedFileMissing(source)
			}
			return "", err
		}
	}
	return stackSwitch(home, spec, config)
}
