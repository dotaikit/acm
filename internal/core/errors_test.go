package core

import (
	"errors"
	"strings"
	"testing"
)

// Core returns typed errors with no usage text; the CLI owns usage lines.
func TestCoreErrorsCarryNoUsageText(t *testing.T) {
	home := t.TempDir()
	calls := map[string]func() error{
		"install": func() error { _, err := InstallManagedClient(home, "nope", "1.0.0", ClientRuntime{}); return err },
		"pin":     func() error { return PinManagedClient(home, "nope", "1.0.0") },
		"unpin":   func() error { return UnpinManagedClient(home, "nope") },
		"binary":  func() error { _, err := ManagedClientBinary(home, "nope"); return err },
		"use":     func() error { _, err := ApplySwitch(home, "nope", "work"); return err },
		"show":    func() error { _, err := SwitchShow(home, "nope", "work"); return err },
		"import":  func() error { _, err := SwitchAdd(home, "nope", "work", "", ""); return err },
		"create":  func() error { _, err := SwitchCreate(home, "nope", "work", "", "", "", "key"); return err },
		"edit": func() error {
			d := "x"
			_, err := ApplySwitchEdit(home, "nope", "work", SwitchEdit{Description: &d})
			return err
		},
		"rename":    func() error { _, err := SwitchMove(home, "nope", "a", "b"); return err },
		"remove":    func() error { _, err := SwitchRemove(home, "nope", "work"); return err },
		"field add": func() error { _, err := AddSwitchField(home, "nope", "a.json", "k"); return err },
		"field rm":  func() error { return RemoveSwitchField(home, "nope", "a.json", "k") },
		"schema":    func() error { return SchemaSetSource(home, "nope", "url", "https://example.test") },
		"schema imp": func() error {
			_, err := SchemaImport(home, "nope", "", []byte("{}"))
			return err
		},
	}
	for name, call := range calls {
		err := call()
		var failure *SwitchFailure
		if !errors.As(err, &failure) || failure.Code != 2 {
			t.Errorf("%s: err = %v, want an exit-2 SwitchFailure", name, err)
			continue
		}
		if strings.Contains(strings.ToLower(failure.Text), "usage") || !strings.Contains(failure.Text, `unknown client "nope"`) {
			t.Errorf("%s: text = %q", name, failure.Text)
		}
	}
	for name, call := range map[string]func() error{
		"import": func() error { _, err := SwitchAdd(home, "codex", "../x", "", ""); return err },
		"remove": func() error { _, err := SwitchRemove(home, "codex", ".x"); return err },
		"rename": func() error { _, err := SwitchMove(home, "codex", "a", "a..b"); return err },
	} {
		err := call()
		if err == nil || strings.Contains(err.Error(), "usage") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
