package core

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type envLinePosition struct {
	Index  int      `json:"index"`
	Ending string   `json:"ending"`
	Before []string `json:"before,omitempty"`
	After  []string `json:"after,omitempty"`
}

// Convert anchors written by earlier builds when a stack or journal is read.
func (position *envLinePosition) UnmarshalJSON(data []byte) error {
	type record envLinePosition
	var decoded record
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	for _, anchors := range [][]string{decoded.Before, decoded.After} {
		for i, anchor := range anchors {
			if line, old := strings.CutPrefix(anchor, "line:"); old {
				anchors[i] = envLineDigest(line)
			}
		}
	}
	*position = envLinePosition(decoded)
	return nil
}

// Pre.7 recorded indices relative to the file at each deletion. Several
// removed lines could carry the same index; their anchors still describe
// their order relative to one another.
func normalizeEnvPositions(positions map[string]envLinePosition) {
	seen := map[int]bool{}
	legacy := false
	for _, position := range positions {
		legacy = legacy || position.Index < 0 || seen[position.Index]
		seen[position.Index] = true
	}
	if !legacy {
		return
	}
	keys := sortedKeys(positions)
	sortEnvRestore(keys, positions)
	predecessors := map[string]map[string]bool{}
	for _, key := range keys {
		position := positions[key]
		for i, anchors := range [][]string{position.Before, position.After} {
			for _, anchor := range anchors {
				other, isKey := strings.CutPrefix(anchor, "key:")
				if _, known := positions[other]; !isKey || !known || other == key {
					continue
				}
				before, after := other, key
				if i == 1 {
					before, after = key, other
				}
				if predecessors[after] == nil {
					predecessors[after] = map[string]bool{}
				}
				predecessors[after][before] = true
			}
		}
	}
	next := 0
	for len(keys) > 0 {
		index := 0
		for i, key := range keys {
			if len(predecessors[key]) == 0 {
				index = i
				break
			}
		}
		key := keys[index]
		keys = append(keys[:index], keys[index+1:]...)
		position := positions[key]
		position.Index = max(position.Index, next)
		positions[key] = position
		next = position.Index + 1
		for _, remaining := range keys {
			delete(predecessors[remaining], key)
		}
	}
}

func envLineEnding(line string) string {
	if strings.HasSuffix(line, "\r\n") {
		return "\r\n"
	}
	if strings.HasSuffix(line, "\n") {
		return "\n"
	}
	if strings.HasSuffix(line, "\r") {
		return "\r"
	}
	return ""
}

func envPhysicalLines(text string) []string {
	var lines []string
	for text != "" {
		end := strings.IndexAny(text, "\r\n")
		if end < 0 {
			return append(lines, text)
		}
		end++
		if text[end-1] == '\r' && end < len(text) && text[end] == '\n' {
			end++
		}
		lines = append(lines, text[:end])
		text = text[end:]
	}
	return lines
}

func validateGeminiEnv(dir string, custom map[string]bool) error {
	path := filepath.Join(dir, ".env")
	data, err := readAccountFile(path, false)
	if err != nil {
		return err
	}
	return validateProjectedEnv(path, data, custom)
}

func validateProjectedEnv(path string, data []byte, custom map[string]bool) error {
	return validateEnvDoc(path, data, func(key string) bool {
		return stackListedKey("gemini", ".env", key, custom)
	})
}

