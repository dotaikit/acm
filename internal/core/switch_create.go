package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func SwitchCreate(home, client, name, description, endpoint, model, apiKey string) (string, error) {
	unlock, lockErr := lockSwitchClient(home, client)
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return "", unknownClient(client)
	}
	if err := ValidateScopedName("config", name); err != nil {
		return "", invalidConfigName(name)
	}
	if err := stackEnter(home, spec); err != nil {
		return "", err
	}
	endpoint = strings.TrimSpace(endpoint)
	model = strings.TrimSpace(model)
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" || strings.ContainsAny(apiKey, "\r\n\x00") {
		return "", fail(1, "the API key is empty or invalid", nothingChanged, "Run again and give the key on one line")
	}
	if err := validateCreateOptions(spec.id, endpoint, model); err != nil {
		return "", err
	}
	destDir := switchConfigDir(home, spec.id, name)
	if _, err := os.Stat(destDir); err == nil {
		return "", configExists(spec.id, name)
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	files, err := createdAccountFiles(spec.id, name, endpoint, model, apiKey)
	if err != nil {
		return "", err
	}
	if err := writeSwitchFiles(home, destDir, ".create-", description, sortedKeys(files), files); err != nil {
		return "", err
	}
	return fmt.Sprintf("created %s/%s\nRun 'acm config use %s %s' to use it.", spec.id, name, spec.id, name), nil
}

func validateCreateOptions(client, endpoint, model string) error {
	if err := ValidateSwitchEndpoint(endpoint, false); err != nil {
		return fail(1, err.Error(), nothingChanged, "Run again with an --endpoint URL such as https://relay.example/v1")
	}
	if model != "" && !validModelName(model) {
		return fail(1, fmt.Sprintf("the model name %q is invalid", model), nothingChanged, "Run again with a --model name without spaces or quotes")
	}
	switch client {
	case "grok":
		if model == "" {
			return fail(1, "creating a grok config needs a model", nothingChanged, "Run again with --model <name>")
		}
	}
	return nil
}

func ValidateSwitchEndpoint(endpoint string, required bool) error {
	if required && strings.TrimSpace(endpoint) == "" {
		return fmt.Errorf("the endpoint is empty or invalid")
	}
	if strings.ContainsAny(strings.Trim(endpoint, " \t"), " \t\r\n\"\x00") {
		return fmt.Errorf("the endpoint is invalid: it contains whitespace, a quote, or a NUL byte")
	}
	return nil
}

func createdAccountFiles(client, name, endpoint, model, apiKey string) (map[string][]byte, error) {
	switch client {
	case "codex":
		return createdCodexAccount(name, endpoint, model, apiKey)
	case "claude":
		return createdClaudeAccount(endpoint, model, apiKey)
	case "gemini":
		return createdGeminiAccount(endpoint, model, apiKey)
	case "grok":
		return createdGrokAccount(endpoint, model, apiKey)
	default:
		return nil, unknownClient(client)
	}
}

func createdCodexAccount(name, endpoint, model, apiKey string) (map[string][]byte, error) {
	auth, err := json.MarshalIndent(struct {
		Key  string `json:"OPENAI_API_KEY"`
		Mode string `json:"auth_mode"`
	}{Key: apiKey, Mode: "apikey"}, "", "  ")
	if err != nil {
		return nil, err
	}
	provider := "openai"
	var config strings.Builder
	if model != "" {
		fmt.Fprintf(&config, "model = %s\n", tomlString(model))
	}
	if endpoint != "" {
		provider = name
	}
	fmt.Fprintf(&config, "model_provider = %s\npreferred_auth_method = \"apikey\"\n", tomlString(provider))
	if endpoint != "" {
		config.WriteString("disable_response_storage = true\n")
	}
	if endpoint != "" {
		fmt.Fprintf(&config, "\n[model_providers.%s]\nname = %s\nbase_url = %s\nwire_api = \"responses\"\nrequires_openai_auth = true\n", tomlKey(name), tomlString(name), tomlString(endpoint))
	}
	toml := []byte(config.String())
	if err := checkCreatedToml(toml); err != nil {
		return nil, err
	}
	patch, err := json.MarshalIndent(extractCodexPatch(toml, DefaultOverlay(), ""), "", "  ")
	if err != nil {
		return nil, err
	}
	return map[string][]byte{
		"auth.json":   append(auth, '\n'),
		"config.toml": toml,
		"patch.json":  append(patch, '\n'),
	}, nil
}

