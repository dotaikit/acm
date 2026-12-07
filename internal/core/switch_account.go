package core

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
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

func readAccountFile(path string, jsonObject bool) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, accountAccessError(path)
	}
	if info.IsDir() {
		return nil, invalidAccountFile(path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, accountAccessError(path)
	}
	if jsonObject {
		if err := validateOptionalJSON(data); err != nil {
			return nil, invalidJSONFile(path)
		}
	}
	return data, nil
}

func validateOptionalJSON(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := requireJSONObject(data); err != nil {
		return invalidAccountJSON()
	}
	return nil
}

func invalidAccountJSON() error {
	return &SwitchFailure{Code: 1, Text: "error: the config file is not valid JSON"}
}

// invalidJSONFile names the broken file. JSON settings files cannot hold
// comments or trailing commas, so the message says what to look for.
func invalidJSONFile(path string) error {
	return &SwitchFailure{Code: 1, Text: "error: " + path + " is not valid JSON (no comments, trailing commas, or a BOM). Fix it and retry. Nothing was changed."}
}

func invalidAccountFile(path string) error {
	return &SwitchFailure{Code: 1, Text: "error: " + filepath.Base(path) + " is not a valid config file"}
}

func accountAccessError(path string) error {
	return &SwitchFailure{Code: 1, Text: "error: cannot read " + filepath.Base(path)}
}

func refuseNonRegular(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return &SwitchFailure{Code: 1, Text: "error: " + filepath.Base(path) + " is a symlink or not a regular file. Check what it is first."}
	}
	return nil
}
