package core

import (
	"bytes"
	"fmt"
	"reflect"
	"sort"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// TOML files are still edited byte by byte so the user's formatting stays.
// A real TOML parser is only used to read and to check: before a write, every
// key acm writes must be defined in the live file the way acm is about to
// write it (no shape conversion), and after rendering, every key acm did not
// write or delete must keep its value and full path. Either check failing
// leaves the file untouched.

type tomlForm int

const (
	tomlFormTable tomlForm = iota + 1
	tomlFormDotted
	tomlFormInline
	tomlFormArrayTable
	tomlFormValue
)

type tomlShape struct {
	form  tomlForm
	owner []string
	// child names the first inline table nested directly in an inline
	// table, so the hint can show the standard table to write instead.
	child string
}

// TOMLWriteError explains why a TOML file was not written. Callers add the
// file path with tomlWriteFailure.
type TOMLWriteError struct {
	Shapes    []string
	Changed   []string
	Unapplied []string
	Invalid   string
}

func (e *TOMLWriteError) Error() string {
	var lines []string
	lines = append(lines, e.Shapes...)
	if len(e.Changed) > 0 {
		lines = append(lines, "The write would change keys that this edit does not touch: "+strings.Join(e.Changed, ", "))
	}
	if len(e.Unapplied) > 0 {
		lines = append(lines, "These keys were not written or deleted as required: "+strings.Join(e.Unapplied, ", "))
	}
	if e.Invalid != "" {
		lines = append(lines, "The result is not valid TOML: "+e.Invalid)
	}
	return strings.Join(lines, "\n")
}

// tomlWriteFailure turns a render error into the message a command prints.
func tomlWriteFailure(path string, err error) error {
	var tomlErr *TOMLWriteError
	if !asTOMLWriteError(err, &tomlErr) {
		return err
	}
	failure := fail(1, "did not rewrite "+path, nothingChanged, "Change the live file as described below, then retry")
	failure.Text += ".\n" + tomlErr.Error()
	return failure
}

func asTOMLWriteError(err error, target **TOMLWriteError) bool {
	if e, ok := err.(*TOMLWriteError); ok {
		*target = e
		return true
	}
	return false
}

func tomlPathID(segs []string) string {
	return strings.Join(segs, "\x00")
}

func tomlPathText(segs []string) string {
	parts := make([]string, len(segs))
	for i, seg := range segs {
		if tomlBareKey(seg) {
			parts[i] = seg
		} else {
			parts[i] = tomlString(seg)
		}
	}
	return strings.Join(parts, ".")
}

// tomlKeySegments splits a keydoc key name (dotted, possibly quoted parts)
// into the key segments a TOML parser would see.
func tomlKeySegments(name string) []string {
	var segs []string
	for {
		dot := tomlKeyDelimiter(name, '.')
		part := name
		if dot >= 0 {
			part = name[:dot]
		}
		segs = append(segs, unquoteTomlKeyPart(strings.TrimSpace(part)))
		if dot < 0 {
			return segs
		}
		name = name[dot+1:]
	}
}

func unquoteTomlKeyPart(part string) string {
	if part == "" || (part[0] != '"' && part[0] != '\'') {
		return part
	}
	var doc map[string]any
	if toml.Unmarshal([]byte(part+" = 0\n"), &doc) == nil && len(doc) == 1 {
		for key := range doc {
			return key
		}
	}
	return strings.Trim(part, `"'`)
}

func tomlNodeKey(it unstable.Iterator) []string {
	var segs []string
	for it.Next() {
		segs = append(segs, string(it.Node().Data))
	}
	return segs
}

// The byte editor tracks the spelling of a key. Refuse escaped keys before
// filtering or recording fields, even in a table header or an inline table.
// Escapes in values and backslashes in literal keys have no effect here.
func validateTomlKeys(path string, data []byte) error {
	if !bytes.ContainsRune(data, '\\') {
		return nil
	}
	var p unstable.Parser
	p.Reset(data)
	var check func(*unstable.Node) error
	check = func(node *unstable.Node) error {
		if node.Kind == unstable.Key {
			raw := p.Raw(node.Raw)
			if len(raw) >= 2 && raw[0] == '"' && !bytes.Equal(raw[1:len(raw)-1], node.Data) {
				return fail(1, fmt.Sprintf("%s contains the escaped TOML key %q", path, node.Data), nothingChanged,
					"Rewrite the key without escape sequences, then retry")
			}
		}
		for child := node.Child(); child != nil; child = child.Next() {
			if err := check(child); err != nil {
				return err
			}
		}
		return nil
	}
	for p.NextExpression() {
		if err := check(p.Expression()); err != nil {
			return err
		}
	}
	return nil
}

func appendPath(prefix []string, segs ...string) []string {
	out := make([]string, 0, len(prefix)+len(segs))
	out = append(out, prefix...)
	return append(out, segs...)
}

type tomlHeader struct {
	path    []string
	array   bool
	kvs     int
	deleted bool
}

// tomlShapes records how each path in a document is defined. Key-value
// pairs named in deleted are left out, and so is a [table] that loses all its
// keys to them and has no subtables left, the same tables the renderer
// drops.
func tomlShapes(data []byte, deleted map[string]bool) (map[string]tomlShape, error) {
	shapes := map[string]tomlShape{}
	set := func(segs []string, shape tomlShape) {
		shapes[tomlPathID(segs)] = shape
	}
	var headers []*tomlHeader
	var current *tomlHeader
	var table []string
	var markInline func(node *unstable.Node, prefix, owner []string)
	markInline = func(node *unstable.Node, prefix, owner []string) {
		children := node.Children()
		for children.Next() {
			kv := children.Node()
			if kv.Kind != unstable.KeyValue {
				continue
			}
			key := tomlNodeKey(kv.Key())
			for i := 1; i <= len(key); i++ {
				set(appendPath(prefix, key[:i]...), tomlShape{form: tomlFormInline, owner: owner})
			}
			if value := kv.Value(); value.Kind == unstable.InlineTable {
				markInline(value, appendPath(prefix, key...), owner)
			}
		}
	}
	var p unstable.Parser
	p.Reset(data)
	for p.NextExpression() {
		expr := p.Expression()
		switch expr.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = tomlNodeKey(expr.Key())
			current = &tomlHeader{path: table, array: expr.Kind == unstable.ArrayTable}
			headers = append(headers, current)
		case unstable.KeyValue:
			if current != nil && current.array {
				continue
			}
			full := appendPath(table, tomlNodeKey(expr.Key())...)
			if deleted[tomlPathID(full)] {
				if current != nil {
					current.deleted = true
				}
				continue
			}
			if current != nil {
				current.kvs++
			}
			for i := len(table) + 1; i < len(full); i++ {
				set(full[:i], tomlShape{form: tomlFormDotted, owner: full[:i]})
			}
			value := expr.Value()
			switch value.Kind {
			case unstable.InlineTable:
				markInline(value, full, full)
				set(full, tomlShape{form: tomlFormInline, owner: full, child: firstInlineChild(value)})
			default:
				set(full, tomlShape{form: tomlFormValue, owner: full})
			}
		}
	}
	if err := p.Error(); err != nil {
		return nil, err
	}
	gone := make([]bool, len(headers))
	order := make([]int, len(headers))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return len(headers[order[i]].path) > len(headers[order[j]].path) })
	for _, i := range order {
		h := headers[i]
		if h.array || !h.deleted || h.kvs > 0 {
			continue
		}
		child := false
		for j, other := range headers {
			if j != i && !gone[j] && len(other.path) > len(h.path) && tomlPathID(other.path[:len(h.path)]) == tomlPathID(h.path) {
				child = true
				break
			}
		}
		gone[i] = !child
	}
	for i, h := range headers {
		if gone[i] {
			continue
		}
		for n := 1; n < len(h.path); n++ {
			if _, ok := shapes[tomlPathID(h.path[:n])]; !ok {
				set(h.path[:n], tomlShape{form: tomlFormTable, owner: h.path})
			}
		}
		form := tomlFormTable
		if h.array {
			form = tomlFormArrayTable
		}
		if old, ok := shapes[tomlPathID(h.path)]; !ok || old.form == tomlFormTable {
			set(h.path, tomlShape{form: form, owner: h.path})
		}
	}
	return shapes, nil
}

