package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

type SwitchEdit struct {
	Description *string
	Endpoint    *string
	Model       *string
	APIKey      *string
}

func (edit SwitchEdit) changesAccount() bool {
	return edit.Endpoint != nil || edit.Model != nil || edit.APIKey != nil
}

func ApplySwitchEdit(home, client, name string, edit SwitchEdit) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	if edit.Description == nil && !edit.changesAccount() {
		return "", fail(2, "nothing to change", nothingChanged, "Give at least one of --description, --endpoint, --model, or --api-key-stdin")
	}
	spec, ok := switchSpec(client)
	if !ok {
		return "", unknownClient(client)
	}
	if ValidateScopedName("config", name) != nil {
		return "", invalidConfigName(name)
	}
	if err := validateSwitchEdit(spec.id, edit); err != nil {
		return "", err
	}
	// Description-only edits skip stackStateForEdit. Finish any pending
	// rename before looking up the directory that holds meta.json.
	if !edit.changesAccount() {
		if err := settleStackJournal(home, spec); err != nil {
			return "", err
		}
	}
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return "", missingConfig(spec.id, name)
	}
	detail, err := readAccountDetail(spec.id, config.Dir)
	if err != nil {
		return "", err
	}
	if edit.changesAccount() && descriptionOnlyLogin(detail.Login) {
		return "", fail(1, "a provider login can only change its description", nothingChanged, "To use an API key, run 'acm config create "+spec.id+"'")
	}
	if err := makeAcmDir(home, config.Dir); err != nil {
		return "", err
	}
	if !edit.changesAccount() {
		if err := writeSwitchDescription(config, strings.TrimSpace(*edit.Description)); err != nil {
			return "", err
		}
		return fmt.Sprintf("updated %s/%s", spec.id, name), nil
	}
	state, err := stackStateForEdit(home, spec, name)
	if err != nil {
		return "", err
	}
	if state.Name == name {
		if err := refuseGrokRunning(home, spec); err != nil {
			return "", err
		}
	}
	before, err := stackConfigFields(config.Dir, spec, state.customSet())
	if err != nil {
		return "", err
	}
	backup, err := stackSnapshotConfig(config.Dir, spec)
	if err != nil {
		return "", err
	}
	if err := editSavedAccount(home, spec, config, edit, state.Name == name); err != nil {
		return "", err
	}
	if edit.Description != nil {
		if err := writeSwitchDescription(config, strings.TrimSpace(*edit.Description)); err != nil {
			return "", err
		}
	}
	text, err := stackEditCurrent(home, spec, config, state, before, false)
	if prompt, ok := IsSwitchPrompt(err); ok && prompt.Kind == "edit" {
		if restoreErr := stackRestoreConfig(config.Dir, backup); restoreErr != nil {
			return "", restoreErr
		}
	}
	return text, err
}

func ApplySwitchEditAdopt(home, client, name string, edit SwitchEdit) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return "", unknownClient(client)
	}
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return "", missingConfig(spec.id, name)
	}
	state, err := stackStateForEdit(home, spec, name)
	if err != nil {
		return "", err
	}
	if state.Name == name {
		if err := refuseGrokRunning(home, spec); err != nil {
			return "", err
		}
	}
	before, err := stackConfigFields(config.Dir, spec, state.customSet())
	if err != nil {
		return "", err
	}
	if err := makeAcmDir(home, config.Dir); err != nil {
		return "", err
	}
	if err := editSavedAccount(home, spec, config, edit, state.Name == name); err != nil {
		return "", err
	}
	if edit.Description != nil {
		if err := writeSwitchDescription(config, strings.TrimSpace(*edit.Description)); err != nil {
			return "", err
		}
	}
	return stackEditCurrent(home, spec, config, state, before, true)
}

func stackStateForEdit(home string, spec switchClientSpec, name string) (stackState, error) {
	if err := stackEnter(home, spec); err != nil {
		return stackState{}, err
	}
	client := spec.id
	state, err := loadStackState(home, client)
	if state.Name == name {
		return requireAppliedStack(home, client, name)
	}
	if state.Name == "" && (readBaselineName(home, client) == name || readActiveName(home, client) == name) {
		return stackState{}, noStackRecord()
	}
	if err != nil {
		return stackState{}, nil
	}
	return state, nil
}

