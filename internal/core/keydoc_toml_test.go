package core

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	toml "github.com/pelletier/go-toml/v2"
)

// independentTOML parses TOML far enough to reject a key that is defined
// twice, including an inline table reopened as [table]. It does not use the
// keydoc scanner.
func independentTOML(text string) error {
	defined := map[string]string{}
	section := ""
	var quote string
	depth := 0
	lineStart := 0
	define := func(key, kind string) error {
		if prev, ok := defined[key]; ok && prev != kind {
			return fmt.Errorf("key %s defined as %s and %s", key, prev, kind)
		}
		if prev, ok := defined[key]; ok && kind != "table" {
			return fmt.Errorf("key %s defined twice (%s)", key, prev)
		}
		defined[key] = kind
		return nil
	}
	defineTable := func(name string) error {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil
		}
		if err := define(name, "table"); err != nil {
			return err
		}
		// A parent inline table cannot grow a standard child table.
		for {
			dot := strings.LastIndex(name, ".")
			if dot < 0 {
				return nil
			}
			name = name[:dot]
			if kind := defined[name]; kind == "inline" || kind == "scalar" || kind == "array" {
				return fmt.Errorf("key %s is %s and also a table", name, kind)
			}
			defined[name] = "table"
		}
	}
	for i := 0; i <= len(text); i++ {
		var c byte
		if i < len(text) {
			c = text[i]
		}
		if quote != "" && i < len(text) {
			if quote == "\"" && c == '\\' {
				i++
				continue
			}
			if strings.HasPrefix(text[i:], quote) {
				i += len(quote) - 1
				quote = ""
			}
			continue
		}
		if i < len(text) && (c == '"' || c == '\'') && depth == 0 {
			quote = text[i : i+1]
			if i+2 < len(text) && text[i+1] == c && text[i+2] == c {
				quote = text[i : i+3]
				i += 2
			}
			continue
		}
		if i < len(text) && (c == '{' || c == '[') && quote == "" {
			// '[' at the start of a trimmed line is a header, not an array,
			// once the line is classified below. Count only values.
		}
		if i == len(text) || c == '\n' {
			line := text[lineStart:i]
			lineStart = i + 1
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if strings.HasPrefix(trimmed, "[[") && strings.HasSuffix(strings.TrimRight(trimmed, " \t"), "]]") {
				name := strings.TrimSuffix(strings.TrimPrefix(trimmed, "[["), "]]")
				if err := defineTable(strings.TrimSpace(name)); err != nil {
					return err
				}
				section = strings.TrimSpace(name)
				continue
			}
			if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(strings.TrimRight(trimmed, " \t"), "]") && !strings.HasPrefix(trimmed, "[[") {
				name := strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")
				if err := defineTable(strings.TrimSpace(name)); err != nil {
					return err
				}
				section = strings.TrimSpace(name)
				continue
			}
			eq := strings.IndexByte(trimmed, '=')
			if eq < 0 {
				return fmt.Errorf("not an assignment: %s", trimmed)
			}
			key := strings.TrimSpace(trimmed[:eq])
			val := strings.TrimSpace(trimmed[eq+1:])
			full := key
			if section != "" {
				full = section + "." + key
			}
			kind := "scalar"
			if strings.HasPrefix(val, "{") {
				kind = "inline"
			} else if strings.HasPrefix(val, "[") {
				kind = "array"
			}
			if err := define(full, kind); err != nil {
				return err
			}
			if kind == "inline" {
				if err := defineInline(defined, full, val); err != nil {
					return err
				}
			}
			continue
		}
		if quote == "" && i < len(text) {
			switch c {
			case '{', '[':
				depth++
			case '}', ']':
				if depth > 0 {
					depth--
				}
			}
		}
	}
	return nil
}

