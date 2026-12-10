package core

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

type envLinePosition struct {
	Index  int    `json:"index"`
	Ending string `json:"ending"`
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
	return validateEnvDoc(path, data, func(key string) bool {
		return stackListedKey("gemini", ".env", key, custom)
	})
}

func validateEnvDoc(path string, data []byte, tracked func(string) bool) error {
	seen := map[string]int{}
	for i, line := range envPhysicalLines(string(data)) {
		key, value, ok := envAssignment(line)
		if !ok {
			continue
		}
		lineNumber := i + 1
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
	for i, line := range envPhysicalLines(live) {
		if key, ok := envAssignmentName(line); ok && updates[key] == deletedAccountKey {
			positions[key] = envLinePosition{Index: i, Ending: envLineEnding(line)}
		}
	}
	return positions
}

// Restore known assignments before adding new keys. The saved line index and
// separator belong to the live layout, even when the saved assignment came
// from a file with different line endings.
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
	sort.Slice(restore, func(i, j int) bool {
		left, right := positions[restore[i]], positions[restore[j]]
		if left.Index == right.Index {
			return restore[i] < restore[j]
		}
		return left.Index < right.Index
	})
	// Apply surviving replacements separately from new assignments so they
	// do not shift a returning line's index.
	added := map[string]string{}
	for key, value := range writes {
		if _, exists := present[key]; !exists {
			added[key] = value
			delete(writes, key)
		}
	}
	lines := envPhysicalLines(string(renderEnvDoc(live, writes, deletes)))
	for _, key := range restore {
		position := positions[key]
		index := min(max(position.Index, 0), len(lines))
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
	}
	return renderEnvDoc([]byte(strings.Join(lines, "")), added, nil)
}