func firstInlineChild(node *unstable.Node) string {
	children := node.Children()
	for children.Next() {
		kv := children.Node()
		if kv.Kind == unstable.KeyValue && kv.Value().Kind == unstable.InlineTable {
			if key := tomlNodeKey(kv.Key()); len(key) == 1 {
				return key[0]
			}
		}
	}
	return ""
}

func describeTomlShape(shape tomlShape) string {
	owner := tomlPathText(shape.owner)
	switch shape.form {
	case tomlFormTable:
		return "a standard table ([" + owner + "])"
	case tomlFormDotted:
		return "dotted keys (" + owner + ".<key> = ...)"
	case tomlFormInline:
		return "an inline table (" + owner + " = {...})"
	case tomlFormArrayTable:
		return "an array of tables ([[" + owner + "]])"
	default:
		return "a single value (" + owner + " = ...)"
	}
}

func tomlShapeHint(shape tomlShape, key []string) string {
	owner := tomlPathText(shape.owner)
	switch shape.form {
	case tomlFormInline:
		example := "[" + owner + "]"
		if shape.child != "" {
			example = "[" + tomlPathText(appendPath(shape.owner, shape.child)) + "] with one table per entry"
		}
		return "Change the live " + owner + " = {...} into a standard table (for example " + example + ", one key per line) and retry."
	case tomlFormDotted:
		return "Change the live " + owner + ".<key> = ... into keys under a [" + owner + "] table and retry."
	case tomlFormTable:
		return "Write " + tomlPathText(key) + " in the config as the same standard table as the live file (for example [" + owner + "]), or change the live file to match the config, and retry."
	default:
		return "Use the same form in the live file and the config, and retry."
	}
}