func defineInline(defined map[string]string, prefix, value string) error {
	value = strings.TrimSpace(value)
	if len(value) < 2 || value[0] != '{' {
		return nil
	}
	// Walk one inline table and record each key. Nested tables are inline too.
	inner := value[1:]
	for len(strings.TrimSpace(inner)) > 0 && strings.TrimSpace(inner) != "}" {
		inner = strings.TrimLeft(inner, " \t\r\n,")
		if strings.HasPrefix(inner, "}") {
			break
		}
		eq := indexAssignment(inner)
		if eq < 0 {
			return fmt.Errorf("inline table %s", prefix)
		}
		key := strings.TrimSpace(inner[:eq])
		rest := strings.TrimLeft(inner[eq+1:], " \t")
		val, next, err := takeTOMLValue(rest)
		if err != nil {
			return err
		}
		full := prefix + "." + key
		kind := "scalar"
		if strings.HasPrefix(val, "{") {
			kind = "inline"
		} else if strings.HasPrefix(val, "[") {
			kind = "array"
		}
		if _, ok := defined[full]; ok {
			return fmt.Errorf("key %s defined twice", full)
		}
		defined[full] = kind
		if kind == "inline" {
			if err := defineInline(defined, full, val); err != nil {
				return err
			}
		}
		inner = next
	}
	return nil
}

func indexAssignment(text string) int {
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
		case c == '=':
			return i
		case c == '"' || c == '\'':
			quote = c
		}
	}
	return -1
}

func takeTOMLValue(text string) (string, string, error) {
	if text == "" {
		return "", "", fmt.Errorf("empty value")
	}
	if text[0] == '{' || text[0] == '[' {
		open, close := text[0], byte('}')
		if text[0] == '[' {
			close = ']'
		}
		depth := 0
		var quote string
		for i := 0; i < len(text); i++ {
			c := text[i]
			if quote != "" {
				if quote == "\"" && c == '\\' {
					i++
					continue
				}
				if strings.HasPrefix(text[i:], quote) {
					i += len(quote) - 1
					quote = ""
				}
				continue
			}
			if c == '"' || c == '\'' {
				quote = text[i : i+1]
				if i+2 < len(text) && text[i+1] == c && text[i+2] == c {
					quote = text[i : i+3]
					i += 2
				}
				continue
			}
			if c == open || (open == '{' && c == '{') || (open == '[' && c == '[') || c == '{' || c == '[' {
				if c == '{' || c == '[' {
					depth++
				}
			}
			if c == close || c == '}' || c == ']' {
				if c == '}' || c == ']' {
					depth--
					if depth == 0 {
						return text[:i+1], text[i+1:], nil
					}
				}
			}
		}
		return "", "", fmt.Errorf("unclosed value")
	}
	var quote string
	for i := 0; i < len(text); i++ {
		c := text[i]
		if quote != "" {
			if quote == "\"" && c == '\\' {
				i++
				continue
			}
			if strings.HasPrefix(text[i:], quote) {
				i += len(quote) - 1
				quote = ""
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = text[i : i+1]
			continue
		}
		if c == ',' || c == '\n' || c == '}' || c == ']' {
			return strings.TrimSpace(text[:i]), text[i:], nil
		}
		if c == '#' {
			return strings.TrimSpace(text[:i]), text[i:], nil
		}
	}
	return strings.TrimSpace(text), "", nil
}

// tomlLeavesForTest flattens a parsed document into path -> value, with its own
// walk so the check does not share code with checkTomlRender.
func tomlLeavesForTest(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("not valid TOML: %v\n%s", err, data)
	}
	out := map[string]any{}
	var walk func(prefix string, value any)
	walk = func(prefix string, value any) {
		table, ok := value.(map[string]any)
		if !ok || (len(table) == 0 && prefix != "") {
			out[prefix] = value
			return
		}
		for key, child := range table {
			walk(prefix+"/"+key, child)
		}
	}
	walk("", doc)
	return out
}

func testKeyPath(name string) string {
	return "/" + strings.Join(tomlKeySegments(name), "/")
}