func createdClaudeAccount(endpoint, model, apiKey string) (map[string][]byte, error) {
	env := map[string]string{}
	known := []string{
		"env.ANTHROPIC_API_KEY",
		"env.ANTHROPIC_AUTH_TOKEN",
		"env.ANTHROPIC_BASE_URL",
		"env.ANTHROPIC_MODEL",
		"env.ANTHROPIC_DEFAULT_OPUS_MODEL",
		"env.ANTHROPIC_DEFAULT_SONNET_MODEL",
		"env.ANTHROPIC_DEFAULT_HAIKU_MODEL",
		"model",
	}
	if endpoint == "" {
		env["ANTHROPIC_API_KEY"] = apiKey
	} else {
		env["ANTHROPIC_AUTH_TOKEN"] = apiKey
		env["ANTHROPIC_BASE_URL"] = endpoint
	}
	settings := map[string]any{"env": env}
	patch := AccountPatch{Env: env, KnownKeys: known, HasModel: true}
	if model != "" {
		env["ANTHROPIC_MODEL"] = model
		settings["model"] = model
		patch.Model = &model
		if endpoint != "" {
			env["ANTHROPIC_DEFAULT_OPUS_MODEL"] = model
			env["ANTHROPIC_DEFAULT_SONNET_MODEL"] = model
			env["ANTHROPIC_DEFAULT_HAIKU_MODEL"] = model
		}
	}
	encoded, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return nil, err
	}
	patchData, err := json.MarshalIndent(patch, "", "  ")
	if err != nil {
		return nil, err
	}
	return map[string][]byte{
		"settings.json": append(encoded, '\n'),
		"patch.json":    append(patchData, '\n'),
	}, nil
}

func createdGeminiAccount(endpoint, model, apiKey string) (map[string][]byte, error) {
	settingsDoc := map[string]any{
		"security": map[string]any{
			"auth": map[string]any{"selectedType": "gemini-api-key"},
		},
	}
	env := "GEMINI_API_KEY=" + tomlString(apiKey) + "\n"
	if model != "" {
		settingsDoc["model"] = map[string]any{"name": model}
		env += "GEMINI_MODEL=" + tomlString(model) + "\n"
	}
	if endpoint != "" {
		env += "GOOGLE_GEMINI_BASE_URL=" + tomlString(endpoint) + "\n"
	}
	settings, err := json.MarshalIndent(settingsDoc, "", "  ")
	if err != nil {
		return nil, err
	}
	return map[string][]byte{
		"settings.json": append(settings, '\n'),
		".env":          []byte(env),
	}, nil
}

func createdGrokAccount(endpoint, model, apiKey string) (map[string][]byte, error) {
	var config strings.Builder
	base := strings.TrimRight(endpoint, "/")
	if base != "" {
		fmt.Fprintf(&config, "[endpoints]\nmodels_base_url = %s\nmodels_list_url = %s\nxai_api_base_url = %s\ncli_chat_proxy_base_url = %s\n\n", tomlString(base), tomlString(endpointModelsURL(base)), tomlString(base), tomlString(base))
	}
	fmt.Fprintf(&config, "[auth]\npreferred_method = \"api_key\"\n\n[models]\ndefault = %s\nweb_search = %s\nimage_description = %s\n\n", tomlString(model), tomlString(model), tomlString(model))
	config.WriteString("[model." + tomlKey(model) + "]\n")
	fmt.Fprintf(&config, "model = %s\napi_key = %s\napi_backend = \"responses\"\n", tomlString(model), tomlString(apiKey))
	if base != "" {
		fmt.Fprintf(&config, "base_url = %s\n", tomlString(base))
	}
	toml := []byte(config.String())
	if err := checkCreatedToml(toml); err != nil {
		return nil, err
	}
	return map[string][]byte{"config.toml": toml}, nil
}

// checkCreatedToml refuses a generated config.toml that a TOML parser cannot
// read, so create never saves a config the client would reject.
func checkCreatedToml(data []byte) error {
	if _, err := decodeTomlTree(data); err != nil {
		return fail(1, "the generated config.toml does not parse ("+err.Error()+")", "The config was not saved", "Check the --endpoint and --model values, then retry")
	}
	return nil
}

func endpointModelsURL(base string) string {
	if strings.HasSuffix(base, "/models") {
		return base
	}
	return base + "/models"
}

func validModelName(model string) bool {
	return model != "" && !strings.ContainsAny(model, " \t\r\n\"'\\")
}

func tomlString(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}

func tomlKey(value string) string {
	if tomlBareKey(value) {
		return value
	}
	return tomlString(value)
}

func tomlBareKey(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func writeSwitchFiles(home, destDir, prefix, description string, order []string, files map[string][]byte) error {
	parent := filepath.Dir(destDir)
	if err := makeAcmDir(home, parent); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, prefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.Chmod(tmp, 0o700); err != nil {
		return err
	}
	for _, name := range order {
		data, present := files[name]
		if !present {
			continue
		}
		if err := replaceFileAtomic(filepath.Join(tmp, name), data, 0o600); err != nil {
			return err
		}
	}
	// Writing metadata last syncs the temporary directory for all files.
	if err := writeSwitchMeta(tmp, switchMeta{Description: description}); err != nil {
		return err
	}
	if err := syncSwitchDirChain(home, parent); err != nil {
		return err
	}
	if err := os.Rename(tmp, destDir); err != nil {
		return err
	}
	return syncSwitchParent(destDir)
}
