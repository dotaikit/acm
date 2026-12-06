package core

import (
	"strings"
)

type tomlBlock struct {
	kind string
	name string
	raw  string
}

func parseTomlBlocks(data []byte) []tomlBlock {
	var blocks []tomlBlock
	var current tomlBlock
	flush := func() {
		if strings.TrimSpace(current.raw) == "" && current.kind == "" {
			return
		}
		blocks = append(blocks, current)
		current = tomlBlock{}
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if name, ok := tomlTableHeader(trimmed); ok {
			flush()
			current.kind = "table"
			current.name = name
			current.raw = line + "\n"
			continue
		}
		if current.kind != "table" && isTomlAssignment(trimmed) {
			flush()
			current.kind = "key"
			current.name = tomlAssignmentKey(trimmed)
			current.raw = line + "\n"
			continue
		}
		if current.kind == "" {
			current.raw += line + "\n"
			continue
		}
		current.raw += line + "\n"
	}
	flush()
	return blocks
}

func tomlTableHeader(line string) (string, bool) {
	if !strings.HasPrefix(line, "[") || strings.HasPrefix(line, "[[") {
		return "", false
	}
	rest := line[1:]
	end := strings.Index(rest, "]")
	if end < 0 {
		return "", false
	}
	name := strings.TrimSpace(rest[:end])
	if name == "" || strings.ContainsAny(name, "[]#") {
		return "", false
	}
	after := strings.TrimSpace(rest[end+1:])
	if after != "" && !strings.HasPrefix(after, "#") {
		return "", false
	}
	return name, true
}

func isTomlAssignment(line string) bool {
	if line == "" || strings.HasPrefix(line, "#") {
		return false
	}
	key, _, ok := strings.Cut(line, "=")
	if !ok {
		return false
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	for _, r := range key {
		if r == ' ' || r == '\t' {
			return false
		}
	}
	return true
}

func tomlAssignmentKey(line string) string {
	key, _, _ := strings.Cut(line, "=")
	return strings.Trim(strings.TrimSpace(key), `"`)
}

func writeTomlBlock(out *strings.Builder, raw string) {
	raw = strings.TrimRight(raw, "\n")
	if strings.TrimSpace(raw) == "" {
		return
	}
	if out.Len() > 0 {
		out.WriteString("\n")
	}
	out.WriteString(raw)
	out.WriteString("\n")
}
