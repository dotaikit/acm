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
	name, _, ok := envAssignment(line)
	return name, ok
}

func envAssignment(line string) (name, value string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", "", false
	}
	if rest, found := strings.CutPrefix(trimmed, "export"); found && rest != "" && strings.ContainsRune(" \t", rune(rest[0])) {
		trimmed = strings.TrimSpace(rest)
	}
	i := strings.IndexAny(trimmed, "=:")
	if i <= 0 {
		return "", "", false
	}
	if trimmed[i] == ':' && (i+1 == len(trimmed) || !strings.ContainsRune(" \t", rune(trimmed[i+1]))) {
		return "", "", false
	}
	name = strings.TrimSpace(trimmed[:i])
	for _, ch := range name {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.ContainsRune("_-.", ch)) {
			return "", "", false
		}
	}
	return name, strings.TrimSpace(trimmed[i+1:]), true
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

// Validate whole documents before filtering keys or treating credentials as
// opaque bytes. An absent optional file is distinct from an empty JSON file.
func validateAccountFile(path string, data []byte) error {
	switch filepath.Base(path) {
	case "config.toml":
		if _, err := decodeTomlTree(data); err != nil {
			return fail(1, path+" is not valid TOML", nothingChanged, "Fix the file, then retry")
		}
		return validateTomlKeys(path, data)
	case "auth.json", "oauth_creds.json", "settings.json":
		if err := requireJSONObject(data); err != nil {
			return fail(1, path+" must contain one JSON object", nothingChanged, "Fix the file, then retry")
		}
	}
	return nil
}

func validateAccountDir(dir string, spec switchClientSpec) error {
	for _, file := range spec.files {
		if file == ".env" {
			continue
		}
		path := filepath.Join(dir, file)
		data, err := readAccountFile(path, false)
		if err != nil {
			return err
		}
		if data != nil {
			if err := validateAccountFile(path, data); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateOptionalJSON(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := requireJSONObject(data); err != nil {
		return err
	}
	return nil
}

// invalidJSONFile names the broken file. JSON settings files cannot hold
// comments or trailing commas, so the message says what to look for.
func invalidJSONFile(path string) error {
	return fail(1, path+" is not valid JSON (no comments, trailing commas, or a BOM)", nothingChanged, "Fix the file, then retry")
}

func invalidAccountFile(path string) error {
	return fail(1, path+" is not a regular file", nothingChanged, "Move it aside, then retry")
}

func accountAccessError(path string) error {
	return fail(1, "cannot read "+path, nothingChanged, "Check that the file is readable, then retry")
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
		return fail(1, path+" is a symlink or not a regular file", nothingChanged, "Check what it is, replace it with a regular file, then retry")
	}
	return nil
}
