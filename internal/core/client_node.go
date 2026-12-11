package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

func checkManagedNode(dir, id string, lookPath func(string) (string, error)) error {
	pkg, _ := npmPackage(id)
	manifest := filepath.Join(dir, "node_modules", filepath.FromSlash(pkg), "package.json")
	data, err := os.ReadFile(manifest)
	if errors.Is(err, os.ErrNotExist) {
		// Existing direct executable layouts have no npm metadata.
		return nil
	}
	var metadata struct {
		Engines struct {
			Node string `json:"node"`
		} `json:"engines"`
	}
	if err != nil || json.Unmarshal(data, &metadata) != nil {
		return fmt.Errorf("%s: could not read Node.js requirements in the package manifest", id)
	}
	required := strings.TrimSpace(metadata.Engines.Node)
	if required == "" {
		required = "*"
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	node, err := lookPath("node")
	if err != nil || node == "" {
		return fmt.Errorf("%s requires Node.js %s. Node.js was not found on PATH", id, required)
	}
	ctx, cancel := context.WithTimeout(context.Background(), MetadataTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, node, "--version")
	setChildProcessGroup(command)
	output, err := command.Output()
	version := strings.TrimPrefix(strings.TrimSpace(string(output)), "v")
	if err != nil || managedVersionParts(version) == nil {
		return fmt.Errorf("%s requires Node.js %s. Could not read the installed Node.js version", id, required)
	}
	if !nodeRangeMatches(version, required) {
		return fmt.Errorf("%s requires Node.js %s. Found %s", id, required, version)
	}
	return nil
}

var nodeComparator = regexp.MustCompile(`^(<=|>=|<|>|=|\^|~>?)?[v=]?([0-9xX*]+)(?:\.([0-9xX*]+))?(?:\.([0-9xX*]+))?([-+].*)?$`)

// npm accepts unions of comparator sets. Partial, caret, tilde and
// hyphen ranges expand to lower and upper SemVer bounds.
func nodeRangeMatches(version, required string) bool {
	for _, alternative := range strings.Split(required, "||") {
		fields := strings.Fields(strings.ReplaceAll(alternative, ",", " "))
		matches, allowsPrerelease := true, false
		current := managedVersionParts(version)
		for i := 0; i < len(fields); i++ {
			token := fields[i]
			if i+2 < len(fields) && fields[i+1] == "-" {
				lower, lowerPre := nodeComparatorMatches(version, ">="+token)
				upper, upperPre := nodeComparatorMatches(version, "<="+fields[i+2])
				matches = matches && lower && upper
				allowsPrerelease = allowsPrerelease || lowerPre || upperPre
				i += 2
				continue
			}
			if strings.Contains(" < <= > >= = ^ ~ ~> ", " "+token+" ") && i+1 < len(fields) {
				i++
				token += fields[i]
			}
			ok, prerelease := nodeComparatorMatches(version, token)
			matches = matches && ok
			allowsPrerelease = allowsPrerelease || prerelease
		}
		if matches && (current[4] == "" || allowsPrerelease) {
			return true
		}
	}
	return false
}

func nodeComparatorMatches(version, token string) (matches, prerelease bool) {
	parts := nodeComparator.FindStringSubmatch(token)
	if parts == nil {
		return false, false
	}
	var numbers [3]int
	specified := 0
	for _, part := range parts[2:5] {
		if part == "" || strings.ContainsAny(part, "xX*") {
			if part != "" && len(part) != 1 {
				return false, false
			}
			break
		}
		number, err := strconv.Atoi(part)
		if err != nil || number == int(^uint(0)>>1) {
			return false, false
		}
		numbers[specified] = number
		specified++
	}
	op := parts[1]
	if specified == 0 {
		return op != "<" && op != ">", false
	}
	base := nodeVersion(numbers) + parts[5]
	bound := managedVersionParts(base)
	if bound == nil || (specified < 3 && parts[5] != "") {
		return false, false
	}
	current := managedVersionParts(version)
	prerelease = bound[4] != "" && strings.Join(current[1:4], ".") == nodeVersion(numbers)
	lower, higher := versionLess(version, base), versionLess(base, version)
	upperIndex := specified - 1
	switch op {
	case "~", "~>":
		upperIndex = min(1, upperIndex)
	case "^":
		upperIndex = 0
		for upperIndex < specified-1 && numbers[upperIndex] == 0 {
			upperIndex++
		}
	}
	numbers[upperIndex]++
	clear(numbers[upperIndex+1:])
	belowNext := versionLess(version, nodeVersion(numbers)+"-0")
	switch op {
	case ">=":
		return !lower, prerelease
	case ">":
		return higher && (specified == 3 || !belowNext), prerelease
	case "<=":
		return !higher || specified < 3 && belowNext, prerelease
	case "<":
		return lower && (specified == 3 || versionLess(version, base+"-0")), prerelease
	case "^", "~", "~>":
		return !lower && belowNext, prerelease
	default:
		return !lower && (!higher || specified < 3 && belowNext), prerelease
	}
}

func nodeVersion(numbers [3]int) string {
	return fmt.Sprintf("%d.%d.%d", numbers[0], numbers[1], numbers[2])
}