// dotenv 17's LINE expression, with ECMAScript whitespace spelled out and
// carriage returns normalized to LF as dotenv does before matching.
const dotenvSpace = `[\t\n\v\f\r \x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

var dotenvLine = regexp.MustCompile(`(?m)^` + dotenvSpace + `*(?:export` + dotenvSpace + `+)?([\w.-]+)(?:` +
	dotenvSpace + `*=` + dotenvSpace + `*?|:` + dotenvSpace + `+?)(` + dotenvSpace + `*'(?:\\'|[^'])*'|` +
	dotenvSpace + `*"(?:\\"|[^"])*"|` + dotenvSpace + "\\x60(?:\\\\\\x60|[^\\x60])*\\x60|[^#\\n]+)?" +
	dotenvSpace + `*(?:#[^\n\x{2028}\x{2029}]*)?$`)

func validateEnvDoc(path string, data []byte, tracked func(string) bool) error {
	text := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
	lines := envPhysicalLines(text)
	assignments := make(map[int]string)
	lineNumber, offset := 1, 0
	failLine := func(line int) error {
		return fail(1, fmt.Sprintf("%s:%d contains an assignment that acm cannot safely read", path, line),
			nothingChanged, "Put each assignment and quoted value on one line and remove any leading BOM, then retry")
	}
	for _, match := range dotenvLine.FindAllStringSubmatchIndex(text, -1) {
		lineNumber += strings.Count(text[offset:match[2]], "\n")
		offset = match[2]
		key := text[match[2]:match[3]]
		if match[4] >= 0 && strings.Contains(text[match[3]:match[5]], "\n") {
			return fail(1, fmt.Sprintf("%s:%d contains an assignment that spans lines", path, lineNumber),
				nothingChanged, "Put the quoted value on one line and keep its delimiter next to the key, then retry")
		}
		assignments[lineNumber] = key
	}
	seen := map[string]int{}
	for i, line := range lines {
		lineNumber := i + 1
		key, value, ok := envAssignment(line)
		if key != assignments[lineNumber] || strings.ContainsAny(line, "\x00\u2028\u2029") {
			return failLine(lineNumber)
		}
		if !ok {
			continue
		}
		if len(value) > 0 && strings.ContainsRune("\"'`", rune(value[0])) && !envQuoteCloses(value) {
			return fail(1, fmt.Sprintf("%s:%d contains a quoted value that does not end on the same line", path, lineNumber),
				nothingChanged, "Put the quoted value on one line, then retry")
		}
		if !tracked(key) {
			continue
		}
		if first := seen[key]; first != 0 {
			return fail(1, fmt.Sprintf("%s:%d assigns %s again (first assigned on line %d)", path, lineNumber, key, first),
				nothingChanged, "Keep one assignment for the tracked key, then retry")
		}
		seen[key] = lineNumber
	}
	return nil
}

func envQuoteCloses(value string) bool {
	for i := 1; i < len(value); i++ {
		switch value[i] {
		case value[0]:
			return true
		case '\\':
			i++
		}
	}
	return false
}

func rememberEnvLines(live string, updates map[string]string, positions map[string]envLinePosition) map[string]envLinePosition {
	lines := envPhysicalLines(live)
	anchors := make([]string, len(lines))
	present := map[string]string{}
	for i, line := range lines {
		anchors[i] = envAnchor(line)
		if key, ok := envAssignmentName(line); ok {
			present[key] = envLineEnding(line)
		}
	}
	var absent []string
	for key := range positions {
		if _, ok := present[key]; !ok {
			absent = append(absent, key)
		}
	}
	// Reconstruct the layout of previously removed lines before recording
	// the positions of assignments that survived until this switch.
	sortEnvRestore(absent, positions)
	for _, key := range absent {
		index := envRestoreIndex(anchors, positions[key])
		anchors = append(anchors, "")
		copy(anchors[index+1:], anchors[index:])
		anchors[index] = "key:" + key
	}
	for i, anchor := range anchors {
		key, assignment := strings.CutPrefix(anchor, "key:")
		ending, liveAssignment := present[key]
		if _, known := positions[key]; assignment && liveAssignment && !known && updates[key] == deletedAccountKey {
			positions[key] = envLinePosition{Index: i, Ending: ending, Before: anchors[:i], After: anchors[i+1:]}
		}
	}
	return positions
}

func envAnchor(line string) string {
	if key, ok := envAssignmentName(line); ok {
		return "key:" + key
	}
	return envLineDigest(strings.TrimSuffix(line, envLineEnding(line)))
}

func envLineDigest(line string) string {
	return "sha256:" + stackBytesHash([]byte(line))
}

func envRestoreIndex(layout []string, position envLinePosition) int {
	// Older records have only the original index.
	if len(position.Before) == 0 && len(position.After) == 0 {
		return min(max(position.Index, 0), len(layout))
	}
	remembered := map[string]int{}
	for _, anchors := range [][]string{position.Before, position.After} {
		for _, anchor := range anchors {
			remembered[anchor]++
		}
	}
	current := map[string]int{}
	for i, anchor := range layout {
		if _, exists := current[anchor]; exists {
			current[anchor] = -1
		} else {
			current[anchor] = i
		}
	}

	// Use an unambiguous line to locate the group, then match its adjacent
	// context. Repeated lines can preserve spacing within a group.
	rememberedLines := len(position.Before) + len(position.After)
	bestIndex, bestDistance, bestIsKey := len(layout), rememberedLines+1, false
	consider := func(anchors []string, start, step int) {
		foundKey, foundLine := false, false
		for i := start; i >= 0 && i < len(anchors) && !(foundKey && foundLine); i -= step {
			anchor := anchors[i]
			line, found := current[anchor]
			if !found || line < 0 || remembered[anchor] != 1 {
				continue
			}
			isKey := strings.HasPrefix(anchor, "key:")
			if isKey {
				if foundKey {
					continue
				}
				foundKey = true
			} else {
				if foundLine {
					continue
				}
				foundLine = true
			}
			index, next := line, i
			for next != start {
				next += step
				if successor := index + step; successor >= 0 && successor < len(layout) && layout[successor] == anchors[next] {
					index = successor
				} else {
					next -= step
					break
				}
			}
			distance := (start - next) * step
			if distance < bestDistance || (distance == bestDistance && isKey && !bestIsKey) {
				if step == 1 {
					index++
				}
				bestIndex, bestDistance, bestIsKey = index, distance, isKey
			}
		}
	}
	consider(position.After, 0, -1)
	consider(position.Before, len(position.Before)-1, 1)

	if bestDistance > rememberedLines {
		bestIndex = min(max(position.Index, 0), len(layout))
	}
	// Corroborate the gap with anchors on both sides. Ordered matching
	// allows unrelated insertions between repeated lines and unique anchors.
	before := envAnchorMatches(layout, position.Before, false)
	after := envAnchorMatches(layout, position.After, true)
	anchorIndex := bestIndex
	bestMatches := before[bestIndex] + after[len(layout)-bestIndex]
	for index := range before {
		matches := before[index] + after[len(layout)-index]
		if matches > bestMatches || (matches == bestMatches && envDistance(index, anchorIndex) < envDistance(bestIndex, anchorIndex)) {
			bestIndex, bestMatches = index, matches
		}
	}
	return bestIndex
}

func envDistance(left, right int) int {
	return max(left, right) - min(left, right)
}

// Return ordered matches for each prefix, or suffix for the following anchors.
func envAnchorMatches(layout, anchors []string, reverse bool) []int {
	result := make([]int, len(layout)+1)
	next := 0
	for i, line := range layout {
		if reverse {
			line = layout[len(layout)-1-i]
		}
		if next < len(anchors) {
			index := next
			if reverse {
				index = len(anchors) - 1 - next
			}
			if line == anchors[index] {
				next++
			}
		}
		result[i+1] = next
	}
	return result
}

// Restore known assignments before adding new keys. The saved line ending
// belongs to the live layout even when the assignment came from another file.
func projectEnvLines(live []byte, updates map[string]string, positions map[string]envLinePosition) []byte {
	writes := map[string]string{}
	var deletes, restore []string
	present := parseEnvDoc(live)
	for key, value := range updates {
		if value == deletedAccountKey {
			deletes = append(deletes, key)
			continue
		}
		if _, exists := present[key]; !exists {
			if _, known := positions[key]; known {
				restore = append(restore, key)
				continue
			}
		}
		writes[key] = value
	}
	if len(restore) == 0 {
		return renderEnvDoc(live, writes, deletes)
	}
	sortEnvRestore(restore, positions)
	// Place returning lines against the surviving layout before adding new keys.
	added := map[string]string{}
	for key, value := range writes {
		if _, exists := present[key]; !exists {
			added[key] = value
			delete(writes, key)
		}
	}
	lines := envPhysicalLines(string(renderEnvDoc(live, writes, deletes)))
	layout := make([]string, len(lines))
	for i, line := range lines {
		layout[i] = envAnchor(line)
	}
	for _, key := range restore {
		position := positions[key]
		index := envRestoreIndex(layout, position)
		ending := position.Ending
		if ending == "" {
			// The assignment was the final line. Keep it unterminated.
			index = len(lines)
		}
		if index > 0 && envLineEnding(lines[index-1]) == "" {
			// Retain the existing unterminated line if the live layout has
			// been edited since the assignment was removed.
			index--
			if ending == "" {
				ending = "\n"
			}
		}
		lines = append(lines, "")
		copy(lines[index+1:], lines[index:])
		lines[index] = updates[key] + ending
		layout = append(layout, "")
		copy(layout[index+1:], layout[index:])
		layout[index] = "key:" + key
	}
	return renderEnvDoc([]byte(strings.Join(lines, "")), added, nil)
}

func sortEnvRestore(keys []string, positions map[string]envLinePosition) {
	sort.Slice(keys, func(i, j int) bool {
		left, right := positions[keys[i]], positions[keys[j]]
		if left.Index == right.Index {
			return keys[i] < keys[j]
		}
		return left.Index < right.Index
	})
}
