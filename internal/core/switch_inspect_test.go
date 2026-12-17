package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectionClass(t *testing.T) {
	for _, tc := range []struct {
		client, file           string
		account, secret, other []string
	}{
		{"codex", "auth.json", nil, []string{"*"}, nil},
		{"codex", "config.toml",
			[]string{"openai_base_url", "chatgpt_base_url", "forced_chatgpt_workspace_id", "preferred_auth_method", "forced_login_method", "model_provider", selectedPrefix + "base_url", selectedPrefix + "requires_openai_auth"},
			[]string{selectedPrefix + "experimental_bearer_token", selectedPrefix + "http_headers", selectedPrefix + "http_headers.X-Custom", selectedPrefix + "env_key", selectedPrefix + "credentials.password"},
			[]string{"model", "model_reasoning_effort", selectedPrefix + "wire_api", "model_providers.extra.wire_api"}},
		{"codex", "config.toml",
			[]string{"model_providers.extra.base_url", "model_providers.extra.requires_openai_auth"},
			[]string{"model_providers.extra.experimental_bearer_token", "model_providers.extra.http_headers", "model_providers.extra.http_headers.X-Custom", "model_providers.extra.env_key", "model_providers.extra.credentials.password"},
			[]string{"model_providers.extra.name"}},
		{"claude", "settings.json",
			[]string{"env.ANTHROPIC_BASE_URL"},
			[]string{"env.ANTHROPIC_AUTH_TOKEN", "env.ANTHROPIC_API_KEY", "env.CLAUDE_CODE_OAUTH_TOKEN", "env.CLAUDE_CODE_OAUTH", "apiKeyHelper"},
			[]string{"env.ANTHROPIC_MODEL", "model"}},
		{"gemini", ".env", []string{"GOOGLE_GEMINI_BASE_URL", "GOOGLE_GENAI_USE_VERTEXAI"},
			[]string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS"}, []string{"GEMINI_MODEL"}},
		{"gemini", "settings.json", []string{"security.auth.selectedType", "security.auth.useExternal"}, nil, []string{"model.name"}},
		{"gemini", "oauth_creds.json", nil, []string{"*"}, nil},
		{"grok", "auth.json", nil, []string{"*"}, nil},
		{"grok", "config.toml", []string{"endpoints", "endpoints.models_list_url", "model.demo.base_url", "auth.preferred_method"},
			[]string{"model.demo.api_key", "api_key"}, []string{"models.default", "model.demo.model"}},
	} {
		check := func(keys []string, account, secret bool) {
			t.Helper()
			for _, key := range keys {
				a, s := inspectionClass(tc.client, tc.file, key)
				if a != account || s != secret {
					t.Errorf("%s %s %s: account=%t secret=%t, want %t %t", tc.client, tc.file, key, a, s, account, secret)
				}
			}
		}
		check(tc.account, true, false)
		check(tc.secret, true, true)
		check(tc.other, false, false)
	}
}

func TestInspectionExistingLock(t *testing.T) {
	home := t.TempDir()
	dir := switchAppliedDir(home, "claude")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	handle, acquired, err := tryLockFile(filepath.Join(dir, switchLockFile))
	if err != nil || !acquired {
		t.Fatalf("acquire: %v %v", acquired, err)
	}
	defer handle.Close()
	if _, err := InspectConfigBase(home, "claude"); !IsBusy(err) {
		t.Errorf("base: %v", err)
	}
	if _, err := InspectSavedConfig(home, "claude", "work"); !IsBusy(err) {
		t.Errorf("fields: %v", err)
	}
	if _, err := CompareSavedConfigs(home, "claude", "work", "relay", nil); !IsBusy(err) {
		t.Errorf("compare: %v", err)
	}
}
