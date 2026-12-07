package core

import (
	"errors"
	"strings"
	"testing"
)

func TestSpecsIncludesInitialCommandSurface(t *testing.T) {
	want := map[string]bool{
		"list":    false,
		"doctor":  false,
		"upgrade": false,
		"client":  false,
		"schema":  false,
		"switch":  false,
	}

	for _, spec := range Specs() {
		if _, ok := want[spec.Name]; ok {
			want[spec.Name] = true
		}
		if spec.Usage == "" || spec.Summary == "" {
			t.Fatalf("spec %q should include usage and summary", spec.Name)
		}
	}

	for command, found := range want {
		if !found {
			t.Fatalf("missing command spec %q", command)
		}
	}
}

func TestPlanCommandRemovedProfilesAreUnknown(t *testing.T) {
	for _, command := range []string{"new", "use", "import", "alias", "local", "info", "diff", "current", "env", "run", "shell", "shim", "__shim", "rm", "remove", "delete", "trash", "backup", "restore"} {
		_, err := PlanCommand([]string{command})
		if err == nil || !strings.Contains(err.Error(), "unknown command") {
			t.Fatalf("%s error = %v, want unknown command", command, err)
		}
	}
}

func TestPlanCommandHelpAndVersion(t *testing.T) {
	if _, err := PlanCommand(nil); !errors.Is(err, ErrHelp) {
		t.Fatalf("empty args error = %v, want ErrHelp", err)
	}
	if _, err := PlanCommand([]string{"--version"}); !errors.Is(err, ErrVersion) {
		t.Fatalf("--version error = %v, want ErrVersion", err)
	}
}

func TestPlanCommandUnknown(t *testing.T) {
	if _, err := PlanCommand([]string{"install"}); err == nil {
		t.Fatalf("expected unknown command error")
	}
}
