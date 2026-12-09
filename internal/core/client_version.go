package core

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var clientSemVer = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

func managedVersionParts(version string) []string {
	parts := clientSemVer.FindStringSubmatch(version)
	if parts != nil {
		for _, id := range strings.Split(parts[4], ".") {
			if len(id) > 1 && id[0] == '0' && numericIdentifier(id) {
				return nil
			}
		}
	}
	return parts
}

func validateManagedVersion(version string) error {
	if managedVersionParts(version) == nil {
		return fmt.Errorf("invalid version %q: use an exact SemVer version such as 1.2.3 or 1.2.3-rc.1", version)
	}
	return nil
}

func numericIdentifier(id string) bool {
	return strings.Trim(id, "0123456789") == ""
}

func versionLess(current, latest string) bool {
	left, right := managedVersionParts(current), managedVersionParts(latest)
	if right == nil {
		return false
	}
	if left == nil {
		// Move a legacy installation named by an npm selector to an exact version.
		return true
	}
	for i := 1; i <= 3; i++ {
		if cmp := compareVersionPart(left[i], right[i]); cmp != 0 {
			return cmp < 0
		}
	}
	if left[4] == "" || right[4] == "" {
		return left[4] != "" && right[4] == ""
	}
	return slices.CompareFunc(strings.Split(left[4], "."), strings.Split(right[4], "."), comparePrereleaseIdentifier) < 0
}

func comparePrereleaseIdentifier(left, right string) int {
	leftNumeric, rightNumeric := numericIdentifier(left), numericIdentifier(right)
	switch {
	case leftNumeric && rightNumeric:
		return compareVersionPart(left, right)
	case leftNumeric:
		return -1
	case rightNumeric:
		return 1
	default:
		return strings.Compare(left, right)
	}
}