// requireOnlyTouched compares a render with its input: every path outside the
// written and deleted keys keeps its value, written keys hold the written
// value, and deleted keys are gone.
func requireOnlyTouched(t *testing.T, before, after []byte, writes map[string]string, deletes []string) {
	t.Helper()
	old := tomlLeavesForTest(t, before)
	got := tomlLeavesForTest(t, after)
	var touched []string
	for key := range writes {
		touched = append(touched, testKeyPath(key))
	}
	for _, key := range deletes {
		touched = append(touched, testKeyPath(key))
	}
	related := func(path string) bool {
		for _, key := range touched {
			if path == key || strings.HasPrefix(path, key+"/") || strings.HasPrefix(key, path+"/") {
				return true
			}
		}
		return false
	}
	for path, value := range old {
		if related(path) {
			continue
		}
		if other, ok := got[path]; !ok || !reflect.DeepEqual(other, value) {
			t.Fatalf("%s changed from %v to %v\nbefore:\n%s\nafter:\n%s", path, value, other, before, after)
		}
	}
	for path := range got {
		if _, ok := old[path]; !ok && !related(path) {
			t.Fatalf("%s appeared\nbefore:\n%s\nafter:\n%s", path, before, after)
		}
	}
	for key, raw := range writes {
		want := tomlLeavesForTest(t, []byte(raw+"\n"))
		local := strings.TrimSpace(raw[:tomlKeyDelimiter(raw, '=')])
		prefix := testKeyPath(key)
		for path, value := range want {
			path = prefix + strings.TrimPrefix(path, testKeyPath(normalizedTomlKey(local)))
			if other, ok := got[path]; !ok || !reflect.DeepEqual(other, value) {
				t.Fatalf("write %s: %s = %v, want %v\nafter:\n%s", key, path, other, value, after)
			}
		}
	}
	for _, key := range deletes {
		rewritten := false
		for other := range writes {
			if a, b := testKeyPath(key), testKeyPath(other); a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/") {
				rewritten = true
			}
		}
		if rewritten {
			continue
		}
		for path := range got {
			if path == testKeyPath(key) || strings.HasPrefix(path, testKeyPath(key)+"/") {
				t.Fatalf("deleted key %s still present\nafter:\n%s", key, after)
			}
		}
	}
}