// stackSnapshotConfig copies the draft files an edit may change, including
// the description and the account patch, so a cancelled edit leaves the
// directory as it was.
func stackSnapshotConfig(dir string, spec switchClientSpec) (map[string][]byte, error) {
	out := map[string][]byte{}
	for _, file := range append(append([]string{}, spec.files...), switchMetaFile, "patch.json") {
		data, err := readAccountFile(filepath.Join(dir, file), false)
		if err != nil {
			return nil, err
		}
		out[file] = append([]byte{}, data...)
	}
	return out, nil
}

func stackRestoreConfig(dir string, files map[string][]byte) error {
	for file, data := range files {
		if err := writeStackBytes(filepath.Join(dir, file), data); err != nil {
			return err
		}
	}
	return nil
}

func validateSwitchEdit(client string, edit SwitchEdit) error {
	if edit.Description != nil && strings.ContainsAny(*edit.Description, "\r\n\x00") {
		return fail(1, "the description cannot contain a line break", nothingChanged, "Run again with a one-line --description")
	}
	endpoint := ""
	if edit.Endpoint != nil {
		endpoint = strings.TrimSpace(*edit.Endpoint)
		if endpoint == "" || strings.ContainsAny(endpoint, "\r\n\x00") {
			return fail(1, "the endpoint is empty or invalid", nothingChanged, "Run again with an --endpoint URL such as https://relay.example/v1")
		}
		*edit.Endpoint = endpoint
	}
	model := ""
	if edit.Model != nil {
		model = strings.TrimSpace(*edit.Model)
		if model == "" || strings.ContainsAny(model, "\r\n\x00") {
			return fail(1, "the model is empty or invalid", nothingChanged, "Run again with a --model name without spaces or quotes")
		}
		*edit.Model = model
	}
	if edit.APIKey != nil {
		key := strings.TrimSpace(*edit.APIKey)
		if key == "" || strings.ContainsAny(key, "\r\n\x00") {
			return fail(1, "the API key is empty or invalid", nothingChanged, "Run again and give the key on one line")
		}
		*edit.APIKey = key
	}
	if edit.Endpoint != nil || edit.Model != nil {
		return validateCreateOptions(client, endpoint, model)
	}
	return nil
}

func writeSwitchDescription(config SwitchConfig, description string) error {
	meta, err := readSwitchMeta(filepath.Join(config.Dir, switchMetaFile))
	if err != nil {
		meta = switchMeta{}
	}
	meta.Description = description
	meta.Success = ""
	return writeSwitchMeta(config.Dir, meta)
}

func writeSwitchMeta(dir string, meta switchMeta) error {
	meta.Success = ""
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(filepath.Join(dir, switchMetaFile), append(data, '\n'))
}

func editSavedAccount(home string, spec switchClientSpec, config SwitchConfig, edit SwitchEdit, current bool) error {
	liveDir := ""
	if current {
		liveDir = filepath.Join(home, spec.liveDir)
	}
	switch spec.id {
	case "codex":
		return editCodexAccount(home, config, edit)
	case "claude":
		return editClaudeAccount(home, config, edit, liveDir)
	case "gemini":
		return editGeminiAccount(config, edit, liveDir)
	case "grok":
		return editGrokAccount(config, edit)
	default:
		return unknownClient(spec.id)
	}
}

func editCodexAccount(home string, config SwitchConfig, edit SwitchEdit) error {
	authPath := filepath.Join(config.Dir, "auth.json")
	configPath := filepath.Join(config.Dir, "config.toml")
	auth, _, err := readOptionalFile(authPath)
	if err != nil {
		return err
	}
	toml, _, err := readOptionalFile(configPath)
	if err != nil {
		return err
	}
	original := toml
	touched := []string{"model", "preferred_auth_method"}
	if edit.APIKey != nil {
		auth, err = setJSONStringField(authPath, auth, "OPENAI_API_KEY", *edit.APIKey)
		if err != nil {
			return err
		}
		var doc map[string]any
		if decodeJSONNumbers(auth, &doc) == nil {
			if _, ok := doc["auth_mode"]; !ok {
				auth, err = setJSONStringField(authPath, auth, "auth_mode", "apikey")
				if err != nil {
					return err
				}
			}
		}
	}
	if edit.Model != nil {
		toml = upsertTomlAssignment(toml, "", "model", tomlString(strings.TrimSpace(*edit.Model)))
	}
	if edit.Endpoint != nil {
		toml = setCodexEndpoint(toml, config.Name, strings.TrimSpace(*edit.Endpoint))
		provider, _ := tomlBlockValue(toml, "", "model_provider")
		touched = append(touched, "model_provider", "model_providers."+tomlKey(provider))
	}
	if edit.APIKey != nil {
		if _, ok := tomlBlockValue(toml, "", "preferred_auth_method"); !ok {
			toml = upsertTomlAssignment(toml, "", "preferred_auth_method", tomlString("apikey"))
		}
	}
	if err := checkTomlEdit(original, toml, touched); err != nil {
		return tomlWriteFailure(configPath, err)
	}
	if edit.APIKey != nil || len(bytes.TrimSpace(auth)) > 0 {
		if err := writePrivateFile(authPath, auth); err != nil {
			return err
		}
	}
	if err := writePrivateFile(configPath, toml); err != nil {
		return err
	}
	return refreshCodexPatch(home, config.Dir)
}

