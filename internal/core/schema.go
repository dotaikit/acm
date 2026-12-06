package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type SchemaSource struct {
	Kind      string    `json:"kind"`
	Location  string    `json:"location,omitempty"`
	FetchedAt time.Time `json:"fetchedAt,omitempty"`
	ETag      string    `json:"etag,omitempty"`
	Version   string    `json:"version,omitempty"`
	Error     string    `json:"error,omitempty"`
}

type SchemaRuntime struct {
	Get     func(url string) (body []byte, etag string, err error)
	Command func(line string) (string, error)
}

func SchemaUpdate(home, id string, runtime SchemaRuntime) (string, error) {
	if id != "" {
		line, err := updateOneSchema(home, id, runtime)
		return line, err
	}
	var lines []string
	var failed error
	for _, client := range []string{"codex", "claude", "gemini", "grok"} {
		line, err := updateOneSchema(home, client, runtime)
		if line != "" {
			lines = append(lines, line)
		}
		if err != nil {
			failed = errors.Join(failed, err)
		}
	}
	return strings.Join(lines, "\n"), failed
}

func SchemaImport(home, id, version string, data []byte) (string, error) {
	if !knownSchemaClient(id) {
		return "", &SwitchFailure{Code: 2, Text: "usage: acm schema import <codex|claude|gemini|grok> --file <path>"}
	}
	if !json.Valid(data) {
		return "", errors.New("schema file is not JSON")
	}
	if version == "" {
		version = schemaVersion(data)
	}
	if err := writeSchemaFile(home, id, version, data); err != nil {
		return "", err
	}
	source := SchemaSource{Kind: "file", Version: version, FetchedAt: time.Now().UTC()}
	if err := writeSchemaSource(home, id, source); err != nil {
		return "", err
	}
	return fmt.Sprintf("imported %s %s", id, version), nil
}

func SchemaSetSource(home, id, kind, location string) error {
	if !knownSchemaClient(id) || (kind != "url" && kind != "command") || location == "" {
		return &SwitchFailure{Code: 2, Text: "usage: acm schema source <id> --url <url> | --command <command>"}
	}
	current, _ := readSchemaSource(home, id)
	current.Kind = kind
	current.Location = location
	current.Error = ""
	return writeSchemaSource(home, id, current)
}

func SchemaShow(home, id string) (string, error) {
	source, err := readSchemaSource(home, id)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if source.Kind == "" {
		source = builtinSource(id)
	}
	encoded, err := json.MarshalIndent(source, "", "  ")
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func SchemaList(home string) (string, error) {
	var lines []string
	for _, id := range []string{"codex", "claude", "gemini", "grok"} {
		source, err := readSchemaSource(home, id)
		if err != nil {
			source = builtinSource(id)
		}
		version := source.Version
		if version == "" {
			version = "-"
		}
		lines = append(lines, fmt.Sprintf("%s\t%s\t%s", id, source.Kind, version))
	}
	return strings.Join(lines, "\n"), nil
}

func updateOneSchema(home, id string, runtime SchemaRuntime) (string, error) {
	if !knownSchemaClient(id) {
		return "", &SwitchFailure{Code: 2, Text: "usage: acm schema update [codex|claude|gemini|grok]"}
	}
	source, err := readSchemaSource(home, id)
	if err != nil {
		source = builtinSource(id)
	}
	if source.Kind == "file" {
		return id + "\tfile", nil
	}
	if source.Kind == "" {
		return "", fmt.Errorf("%s: no schema source is set", id)
	}
	now := time.Now().UTC()
	body, etag, err := fetchSchema(source, runtime)
	if err != nil {
		source.Error = err.Error()
		_ = writeSchemaSource(home, id, source)
		return "", fmt.Errorf("%s: %w", id, err)
	}
	version := schemaVersion(body)
	if err := writeSchemaFile(home, id, version, body); err != nil {
		return "", err
	}
	source.FetchedAt = now
	source.ETag = etag
	source.Version = version
	source.Error = ""
	if err := writeSchemaSource(home, id, source); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\t%s", id, version), nil
}

func fetchSchema(source SchemaSource, runtime SchemaRuntime) ([]byte, string, error) {
	switch source.Kind {
	case "builtin", "url":
		if runtime.Get == nil {
			return nil, "", errors.New("schema fetch is unavailable")
		}
		return runtime.Get(source.Location)
	case "command":
		if runtime.Command == nil {
			return nil, "", errors.New("schema command is unavailable")
		}
		text, err := runtime.Command(source.Location)
		if err != nil {
			return nil, "", err
		}
		body := []byte(text)
		if !json.Valid(body) {
			return nil, "", errors.New("command output is not JSON")
		}
		return body, "", nil
	default:
		return nil, "", fmt.Errorf("cannot fetch a %s source", source.Kind)
	}
}

func builtinSource(id string) SchemaSource {
	switch id {
	case "codex":
		return SchemaSource{Kind: "builtin", Location: "https://github.com/openai/codex/releases/latest/download/config-schema.json"}
	case "claude":
		return SchemaSource{Kind: "builtin", Location: "https://json.schemastore.org/claude-code-settings.json"}
	default:
		return SchemaSource{}
	}
}

func schemaVersion(data []byte) string {
	var doc map[string]any
	if json.Unmarshal(data, &doc) == nil {
		if version, ok := doc["version"].(string); ok && version != "" {
			return version
		}
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12]
}

func writeSchemaFile(home, id, version string, data []byte) error {
	return writePrivateFile(filepath.Join(home, ".acm", "schema", id, version+".json"), append(bytesTrim(data), '\n'))
}

func writeSchemaSource(home, id string, source SchemaSource) error {
	data, err := json.MarshalIndent(source, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(filepath.Join(home, ".acm", "schema", id, "source.json"), append(data, '\n'))
}

func readSchemaSource(home, id string) (SchemaSource, error) {
	data, err := os.ReadFile(filepath.Join(home, ".acm", "schema", id, "source.json"))
	if err != nil {
		return SchemaSource{}, err
	}
	var source SchemaSource
	if err := json.Unmarshal(data, &source); err != nil {
		return SchemaSource{}, err
	}
	return source, nil
}

func knownSchemaClient(id string) bool {
	switch id {
	case "codex", "claude", "gemini", "grok":
		return true
	default:
		return false
	}
}

func bytesTrim(data []byte) []byte {
	return []byte(strings.TrimSpace(string(data)))
}