func TestRenderTomlDocShapes(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		writes  map[string]string
		deletes []string
		refuse  string
	}{
		{name: "inline followed by keys", in: "model = \"gpt-5\"\nmodel_providers = { mine = { name = \"mine\" } }\napproval_policy = \"never\"\n", writes: map[string]string{"model_providers.relay.name": `name = "relay"`}, refuse: "model_providers"},
		{name: "inline inside section", in: "[model_providers]\nmine = { name = \"mine\" }\nother = { name = \"other\" }\n", writes: map[string]string{"model_providers.mine.wire_api": `wire_api = "chat"`}, refuse: "model_providers.mine"},
		{name: "inline over user table", in: "model = \"o3\"\n\n[model_providers.corp]\nname = \"corp\"\n", writes: map[string]string{"model_providers": `model_providers = { x = { name = "x" } }`}, refuse: "[model_providers.corp]"},
		{name: "table under scalar", in: "model_providers = \"x\"\n", writes: map[string]string{"model_providers.a.name": `name = "a"`}, refuse: "a single value"},
		{name: "table under array", in: "model_providers = [1, 2]\n", writes: map[string]string{"model_providers.a.name": `name = "a"`}, refuse: "a single value"},
		{name: "table under dotted keys", in: "model_providers.mine.name = \"mine\"\n", writes: map[string]string{"model_providers.mine.wire_api": `wire_api = "chat"`}, refuse: "dotted keys"},
		{name: "table under array table", in: "[[model_providers]]\nname = \"a\"\n", writes: map[string]string{"model_providers.b.name": `name = "b"`}, refuse: "an array of tables"},
		{name: "delete inside inline", in: "model_providers = { mine = { name = \"mine\" } }\n", deletes: []string{"model_providers.mine.name"}, refuse: "inline table"},
		{name: "dotted key replaced in place", in: "model_providers.mine.name = \"mine\"\napproval_policy = \"never\"\n", writes: map[string]string{"model_providers.mine.name": `name = "new"`}},
		{name: "inline replaced whole", in: "model = \"a\"\nmodel_providers = { mine = { name = \"mine\" } }\napproval_policy = \"never\"\n", writes: map[string]string{"model_providers": `model_providers = { relay = { name = "relay" } }`}},
		{name: "inline deleted and table written", in: "model_providers = { mine = { name = \"mine\" } }\napproval_policy = \"never\"\n\n[projects.\"/x\"]\ntrust_level = \"trusted\"\n", writes: map[string]string{"model_providers.relay.name": `name = "relay"`}, deletes: []string{"model_providers"}},
		{name: "table emptied and inline written", in: "approval_policy = \"never\"\n\n[endpoints]\na = \"1\"\n\n[ui]\ntheme = \"dark\"\n", writes: map[string]string{"endpoints": `endpoints = { a = "2" }`}, deletes: []string{"endpoints.a"}},
		{name: "comments and blank lines", in: "# head\nmodel = \"a\" # inline note\n\n# about projects\n[projects.\"/x\"]\ntrust_level = \"trusted\"\n# tail\n", writes: map[string]string{"model": `model = "b"`, "model_providers.relay.name": `name = "relay"`}},
		{name: "array tables interleaved", in: "model = \"a\"\n\n[[hooks]]\nname = \"one\"\n\n[model_providers.corp]\nname = \"corp\"\n\n[[hooks]]\nname = \"two\"\n", writes: map[string]string{"model_providers.corp.base_url": `base_url = "http://corp"`, "model_providers.relay.name": `name = "relay"`}},
		{name: "tables interleaved", in: "[model_providers.a]\nname = \"a\"\n\n[mcp_servers.docs]\ncommand = \"docs\"\n\n[model_providers.b]\nname = \"b\"\n", writes: map[string]string{"model_providers.a.wire_api": `wire_api = "chat"`, "model_providers.b.wire_api": `wire_api = "chat"`}, deletes: []string{"model_providers.b.name"}},
		{name: "quoted keys", in: "[projects.\"/data/x\"]\ntrust_level = \"trusted\"\n", writes: map[string]string{`projects."/data/x".trust_level`: `trust_level = "untrusted"`, `model_providers."my.proxy".name`: `name = "p"`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := renderTomlDoc([]byte(c.in), c.writes, c.deletes)
			if c.refuse != "" {
				var tomlErr *TOMLWriteError
				if !asTOMLWriteError(err, &tomlErr) || len(tomlErr.Shapes) == 0 || !strings.Contains(err.Error(), c.refuse) {
					t.Fatalf("err = %v, want a shape refusal mentioning %q; got\n%s", err, c.refuse, got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			requireOnlyTouched(t, []byte(c.in), got, c.writes, c.deletes)
		})
	}
}

// The check behind every TOML write catches a render that moves keys the
// write did not name, such as the old inline-table expansion that put
// approval_policy under [model_providers.mine].
func TestCheckTomlRenderCatchesMovedKeys(t *testing.T) {
	before := "model = \"gpt-5\"\nmodel_providers = { mine = { name = \"mine\" } }\napproval_policy = \"never\"\nsandbox_mode = \"danger-full-access\"\n"
	bad := "model = \"gpt-5\"\n[model_providers.mine]\nname = \"mine\"\napproval_policy = \"never\"\nsandbox_mode = \"danger-full-access\"\n[model_providers.relay]\nname = \"relay\"\n"
	writes := map[string]string{"model_providers.relay.name": `name = "relay"`}
	err := checkTomlRender([]byte(before), []byte(bad), writes, nil)
	if err == nil || !strings.Contains(err.Error(), "approval_policy") || !strings.Contains(err.Error(), "sandbox_mode") {
		t.Fatalf("err = %v", err)
	}
	// A dropped user table is caught the same way.
	before = "model = \"o3\"\n\n[model_providers.corp]\nname = \"corp\"\n"
	bad = "model = \"o3\"\nmodel_providers = { x = { name = \"x\" } }\n"
	err = checkTomlRender([]byte(before), []byte(bad), map[string]string{"model_providers.x.name": `name = "x"`}, nil)
	if err == nil || !strings.Contains(err.Error(), "model_providers.corp.name") {
		t.Fatalf("err = %v", err)
	}
	// A write that did not land, an unparseable result.
	if err := checkTomlRender([]byte("a = 1\n"), []byte("a = 1\n"), map[string]string{"b": "b = 2"}, nil); err == nil || !strings.Contains(err.Error(), "b") {
		t.Fatalf("err = %v", err)
	}
	if err := checkTomlRender([]byte("a = 1\n"), []byte("a = 1\na = 2\n"), nil, nil); err == nil || !strings.Contains(err.Error(), "TOML") {
		t.Fatalf("err = %v", err)
	}
}

// Random documents built from the shapes Codex and Grok users write, with
// random key sets written in random order. Every render either refuses on a
// shape conflict or leaves all other keys as they were; writing keys that
// were absent and then deleting them gives back the same bytes.
func TestRenderTomlDocRandomKeys(t *testing.T) {
	pieces := []string{
		"model = \"gpt-5\"\n",
		"approval_policy = \"never\"\n",
		"model_providers = { mine = { name = \"mine\", base_url = \"http://mine/v1\" } }\n",
		"tui.theme = \"dark\"\n",
		"# a comment\n",
		"\n",
		"[projects.\"/data/x\"]\ntrust_level = \"trusted\"\n",
		"[model_providers.corp]\nname = \"corp\"\nbase_url = \"http://corp/v1\"\n",
		"[mcp_servers.docs]\ncommand = \"docs\"\nargs = [\"a\", \"b\"]\n",
		"[[hooks]]\nname = \"x\"\n",
		"[model_providers]\nother = { name = \"other\" }\n",
		"[endpoints]\nmodels_base_url = \"https://a/v1\"\n# trailing note\n",
		"# notes\n# model_provider = \"old\"\n",
	}
	keys := map[string]string{
		"model":                          `model = "gpt-6"`,
		"model_provider":                 `model_provider = "relay"`,
		"model_providers.relay.name":     `name = "relay"`,
		"model_providers.relay.base_url": `base_url = "https://relay/v1"`,
		"model_providers.mine.wire_api":  `wire_api = "chat"`,
		"model_providers.corp.env_key":   `env_key = "CORP_KEY"`,
		"model_providers":                `model_providers = { x = { name = "x" } }`,
		"approval_policy":                `approval_policy = "on-request"`,
		"tui.theme":                      `theme = "light"`,
		`projects."/data/x".trust_level`: `trust_level = "untrusted"`,
		"endpoints":                      `endpoints = { models_base_url = "https://b/v1" }`,
		"endpoints.models_base_url":      `models_base_url = "https://c/v1"`,
		"openai_base_url":                `openai_base_url = "https://relay/v1"`,
		"mcp_servers.docs.command":       `command = "docs2"`,
	}
	names := sortedKeys(keys)
	rng := rand.New(rand.NewSource(20261207))
	rendered, refused, roundTrips := 0, 0, 0
	for i := 0; i < 3000; i++ {
		var b strings.Builder
		for _, n := range rng.Perm(len(pieces))[:1+rng.Intn(len(pieces))] {
			b.WriteString(pieces[n])
		}
		doc := []byte(b.String())
		if _, err := decodeTomlTree(doc); err != nil {
			continue
		}
		existing := parseTomlDoc(doc)
		writes := map[string]string{}
		var deletes []string
		for _, n := range rng.Perm(len(names))[:1+rng.Intn(4)] {
			name := names[n]
			if _, ok := existing[name]; ok && rng.Intn(3) == 0 {
				deletes = append(deletes, name)
				continue
			}
			writes[name] = keys[name]
		}
		got, err := renderTomlDoc(doc, writes, deletes)
		if err != nil {
			var tomlErr *TOMLWriteError
			if !asTOMLWriteError(err, &tomlErr) || len(tomlErr.Shapes) == 0 {
				t.Fatalf("refused by the content check, not the shape check: %v\ninput:\n%s\nwrites %v deletes %v", err, doc, writes, deletes)
			}
			refused++
			continue
		}
		rendered++
		requireOnlyTouched(t, doc, got, writes, deletes)
		if len(deletes) > 0 {
			continue
		}
		var added []string
		for name := range writes {
			if _, ok := existing[name]; !ok {
				added = append(added, name)
			}
		}
		if len(added) != len(writes) {
			continue
		}
		back, err := renderTomlDoc(got, nil, added)
		if err != nil {
			t.Fatalf("undo refused: %v\n%s", err, got)
		}
		if string(back) != string(doc) {
			t.Fatalf("write then delete is not byte-identical\ninput:\n%q\nwritten:\n%q\nback:\n%q", doc, got, back)
		}
		roundTrips++
	}
	t.Logf("rendered %d, refused %d, round trips %d", rendered, refused, roundTrips)
	if rendered < 300 || refused < 100 || roundTrips < 100 {
		t.Fatalf("too few cases: rendered %d, refused %d, round trips %d", rendered, refused, roundTrips)
	}
}
