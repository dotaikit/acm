package core

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"

	"acm/internal/cliout"
)

const opaqueKey = "*"

func parseAccountDoc(file string, data []byte) map[string]string {
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]string{}
	}
	switch file {
	case ".env":
		return parseEnvDoc(data)
	case "config.toml":
		return parseTomlDoc(data)
	default:
		return parseJSONDoc(data)
	}
}

func parseJSONDoc(data []byte) map[string]string {
	var doc map[string]any
	if decodeJSONNumbers(data, &doc) != nil || doc == nil {
		return map[string]string{opaqueKey: string(data)}
	}
	keys := map[string]string{}
	flattenJSON("", doc, keys)
	return keys
}

func flattenJSON(prefix string, value any, keys map[string]string) {
	doc, ok := value.(map[string]any)
	if !ok {
		if prefix == "" {
			raw, err := json.Marshal(value)
			if err != nil {
				return
			}
			keys[opaqueKey] = string(raw)
			return
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return
		}
		keys[prefix] = string(raw)
		return
	}
	if len(doc) == 0 {
		if prefix != "" {
			keys[prefix] = "{}"
		}
		return
	}
	for name, child := range doc {
		next := name
		if prefix != "" {
			next = prefix + "." + name
		}
		if nested, ok := child.(map[string]any); ok && len(nested) > 0 {
			flattenJSON(next, nested, keys)
			continue
		}
		raw, err := json.Marshal(child)
		if err != nil {
			continue
		}
		keys[next] = string(raw)
	}
}

func parseEnvDoc(data []byte) map[string]string {
	keys := map[string]string{}
	for _, line := range envPhysicalLines(string(data)) {
		line = strings.TrimSuffix(line, envLineEnding(line))
		name, ok := envAssignmentName(line)
		if !ok {
			continue
		}
		keys[name] = line
	}
	return keys
}

func frameworkAccountKey(client, file, key string) bool {
	switch client {
	case "codex":
		if file != "config.toml" || key == opaqueKey {
			return false
		}
		return DefaultOverlay().codexFrameworkName(key)
	case "claude":
		if file != "settings.json" || key == opaqueKey {
			return false
		}
		top := key
		if dot := strings.IndexByte(key, '.'); dot >= 0 {
			top = key[:dot]
		}
		return top == "permissions" || top == "hooks"
	default:
		return false
	}
}

const deletedAccountKey = "\x00"

func accountKeyID(file, key string) string {
	return file + "\x00" + key
}

// renderAccountDoc applies key writes and deletes to one account file. Only
// TOML can fail, with a *TOMLWriteError; nothing should be written then.
func renderAccountDoc(file string, live []byte, writes map[string]string, deletes []string) ([]byte, error) {
	if raw, ok := writes[opaqueKey]; ok {
		return []byte(raw), nil
	}
	for _, key := range deletes {
		if key == opaqueKey {
			return nil, nil
		}
	}
	switch file {
	case ".env":
		return renderEnvDoc(live, writes, deletes), nil
	case "config.toml":
		return renderTomlDoc(live, writes, deletes)
	default:
		return renderJSONDoc(live, writes, deletes), nil
	}
}

func renderJSONDoc(live []byte, writes map[string]string, deletes []string) []byte {
	data := live
	if !json.Valid(live) {
		data = []byte("{}\n")
	} else if root, ok := jsonRoot(live); !ok {
		data = []byte("{}\n")
	} else if len(writes) == 0 && len(deletes) == 0 && len(root.members) > 0 {
		return live
	}
	for _, key := range deletes {
		data = jsonDeletePath(data, strings.Split(key, "."))
	}
	for _, key := range sortedKeys(writes) {
		if key == opaqueKey {
			continue
		}
		data = jsonSetPath(data, strings.Split(key, "."), writes[key])
	}
	if root, ok := jsonRoot(data); !ok || len(root.members) == 0 {
		return nil
	}
	return data
}

