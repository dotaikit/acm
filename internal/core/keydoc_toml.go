package core

import (
	"sort"
	"strings"
)

type tomlAssignment struct {
	name                 string
	section              string
	start, end           int
	valueStart, valueEnd int
}

// tomlTable is one table header and the body that follows it, up to the next
// header. An array and all its subtables share one field, in source order.
type tomlTable struct {
	name        string
	array       string
	headerStart int
	bodyEnd     int
}

type tomlKeyDocument struct {
	assignments []tomlAssignment
	tables      []tomlTable
	sectionEnd  map[string]int
	opaque      bool
}

func parseTomlDoc(data []byte) map[string]string {
	text := string(data)
	doc := scanTomlKeyDocument(text)
	values := map[string]string{}
	for _, entry := range doc.assignments {
		values[entry.name] = strings.TrimSpace(text[entry.start:entry.valueEnd])
	}
	arrays := map[string][]string{}
	for _, table := range doc.tables {
		if table.array != "" {
			end := tomlTableSpan(text, table).end
			arrays[table.array] = append(arrays[table.array], strings.TrimSpace(text[table.headerStart:end]))
		}
	}
	for name, blocks := range arrays {
		values[name] = strings.Join(blocks, "\n")
	}
	if len(values) == 0 && doc.opaque {
		values[opaqueKey] = text
	}
	return values
}

func tomlArrayRaw(raw string) bool {
	return strings.HasPrefix(strings.TrimSpace(raw), "[[")
}

func scanTomlKeyDocument(text string) tomlKeyDocument {
	doc := tomlKeyDocument{sectionEnd: map[string]int{}}
	section := ""
	array := ""
	arrays := map[string]bool{}
	closeTable := func(at int) {
		if n := len(doc.tables); n > 0 && doc.tables[n-1].bodyEnd < 0 {
			doc.tables[n-1].bodyEnd = at
		}
	}
	for offset := 0; offset < len(text); {
		start := offset
		line, _, _ := strings.Cut(text[start:], "\n")
		offset = tomlLineEnd(text, start)
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			if array == "" {
				doc.sectionEnd[section] = start
			}
			closeTable(start)
			header := strings.TrimLeft(trimmed, "[")
			end := tomlKeyDelimiter(header, ']')
			if end < 0 {
				doc.opaque = true
				continue
			}
			section = normalizedTomlKey(header[:end])
			array = ""
			if tomlArrayRaw(trimmed) || len(arrays) > 0 {
				path := tomlKeySegments(section)
				if tomlArrayRaw(trimmed) {
					arrays[tomlPathID(path)] = true
				}
				for i := 1; i <= len(path); i++ {
					if arrays[tomlPathID(path[:i])] {
						array = tomlPathText(path[:i])
						break
					}
				}
			}
			doc.tables = append(doc.tables, tomlTable{name: section, array: array, headerStart: start, bodyEnd: -1})
			continue
		}
		equals := tomlKeyDelimiter(line, '=')
		if equals < 0 || strings.TrimSpace(line[:equals]) == "" {
			doc.opaque = true
			continue
		}
		name := normalizedTomlKey(line[:equals])
		if section != "" {
			name = section + "." + name
		}
		valueStart := start + equals + 1
		for valueStart < offset && (text[valueStart] == ' ' || text[valueStart] == '\t') {
			valueStart++
		}
		valueEnd := tomlValueEnd(text, valueStart)
		offset = tomlLineEnd(text, valueEnd)
		if array != "" {
			continue
		}
		doc.assignments = append(doc.assignments, tomlAssignment{name, section, start, offset, valueStart, valueEnd})
	}
	if array == "" {
		doc.sectionEnd[section] = len(text)
	}
	closeTable(len(text))
	return doc
}

func tomlLineEnd(text string, offset int) int {
	if next := strings.IndexByte(text[offset:], '\n'); next >= 0 {
		return offset + next + 1
	}
	return len(text)
}

// Dots and equals signs inside a quoted TOML key are part of that key.
func tomlKeyDelimiter(text string, delimiter byte) int {
	var quote byte
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case quote == '"' && c == '\\':
			i++
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
			continue
		case c == delimiter:
			return i
		case c == '"' || c == '\'':
			quote = c
		}
	}
	return -1
}

func normalizedTomlKey(key string) string {
	var parts []string
	for {
		dot := tomlKeyDelimiter(key, '.')
		part := key
		if dot >= 0 {
			part = key[:dot]
		}
		part = strings.TrimSpace(part)
		if len(part) >= 2 && (part[0] == '"' || part[0] == '\'') && part[0] == part[len(part)-1] && tomlBareKey(part[1:len(part)-1]) {
			part = part[1 : len(part)-1]
		}
		parts = append(parts, part)
		if dot < 0 {
			return strings.Join(parts, ".")
		}
		key = key[dot+1:]
	}
}

