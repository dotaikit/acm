package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
)

// Keep ordinary field names compatible with the tracked-field lists. Quote
// individual segments that could be mistaken for separators or a whole file.
func jsonPathPart(name string) string {
	if name == "" || name == opaqueKey || strings.ContainsAny(name, ".\"\x00") {
		return strconv.Quote(name)
	}
	return name
}

func jsonPathSegments(key string) []string {
	var path []string
	for {
		if quoted, err := strconv.QuotedPrefix(key); err == nil && key[0] == '"' {
			rest := key[len(quoted):]
			if rest == "" || rest[0] == '.' {
				part, _ := strconv.Unquote(quoted)
				path = append(path, part)
				if rest == "" {
					return path
				}
				key = rest[1:]
				continue
			}
		}
		part, rest, more := strings.Cut(key, ".")
		path = append(path, part)
		if !more {
			return path
		}
		key = rest
	}
}

// A leaf preimage cannot restore an ancestor or a subtree that would be
// displaced. An empty object is also a leaf, as removal prunes empty parents.
func checkJSONShapes(file string, data []byte, writes map[string]string, deletes []string) error {
	if len(data) == 0 || len(writes)+len(deletes) == 0 {
		return nil
	}
	root, ok := jsonObject(data)
	if !ok {
		return invalidJSONFile(file)
	}
	conflicts := map[string]bool{}
	for _, key := range append(sortedKeys(writes), deletes...) {
		raw, writing := writes[key]
		obj := root
		parts := jsonPathSegments(key)
		var prefix string
		for i, part := range parts {
			value, found := obj[part]
			if !found {
				break
			}
			if i > 0 {
				prefix += "."
			}
			prefix += jsonPathPart(part)
			child, object := value.(map[string]any)
			if i == len(parts)-1 {
				if len(child) != 0 || (writing && object != (raw == "{}")) {
					conflicts[prefix] = true
				}
			} else if len(child) == 0 {
				conflicts[prefix] = true
				break
			}
			obj = child
		}
	}
	if len(conflicts) > 0 {
		return fail(1, file+" has an incompatible JSON shape at "+strings.Join(sortedKeys(conflicts), ", "), nothingChanged, "Use the same object structure in both files and retry")
	}
	return nil
}

// The JSON editor below changes one member at a time and leaves every other
// byte of the file in place: untouched values, key order, whitespace, and
// string escapes are kept. A changed member is replaced where it is; a new
// member is appended to the end of its object.

type jsonMember struct {
	name       string
	keyStart   int
	keyEnd     int
	valueStart int
	valueEnd   int
}

type jsonObjectSpan struct {
	start   int
	end     int
	members []jsonMember
}

// decodeJSONNumbers decodes one JSON value, keeping numbers as their literal
// text so large integers do not lose precision.
func decodeJSONNumbers(data []byte, value any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(value); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("json file must contain one value")
	}
	return nil
}

func jsonSkipSpace(data []byte, i int) int {
	for i < len(data) {
		switch data[i] {
		case ' ', '\t', '\n', '\r':
			i++
		default:
			return i
		}
	}
	return i
}