func renderEnvDoc(live []byte, writes map[string]string, deletes []string) []byte {
	drop := map[string]bool{}
	for _, key := range deletes {
		drop[key] = true
	}
	seen := map[string]bool{}
	var kept strings.Builder
	lines := envPhysicalLines(string(live))
	for _, line := range lines {
		name, ok := envAssignmentName(line)
		if ok && drop[name] {
			continue
		}
		if ok {
			if raw, ok := writes[name]; ok {
				kept.WriteString(raw)
				kept.WriteString(envLineEnding(line))
				seen[name] = true
				continue
			}
		}
		kept.WriteString(line)
	}
	ending := "\n"
	if len(lines) > 0 && envLineEnding(lines[0]) != "" {
		ending = envLineEnding(lines[0])
	}
	var added strings.Builder
	for _, name := range sortedKeys(writes) {
		if seen[name] || drop[name] || name == opaqueKey {
			continue
		}
		added.WriteString(writes[name])
		added.WriteString(ending)
	}
	if kept.Len()+added.Len() == 0 {
		return nil
	}
	// Insert before an unterminated file so deleting the new assignments
	// later also removes every byte that was inserted.
	if kept.Len() > 0 && envLineEnding(kept.String()) == "" {
		return []byte(added.String() + kept.String())
	}
	return []byte(kept.String() + added.String())
}

func sortedKeys[V any](values map[string]V) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

type accountChange struct {
	File      string
	Key       string
	From      string
	To        string
	Secret    bool
	Untracked bool
}

func (change accountChange) id() string {
	return accountKeyID(change.File, change.Key)
}

var accountFieldNames = map[string]string{
	"model":                   "model",
	"model_reasoning_effort":  "reasoning effort",
	"model_reasoning_summary": "reasoning summary",
	"model_verbosity":         "verbosity",
	"model_provider":          "model provider",
	"approval_policy":         "approval policy",
	"sandbox_mode":            "sandbox",
	"base_url":                "endpoint",
	"ANTHROPIC_MODEL":         "model",
	"env.ANTHROPIC_MODEL":     "model",
	"ANTHROPIC_BASE_URL":      "endpoint",
	"OPENAI_BASE_URL":         "endpoint",
	"GOOGLE_GEMINI_BASE_URL":  "endpoint",
	"GEMINI_MODEL":            "model",
}

func (change accountChange) label() string {
	if change.Key == opaqueKey {
		return change.File
	}
	return accountFieldLabel(change.Key)
}

func accountFieldLabel(key string) string {
	base := key
	if dot := strings.LastIndex(key, "."); dot >= 0 {
		base = key[dot+1:]
	}
	if name, ok := accountFieldNames[key]; ok {
		return name
	}
	// model is reserved for the exact top-level keys above; nested keys such
	// as profiles.x.model or model_providers.x.name keep their key name.
	if name, ok := accountFieldNames[base]; ok && name != "model" {
		return name
	}
	return RedactURLs(key)
}

type changeRow struct {
	label string
	value string
	file  string
	key   string
}

// rows renders one change as human-readable rows: a field name and either
// "old -> new", the new value alone for untracked keys, or "changed" for secrets.
func (change accountChange) rows() []changeRow {
	label := change.label()
	if change.Secret {
		return []changeRow{{label, "changed", change.File, change.Key}}
	}
	if change.Key == opaqueKey {
		return []changeRow{{label, opaqueChangeText(change.From, change.To, change.Untracked), change.File, change.Key}}
	}
	if change.File == "config.toml" && (tomlTableRaw(change.From) || tomlTableRaw(change.To)) {
		return change.tableRows()
	}
	to := accountDisplayValue(change.File, change.Key, change.To)
	if change.Untracked {
		return []changeRow{{label, to, change.File, change.Key}}
	}
	return []changeRow{{label, accountDisplayValue(change.File, change.Key, change.From) + " -> " + to, change.File, change.Key}}
}

func (change accountChange) tableRows() []changeRow {
	from := tomlTableValues(change.From)
	to := tomlTableValues(change.To)
	keys := map[string]string{}
	for key := range from {
		keys[key] = ""
	}
	for key := range to {
		keys[key] = ""
	}
	var rows []changeRow
	for _, key := range sortedKeys(keys) {
		before, hadBefore := from[key]
		after, hasAfter := to[key]
		if !change.Untracked && hadBefore == hasAfter && before == after {
			continue
		}
		label := accountFieldLabel(change.Key + "." + key)
		if secretAccountKey(key) {
			rows = append(rows, changeRow{label, "changed", change.File, change.Key + "." + key})
			continue
		}
		if !hadBefore {
			before = "(none)"
		}
		if !hasAfter {
			after = "(none)"
		}
		before = accountDisplayValue(change.File, key, before)
		after = accountDisplayValue(change.File, key, after)
		if change.Untracked {
			rows = append(rows, changeRow{label, after, change.File, change.Key + "." + key})
			continue
		}
		rows = append(rows, changeRow{label, before + " -> " + after, change.File, change.Key + "." + key})
	}
	if len(rows) == 0 {
		rows = append(rows, changeRow{change.label(), opaqueChangeText(change.From, change.To, change.Untracked), change.File, change.Key})
	}
	return rows
}

