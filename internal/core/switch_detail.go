package core

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"acm/internal/cliout"
)

type accountDetail struct {
	Description string
	Login       string
	Account     string
	Endpoint    string
	Model       string
	KeySet      bool
	Credential  bool
	Current     string
}

// ConfigDetail is what 'acm config show' reports about one saved config.
// Secrets are never included; KeySet and Credentials only say whether one
// is present.
type ConfigDetail struct {
	Client      string
	Name        string
	Description string
	Login       string
	Identity    string
	Endpoint    string
	Model       string
	KeySet      bool
	Credentials bool
	Current     bool
}

func SwitchShow(home, client, name string) (string, error) {
	detail, err := SwitchShowDetail(home, client, name)
	if err != nil {
		return "", err
	}
	return FormatConfigDetail(detail), nil
}

// SwitchShowDetail reads one saved config. It does not wait for another acm
// process (IsBusy).
func SwitchShowDetail(home, client, name string) (ConfigDetail, error) {
	unlock, lockErr := lockSwitchClientNow(home, client)
	if lockErr != nil {
		return ConfigDetail{}, lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return ConfigDetail{}, unknownClient(client)
	}
	if err := ValidateScopedName("config", name); err != nil {
		return ConfigDetail{}, invalidConfigName(name)
	}
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return ConfigDetail{}, missingConfig(spec.id, name)
	}
	detail, err := readAccountDetail(spec.id, config.Dir)
	if err != nil {
		return ConfigDetail{}, err
	}
	return ConfigDetail{
		Client:      spec.id,
		Name:        name,
		Description: config.Description,
		Login:       RedactURLs(detail.Login),
		Identity:    RedactURLs(detail.Account),
		Endpoint:    displayEndpoint(detail.Endpoint),
		Model:       RedactURLs(detail.Model),
		KeySet:      detail.KeySet,
		Credentials: detail.Credential,
		Current:     stackCurrentName(home, spec.id) == name,
	}, nil
}

// FormatConfigDetail is the human form of a config detail.
func FormatConfigDetail(detail ConfigDetail) string {
	current := "no"
	if detail.Current {
		current = "yes"
	}
	return formatAccountDetail(detail.Client+"/"+detail.Name, accountDetail{
		Description: detail.Description,
		Login:       detail.Login,
		Account:     detail.Identity,
		Endpoint:    detail.Endpoint,
		Model:       detail.Model,
		KeySet:      detail.KeySet,
		Credential:  detail.Credentials,
		Current:     current,
	})
}

func formatAccountDetail(header string, detail accountDetail) string {
	var b strings.Builder
	fields := [][2]string{{"config", header}}
	if detail.Description != "" {
		fields = append(fields, [2]string{"description", RedactURLs(detail.Description)})
	}
	login := detail.Login
	if login == "" {
		login = "not set"
	}
	fields = append(fields, [2]string{"login", RedactURLs(login)})
	if detail.Account != "" {
		fields = append(fields, [2]string{"identity", RedactURLs(detail.Account)})
	}
	if detail.Endpoint != "" {
		fields = append(fields, [2]string{"endpoint", displayEndpoint(detail.Endpoint)})
	}
	if detail.Model != "" {
		fields = append(fields, [2]string{"model", RedactURLs(detail.Model)})
	}
	state := "not set"
	if detail.KeySet {
		state = "set"
	}
	fields = append(fields, [2]string{"key", state})
	if detail.Credential {
		fields = append(fields, [2]string{"credentials", "set"})
	}
	fields = append(fields, [2]string{"current", detail.Current})
	cliout.Record(&b, fields...)
	return strings.TrimSuffix(b.String(), "\n")
}

func readAccountDetail(client, dir string) (accountDetail, error) {
	switch client {
	case "codex":
		return readCodexDetail(dir)
	case "claude":
		return readClaudeDetail(dir)
	case "gemini":
		return readGeminiDetail(dir)
	case "grok":
		return readGrokDetail(dir)
	default:
		return accountDetail{}, unknownClient(client)
	}
}

func readCodexDetail(dir string) (accountDetail, error) {
	auth, _, err := readOptionalFile(filepath.Join(dir, "auth.json"))
	if err != nil {
		return accountDetail{}, err
	}
	config, _, err := readOptionalFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		return accountDetail{}, err
	}
	detail := accountDetail{Login: "not set"}
	if len(bytes.TrimSpace(auth)) > 0 {
		parsed, err := codexAuthDetail(filepath.Join(dir, "auth.json"), auth)
		if err != nil {
			return accountDetail{}, err
		}
		detail = parsed
	}
	detail.Model, _ = tomlBlockValue(config, "", "model")
	if doc, err := decodeTomlTree(config); err == nil {
		provider, _ := doc["model_provider"].(string)
		if provider != "" && provider != "openai" {
			value, _ := tomlTreeValue(doc, []string{"model_providers", provider, "base_url"})
			detail.Endpoint, _ = value.(string)
		}
		if detail.Endpoint == "" {
			detail.Endpoint, _ = doc["openai_base_url"].(string)
		}
	} else if provider, _ := tomlBlockValue(config, "", "model_provider"); provider != "" && provider != "openai" {
		// Keep the previous best-effort summary for malformed saved files.
		detail.Endpoint, _ = tomlBlockValue(config, "model_providers."+tomlKey(provider), "base_url")
	}
	return detail, nil
}

