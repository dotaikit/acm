package core

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var ErrInvalidName = errors.New("invalid name")

var scopedNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func ValidateScopedName(kind, value string) error {
	if value == "" {
		return fmt.Errorf("%w: %s cannot be empty", ErrInvalidName, kind)
	}
	if !isScopedNameStart(rune(value[0])) {
		return fmt.Errorf("%w: %s %q must start with a letter, number, or underscore", ErrInvalidName, kind, value)
	}
	if value == "." || strings.Contains(value, "..") {
		return fmt.Errorf("%w: %s %q cannot be . or contain ..", ErrInvalidName, kind, value)
	}
	if !scopedNamePattern.MatchString(value) {
		return fmt.Errorf("%w: %s %q may contain only letters, numbers, dot, underscore, and hyphen", ErrInvalidName, kind, value)
	}
	return nil
}

func isScopedNameStart(value rune) bool {
	return value == '_' || value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9'
}
