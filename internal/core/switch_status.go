package core

import (
	"path/filepath"
	"strings"
	"time"
)

// SwitchState is what acm knows about a client's live files.
type SwitchState string

const (
	// StateCurrent: a saved config is current. Name and the marks say which
	// one and whether the live files carry unsaved edits.
	StateCurrent SwitchState = "current"
	// StateUnknown: saved configs exist, but no record says which is current.
	StateUnknown SwitchState = "unknown"
	// StateMissingConfig: the applied record names a missing saved directory.
	StateMissingConfig SwitchState = "missing config"
	// StateNotImported: no config is saved for the client.
	StateNotImported SwitchState = "not imported"
	// StateNotConfigured: configs exist, but the live files are missing.
	StateNotConfigured SwitchState = "not configured"
	// StateDetached: the current config was removed and its values stayed in
	// the live files as the base.
	StateDetached SwitchState = "detached"
	// StateNotInstalled: acm does not manage an installed copy of the client.
	StateNotInstalled SwitchState = "not installed"
	// StateBusy: another acm process holds the client's lock, so a read
	// command did not look.
	StateBusy SwitchState = "busy"
	// StateProblem: the state could not be read. Problem says why and what
	// to run next.
	StateProblem SwitchState = "error"
)

// SwitchStatus is one client's switch state. Callers read the fields; Word
// is only for display.
type SwitchStatus struct {
	Client     string
	State      SwitchState
	Name       string
	Edited     bool
	BaseEdited bool
	Problem    string
}

// Marks is the edit note for a current config: "edited", "base edited",
// both, or empty.
func (s SwitchStatus) Marks() string {
	var marks []string
	if s.Edited {
		marks = append(marks, "edited")
	}
	if s.BaseEdited {
		marks = append(marks, "base edited")
	}
	return strings.Join(marks, ", ")
}

// Word is the status word shown by 'acm config status'.
func (s SwitchStatus) Word() string {
	switch s.State {
	case StateCurrent:
		if marks := s.Marks(); marks != "" {
			return s.Name + " (" + marks + ")"
		}
		return s.Name
	case StateProblem:
		return "error: " + s.Problem
	case StateMissingConfig:
		return s.Problem
	default:
		return string(s.State)
	}
}

// Clean reports a current config with no unsaved edits.
func (s SwitchStatus) Clean() bool {
	return s.State == StateCurrent && !s.Edited && !s.BaseEdited
}

// SwitchStatusOf reads one client's state. It fails for an unknown client
// and when the state cannot be read.
func SwitchStatusOf(home, client string) (SwitchStatus, error) {
	spec, ok := switchSpec(client)
	if !ok {
		return SwitchStatus{}, unknownClient(client)
	}
	unlock, err := lockSwitchClient(home, client)
	if err != nil {
		return SwitchStatus{}, err
	}
	defer unlock()
	return switchStatus(home, spec)
}

// ReadSwitchStatus reads one client's state for a read command. It does not
// wait for another acm process: a held lock is StateBusy.
func ReadSwitchStatus(home, client string) (SwitchStatus, error) {
	spec, ok := switchSpec(client)
	if !ok {
		return SwitchStatus{}, unknownClient(client)
	}
	return overviewStatus(home, spec), nil
}

// SwitchStatuses reads every client's state, installed or not, without
// waiting for another acm process (a held lock is StateBusy). A client
// whose state cannot be read is reported as StateProblem, so one broken
// client does not hide the others.
func SwitchStatuses(home string) []SwitchStatus {
	var out []SwitchStatus
	for _, spec := range managedClientSpecs() {
		out = append(out, overviewStatus(home, spec.switchSpec()))
	}
	return out
}

func overviewStatus(home string, spec switchClientSpec) SwitchStatus {
	installed, err := ManagedClientInstalled(home, spec.id)
	if err != nil {
		return SwitchStatus{Client: spec.id, State: StateProblem, Problem: switchListProblem(home, spec.id, err)}
	}
	if !installed {
		return SwitchStatus{Client: spec.id, State: StateNotInstalled}
	}
	status, err := lockedSwitchStatus(home, spec, 0)
	if err == nil {
		return status
	}
	if IsBusy(err) {
		return SwitchStatus{Client: spec.id, State: StateBusy}
	}
	problem := switchListProblem(home, spec.id, err)
	if isUnfinishedSwitch(err) {
		problem = "last switch did not finish (run 'acm config discard " + spec.id + "')"
	}
	if isLegacyConfigMissing(err) {
		problem = "config " + readLegacyName(home, spec.id) + " recorded by an older version is gone (run 'acm config use " + spec.id + "')"
	}
	return SwitchStatus{Client: spec.id, State: StateProblem, Problem: problem}
}

// lockedSwitchStatus reads a status under the client lock, waiting up to
// wait for another acm process (0 for read commands).
func lockedSwitchStatus(home string, spec switchClientSpec, wait time.Duration) (SwitchStatus, error) {
	unlock, err := lockSwitchClientWait(home, spec.id, wait)
	if err != nil {
		return SwitchStatus{}, err
	}
	defer unlock()
	return switchStatus(home, spec)
}

func switchStatus(home string, spec switchClientSpec) (SwitchStatus, error) {
	status := SwitchStatus{Client: spec.id}
	configs, err := listSwitchConfigs(home, spec)
	if err != nil {
		return status, err
	}
	if err := stackEnter(home, spec); err != nil {
		return status, err
	}
	name := stackCurrentName(home, spec.id)
	if name != "" && !stackConfigExists(home, spec, name) {
		status.State = StateMissingConfig
		status.Name = name
		status.Problem = "saved config " + name + " is missing. Restore it or run 'acm config use " + spec.id + " <name>' to switch to another saved config."
		return status, nil
	}
	missing, err := switchLiveMissing(home, spec)
	if err != nil {
		return status, err
	}
	if len(configs) == 0 {
		if stackIsDetached(home, spec.id) && !missing {
			status.State = StateDetached
			return status, nil
		}
		status.State = StateNotImported
		return status, nil
	}
	if missing {
		status.State = StateNotConfigured
		return status, nil
	}
	for _, file := range spec.files {
		if !jsonAccountFile(spec.id, file) {
			continue
		}
		if _, err := readAccountFile(filepath.Join(home, spec.liveDir, file), true); err != nil {
			return status, err
		}
	}
	if name != "" {
		return stackStatus(home, spec, name)
	}
	if stackIsDetached(home, spec.id) {
		status.State = StateDetached
		return status, nil
	}
	status.State = StateUnknown
	return status, nil
}
