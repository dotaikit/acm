package core

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

// The inspection results contain display values only, never saved bytes.
type ConfigInspection struct {
	Client string        `json:"client"`
	Name   string        `json:"name"`
	Base   bool          `json:"base"`
	Fields []ConfigField `json:"fields"`
}

type ConfigField struct {
	File    string `json:"file"`
	Key     string `json:"key"`
	Value   string `json:"value"`
	Account bool   `json:"account"`
	Secret  bool   `json:"secret"`
}

// Unlike stackEnter, inspection must not settle journals, refresh credentials,
// migrate records or even create the applied directory on a first read.
func beginInspection(home, client string, names ...string) (switchClientSpec, func(), error) {
	spec, ok := switchSpec(client)
	if !ok {
		return spec, nil, unknownClient(client)
	}
	for _, name := range names {
		if ValidateScopedName("config", name) != nil {
			return spec, nil, invalidConfigName(name)
		}
	}
	unlock := func() {}
	path := filepath.Join(switchAppliedDir(home, client), switchLockFile)
	lock, acquired, err := openLockFile(path, false)
	if err == nil {
		if !acquired {
			return spec, nil, switchBusy(client)
		}
		unlock = func() { _ = lock.Close() }
	} else if !errors.Is(err, os.ErrNotExist) {
		return spec, nil, accountAccessError(path)
	}
	if _, err := readStackJournal(home, client); !errors.Is(err, os.ErrNotExist) {
		unlock()
		if err == nil {
			err = fail(1, "recovery is pending for "+client, nothingChanged, "Run 'acm config status "+client+"' first")
		}
		return spec, nil, err
	}
	return spec, unlock, nil
}

func inspectionCustomFields(home, client string) (map[string]bool, error) {
	fields, err := CompletionCustomFields(home, client)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, noStackRecord()
	}
	custom := make(map[string]bool, len(fields))
	for _, field := range fields {
		custom[accountKeyID(field.File, field.Key)] = true
	}
	return custom, nil
}

func savedInspectionFields(home string, spec switchClientSpec, name string, custom map[string]bool) (map[string]string, error) {
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return nil, missingConfig(spec.id, name)
	}
	if err := validateAccountDir(config.Dir, spec); err != nil {
		return nil, err
	}
	fields, err := stackConfigFields(config.Dir, spec, custom)
	if err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		found := false
		for _, file := range spec.files {
			if regularFilePresent(filepath.Join(config.Dir, file)) {
				found = true
				break
			}
		}
		if !found {
			return nil, fail(1, spec.id+"/"+name+" holds no account files", nothingChanged, "Import the config again with 'acm config import'")
		}
	}
	if spec.id == "codex" {
		expandProviderTables(fields)
	}
	return fields, nil
}

// An inline provider table is one assignment to the overlay, but may
// contain both account and ordinary settings. Project its immediate keys
// through the same TOML keydoc representation as a standard table.
func expandProviderTables(fields map[string]string) {
	for depth := 1; depth <= 2; depth++ {
		for id, raw := range fields {
			key := keyOf(id)
			if key != "model_providers" && !strings.HasPrefix(key, "model_providers.") {
				continue
			}
			if len(tomlKeySegments(key)) != depth || raw == deletedAccountKey {
				continue
			}
			entry, _ := tomlEntryValue(raw)
			table, ok := entry.(map[string]any)
			if !ok || len(table) == 0 {
				continue
			}
			var buf bytes.Buffer
			if err := toml.NewEncoder(&buf).SetTablesInline(true).Encode(table); err != nil {
				continue
			}
			delete(fields, id)
			for child, value := range parseTomlDoc(buf.Bytes()) {
				fields[accountKeyID("config.toml", key+"."+child)] = value
			}
		}
	}
}