func codexAuthDetail(path string, data []byte) (accountDetail, error) {
	var doc map[string]any
	if err := decodeJSONNumbers(data, &doc); err != nil {
		return accountDetail{}, invalidJSONFile(path)
	}
	detail := accountDetail{Login: "not set"}
	mode, _ := doc["auth_mode"].(string)
	if key, _ := doc["OPENAI_API_KEY"].(string); strings.TrimSpace(key) != "" {
		detail.KeySet = true
	}
	if tokens, _ := doc["tokens"].(map[string]any); tokens != nil {
		for _, field := range []string{"refresh_token", "access_token", "id_token"} {
			if text, _ := tokens[field].(string); strings.TrimSpace(text) != "" {
				detail.Credential = true
			}
		}
		if email, _ := tokens["email"].(string); plainAccount(email) {
			detail.Account = email
		} else if id, _ := tokens["account_id"].(string); plainAccount(id) {
			detail.Account = id
		}
	}
	switch {
	case mode == "chatgpt" || (detail.Credential && !detail.KeySet):
		detail.Login = "chatgpt"
	case mode == "apikey" || detail.KeySet:
		detail.Login = "apikey"
	case mode != "":
		detail.Login = mode
	}
	return detail, nil
}

func readClaudeDetail(dir string) (accountDetail, error) {
	data, _, err := readOptionalFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return accountDetail{}, err
	}
	detail := accountDetail{Login: "not set"}
	if len(bytes.TrimSpace(data)) == 0 {
		return detail, nil
	}
	var doc map[string]any
	if err := decodeJSONNumbers(data, &doc); err != nil {
		return accountDetail{}, invalidJSONFile(filepath.Join(dir, "settings.json"))
	}
	if model, _ := doc["model"].(string); strings.TrimSpace(model) != "" {
		detail.Model = strings.TrimSpace(model)
	}
	env, _ := doc["env"].(map[string]any)
	for key, value := range env {
		text, _ := value.(string)
		if strings.TrimSpace(text) == "" {
			continue
		}
		switch key {
		case "ANTHROPIC_BASE_URL":
			detail.Endpoint = text
		case "ANTHROPIC_MODEL":
			if detail.Model == "" {
				detail.Model = text
			}
		case "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN":
			detail.KeySet = true
		default:
			if strings.HasPrefix(key, "CLAUDE_CODE_OAUTH") {
				detail.Credential = true
			}
		}
	}
	if detail.KeySet {
		detail.Login = "api"
	} else if detail.Credential {
		detail.Login = "oauth"
	}
	return detail, nil
}

func readGeminiDetail(dir string) (accountDetail, error) {
	settings, _, err := readOptionalFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return accountDetail{}, err
	}
	env, _, err := readOptionalFile(filepath.Join(dir, ".env"))
	if err != nil {
		return accountDetail{}, err
	}
	detail := accountDetail{Login: "not set"}
	selected := ""
	if len(bytes.TrimSpace(settings)) > 0 {
		var doc map[string]any
		if err := decodeJSONNumbers(settings, &doc); err != nil {
			return accountDetail{}, invalidJSONFile(filepath.Join(dir, "settings.json"))
		}
		if value, ok := geminiAuthValue(doc, "selectedType"); ok {
			selected, _ = value.(string)
		}
		if name, ok := geminiModelName(doc); ok {
			detail.Model = name
		}
	}
	if detail.Model == "" {
		detail.Model = strings.TrimSpace(dotEnvValue(env, "GEMINI_MODEL"))
	}
	detail.Endpoint = strings.TrimSpace(dotEnvValue(env, "GOOGLE_GEMINI_BASE_URL"))
	geminiKey := strings.TrimSpace(dotEnvValue(env, "GEMINI_API_KEY"))
	googleKey := strings.TrimSpace(dotEnvValue(env, "GOOGLE_API_KEY"))
	detail.KeySet = geminiKey != "" || googleKey != ""
	detail.Credential = regularFilePresent(filepath.Join(dir, "oauth_creds.json"))
	switch {
	case selected == "gemini-api-key" || detail.KeySet:
		detail.Login = "api"
	case detail.Credential || strings.Contains(strings.ToLower(selected), "oauth"):
		detail.Login = "oauth"
	case selected != "":
		detail.Login = selected
	}
	return detail, nil
}

