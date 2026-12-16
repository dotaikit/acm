package core

import (
	"errors"
	"fmt"
	"os"
)

// MigrateAction is what 'acm client migrate' does, or did, for one client.
type MigrateAction string

const (
	// MigrateSkip: nothing to save (not installed or no live files).
	MigrateSkip MigrateAction = "skip"
	// MigrateSaved: the live files already match a saved config.
	MigrateSaved MigrateAction = "saved"
	// MigrateCreate: the live files are saved as a new config.
	MigrateCreate MigrateAction = "create"
	// MigrateRefuse: the live files carry unsaved edits to a saved config;
	// migrate leaves them for 'acm config save' or 'acm config discard'.
	MigrateRefuse MigrateAction = "refuse"
)

// MigrateStep is one client's migrate plan or result.
type MigrateStep struct {
	Client string
	Status SwitchStatus
	Action MigrateAction
	// Name is the saved config: the current one for MigrateSaved, the new
	// one for MigrateCreate.
	Name string
}

// PlanMigrate decides what migrate does for each client without writing.
func PlanMigrate(home string) ([]MigrateStep, error) {
	// Reading status can refresh credentials. Check every record before
	// allowing even the first client to do that.
	specs := managedClientSpecs()
	for _, spec := range specs {
		if err := checkMigrateRecord(home, spec.switchSpec()); err != nil {
			return nil, err
		}
	}
	var steps []MigrateStep
	for _, spec := range specs {
		step, err := planMigrateClient(home, spec.switchSpec())
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return steps, nil
}

func checkMigrateRecord(home string, spec switchClientSpec) error {
	name := stackCurrentName(home, spec.id)
	if name == "" || stackConfigExists(home, spec, name) {
		return nil
	}
	unlock, err := lockSwitchClient(home, spec.id)
	if err != nil {
		return err
	}
	defer unlock()
	name = stackCurrentName(home, spec.id)
	if name != "" && !stackConfigExists(home, spec, name) {
		// A pending rename or removal can temporarily move this directory.
		// Let the locked status check finish recovery before deciding.
		if _, err := readStackJournal(home, spec.id); errors.Is(err, os.ErrNotExist) {
			return migrateMissingConfig(spec.id, name)
		}
	}
	return nil
}

func migrateMissingConfig(client, name string) error {
	return fail(1, client+" config "+name+" is missing", nothingChanged, "Restore its saved directory or run 'acm config use "+client+" <name>' to switch to another config")
}

func planMigrateClient(home string, spec switchClientSpec) (MigrateStep, error) {
	step := MigrateStep{Client: spec.id}
	installed, err := ManagedClientInstalled(home, spec.id)
	if err != nil {
		return step, err
	}
	if !installed {
		step.Status = SwitchStatus{Client: spec.id, State: StateNotInstalled}
		step.Action = MigrateSkip
		return step, nil
	}
	status, err := lockedSwitchStatus(home, spec, switchLockWait)
	if err != nil {
		return step, err
	}
	step.Status = status
	switch status.State {
	case StateMissingConfig:
		return step, migrateMissingConfig(spec.id, status.Name)
	case StateNotConfigured:
		step.Action = MigrateSkip
	case StateCurrent:
		if status.Clean() {
			step.Action = MigrateSaved
			step.Name = status.Name
			return step, nil
		}
		step.Action = MigrateRefuse
		step.Name = status.Name
	case StateNotImported:
		missing, err := switchLiveMissing(home, spec)
		if err != nil {
			return step, err
		}
		if missing {
			step.Action = MigrateSkip
			return step, nil
		}
		fallthrough
	default:
		// Unknown and detached: the live files hold a config acm cannot
		// name. Save them under a new name; nothing in them changes.
		name, err := nextLiveConfigName(home, spec)
		if err != nil {
			return step, err
		}
		step.Action = MigrateCreate
		step.Name = name
	}
	return step, nil
}

// ApplyMigrate saves the configs a plan creates. Steps with another action
// are returned unchanged. It stops at the first failure.
func ApplyMigrate(home string, steps []MigrateStep) ([]MigrateStep, error) {
	// Confirmation can take time. Recheck all clients before creating any
	// config and keep their locks through import and record publication.
	for _, step := range steps {
		if step.Status.State == StateNotInstalled {
			continue
		}
		spec, ok := switchSpec(step.Client)
		if !ok {
			return nil, unknownClient(step.Client)
		}
		unlock, err := lockSwitchClient(home, step.Client)
		if err != nil {
			return nil, err
		}
		defer unlock()
		if err := checkMigrateRecord(home, spec); err != nil {
			return nil, err
		}
	}
	for _, step := range steps {
		if step.Action != MigrateCreate {
			continue
		}
		spec, _ := switchSpec(step.Client)
		current, err := planMigrateClient(home, spec)
		if err != nil {
			return nil, err
		}
		if current.Action != step.Action || current.Name != step.Name {
			return nil, fail(1, step.Client+" changed since migration was planned", nothingChanged, "Run 'acm client migrate' again")
		}
	}
	out := append([]MigrateStep(nil), steps...)
	for i, step := range out {
		if step.Action != MigrateCreate {
			continue
		}
		if _, err := SwitchAdd(home, step.Client, step.Name, "", ""); err != nil {
			return out[:i], err
		}
		if err := recordMigratedConfig(home, step.Client, step.Name); err != nil {
			return out[:i], err
		}
	}
	return out, nil
}

// recordMigratedConfig makes the config migrate saved from the live files
// the client's current config, the way adoption records one, so a second
// migrate reports it as saved.
func recordMigratedConfig(home, client, name string) error {
	spec, _ := switchSpec(client)
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return missingConfig(client, name)
	}
	var custom []string
	state, err := loadStackState(home, client)
	if err == nil {
		custom = state.Custom
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	next, err := adoptedStackState(home, spec, config, custom)
	if err != nil {
		return err
	}
	return saveStackState(home, client, next)
}

func nextLiveConfigName(home string, spec switchClientSpec) (string, error) {
	for i := 1; i < 1000; i++ {
		name := "live"
		if i > 1 {
			name = fmt.Sprintf("live-%d", i)
		}
		if _, ok := findSwitchConfig(home, spec, name); !ok {
			return name, nil
		}
	}
	return "", errors.New("no free config name")
}