func InspectSavedConfig(home, client, name string) (ConfigInspection, error) {
	spec, unlock, err := beginInspection(home, client, name)
	if err != nil {
		return ConfigInspection{}, err
	}
	defer unlock()
	custom, err := inspectionCustomFields(home, client)
	if err != nil {
		return ConfigInspection{}, err
	}
	fields, err := savedInspectionFields(home, spec, name, custom)
	if err != nil {
		return ConfigInspection{}, err
	}
	return inspectFields(client, name, false, fields), nil
}

func InspectConfigBase(home, client string) (ConfigInspection, error) {
	_, unlock, err := beginInspection(home, client)
	if err != nil {
		return ConfigInspection{}, err
	}
	defer unlock()
	state, err := loadStackState(home, client)
	if errors.Is(err, os.ErrNotExist) || (err == nil && state.Name == "") {
		return ConfigInspection{}, errNoSelectedSwitchConfig
	}
	if err != nil || ValidateScopedName("config", state.Name) != nil {
		return ConfigInspection{}, noStackRecord()
	}
	if client == "codex" {
		expandProviderTables(state.Covered)
	}
	return inspectFields(client, state.Name, true, state.Covered), nil
}

// Classification is narrower than tracking: e.g. a model is tracked but
// should normally match across accounts. Masking is independent of alignment.
func inspectionClass(client, file, key string) (account, secret bool) {
	if key == stackWholeKey {
		return stackWholeFile(client, file), true
	}
	secret = secretAccountKey(key)
	var parts []string
	if file == "config.toml" {
		parts = tomlKeySegments(key)
	} else {
		parts = jsonPathSegments(key)
	}
	for _, part := range parts {
		folded := strings.ReplaceAll(strings.ToLower(part), "-", "_")
		if secretAccountKey(folded) || folded == "headers" || strings.HasSuffix(folded, "_headers") {
			secret = true
		}
	}
	switch client {
	case "codex":
		switch key {
		case "openai_base_url", "chatgpt_base_url", "forced_chatgpt_workspace_id", "preferred_auth_method", "forced_login_method", "model_provider":
			account = true
		}
		if len(parts) >= 3 && parts[0] == "model_providers" {
			account = secret || parts[2] == "base_url" || parts[2] == "requires_openai_auth"
		}
	case "claude":
		if key == "apiKeyHelper" || strings.HasPrefix(key, "env.CLAUDE_CODE_OAUTH") {
			return true, true
		}
		account = key == "env.ANTHROPIC_BASE_URL" || (strings.HasPrefix(key, "env.ANTHROPIC_") && secret)
	case "gemini":
		if file == ".env" {
			account = secret || key == "GOOGLE_GEMINI_BASE_URL" || key == "GOOGLE_GENAI_USE_VERTEXAI"
		} else {
			account = key == "security.auth.selectedType" || key == "security.auth.useExternal"
		}
	case "grok":
		last := parts[len(parts)-1]
		modelURL := (parts[0] == "model" || parts[0] == "models") && (last == "url" || strings.HasSuffix(last, "_url"))
		account = parts[0] == "endpoints" || modelURL || secret || key == "auth.preferred_method"
	}
	return account, secret
}

func inspectFields(client, name string, base bool, fields map[string]string) ConfigInspection {
	out := ConfigInspection{Client: client, Name: name, Base: base, Fields: make([]ConfigField, 0, len(fields))}
	for _, id := range sortedKeys(fields) {
		file, key, raw := fileOf(id), keyOf(id), fields[id]
		account, secret := inspectionClass(client, file, key)
		value := inspectionValue(file, key, raw, secret)
		if stackWholeFile(client, file) && raw != deletedAccountKey {
			if label := jsonAccountLabel([]byte(raw)); label != "" {
				value += fmt.Sprintf(" (%s)", RedactURLs(label))
			}
		}
		out.Fields = append(out.Fields, ConfigField{file, RedactURLs(key), value, account, secret})
	}
	return out
}

func inspectionValue(file, key, raw string, secret bool) string {
	switch {
	case raw == deletedAccountKey:
		return "(absent)"
	case secret:
		return "(set)"
	default:
		return accountDisplayValue(file, key, raw)
	}
}