func setCodexEndpoint(data []byte, name, endpoint string) []byte {
	provider, _ := tomlBlockValue(data, "", "model_provider")
	if provider == "" || provider == "openai" {
		provider = name
		data = upsertTomlAssignment(data, "", "model_provider", tomlString(provider))
	}
	table := "model_providers." + tomlKey(provider)
	if _, ok := tomlBlockValue(data, table, "name"); !ok {
		data = upsertTomlAssignment(data, table, "name", tomlString(provider))
	}
	data = upsertTomlAssignment(data, table, "base_url", tomlString(endpoint))
	if _, ok := tomlBlockValue(data, table, "wire_api"); !ok {
		data = upsertTomlAssignment(data, table, "wire_api", tomlString("responses"))
	}
	if _, ok := tomlBlockValue(data, table, "requires_openai_auth"); !ok {
		data = upsertTomlAssignment(data, table, "requires_openai_auth", "true")
	}
	return data
}

// Check the active overlay before publishing the saved edit. The two
// files can have different base values at the same path.
func editSettings(path, liveDir string, data []byte, writes map[string]string, deletes []string) ([]byte, error) {
	if err := checkJSONShapes(path, data, writes, deletes); err != nil {
		return nil, err
	}
	if liveDir != "" {
		livePath := filepath.Join(liveDir, "settings.json")
		live, err := readAccountFile(livePath, true)
		if err != nil {
			return nil, err
		}
		if err := checkJSONShapes(livePath, live, writes, deletes); err != nil {
			return nil, err
		}
	}
	return renderJSONDoc(data, writes, deletes), nil
}

func editClaudeAccount(home string, config SwitchConfig, edit SwitchEdit, liveDir string) error {
	path := filepath.Join(config.Dir, "settings.json")
	data, _, err := readOptionalFile(path)
	if err != nil {
		return err
	}
	doc, _ := jsonObject(data)
	env, _ := doc["env"].(map[string]any)
	writes := map[string]string{}
	var deletes []string
	setEnv := func(name, value string) {
		writes["env."+name] = string(jsonEncodeString(value))
	}
	endpoint := jsonString(env, "ANTHROPIC_BASE_URL")
	if edit.Endpoint != nil {
		endpoint = strings.TrimSpace(*edit.Endpoint)
		setEnv("ANTHROPIC_BASE_URL", endpoint)
	}
	_, hasToken := env["ANTHROPIC_AUTH_TOKEN"]
	if endpoint != "" && (edit.APIKey != nil || jsonString(env, "ANTHROPIC_API_KEY") != "") {
		if !hasToken {
			setEnv("ANTHROPIC_AUTH_TOKEN", jsonString(env, "ANTHROPIC_API_KEY"))
		}
		deletes = append(deletes, "env.ANTHROPIC_API_KEY")
	}
	if edit.APIKey != nil {
		if endpoint != "" || hasToken {
			setEnv("ANTHROPIC_AUTH_TOKEN", *edit.APIKey)
		} else {
			setEnv("ANTHROPIC_API_KEY", *edit.APIKey)
		}
	}
	if edit.Model != nil {
		model := strings.TrimSpace(*edit.Model)
		writes["model"] = string(jsonEncodeString(model))
		setEnv("ANTHROPIC_MODEL", model)
		if endpoint != "" {
			setEnv("ANTHROPIC_DEFAULT_OPUS_MODEL", model)
			setEnv("ANTHROPIC_DEFAULT_SONNET_MODEL", model)
			setEnv("ANTHROPIC_DEFAULT_HAIKU_MODEL", model)
		}
	}
	encoded, err := editSettings(path, liveDir, data, writes, deletes)
	if err != nil {
		return err
	}
	if err := writePrivateFile(path, encoded); err != nil {
		return err
	}
	return refreshClaudePatch(home, config.Dir, encoded)
}