// tomlShapeConflicts reports each write or delete whose key is defined in the
// live document in a form the byte editor cannot change in place. A live
// document the parser cannot read is left to the existing logic.
func tomlShapeConflicts(text string, writes map[string]string, deletes []string) []string {
	if len(writes) == 0 && len(deletes) == 0 {
		return nil
	}
	data := []byte(text)
	deleted := map[string]bool{}
	for _, key := range deletes {
		if key != opaqueKey {
			deleted[tomlPathID(tomlKeySegments(key))] = true
		}
	}
	all, err := tomlShapes(data, nil)
	if err != nil {
		return nil
	}
	shapes, err := tomlShapes(data, deleted)
	if err != nil {
		return nil
	}
	inPlace := map[string]bool{}
	for _, entry := range scanTomlKeyDocument(text).assignments {
		inPlace[tomlPathID(tomlKeySegments(entry.name))] = true
	}
	type conflict struct {
		at    []string
		shape tomlShape
		want  string
		keys  []string
	}
	var order []string
	conflicts := map[string]*conflict{}
	report := func(at []string, shape tomlShape, want string, key []string) {
		id := tomlPathID(at) + "\x01" + want
		c, ok := conflicts[id]
		if !ok {
			c = &conflict{at: at, shape: shape, want: want}
			conflicts[id] = c
			order = append(order, id)
		}
		c.keys = append(c.keys, tomlPathText(key))
	}
	for _, name := range sortedKeys(writes) {
		if name == opaqueKey {
			continue
		}
		key := tomlKeySegments(name)
		id := tomlPathID(key)
		raw := writes[name]
		if tomlArrayRaw(raw) {
			for n := 1; n <= len(key); n++ {
				shape, ok := shapes[tomlPathID(key[:n])]
				if ok && ((n == len(key) && shape.form != tomlFormArrayTable) || (n < len(key) && shape.form != tomlFormTable)) {
					report(key[:n], shape, "written as an array of tables", key)
					break
				}
			}
			continue
		}
		if inPlace[id] && !deleted[id] {
			continue
		}
		equals := tomlKeyDelimiter(raw, '=')
		if equals < 0 {
			continue
		}
		local := tomlKeySegments(normalizedTomlKey(raw[:equals]))
		if len(local) > len(key) {
			local = key[len(key)-1:]
		}
		section := key[:len(key)-len(local)]
		want := "written as a top-level key (key = ...)"
		if len(section) > 0 {
			want = "written under the standard table [" + tomlPathText(section) + "]"
		}
		conflict := false
		for n := 1; n <= len(section) && !conflict; n++ {
			if shape, ok := shapes[tomlPathID(key[:n])]; ok && shape.form != tomlFormTable {
				report(key[:n], shape, want, key)
				conflict = true
			}
		}
		for n := len(section) + 1; n < len(key) && !conflict; n++ {
			if shape, ok := shapes[tomlPathID(key[:n])]; ok && shape.form != tomlFormDotted {
				report(key[:n], shape, want, key)
				conflict = true
			}
		}
		if conflict {
			continue
		}
		if shape, ok := shapes[id]; ok {
			report(key, shape, want, key)
		}
	}
	for _, name := range deletes {
		if name == opaqueKey {
			continue
		}
		key := tomlKeySegments(name)
		id := tomlPathID(key)
		if inPlace[id] {
			continue
		}
		shape, ok := all[id]
		if !ok || shape.form == tomlFormArrayTable {
			continue
		}
		parentDeleted := false
		for n := 1; n < len(key); n++ {
			if prefix := tomlPathID(key[:n]); inPlace[prefix] && deleted[prefix] {
				parentDeleted = true
				break
			}
		}
		if !parentDeleted {
			report(key, shape, "deleted key by key", key)
		}
	}
	var problems []string
	names := sortedKeys(writes)
	for i, name := range names {
		for _, other := range names[i+1:] {
			if name == opaqueKey || other == opaqueKey {
				continue
			}
			a, b := tomlKeySegments(name), tomlKeySegments(other)
			if tomlPrefixOf(a, b) || tomlPrefixOf(b, a) {
				problems = append(problems, "config.toml cannot write "+tomlPathText(a)+" and "+tomlPathText(b)+" together: one is the parent of the other. Use one form in the config and retry.")
			}
		}
	}
	for _, id := range order {
		c := conflicts[id]
		problems = append(problems, "In config.toml, "+tomlPathText(c.at)+" is "+describeTomlShape(c.shape)+" in the live file. This edit needs "+strings.Join(limitedList(c.keys, 4), ", ")+" "+c.want+". "+tomlShapeHint(c.shape, c.at))
	}
	return problems
}

