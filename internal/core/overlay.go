package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

type SchemaOverlay struct {
	ClaudeFramework []string `json:"claudeFramework"`
	CodexFramework  []string `json:"codexFramework"`
	ClaudeEnvPrefix []string `json:"claudeEnvPrefix"`
	CodexAccount    []string `json:"codexAccount"`
	ClaudeAccount   []string `json:"claudeAccount"`
}

func DefaultOverlay() SchemaOverlay {
	return SchemaOverlay{
		ClaudeFramework: []string{"permissions", "hooks"},
		CodexFramework:  []string{"approval_policy", "sandbox_mode", "sandbox_workspace_write", "projects"},
		ClaudeEnvPrefix: []string{"ANTHROPIC_", "CLAUDE_CODE_OAUTH"},
		CodexAccount:    []string{"model", "model_provider", "model_providers"},
		ClaudeAccount:   []string{"model"},
	}
}

func LoadOverlay(home string) SchemaOverlay {
	data, err := os.ReadFile(filepath.Join(home, ".acm", "schema", "overlay.json"))
	if err != nil {
		return DefaultOverlay()
	}
	overlay := DefaultOverlay()
	if json.Unmarshal(data, &overlay) != nil {
		return DefaultOverlay()
	}
	return overlay
}

func (o SchemaOverlay) claudeAccount(key string) bool {
	return containsString(o.ClaudeAccount, key)
}

func (o SchemaOverlay) accountEnv(key string) bool {
	for _, prefix := range o.ClaudeEnvPrefix {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

func (o SchemaOverlay) codexFrameworkName(name string) bool {
	for _, key := range o.CodexFramework {
		if name == key || strings.HasPrefix(name, key+".") {
			return true
		}
	}
	return false
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
