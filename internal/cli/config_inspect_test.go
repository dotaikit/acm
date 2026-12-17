package cli

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"acm/internal/core"
)

func inspectionTree(t *testing.T, home string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%q:%s:%d:%d:", path, info.Mode(), info.Size(), info.ModTime().UnixNano())
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			h.Write(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func inspectCLI(t *testing.T, home string, want int, args ...string) string {
	t.Helper()
	before := inspectionTree(t, home)
	code, out, diag := run3(t, home, false, "", args...)
	if inspectionTree(t, home) != before {
		t.Fatalf("%v changed the home tree", args)
	}
	if strings.Contains(out+diag, "private-value") {
		t.Fatalf("%v leaked a secret", args)
	}
	if code != want || (code == 0 && diag != "") {
		t.Fatalf("%v: got %d %q %q, want %d", args, code, out, diag, want)
	}
	if code != 0 {
		return diag
	}
	return out
}

func TestInspectionFieldsAndBase(t *testing.T) {
	home := t.TempDir()
	if got := inspectCLI(t, home, 1, "config", "show", "claude", "--base"); !strings.Contains(got, "no current config") {
		t.Fatal(got)
	}
	dir := filepath.Join(home, ".acm", "configs", "claude", "work")
	mustWriteFile(t, filepath.Join(dir, "settings.json"), `{"model":"demo","env":{"ANTHROPIC_BASE_URL":"https://relay.example/v1?private-value","ANTHROPIC_API_KEY":"private-value","CLAUDE_CODE_OAUTH":"private-value"},"theme":"light","hooks":{"ignored":"private-value"}}`, 0600)
	applied := filepath.Join(home, ".acm", "applied", "claude")
	mustWriteFile(t, filepath.Join(applied, "stack.json"), `{"name":"work","custom":["settings.json\u0000theme"],"covered":{"settings.json\u0000model":"\"before\"","settings.json\u0000env.ANTHROPIC_API_KEY":"\"private-value\"","settings.json\u0000theme":"\u0000"},"seen":{"settings.json\u0000model":"\"demo\""}}`, 0600)
	for _, base := range []bool{false, true} {
		args := []string{"config", "show", "claude", "work", "--fields"}
		if base {
			args = []string{"config", "show", "claude", "--base"}
		}
		text := inspectCLI(t, home, 0, args...)
		if !strings.Contains(text, "(set)") || !strings.Contains(text, "account") || strings.Contains(text, "hooks") {
			t.Fatal(text)
		}
		data := inspectCLI(t, home, 0, append(args, "-j")...)
		var out core.ConfigInspection
		if err := json.Unmarshal([]byte(data), &out); err != nil || out.Name != "work" || out.Client != "claude" || out.Base != base {
			t.Fatal(data, err)
		}
		fields := map[string]core.ConfigField{}
		for _, field := range out.Fields {
			fields[field.Key] = field
		}
		key := fields["env.ANTHROPIC_API_KEY"]
		if key.File != "settings.json" || key.Value != "(set)" || !key.Secret || !key.Account || fields["model"].Account {
			t.Fatal(data)
		}
		if base {
			if !strings.Contains(text, "Current config: work") || !strings.Contains(text, "(absent)") || len(fields) != 3 || fields["theme"].Value != "(absent)" || fields["model"].Value != "before" {
				t.Fatal(text, data)
			}
		} else if len(fields) != 5 || fields["theme"].Value != "light" || fields["model"].Value != "demo" || !fields["env.ANTHROPIC_BASE_URL"].Account {
			t.Fatal(data)
		}
	}
}

func TestInspectionCompare(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".acm", "configs", "codex")
	// An invalid live file must not affect saved-only inspections.
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "not TOML", 0600)
	for _, name := range []string{"work", "relay"} {
		mustWriteFile(t, filepath.Join(dir, name, "auth.json"), `{"tokens":{"account_id":"demo","access_token":"private-value"}}`, 0600)
		config := fmt.Sprintf(`model_provider = "%[1]s.v1"
model = "demo"
[model_providers."%[1]s.v1"]
name = "%[1]s.v1"
base_url = "https://%[1]s.example/v1"
experimental_bearer_token = "private-value-%[1]s"
http_headers = { X = "private-value" }
wire_api = "responses"
[model_providers.extra]
wire_api = "responses"
`, name)
		mustWriteFile(t, filepath.Join(dir, name, "config.toml"), config, 0600)
	}
	show := inspectCLI(t, home, 0, "config", "show", "codex", "work", "--fields")
	if strings.Count(show, "auth.json") != 1 || !strings.Contains(show, "(set) (demo)") || strings.Contains(show, "tokens") {
		t.Fatal(show)
	}
	inspectCLI(t, home, 0, "config", "show", "codex", "work", "--fields", "--json")
	args := []string{"config", "diff", "codex", "work", "relay"}
	text := inspectCLI(t, home, 0, args...)
	for _, want := range []string{"Account fields:", "Other fields:", "same", "differs", "model_providers.<selected>.base_url", "aligned apart from account fields"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q: %s", want, text)
		}
	}
	compare := func(extra ...string) core.ConfigComparison {
		t.Helper()
		data := inspectCLI(t, home, 0, append(append(args, "--json"), extra...)...)
		var out core.ConfigComparison
		if err := json.Unmarshal([]byte(data), &out); err != nil || out.Client != "codex" || out.A != "work" || out.B != "relay" || out.AccountFields == nil || out.OtherFields == nil {
			t.Fatal(data, err)
		}
		return out
	}
	result := compare()
	if !result.Aligned || len(result.OtherFields) != 0 || len(result.AccountFields) != 5 {
		t.Fatalf("%+v", result)
	}
	for _, row := range result.AccountFields {
		if row.Secret && (row.A != "(set)" || row.B != "(set)" || row.Same == strings.HasSuffix(row.Key, "bearer_token")) {
			t.Fatalf("%+v", row)
		}
	}
	path := filepath.Join(dir, "relay", "config.toml")
	updated := strings.Replace(string(mustReadCLI(t, path)), `model = "demo"`, "model = 'demo'\nmodel_reasoning_effort = 'high'", 1)
	updated = strings.Replace(updated, `[model_providers.extra]`, "[model_providers.other]", 1)
	mustWriteFile(t, path, updated, 0600)
	result = compare()
	if result.Aligned || len(result.OtherFields) != 3 || result.OtherFields[0].Key != "model_providers.extra.wire_api" || result.OtherFields[0].B != "(absent)" {
		t.Fatalf("%+v", result)
	}
	result = compare("--keep", "model_reasoning_effort", "--keep=model_providers.extra.wire_api", "--keep", "model_providers.other.wire_api")
	if !result.Aligned || len(result.OtherFields) != 0 || compare().Aligned {
		t.Fatalf("%+v", result)
	}
	for _, path := range []string{"model..missing", "unknown", "*", ""} {
		diag := inspectCLI(t, home, 2, append(args, "--keep", path)...)
		if !strings.Contains(diag, path) || !strings.Contains(diag, "--keep") {
			t.Fatal(diag)
		}
	}
	mustWriteFile(t, path, "model = [ private-value", 0600)
	inspectCLI(t, home, 1, args...)
}

