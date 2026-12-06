package core

import (
	"strings"
)

var geminiAccountEnvKeys = []string{
	"GEMINI_API_KEY",
	"GEMINI_MODEL",
	"GOOGLE_API_KEY",
	"GOOGLE_GEMINI_BASE_URL",
	"GOOGLE_GENAI_USE_VERTEXAI",
	"GOOGLE_CLOUD_PROJECT",
	"GOOGLE_CLOUD_PROJECT_ID",
	"GOOGLE_CLOUD_LOCATION",
	"GOOGLE_APPLICATION_CREDENTIALS",
}

func geminiModelName(account map[string]any) (string, bool) {
	model, _ := account["model"].(map[string]any)
	name, _ := model["name"].(string)
	name = strings.TrimSpace(name)
	return name, name != ""
}

func geminiAuthValue(account map[string]any, key string) (any, bool) {
	security, _ := account["security"].(map[string]any)
	auth, _ := security["auth"].(map[string]any)
	value, ok := auth[key]
	return value, ok
}

func envAssignmentName(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", false
	}
	if rest, found := strings.CutPrefix(trimmed, "export"); found {
		if rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
			return "", false
		}
		trimmed = strings.TrimSpace(rest)
	}
	name, _, ok := strings.Cut(trimmed, "=")
	if !ok {
		return "", false
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, " \t") {
		return "", false
	}
	return name, true
}