func editGeminiAccount(config SwitchConfig, edit SwitchEdit, liveDir string) error {
	if !edit.changesAccount() {
		return nil
	}
	settingsPath := filepath.Join(config.Dir, "settings.json")
	envPath := filepath.Join(config.Dir, ".env")
	settings, _, err := readOptionalFile(settingsPath)
	if err != nil {
		return err
	}
	env, _, err := readOptionalFile(envPath)
	if err != nil {
		return err
	}
	writes := map[string]string{}
	if edit.APIKey != nil {
		writes["security.auth.selectedType"] = string(jsonEncodeString("gemini-api-key"))
		env = replaceGeminiKey(env, *edit.APIKey)
	}
	if edit.Model != nil {
		writes["model.name"] = string(jsonEncodeString(*edit.Model))
		env = setDotEnvKey(env, "GEMINI_MODEL", *edit.Model)
	}
	if edit.Endpoint != nil {
		env = setDotEnvKey(env, "GOOGLE_GEMINI_BASE_URL", *edit.Endpoint)
	}
	if len(writes) > 0 {
		encoded, err := editSettings(settingsPath, liveDir, settings, writes, nil)
		if err != nil {
			return err
		}
		if err := writePrivateFile(settingsPath, encoded); err != nil {
			return err
		}
	}
	return writePrivateFile(envPath, env)
}

func replaceGeminiKey(data []byte, key string) []byte {
	hasGemini := strings.TrimSpace(dotEnvValue(data, "GEMINI_API_KEY")) != ""
	hasGoogle := strings.TrimSpace(dotEnvValue(data, "GOOGLE_API_KEY")) != ""
	if !hasGemini && !hasGoogle {
		return setDotEnvKey(data, "GEMINI_API_KEY", key)
	}
	if hasGemini {
		data = setDotEnvKey(data, "GEMINI_API_KEY", key)
	}
	if hasGoogle {
		data = setDotEnvKey(data, "GOOGLE_API_KEY", key)
	}
	return data
}

func editGrokAccount(config SwitchConfig, edit SwitchEdit) error {
	path := filepath.Join(config.Dir, "config.toml")
	data, _, err := readOptionalFile(path)
	if err != nil {
		return err
	}
	current := grokModelName(data)
	target := current
	if edit.Model != nil {
		target = strings.TrimSpace(*edit.Model)
	}
	if target == "" {
		return fail(1, "changing a grok key needs a model, and this config has none", nothingChanged, "Run again with --model <name>")
	}
	original := data
	oldTable := existingModelTable(data, current)
	newTable := modelTableName(target)
	touched := []string{oldTable, newTable, "auth.preferred_method", "models.default", "endpoints.models_base_url", "endpoints.models_list_url", "endpoints.xai_api_base_url", "endpoints.cli_chat_proxy_base_url"}
	if current != "" && current != target && oldTable != "" {
		data = renameTomlTable(data, oldTable, newTable)
	}
	data = upsertTomlAssignment(data, "auth", "preferred_method", tomlString("api_key"))
	data = upsertTomlAssignment(data, "models", "default", tomlString(target))
	data = upsertTomlAssignment(data, newTable, "model", tomlString(target))
	if edit.APIKey != nil {
		data = upsertTomlAssignment(data, newTable, "api_key", tomlString(*edit.APIKey))
	}
	if edit.Endpoint != nil {
		base := strings.TrimRight(strings.TrimSpace(*edit.Endpoint), "/")
		data = upsertTomlAssignment(data, newTable, "base_url", tomlString(base))
		data = upsertTomlAssignment(data, "endpoints", "models_base_url", tomlString(base))
		data = upsertTomlAssignment(data, "endpoints", "models_list_url", tomlString(endpointModelsURL(base)))
		data = upsertTomlAssignment(data, "endpoints", "xai_api_base_url", tomlString(base))
		data = upsertTomlAssignment(data, "endpoints", "cli_chat_proxy_base_url", tomlString(base))
	}
	if _, ok := tomlBlockValue(data, newTable, "api_backend"); !ok {
		data = upsertTomlAssignment(data, newTable, "api_backend", tomlString("responses"))
	}
	if err := checkTomlEdit(original, data, touched); err != nil {
		return tomlWriteFailure(path, err)
	}
	return writePrivateFile(path, data)
}

