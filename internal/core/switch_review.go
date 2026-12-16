package core

import (
	"errors"
	"fmt"
	"maps"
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
	Kind   string
	Client string
	Name   string
	Groups []accountChange
	Target string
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

func SwitchDiff(home, client, name string) (string, error) {
	text, _, _, err := SwitchDiffCounts(home, client, name)
	return text, err
}

// SwitchDiffCounts includes the save warnings in the review text.
func SwitchDiffCounts(home, client, name string) (string, int, int, error) {
	diff, err := PreviewSwitchDiff(home, client, name)
	return diff.WithWarnings(), diff.ConfigCount, diff.BaseCount, err
}

// DiffPreview keeps the redacted text separate from warnings for stderr.
type DiffPreview struct {
	Config                 string
	Text                   string
	ConfigCount, BaseCount int
	Warnings               []string
}

func (d DiffPreview) WithWarnings() string {
	if len(d.Warnings) == 0 {
		return d.Text
	}
	return d.Text + "\nnote: " + strings.Join(d.Warnings, "\nnote: ")
}

// PreviewSwitchDiff waits for the client lock before a save or switch.
func PreviewSwitchDiff(home, client, name string) (DiffPreview, error) {
	diff, err := switchDiff(home, client, name, lockSwitchTarget)
	if err != nil {
		return DiffPreview{}, err
	}
	return diff.preview(), nil
}

// ReadSwitchDiffPreview reports a busy client without waiting.
func ReadSwitchDiffPreview(home, client string) (DiffPreview, error) {
	diff, err := switchDiff(home, client, "", lockSwitchClientNow)
	if err != nil {
		return DiffPreview{}, err
	}
	return diff.preview(), nil
}

// Keep raw account values inside core. Only render the requested format.
type pendingDiff struct {
	config        string
	tracked, base []accountChange
	warnings      []string
}

func (d pendingDiff) preview() DiffPreview {
	return DiffPreview{
		Config: d.config, Text: formatAccountSections(d.tracked, d.base),
		ConfigCount: len(d.tracked), BaseCount: len(d.base), Warnings: d.warnings,
	}
}

func switchDiff(home, client, name string, lock func(string, string) (func(), error)) (pendingDiff, error) {
	unlock, err := lock(home, client)
	if err != nil {
		return pendingDiff{}, err
	}
	defer unlock()
	spec, config, err := resolveSwitchTarget(home, client, name)
	if err != nil {
		return pendingDiff{}, err
	}
	state, err := requireAppliedStack(home, spec.id, config.Name)
	if err != nil {
		return pendingDiff{}, err
	}
	tracked, base, err := stackPending(home, spec, state, config)
	if err != nil {
		return pendingDiff{}, err
	}
	warnings, err := stackSaveWarnings(spec, config, tracked)
	if err != nil {
		return pendingDiff{}, err
	}
	return pendingDiff{config.Name, tracked, base, warnings}, nil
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
	diff, err := switchDiff(home, client, "", lockSwitchClientNow)
	if err != nil {
		return ConfigDiff{}, err
	}
	return ConfigDiff{
		Client:        client,
		Config:        diff.config,
		ConfigChanges: fieldChanges(diff.tracked),
		BaseChanges:   fieldChanges(diff.base),
		Warnings:      diff.warnings,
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
		out = append(out, FieldChange{
			File:   change.File,
			Key:    change.Key,
			Label:  change.label(),
			From:   change.displayValue(change.From),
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
	NoOp    bool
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

type restoreTarget struct {
	spec      switchClientSpec
	name      string
	journal   *stackJournal
	conflicts map[string]string
}

func resolveRestoreLocked(home, client, name string) (restoreTarget, error) {
	spec, err := resolveSwitchClient(home, client)
	if errors.Is(err, errNoSelectedSwitchConfig) {
		return restoreTarget{}, noStackRecord()
	}
	if err != nil {
		return restoreTarget{}, err
	}
	journal, conflicts, err := brokenStackJournal(home, spec)
	if err != nil {
		return restoreTarget{}, err
	}
	if journal != nil {
		current := journal.Remove
		if current == "" {
			current = stackCurrentName(home, client)
		}
		if name != "" && name != current {
			return restoreTarget{}, notCurrentConfig(client, name)
		}
		return restoreTarget{spec: spec, name: current, journal: journal, conflicts: conflicts}, nil
	}
	if err := stackEnter(home, spec); err != nil {
		return restoreTarget{}, err
	}
	current := stackCurrentName(home, client)
	if name == "" {
		name = current
	}
	if name == "" {
		return restoreTarget{}, noStackRecord()
	}
	// The current config can be restored from the record even if its
	// directory is gone. Keep the normal diagnostics for other names.
	if name != current {
		if _, _, err := resolveSwitchName(home, spec, name); err != nil {
			return restoreTarget{}, err
		}
	} else if ValidateScopedName("config", name) != nil {
		return restoreTarget{}, invalidConfigName(name)
	}
	return restoreTarget{spec: spec, name: name}, nil
}

func (r restoreTarget) pending(home string) (stackState, []accountChange, error) {
	state, err := requireAppliedStack(home, r.spec.id, r.name)
	if err != nil {
		return stackState{}, nil, err
	}
	config := SwitchConfig{Name: r.name, Dir: switchConfigDir(home, r.spec.id, r.name)}
	tracked, base, err := stackPending(home, r.spec, state, config)
	return state, append(tracked, base...), err
}

func PrepareRestore(home, client string) (SwitchReview, error) {
	return prepareRestore(home, client, "", true)
}

func RestorePreview(home, client, name string) (string, error) {
	review, err := prepareRestore(home, client, name, false)
	return review.Preview, err
}

func prepareRestore(home, client, name string, bind bool) (SwitchReview, error) {
	unlock, err := lockSwitchTarget(home, client)
	if err != nil {
		return SwitchReview{}, err
	}
	defer unlock()
	target, err := resolveRestoreLocked(home, client, name)
	if err != nil {
		return SwitchReview{}, err
	}
	var review SwitchReview
	if bind {
		// Snapshot before reading edits. Only the name crosses the prompt.
		name = target.name
		if target.journal != nil {
			name = target.journal.Remove
		}
		review.Apply, err = bindSwitchReview(home, target.spec, name, func() (string, error) {
			return restoreSwitchLocked(home, client, name)
		})
		if err != nil {
			return SwitchReview{}, err
		}
	}
	if target.journal != nil {
		review.Preview, err = target.unfinishedPreview()
		return review, err
	}
	_, lost, err := target.pending(home)
	if err != nil {
		return SwitchReview{}, err
	}
	if len(lost) == 0 {
		review.NoOp = true
		review.Preview = nothingToRestore
		return review, nil
	}
	for i := range lost {
		lost[i].From, lost[i].To = lost[i].To, lost[i].From
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Restore %s/%s. These live changes will be discarded (current value -> restored):\n", client, target.name)
	for _, line := range changeLines(lost) {
		b.WriteString("  " + line + "\n")
	}
	b.WriteString("The live files are backed up first.")
	review.Preview = b.String()
	return review, nil
}

func (r restoreTarget) unfinishedPreview() (string, error) {
	journal := r.journal
	if journal.Remove != "" {
		paths := sortedKeys(r.conflicts)
		for i, path := range paths {
			paths[i] = restorePreviewPath(path)
		}
		return "Finish the interrupted removal of " + r.spec.id + "/" + journal.Remove +
			". These live files will be backed up and replaced:\n  " + strings.Join(paths, "\n  "), nil
	}
	target := r.spec.id
	if r.name != "" {
		target += "/" + r.name
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The last switch did not finish. Restoring the previous %s rewrites these files:\n", target)
	if journal.Before == nil {
		b.WriteString("  (restore each value from the record)\n")
	} else {
		writes, err := stackJournalRollback(*journal)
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
	return restoreSwitchLocked(home, client, name)
}

func restoreSwitchLocked(home, client, name string) (string, error) {
	target, err := resolveRestoreLocked(home, client, name)
	if err != nil {
		return "", err
	}
	spec := target.spec
	if target.journal != nil {
		journal := *target.journal
		if journal.Remove != "" {
			conflicts := target.conflicts
			backup, err := backupLiveSwitchFiles(home, spec.id, sortedKeys(conflicts))
			if err != nil {
				return "", err
			}
			if journal.RemovalAccepted == nil {
				journal.RemovalAccepted = conflicts
			} else {
				maps.Copy(journal.RemovalAccepted, conflicts)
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
	state, changes, err := target.pending(home)
	if err != nil {
		return "", err
	}
	if len(changes) == 0 {
		return nothingToRestore, nil
	}
	backup, err := stackRestore(home, spec, state, changes)
	if err != nil {
		return "", err
	}
	return noteBackup("discarded changes to "+spec.id+"/"+target.name, backup), nil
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

func switchedLine(spec switchClientSpec, config SwitchConfig) string {
	names := map[string]string{"claude": "Claude Code", "gemini": "Gemini", "grok": "Grok"}
	client, ok := names[spec.id]
	if !ok {
		client = "Codex"
	}
	return switchSuccessLine(config.Name, config.Description) + "\nRestart " + client + " if it is running."
}

func applyCodexResolved(home string, spec switchClientSpec, config SwitchConfig) (string, error) {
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