func opaqueChangeText(from, to string, untracked bool) string {
	switch {
	case absentAccountValue(to):
		return "removed"
	case untracked || absentAccountValue(from):
		return "added"
	default:
		return "changed"
	}
}

func absentAccountValue(value string) bool {
	return value == "(none)" || value == deletedAccountKey || strings.TrimSpace(value) == ""
}

func (change accountChange) displayValue(raw string) string {
	if change.Secret {
		return "changed"
	}
	if change.Key == opaqueKey {
		if absentAccountValue(raw) {
			return "(none)"
		}
		return "set"
	}
	if change.File == "config.toml" && tomlTableRaw(raw) {
		values := tomlTableValues(raw)
		parts := make([]string, 0, len(values))
		for _, key := range sortedKeys(values) {
			value := accountDisplayValue(change.File, key, values[key])
			if secretAccountKey(key) {
				value = "set"
			}
			parts = append(parts, accountFieldLabel(change.Key+"."+key)+" "+value)
		}
		if len(parts) == 0 {
			return "(empty)"
		}
		return displayAccountValue(strings.Join(parts, ", "))
	}
	return accountDisplayValue(change.File, change.Key, raw)
}

// accountDisplayValue turns a stored key entry (a TOML assignment, an .env
// line, or a JSON value) into just the value a person would read.
func accountDisplayValue(file, key, raw string) string {
	if absentAccountValue(raw) {
		return "(none)"
	}
	value := raw
	switch file {
	case "config.toml":
		_, assignment, ok := cutTomlAssignment(raw)
		if !ok {
			return "[redacted]"
		}
		tree, err := decodeTomlTree([]byte("value = " + assignment))
		if err != nil {
			return "[redacted]"
		}
		switch decoded := tree["value"].(type) {
		case map[string]any, []any:
			// Inline TOML can hold arbitrary headers and credential fields.
			return "[redacted]"
		case string:
			value = decoded
		default:
			value = tomlScalarValue(raw)
		}
	case ".env":
		if _, text, ok := envAssignment(raw); ok {
			value = unquoteDisplay(text)
		}
	default:
		var decoded any
		if decodeJSONNumbers([]byte(raw), &decoded) == nil {
			switch text := decoded.(type) {
			case string:
				value = text
			case []any, map[string]any:
				if data, err := json.Marshal(redactJSONValues(decoded)); err == nil {
					return displayAccountValue(string(data))
				}
			}
		} else {
			return "[redacted]"
		}
	}
	return displayAccountValue(redactAccountValue(key, value))
}

func redactAccountValue(key, value string) string {
	key = strings.ToLower(key)
	if strings.Contains(key, "url") || strings.Contains(key, "endpoint") || strings.HasSuffix(key, "_proxy") {
		return displayEndpoint(value)
	}
	return RedactURLs(value)
}

func tomlTableRaw(raw string) bool {
	_, ok := tomlTableHeader(strings.TrimSpace(strings.SplitN(strings.TrimSpace(raw), "\n", 2)[0]))
	return ok
}

func tomlTableValues(raw string) map[string]string {
	values := map[string]string{}
	if !tomlTableRaw(raw) {
		return values
	}
	lines := strings.Split(strings.TrimSpace(raw), "\n")[1:]
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !isTomlAssignment(trimmed) {
			continue
		}
		entry := trimmed
		for _, next := range lines[i+1:] {
			if isTomlAssignment(strings.TrimSpace(next)) {
				break
			}
			entry += "\n" + next
		}
		values[tomlAssignmentKey(trimmed)] = entry
	}
	return values
}

func cutTomlAssignment(raw string) (key, value string, found bool) {
	line, _, _ := strings.Cut(raw, "\n")
	key = tomlAssignmentKey(line)
	// The key parser returns the complete dotted or quoted key.
	if key != "" {
		value, found = strings.CutPrefix(strings.TrimSpace(raw), key)
		if found {
			value, found = strings.CutPrefix(strings.TrimSpace(value), "=")
			return key, strings.TrimSpace(value), found
		}
	}
	return strings.Cut(raw, "=")
}