func refreshCodexPatch(home, dir string) error {
	data, _, err := readOptionalFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		return err
	}
	patch := extractCodexPatch(data, LoadOverlay(home), "")
	if old, ok := readPatch(dir); ok {
		patch.SchemaVersion = old.SchemaVersion
	}
	return writePatch(dir, patch)
}

func refreshClaudePatch(home, dir string, settings []byte) error {
	patch, err := extractClaudePatch(settings, LoadOverlay(home), "", nil)
	if err != nil {
		return err
	}
	keys := []string{"model", "apiKeyHelper", "env.ANTHROPIC_API_KEY", "env.ANTHROPIC_AUTH_TOKEN", "env.ANTHROPIC_BASE_URL"}
	if old, ok := readPatch(dir); ok {
		patch.SchemaVersion = old.SchemaVersion
		keys = append(old.KnownKeys, keys...)
	}
	patch.KnownKeys = unionStrings(patch.KnownKeys, keys)
	return writePatch(dir, patch)
}

func unionStrings(values []string, extra []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range append(values, extra...) {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func setJSONStringField(path string, data []byte, key, value string) ([]byte, error) {
	if len(bytes.TrimSpace(data)) > 0 && requireJSONObject(data) != nil {
		return nil, invalidJSONFile(path)
	}
	return renderJSONDoc(data, map[string]string{key: string(jsonEncodeString(value))}, nil), nil
}

func setDotEnvKey(data []byte, key, value string) []byte {
	line := key + "=" + tomlString(value)
	var out []string
	replaced := false
	for _, existing := range strings.Split(string(data), "\n") {
		name, ok := envAssignmentName(existing)
		if ok && name == key {
			if !replaced {
				out = append(out, line)
				replaced = true
			}
			continue
		}
		out = append(out, strings.TrimRight(existing, "\r"))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if !replaced {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, line)
	}
	return append([]byte(strings.Join(out, "\n")), '\n')
}

func upsertTomlAssignment(data []byte, table, key, rawValue string) []byte {
	assignment := key + " = " + rawValue + "\n"
	blocks := parseTomlBlocks(data)
	if table == "" {
		replaced := false
		for i, block := range blocks {
			if block.kind == "key" && block.name == key {
				blocks[i].raw = assignment
				replaced = true
			}
		}
		if !replaced {
			blocks = append(blocks, tomlBlock{kind: "key", name: key, raw: assignment})
		}
	} else {
		found := false
		for i, block := range blocks {
			if block.kind == "table" && block.name == table {
				blocks[i].raw = upsertRawAssignment(block.raw, key, assignment)
				found = true
			}
		}
		if !found {
			blocks = append(blocks, tomlBlock{kind: "table", name: table, raw: "[" + table + "]\n" + assignment})
		}
	}
	var b strings.Builder
	writeOrderedTomlBlocks(&b, blocks)
	return []byte(b.String())
}

func upsertRawAssignment(raw, key, assignment string) string {
	lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	replaced := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if isTomlAssignment(trimmed) && tomlAssignmentKey(trimmed) == key {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			lines[i] = indent + strings.TrimRight(assignment, "\n")
			replaced = true
			break
		}
	}
	if !replaced {
		lines = append(lines, strings.TrimRight(assignment, "\n"))
	}
	return strings.Join(lines, "\n") + "\n"
}

func renameTomlTable(data []byte, oldName, newName string) []byte {
	if oldName == "" || oldName == newName {
		return data
	}
	blocks := parseTomlBlocks(data)
	found := false
	for i, block := range blocks {
		if block.kind != "table" || block.name != oldName {
			continue
		}
		lines := strings.Split(strings.TrimRight(block.raw, "\n"), "\n")
		if len(lines) == 0 {
			lines = []string{"[" + newName + "]"}
		} else {
			lines[0] = "[" + newName + "]"
		}
		blocks[i].name = newName
		blocks[i].raw = strings.Join(lines, "\n") + "\n"
		found = true
	}
	if !found {
		return data
	}
	var b strings.Builder
	writeOrderedTomlBlocks(&b, blocks)
	return []byte(b.String())
}