func readGrokDetail(dir string) (accountDetail, error) {
	config, _, err := readOptionalFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		return accountDetail{}, err
	}
	auth, _, err := readOptionalFile(filepath.Join(dir, "auth.json"))
	if err != nil {
		return accountDetail{}, err
	}
	detail := accountDetail{Login: "not set"}
	detail.Model = grokModelName(config)
	if detail.Model != "" {
		table := existingModelTable(config, detail.Model)
		if table == "" {
			table = modelTableName(detail.Model)
		}
		detail.Endpoint, _ = tomlBlockValue(config, table, "base_url")
	}
	detail.KeySet = grokKeySet(config)
	if len(bytes.TrimSpace(auth)) > 0 {
		detail.Credential = true
		detail.Account = jsonAccountLabel(auth)
	}
	method, _ := tomlBlockValue(config, "auth", "preferred_method")
	switch {
	case detail.KeySet:
		detail.Login = "api"
	case detail.Credential:
		detail.Login = "oauth"
	case method == "api_key":
		detail.Login = "api"
	case method != "":
		detail.Login = method
	}
	return detail, nil
}

func descriptionOnlyLogin(login string) bool {
	return login == "chatgpt" || login == "oauth"
}

func plainAccount(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && !strings.ContainsAny(value, "\r\n") && !strings.Contains(value, "sk-")
}

func jsonAccountLabel(data []byte) string {
	var doc map[string]any
	if decodeJSONNumbers(data, &doc) != nil {
		return ""
	}
	for _, key := range []string{"email", "account_id"} {
		if text, _ := doc[key].(string); plainAccount(text) {
			return text
		}
	}
	if tokens, _ := doc["tokens"].(map[string]any); tokens != nil {
		for _, key := range []string{"email", "account_id"} {
			if text, _ := tokens[key].(string); plainAccount(text) {
				return text
			}
		}
	}
	return ""
}

func grokModelName(data []byte) string {
	if name, ok := tomlBlockValue(data, "models", "default"); ok && name != "" {
		return name
	}
	for _, block := range parseTomlBlocks(data) {
		if block.kind == "table" && strings.HasPrefix(block.name, "model.") {
			if value, ok := tomlBlockValue(data, block.name, "api_key"); ok && value != "" {
				return modelSuffix(block.name)
			}
		}
	}
	for _, block := range parseTomlBlocks(data) {
		if block.kind == "table" && strings.HasPrefix(block.name, "model.") {
			return modelSuffix(block.name)
		}
	}
	return ""
}

func grokKeySet(data []byte) bool {
	for _, block := range parseTomlBlocks(data) {
		if block.kind != "table" || !strings.HasPrefix(block.name, "model.") {
			continue
		}
		if value, ok := tomlBlockValue(data, block.name, "api_key"); ok && strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func modelTableName(model string) string {
	return "model." + tomlKey(model)
}

func existingModelTable(data []byte, model string) string {
	if model == "" {
		return ""
	}
	for _, block := range parseTomlBlocks(data) {
		if block.kind == "table" && strings.HasPrefix(block.name, "model.") && modelSuffix(block.name) == model {
			return block.name
		}
	}
	return ""
}

func modelSuffix(table string) string {
	suffix := strings.TrimPrefix(table, "model.")
	if strings.HasPrefix(suffix, `"`) {
		return tomlAssignedValue("k = " + suffix)
	}
	return suffix
}

func regularFilePresent(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func dotEnvValue(data []byte, key string) string {
	for _, line := range envPhysicalLines(string(data)) {
		name, value, ok := envAssignment(line)
		if !ok || name != key {
			continue
		}
		return tomlAssignedValue("k = " + value)
	}
	return ""
}

func tomlBlockValue(data []byte, table, key string) (string, bool) {
	for _, block := range parseTomlBlocks(data) {
		if table == "" {
			if block.kind == "key" && block.name == key {
				return tomlAssignedValue(strings.TrimSpace(block.raw)), true
			}
			continue
		}
		if block.kind != "table" || block.name != table {
			continue
		}
		for _, line := range strings.Split(block.raw, "\n") {
			trimmed := strings.TrimSpace(line)
			if isTomlAssignment(trimmed) && tomlAssignmentKey(trimmed) == key {
				return tomlAssignedValue(trimmed), true
			}
		}
	}
	return "", false
}

func tomlAssignedValue(line string) string {
	_, rest, ok := strings.Cut(line, "=")
	if !ok {
		return ""
	}
	value := strings.TrimSpace(rest)
	if value == "" {
		return ""
	}
	if value[0] != '"' {
		if i := strings.Index(value, " #"); i >= 0 {
			value = strings.TrimSpace(value[:i])
		}
		return value
	}
	var b strings.Builder
	for i := 1; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) {
			b.WriteByte(value[i+1])
			i++
			continue
		}
		if value[i] == '"' {
			return b.String()
		}
		b.WriteByte(value[i])
	}
	return strings.Trim(value, `"`)
}