func jsonScanString(data []byte, i int) int {
	for i++; i < len(data); i++ {
		switch data[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(data)
}

func jsonScanValue(data []byte, i int) int {
	if i >= len(data) {
		return i
	}
	switch data[i] {
	case '"':
		return jsonScanString(data, i)
	case '{', '[':
		depth := 0
		for ; i < len(data); i++ {
			switch data[i] {
			case '"':
				i = jsonScanString(data, i) - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
		}
		return len(data)
	default:
		for ; i < len(data); i++ {
			switch data[i] {
			case ',', '}', ']', ' ', '\t', '\n', '\r':
				return i
			}
		}
		return i
	}
}

// jsonParseObject reads the object whose '{' is at start. The data must be
// valid JSON.
func jsonParseObject(data []byte, start int) jsonObjectSpan {
	obj := jsonObjectSpan{start: start}
	i := jsonSkipSpace(data, start+1)
	for i < len(data) && data[i] != '}' {
		keyStart := i
		keyEnd := jsonScanString(data, i)
		var name string
		_ = json.Unmarshal(data[keyStart:keyEnd], &name)
		i = jsonSkipSpace(data, keyEnd)
		i = jsonSkipSpace(data, i+1) // ':'
		valueStart := i
		valueEnd := jsonScanValue(data, i)
		obj.members = append(obj.members, jsonMember{name: name, keyStart: keyStart, keyEnd: keyEnd, valueStart: valueStart, valueEnd: valueEnd})
		i = jsonSkipSpace(data, valueEnd)
		if i < len(data) && data[i] == ',' {
			i = jsonSkipSpace(data, i+1)
		}
	}
	obj.end = i
	return obj
}

func (obj jsonObjectSpan) find(name string) (jsonMember, int, bool) {
	for i := len(obj.members) - 1; i >= 0; i-- {
		if obj.members[i].name == name {
			return obj.members[i], i, true
		}
	}
	return jsonMember{}, -1, false
}

func jsonRoot(data []byte) (jsonObjectSpan, bool) {
	i := jsonSkipSpace(data, 0)
	if i >= len(data) || data[i] != '{' {
		return jsonObjectSpan{}, false
	}
	return jsonParseObject(data, i), true
}

// jsonLocate follows path from the root and returns the object it names.
func jsonLocate(data []byte, path []string) (jsonObjectSpan, bool) {
	obj, ok := jsonRoot(data)
	if !ok {
		return obj, false
	}
	for _, part := range path {
		member, _, found := obj.find(part)
		if !found || data[member.valueStart] != '{' {
			return jsonObjectSpan{}, false
		}
		obj = jsonParseObject(data, member.valueStart)
	}
	return obj, true
}

type jsonStyle struct {
	unit      string
	sep       string
	multiline bool
}

func jsonDocStyle(data []byte) jsonStyle {
	style := jsonStyle{unit: "  ", sep: ": ", multiline: true}
	root, ok := jsonRoot(data)
	if !ok || len(root.members) == 0 {
		return style
	}
	first := root.members[0]
	style.sep = string(data[first.keyEnd:first.valueStart])
	gap := data[root.start+1 : first.keyStart]
	if nl := bytes.LastIndexByte(gap, '\n'); nl >= 0 {
		if indent := string(gap[nl+1:]); indent != "" {
			style.unit = indent
		}
	} else {
		style.multiline = false
	}
	return style
}

func jsonLineIndent(data []byte, pos int) string {
	start := bytes.LastIndexByte(data[:pos], '\n') + 1
	end := start
	for end < len(data) && (data[end] == ' ' || data[end] == '\t') {
		end++
	}
	return string(data[start:end])
}

func (obj jsonObjectSpan) multiline(data []byte, style jsonStyle) bool {
	if len(obj.members) == 0 {
		return style.multiline
	}
	return bytes.IndexByte(data[obj.start+1:obj.members[0].keyStart], '\n') >= 0
}

func (obj jsonObjectSpan) memberIndent(data []byte, style jsonStyle) string {
	if len(obj.members) > 0 && obj.multiline(data, style) {
		return jsonLineIndent(data, obj.members[0].keyStart)
	}
	return jsonLineIndent(data, obj.start) + style.unit
}

func (obj jsonObjectSpan) separator(data []byte, style jsonStyle) string {
	if len(obj.members) > 0 {
		first := obj.members[0]
		return string(data[first.keyEnd:first.valueStart])
	}
	return style.sep
}

// jsonUnescapeHTML turns the &, <, and > escapes added by
// encoding/json back into the characters they stand for.
func jsonUnescapeHTML(raw []byte) []byte {
	if !bytes.Contains(raw, []byte(`\u00`)) {
		return raw
	}
	out := make([]byte, 0, len(raw))
	inString := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if !inString {
			if c == '"' {
				inString = true
			}
			out = append(out, c)
			continue
		}
		switch c {
		case '"':
			inString = false
			out = append(out, c)
		case '\\':
			if i+5 < len(raw) && raw[i+1] == 'u' {
				switch strings.ToLower(string(raw[i+2 : i+6])) {
				case "0026":
					out = append(out, '&')
					i += 5
					continue
				case "003c":
					out = append(out, '<')
					i += 5
					continue
				case "003e":
					out = append(out, '>')
					i += 5
					continue
				}
			}
			out = append(out, c)
			if i+1 < len(raw) {
				i++
				out = append(out, raw[i])
			}
		default:
			out = append(out, c)
		}
	}
	return out
}

func jsonEncodeString(text string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(text)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// jsonCompactValue returns raw as compact JSON; a raw value that is not JSON
// is written as a JSON string.
func jsonCompactValue(raw string) []byte {
	var buf bytes.Buffer
	if json.Valid([]byte(raw)) && json.Compact(&buf, []byte(raw)) == nil {
		return jsonUnescapeHTML(buf.Bytes())
	}
	return jsonEncodeString(raw)
}

func jsonNestValue(path []string, value []byte) []byte {
	for i := len(path) - 1; i >= 0; i-- {
		next := append([]byte{'{'}, jsonEncodeString(path[i])...)
		next = append(next, ':')
		next = append(next, value...)
		value = append(next, '}')
	}
	return value
}

func jsonFormatValue(compact []byte, prefix string, style jsonStyle, multiline bool) []byte {
	if !multiline || (compact[0] != '{' && compact[0] != '[') {
		return compact
	}
	var buf bytes.Buffer
	if json.Indent(&buf, compact, prefix, style.unit) != nil {
		return compact
	}
	return buf.Bytes()
}

func jsonSplice(data []byte, start, end int, insert []byte) []byte {
	out := make([]byte, 0, len(data)-(end-start)+len(insert))
	out = append(out, data[:start]...)
	out = append(out, insert...)
	return append(out, data[end:]...)
}

// jsonSetPath writes raw at the dotted path, creating objects as needed.
func jsonSetPath(data []byte, path []string, raw string) []byte {
	style := jsonDocStyle(data)
	value := jsonCompactValue(raw)
	obj, ok := jsonRoot(data)
	if !ok {
		return data
	}
	for depth, part := range path {
		member, _, found := obj.find(part)
		rest := path[depth+1:]
		if found && len(rest) > 0 && data[member.valueStart] == '{' {
			obj = jsonParseObject(data, member.valueStart)
			continue
		}
		multiline := obj.multiline(data, style)
		if found {
			formatted := jsonFormatValue(jsonNestValue(rest, value), jsonLineIndent(data, member.keyStart), style, multiline)
			return jsonSplice(data, member.valueStart, member.valueEnd, formatted)
		}
		indent := obj.memberIndent(data, style)
		entry := append(jsonEncodeString(part), obj.separator(data, style)...)
		entry = append(entry, jsonFormatValue(jsonNestValue(rest, value), indent, style, multiline)...)
		if len(obj.members) > 0 {
			last := obj.members[len(obj.members)-1]
			lead := ","
			switch {
			case multiline:
				lead = ",\n" + indent
			case len(obj.members) > 1:
				lead = string(data[obj.members[0].valueEnd:obj.members[1].keyStart])
			case strings.Contains(obj.separator(data, style), " "):
				lead = ", "
			}
			return jsonSplice(data, last.valueEnd, last.valueEnd, append([]byte(lead), entry...))
		}
		if !multiline {
			return jsonSplice(data, obj.start+1, obj.end, entry)
		}
		body := append([]byte("\n"+indent), entry...)
		body = append(body, "\n"+jsonLineIndent(data, obj.start)...)
		return jsonSplice(data, obj.start+1, obj.end, body)
	}
	return data
}

// jsonDeletePath removes the member at the dotted path. Objects left empty by
// the removal are removed as well, up to the root.
func jsonDeletePath(data []byte, path []string) []byte {
	if len(path) == 0 {
		return data
	}
	parentPath, name := path[:len(path)-1], path[len(path)-1]
	removed := false
	for {
		obj, ok := jsonLocate(data, parentPath)
		if !ok {
			return data
		}
		_, index, found := obj.find(name)
		if !found {
			break
		}
		members := obj.members
		switch {
		case len(members) == 1:
			data = jsonSplice(data, obj.start+1, obj.end, nil)
		case index > 0:
			data = jsonSplice(data, members[index-1].valueEnd, members[index].valueEnd, nil)
		default:
			data = jsonSplice(data, members[0].keyStart, members[1].keyStart, nil)
		}
		removed = true
	}
	if removed && len(parentPath) > 0 {
		if parent, ok := jsonLocate(data, parentPath); ok && len(parent.members) == 0 {
			return jsonDeletePath(data, parentPath)
		}
	}
	return data
}