func TestInspectionInlineProvider(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".acm", "configs", "codex")
	mustWriteFile(t, filepath.Join(dir, "work", "config.toml"), `model_provider = "work"
model_providers = { work = { wire_api = "one", http_headers = { X = "private-value" } } }
`, 0600)
	mustWriteFile(t, filepath.Join(dir, "relay", "config.toml"), `model_provider = "relay"
[model_providers.relay]
wire_api = "two"
http_headers = { X = "private-value" }
`, 0600)
	args := []string{"config", "diff", "codex", "work", "relay"}
	out := inspectCLI(t, home, 0, args...)
	if !strings.Contains(out, "model_providers.<selected>.wire_api") || strings.Contains(out, "aligned apart") {
		t.Fatal(out)
	}
	out = inspectCLI(t, home, 0, append(args, "--keep", "model_providers.<selected>.wire_api")...)
	if !strings.Contains(out, "aligned apart") || !strings.Contains(out, "same") {
		t.Fatal(out)
	}
}

func TestInspectionProviderOverlap(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".acm", "configs", "codex")
	work := `model_provider = "work"
[model_providers.work]
name = "Custom"
base_url = "https://work.example"
experimental_bearer_token = "private-value"
[model_providers."relay.v1"]
base_url = "https://extra.example"
requires_openai_auth = true
experimental_bearer_token = "private-value-extra"
http_headers = { X = "private-value" }
env_key = "private-value"
password = "private-value"
wire_api = "responses"
`
	mustWriteFile(t, filepath.Join(dir, "work", "config.toml"), work, 0600)
	mustWriteFile(t, filepath.Join(dir, "work", "auth.json"), `{"OPENAI_API_KEY":"private-value"}`, 0600)
	mustWriteFile(t, filepath.Join(dir, "relay", "config.toml"), `model_provider = "relay.v1"
[model_providers."relay.v1"]
name = "relay.v1"
base_url = "https://relay.example"
experimental_bearer_token = "private-value"
`, 0600)
	base := strings.Replace(work, "extra.example", "base.example", 1)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), base, 0600)
	if _, err := core.ApplySwitch(home, "codex", "work"); err != nil {
		t.Fatal(err)
	}
	const extra = `model_providers."relay.v1".`
	const selected = "model_providers.<selected>."
	credentials := map[string]string{
		"base_url": "https://extra.example", "requires_openai_auth": "true",
		"experimental_bearer_token": "(set)", "http_headers": "(set)", "env_key": "(set)", "password": "(set)",
	}
	for _, args := range [][]string{{"config", "show", "codex", "work", "--fields"}, {"config", "show", "codex", "--base"}} {
		data := inspectCLI(t, home, 0, append(args, "--json")...)
		var out core.ConfigInspection
		if err := json.Unmarshal([]byte(data), &out); err != nil {
			t.Fatal(err)
		}
		for key, value := range credentials {
			if args[3] == "--base" && key == "base_url" {
				value = "https://base.example"
			}
			want := core.ConfigField{File: "config.toml", Key: extra + key, Value: value, Account: true, Secret: value == "(set)"}
			if !slices.Contains(out.Fields, want) {
				t.Errorf("%v: missing %+v in %s", args, want, data)
			}
		}
	}
	for _, names := range [][2]string{{"work", "relay"}, {"relay", "work"}} {
		args := []string{"config", "diff", "codex", names[0], names[1]}
		data := inspectCLI(t, home, 0, append(args, "-j")...)
		var out core.ConfigComparison
		if err := json.Unmarshal([]byte(data), &out); err != nil {
			t.Fatal(err)
		}
		if out.Aligned || len(out.AccountFields) != len(credentials)+4 || len(out.OtherFields) != 2 {
			t.Fatal(data)
		}
		check := func(rows []core.ComparedField, key, workValue, relayValue string) {
			t.Helper()
			want := core.ComparedField{File: "config.toml", Key: key, A: workValue, B: relayValue, Secret: workValue == "(set)", Same: workValue == relayValue}
			if key == "*" {
				want.File = "auth.json"
			}
			if names[0] == "relay" {
				want.A, want.B = want.B, want.A
			}
			if !slices.Contains(rows, want) {
				t.Errorf("%v: missing %+v in %+v", args, want, rows)
			}
		}
		check(out.AccountFields, "*", "(set)", "(absent)")
		check(out.AccountFields, "model_provider", "work", "relay.v1")
		check(out.AccountFields, selected+"base_url", "https://work.example", "https://relay.example")
		check(out.AccountFields, selected+"experimental_bearer_token", "(set)", "(set)")
		for key, value := range credentials {
			check(out.AccountFields, extra+key, value, "(by role)")
		}
		check(out.OtherFields, extra+"wire_api", "responses", "(by role)")
		check(out.OtherFields, selected+"name", "Custom", "relay.v1")
	}

	text := inspectCLI(t, home, 0, "config", "diff", "codex", "work", "relay")
	lines := strings.Split(text, "\n")
	columns := []string{"File", "Key", "work", "relay", "Secret"}
	if len(lines) < 2 || !slices.Equal(strings.Fields(lines[1]), columns) || strings.Count(text, lines[1]) != 2 {
		t.Fatal(text)
	}
	for _, cells := range [][]string{
		{"auth.json", "*", "(set)", "(absent)", "differs"},
		{"config.toml", selected + "experimental_bearer_token", "(set)", "(set)", "same"},
		{"config.toml", extra + "password", "(set)", "(by role)", "differs"},
		{"config.toml", selected + "name", "Custom", "relay.v1"},
	} {
		index := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, cells[1]) })
		for column, cell := range cells {
			start := strings.Index(lines[1], columns[column])
			if index < 0 || start >= len(lines[index]) || !strings.HasPrefix(lines[index][start:], cell) {
				t.Errorf("expected %q under %q:\n%s", cell, columns[column], text)
			}
		}
	}
}

