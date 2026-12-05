package core

import (
	"errors"
	"testing"
)

func TestValidateScopedName(t *testing.T) {
	if err := ValidateScopedName("config", "work-1_main.v2"); err != nil {
		t.Fatalf("ValidateScopedName returned error: %v", err)
	}
	for _, value := range []string{"", "co/dex", "..", "work..main", ".", "$HOME", "$(whoami)", "work=main", "-work", ".work", "work main"} {
		err := ValidateScopedName("profile", value)
		if !errors.Is(err, ErrInvalidName) {
			t.Fatalf("ValidateScopedName(%q) = %v, want ErrInvalidName", value, err)
		}
	}
}