// tomlScalarValue returns the value side of a TOML assignment without quotes,
// trailing comments, or continuation-line comments.
func tomlScalarValue(raw string) string {
	lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	_, first, ok := strings.Cut(lines[0], "=")
	if !ok {
		return strings.TrimSpace(raw)
	}
	parts := []string{strings.TrimSpace(first)}
	for _, line := range lines[1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts = append(parts, trimmed)
	}
	value := strings.Join(parts, " ")
	switch {
	case strings.HasPrefix(value, `"""`) || strings.HasPrefix(value, "'''"):
		return value
	case strings.HasPrefix(value, `"`):
		for i := 1; i < len(value); i++ {
			if value[i] == '\\' {
				i++
				continue
			}
			if value[i] == '"' {
				return unquoteDisplay(value[:i+1])
			}
		}
		return value
	case strings.HasPrefix(value, "'"):
		if end := strings.IndexByte(value[1:], '\''); end >= 0 {
			return value[1 : end+1]
		}
		return value
	}
	if hash := strings.Index(value, " #"); hash >= 0 && !strings.HasPrefix(value, "[") && !strings.HasPrefix(value, "{") {
		value = value[:hash]
	}
	return strings.TrimSpace(value)
}

func unquoteDisplay(value string) string {
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		var text string
		if json.Unmarshal([]byte(value), &text) == nil {
			return text
		}
		return value[1 : len(value)-1]
	}
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return value[1 : len(value)-1]
	}
	return value
}

func displayAccountValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "(none)"
	}
	if runes := []rune(value); len(runes) > 80 {
		return string(runes[:80]) + "…"
	}
	return value
}

func formatChangeRows(rows []changeRow) []string {
	if len(rows) == 0 {
		return nil
	}
	table := make([][]string, 0, len(rows))
	for _, row := range rows {
		table = append(table, []string{row.label, row.value})
	}
	var b strings.Builder
	cliout.Rows(&b, table, nil)
	return strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
}

func changeLines(changes []accountChange) []string {
	var rows []changeRow
	for _, change := range changes {
		rows = append(rows, change.rows()...)
	}
	return formatChangeRows(qualifyChangeRows(rows))
}

// qualifyChangeRows adds the source to labels that appear more than once in
// one block, such as "model (settings)" and "model (env)". If the source still
// does not tell two rows apart, the key name is used instead.
func qualifyChangeRows(rows []changeRow) []changeRow {
	out := append([]changeRow(nil), rows...)
	for _, source := range []func(changeRow) string{changeRowSource, func(row changeRow) string { return RedactURLs(row.key) }} {
		counts := map[string]int{}
		for _, row := range rows {
			counts[row.label]++
		}
		qualified := map[string]int{}
		for i, row := range rows {
			if counts[row.label] > 1 {
				out[i].label = row.label + " (" + source(row) + ")"
			}
			qualified[out[i].label]++
		}
		collision := false
		for i, row := range rows {
			if counts[row.label] > 1 && qualified[out[i].label] > 1 {
				collision = true
			}
		}
		if !collision {
			return out
		}
	}
	return out
}

func changeRowSource(row changeRow) string {
	if row.file == ".env" || strings.HasPrefix(row.key, "env.") {
		return "env"
	}
	return "settings"
}

func secretAccountKey(key string) bool {
	if key == opaqueKey {
		return false
	}
	folded := strings.ToLower(key)
	for _, part := range []string{"token", "secret", "password", "credential", "api_key", "apikey", "authorization"} {
		if strings.Contains(folded, part) {
			return true
		}
	}
	return strings.HasSuffix(folded, "key")
}

func formatAccountSections(tracked, untracked []accountChange, stateSummary string) string {
	var b strings.Builder
	b.WriteString("Current config changes:\n")
	writeAccountChanges(&b, tracked)
	b.WriteString("Base changes:\n")
	if len(untracked) > 0 || stateSummary == "" {
		writeAccountChanges(&b, untracked)
	}
	if stateSummary != "" {
		b.WriteString("  " + stateSummary + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func writeAccountChanges(b *strings.Builder, changes []accountChange) {
	if len(changes) == 0 {
		b.WriteString("  (none)\n")
		return
	}
	for _, line := range changeLines(changes) {
		b.WriteString("  " + line + "\n")
	}
}