// Scan through continued values so their contents never look like assignments.
// The span ends before the inline comment and any whitespace leading into it.
func tomlValueEnd(text string, start int) int {
	var quote string
	depth := 0
	for i := start; i < len(text); i++ {
		c := text[i]
		if quote != "" {
			if quote[0] == '"' && c == '\\' {
				i++
			} else if strings.HasPrefix(text[i:], quote) {
				i += len(quote) - 1
				if len(quote) == 3 {
					for i+1 < len(text) && text[i+1] == c {
						i++
					}
				}
				quote = ""
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = text[i : i+1]
			if i+2 < len(text) && text[i+1] == c && text[i+2] == c {
				quote = text[i : i+3]
				i += 2
			}
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case '#', '\n':
			if depth <= 0 {
				return start + len(strings.TrimRight(text[start:i], " \t\r"))
			}
			if c == '#' {
				i = tomlLineEnd(text, i) - 1
			}
		}
	}
	return start + len(strings.TrimRight(text[start:], " \t\r"))
}

type tomlTextEdit struct {
	start, end int
	text       string
}

// renderTomlDoc edits the live document byte by byte. It refuses, without
// rendering, when a key is defined live in a different shape from the one
// it would be written in, and refuses when the result would change any key
// it was not asked to write or delete.
func renderTomlDoc(live []byte, writes map[string]string, deletes []string) ([]byte, error) {
	text := string(live)
	if problems := tomlShapeConflicts(text, writes, deletes); len(problems) > 0 {
		return nil, &TOMLWriteError{Shapes: problems}
	}
	out, err := renderTomlText(text, writes, deletes)
	if err != nil {
		return nil, err
	}
	if err := checkTomlRender(live, out, writes, deletes); err != nil {
		return nil, err
	}
	return out, nil
}

func renderTomlText(text string, writes map[string]string, deletes []string) ([]byte, error) {
	doc := scanTomlKeyDocument(text)
	if len(doc.assignments) == 0 && doc.opaque && len(writes) > 0 {
		// A keyed profile can replace a legacy file whose contents are opaque.
		text = ""
		doc = scanTomlKeyDocument(text)
	}
	drop := map[string]bool{}
	for _, key := range deletes {
		drop[key] = true
	}
	var edits, arraySpans []tomlTextEdit
	seen := map[string]bool{}
	for _, table := range doc.tables {
		name := table.array
		raw, write := writes[name]
		if name == "" || (!drop[name] && !write) {
			continue
		}
		span := tomlTableSpan(text, table)
		if write && !seen[name] {
			span.start = table.headerStart
			span.text = raw + "\n"
			seen[name] = true
		}
		arraySpans = append(arraySpans, span)
	}
	for _, entry := range doc.assignments {
		if drop[entry.name] {
			edits = append(edits, tomlTextEdit{start: entry.start, end: entry.end})
			continue
		}
		if raw, ok := writes[entry.name]; ok {
			if equals := tomlKeyDelimiter(raw, '='); equals >= 0 {
				value := strings.TrimLeft(raw[equals+1:], " \t")
				edits = append(edits, tomlTextEdit{entry.valueStart, entry.valueEnd, value})
			}
			seen[entry.name] = true
		}
	}

	insertions := map[string][]string{}
	var arrays []string
	for _, name := range sortedKeys(writes) {
		if seen[name] || drop[name] {
			continue
		}
		raw := writes[name]
		if tomlArrayRaw(raw) {
			arrays = append(arrays, raw)
			continue
		}
		equals := tomlKeyDelimiter(raw, '=')
		if equals < 0 {
			continue
		}
		local := normalizedTomlKey(raw[:equals])
		section := strings.TrimSuffix(name, "."+local)
		if local == name {
			section = ""
		}
		insertions[section] = append(insertions[section], raw)
	}
	filled := map[string]bool{}
	for section := range insertions {
		filled[section] = true
	}
	for section, offset := range doc.sectionEnd {
		if entries := insertions[section]; len(entries) != 0 {
			raw := strings.Join(entries, "\n") + "\n"
			if offset > 0 && text[offset-1] != '\n' {
				raw = "\n" + raw
			}
			edits = append(edits, tomlTextEdit{offset, offset, raw})
			delete(insertions, section)
		}
	}
	// A table acm appends is always set off by one blank line, even after a
	// blank line, so dropping it later (tomlTableSpan takes the one blank line
	// above a header) gives back the file byte for byte. Comments above it,
	// at the end of the user's file, are then never attached to its header.
	missingNewline := len(text) > 0 && text[len(text)-1] != '\n'
	for _, edit := range edits {
		if edit.start == len(text) && edit.text != "" {
			missingNewline = false
		}
	}
	for _, section := range sortedKeys(insertions) {
		raw := strings.Join(insertions[section], "\n") + "\n"
		if section != "" {
			raw = "[" + section + "]\n" + raw
		}
		offset := len(text)
		switch {
		case missingNewline:
			raw = "\n\n" + raw
			missingNewline = false
		case offset > 0 && section != "":
			raw = "\n" + raw
		}
		edits = append(edits, tomlTextEdit{offset, offset, raw})
	}
	for _, raw := range arrays {
		if len(text) > 0 {
			raw = "\n" + raw
		}
		if missingNewline {
			raw = "\n" + raw
			missingNewline = false
		}
		edits = append(edits, tomlTextEdit{len(text), len(text), raw + "\n"})
	}
	edits = dropEmptiedTomlTables(text, doc, drop, filled, edits, arraySpans)
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].start == edits[j].start {
			return edits[i].end < edits[j].end
		}
		return edits[i].start < edits[j].start
	})
	var out strings.Builder
	offset := 0
	for _, edit := range edits {
		if edit.start < offset {
			return nil, &TOMLWriteError{Shapes: []string{"The requested table edits overlap in config.toml. Separate the tables and retry."}}
		}
		out.WriteString(text[offset:edit.start])
		out.WriteString(edit.text)
		offset = edit.end
	}
	out.WriteString(text[offset:])
	if out.Len() == 0 {
		return nil, nil
	}
	return []byte(out.String()), nil
}