func decodeTomlTree(data []byte) (map[string]any, error) {
	doc := map[string]any{}
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

type tomlLeaf struct {
	path  []string
	value any
}

func flattenTomlTree(prefix []string, doc map[string]any, out map[string]tomlLeaf) {
	if len(doc) == 0 && len(prefix) > 0 {
		out[tomlPathID(prefix)] = tomlLeaf{prefix, map[string]any{}}
		return
	}
	for key, value := range doc {
		path := appendPath(prefix, key)
		if nested, ok := value.(map[string]any); ok {
			flattenTomlTree(path, nested, out)
			continue
		}
		out[tomlPathID(path)] = tomlLeaf{path, value}
	}
}

func tomlTreeValue(doc map[string]any, path []string) (any, bool) {
	var value any = doc
	for _, seg := range path {
		table, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		if value, ok = table[seg]; !ok {
			return nil, false
		}
	}
	return value, true
}

func tomlPrefixOf(prefix, path []string) bool {
	if len(prefix) > len(path) {
		return false
	}
	for i := range prefix {
		if prefix[i] != path[i] {
			return false
		}
	}
	return true
}

// checkTomlRender compares the document before and after a render. Every
// path not written or deleted (nor a container of one) must have the same
// value in both; each written key must hold the written value and each
// deleted key must be gone. A document that could not be parsed before is
// only required to parse afterwards.
func checkTomlRender(before, after []byte, writes map[string]string, deletes []string) error {
	afterDoc, err := decodeTomlTree(after)
	if err != nil {
		return &TOMLWriteError{Invalid: err.Error()}
	}
	beforeDoc, err := decodeTomlTree(before)
	if err != nil {
		return nil
	}
	var touched [][]string
	for name := range writes {
		if name != opaqueKey {
			touched = append(touched, tomlKeySegments(name))
		}
	}
	for _, name := range deletes {
		if name != opaqueKey {
			touched = append(touched, tomlKeySegments(name))
		}
	}
	related := func(path []string) bool {
		for _, key := range touched {
			if tomlPrefixOf(key, path) || tomlPrefixOf(path, key) {
				return true
			}
		}
		return false
	}
	changed := untouchedTomlChanges(beforeDoc, afterDoc, related)
	unapplied := map[string]bool{}
	for _, name := range sortedKeys(writes) {
		if name == opaqueKey {
			continue
		}
		raw := writes[name]
		if tomlArrayRaw(raw) {
			key := tomlKeySegments(name)
			rawDoc, err := decodeTomlTree([]byte(raw))
			want, found := tomlTreeValue(rawDoc, key)
			got, ok := tomlTreeValue(afterDoc, key)
			if err != nil || !found || !ok || !reflect.DeepEqual(got, want) {
				unapplied[tomlPathText(key)] = true
			}
			continue
		}
		equals := tomlKeyDelimiter(raw, '=')
		if equals < 0 {
			continue
		}
		local := tomlKeySegments(normalizedTomlKey(raw[:equals]))
		rawDoc, err := decodeTomlTree([]byte(raw + "\n"))
		if err != nil {
			continue
		}
		want, ok := tomlTreeValue(rawDoc, local)
		if !ok {
			continue
		}
		key := tomlKeySegments(name)
		if got, ok := tomlTreeValue(afterDoc, key); !ok || !reflect.DeepEqual(got, want) {
			unapplied[tomlPathText(key)] = true
		}
	}
	for _, name := range deletes {
		if name == opaqueKey {
			continue
		}
		key := tomlKeySegments(name)
		rewritten := false
		for other := range writes {
			if other == opaqueKey {
				continue
			}
			if segs := tomlKeySegments(other); tomlPrefixOf(key, segs) || tomlPrefixOf(segs, key) {
				rewritten = true
				break
			}
		}
		if rewritten {
			continue
		}
		if _, ok := tomlTreeValue(afterDoc, key); ok {
			unapplied[tomlPathText(key)] = true
		}
	}
	if len(changed) == 0 && len(unapplied) == 0 {
		return nil
	}
	return &TOMLWriteError{Changed: limitedList(sortedKeys(changed), 10), Unapplied: limitedList(sortedKeys(unapplied), 10)}
}

func limitedList(items []string, limit int) []string {
	if len(items) <= limit {
		return items
	}
	return append(items[:limit:limit], fmt.Sprintf("and %d more", len(items)))
}

// untouchedTomlChanges lists the paths outside the touched ones whose value
// differs between two documents, or that exist in only one of them.
func untouchedTomlChanges(beforeDoc, afterDoc map[string]any, related func([]string) bool) map[string]bool {
	beforeLeaves := map[string]tomlLeaf{}
	afterLeaves := map[string]tomlLeaf{}
	flattenTomlTree(nil, beforeDoc, beforeLeaves)
	flattenTomlTree(nil, afterDoc, afterLeaves)
	changed := map[string]bool{}
	for id, leaf := range beforeLeaves {
		if related(leaf.path) {
			continue
		}
		if other, ok := afterLeaves[id]; !ok || !reflect.DeepEqual(leaf.value, other.value) {
			changed[tomlPathText(leaf.path)] = true
		}
	}
	for id, leaf := range afterLeaves {
		if related(leaf.path) {
			continue
		}
		if _, ok := beforeLeaves[id]; !ok {
			changed[tomlPathText(leaf.path)] = true
		}
	}
	return changed
}

// checkTomlEdit guards the TOML writes of switch edit: the result must parse,
// and nothing outside the touched keys (each with everything under it) may
// change.
func checkTomlEdit(before, after []byte, touched []string) error {
	afterDoc, err := decodeTomlTree(after)
	if err != nil {
		return &TOMLWriteError{Invalid: err.Error()}
	}
	beforeDoc, err := decodeTomlTree(before)
	if err != nil {
		return nil
	}
	var keys [][]string
	for _, name := range touched {
		if name != "" {
			keys = append(keys, tomlKeySegments(name))
		}
	}
	changed := untouchedTomlChanges(beforeDoc, afterDoc, func(path []string) bool {
		for _, key := range keys {
			if tomlPrefixOf(key, path) || tomlPrefixOf(path, key) {
				return true
			}
		}
		return false
	})
	if len(changed) == 0 {
		return nil
	}
	return &TOMLWriteError{Changed: limitedList(sortedKeys(changed), 10)}
}