func TestInspectionInvalidAndPending(t *testing.T) {
	home := t.TempDir()
	for _, args := range []string{"show codex --fields", "show codex work --base", "show codex --base --fields", "show codex work --fields --fields", "diff codex work", "diff codex --keep model", "diff codex a b c", "diff codex a b --keep"} {
		got := inspectCLI(t, home, 2, strings.Fields("config "+args)...)
		if !strings.Contains(got, "Usage: acm config") {
			t.Fatal(got)
		}
	}
	inspectCLI(t, home, 1, "config", "diff", "gemini", "work", "relay")
	for _, name := range []string{"work", "relay"} {
		mustWriteFile(t, filepath.Join(home, ".acm", "configs", "gemini", name, ".env"), "GEMINI_API_KEY=private-value\n", 0600)
	}
	mustWriteFile(t, filepath.Join(home, ".acm", "applied", "gemini", "journal.json"), `{"files":{},"next":{"name":"relay"}}`, 0600)
	for _, args := range []string{"show gemini --base", "show gemini work --fields", "diff gemini work relay"} {
		if diag := inspectCLI(t, home, 1, strings.Fields("config "+args)...); !strings.Contains(diag, "acm config status gemini") {
			t.Fatal(diag)
		}
	}
}

func TestInspectionCompletionAndLegacy(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"work", "relay"} {
		mustWriteFile(t, filepath.Join(home, ".acm", "configs", "claude", name, "settings.json"), `{"model":"demo"}`, 0600)
	}
	for _, tc := range []struct{ args, want string }{
		{"show claude --b", "--base"}, {"show claude work --f", "--fields"},
		{"diff claude w", "work"}, {"diff claude work r", "relay"}, {"diff claude work relay --keep model --k", "--keep"},
	} {
		out := inspectCLI(t, home, 0, strings.Fields("__complete config "+tc.args)...)
		if !strings.Contains(out, tc.want) {
			t.Fatal(tc, out)
		}
	}
	if _, err := core.ApplySwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	text := inspectCLI(t, home, 0, "config", "show", "claude", "work")
	if strings.Join(strings.Fields(text), " ") != "Config: claude/work Login: not set Model: demo Key: not set Current: yes" {
		t.Fatal(text)
	}
	diff := inspectCLI(t, home, 0, "config", "diff", "claude")
	if !strings.Contains(diff, "No unsaved changes") {
		t.Fatal(diff)
	}
	for _, tc := range []struct{ args, want string }{
		{"show claude work", "key_set"}, {"diff claude", "config_changes"},
	} {
		data := inspectCLI(t, home, 0, strings.Fields("config "+tc.args+" -j")...)
		if !json.Valid([]byte(data)) || !strings.Contains(data, tc.want) || strings.Contains(data, "account_fields") {
			t.Fatal(data)
		}
	}
}
