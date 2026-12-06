package core

import (
	"encoding/json"
	"strings"
)

type AccountPatch struct {
	SchemaVersion   string            `json:"schemaVersion,omitempty"`
	KnownKeys       []string          `json:"knownKeys,omitempty"`
	Model           *string           `json:"model,omitempty"`
	APIKeyHelper    *string           `json:"apiKeyHelper,omitempty"`
	Env             map[string]string `json:"env,omitempty"`
	Toml            string            `json:"toml,omitempty"`
	HasModel        bool              `json:"hasModel,omitempty"`
	HasAPIKeyHelper bool              `json:"hasApiKeyHelper,omitempty"`
}

func extractClaudePatch(data []byte, overlay SchemaOverlay, schemaVersion string, known []string) (AccountPatch, error) {
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return AccountPatch{}, err
	}
	patch := AccountPatch{SchemaVersion: schemaVersion, KnownKeys: known, Env: map[string]string{}}
	if overlay.claudeAccount("model") {
		if value, ok := doc["model"].(string); ok {
			patch.Model = &value
			patch.HasModel = true
		}
	}
	if helper, ok := doc["apiKeyHelper"].(string); ok && strings.TrimSpace(helper) != "" {
		patch.APIKeyHelper = &helper
		patch.HasAPIKeyHelper = true
	}
	env, _ := doc["env"].(map[string]any)
	for key, value := range env {
		if !overlay.accountEnv(key) {
			continue
		}
		text, ok := value.(string)
		if ok {
			patch.Env[key] = text
		}
	}
	if patch.KnownKeys == nil {
		patch.KnownKeys = claudeKnownKeys(patch, overlay)
	}
	return patch, nil
}

func claudeKnownKeys(patch AccountPatch, overlay SchemaOverlay) []string {
	keys := []string{}
	if overlay.claudeAccount("model") {
		keys = append(keys, "model")
	}
	keys = append(keys, "apiKeyHelper")
	for key := range patch.Env {
		keys = append(keys, "env."+key)
	}
	return keys
}

func extractCodexPatch(data []byte, overlay SchemaOverlay, schemaVersion string) AccountPatch {
	var raw strings.Builder
	var known []string
	for _, block := range parseTomlBlocks(data) {
		if overlay.codexFrameworkName(block.name) || strings.TrimSpace(block.raw) == "" {
			continue
		}
		writeTomlBlock(&raw, block.raw)
		known = append(known, block.name)
	}
	return AccountPatch{SchemaVersion: schemaVersion, KnownKeys: known, Toml: raw.String()}
}

func writeOrderedTomlBlocks(out *strings.Builder, blocks []tomlBlock) {
	var keys, tables []tomlBlock
	for _, block := range blocks {
		if block.kind == "table" {
			tables = append(tables, block)
			continue
		}
		keys = append(keys, block)
	}
	for _, block := range append(keys, tables...) {
		writeTomlBlock(out, block.raw)
	}
}