// dropEmptiedTomlTables removes the header of every table whose last keys
// this render deletes and that has no subtables left, so a client never reads
// an empty table such as [model_providers.x]. Comment lines attached directly
// above the header and the comments in its body go with it. A comment block
// attached to the next header stays, and so does a comment block that opens
// the file.
func dropEmptiedTomlTables(text string, doc tomlKeyDocument, drop, filled map[string]bool, edits, spans []tomlTextEdit) []tomlTextEdit {
	remaining := map[string]int{}
	emptied := map[string]bool{}
	for _, entry := range doc.assignments {
		if drop[entry.name] {
			emptied[entry.section] = true
			continue
		}
		remaining[entry.section]++
	}
	order := make([]int, len(doc.tables))
	for i := range order {
		order[i] = i
	}
	// Children first, so a parent knows whether any of them stays.
	sort.SliceStable(order, func(i, j int) bool { return len(doc.tables[order[i]].name) > len(doc.tables[order[j]].name) })
	removed := map[int]bool{}
	for _, i := range order {
		table := doc.tables[i]
		if table.array != "" {
			removed[i] = drop[table.array]
			continue
		}
		if table.name == "" || !emptied[table.name] || remaining[table.name] > 0 || filled[table.name] {
			continue
		}
		child := false
		for j, other := range doc.tables {
			if j != i && !removed[j] && strings.HasPrefix(other.name, table.name+".") {
				child = true
				break
			}
		}
		if child {
			continue
		}
		removed[i] = true
		spans = append(spans, tomlTableSpan(text, table))
	}
	if len(spans) == 0 {
		return edits
	}
	var out []tomlTextEdit
	for _, edit := range edits {
		keep := true
		for _, span := range spans {
			if edit.start == edit.end {
				if edit.start > span.start && edit.start < span.end {
					edit.start, edit.end = span.start, span.start
				}
				continue
			}
			if edit.start >= span.start && edit.end <= span.end {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, edit)
		}
	}
	return append(out, spans...)
}

func tomlTableSpan(text string, table tomlTable) tomlTextEdit {
	start := table.headerStart
	for start > 0 {
		lineStart := strings.LastIndexByte(text[:start-1], '\n') + 1
		if !strings.HasPrefix(strings.TrimSpace(text[lineStart:start]), "#") {
			break
		}
		start = lineStart
	}
	// Comments belong to this table only when a blank line separates them
	// from the previous section. A comment run that continues that section,
	// including notes at the end of the file, stays where it is.
	if start != table.headerStart && start > 0 {
		prevStart := strings.LastIndexByte(text[:start-1], '\n') + 1
		if strings.TrimSpace(text[prevStart:start]) != "" {
			start = table.headerStart
		}
	}
	if start == 0 && start != table.headerStart {
		start = table.headerStart
	}
	// One blank line above the table goes with it: the separator acm adds
	// when it appends a table, or the one between two user tables.
	if start > 0 {
		prevStart := strings.LastIndexByte(text[:start-1], '\n') + 1
		if strings.TrimSpace(text[prevStart:start]) == "" {
			start = prevStart
		}
	}
	headerEnd := tomlLineEnd(text, table.headerStart)
	end := table.bodyEnd
	if end < len(text) {
		for end > headerEnd {
			lineStart := strings.LastIndexByte(text[:end-1], '\n') + 1
			if lineStart < headerEnd || !strings.HasPrefix(strings.TrimSpace(text[lineStart:end]), "#") {
				break
			}
			end = lineStart
		}
	}
	// Blank lines after the body stay, to keep separating what follows.
	for end > headerEnd {
		lineStart := strings.LastIndexByte(text[:end-1], '\n') + 1
		if lineStart < headerEnd || strings.TrimSpace(text[lineStart:end]) != "" {
			break
		}
		end = lineStart
	}
	return tomlTextEdit{start: start, end: end}
}
