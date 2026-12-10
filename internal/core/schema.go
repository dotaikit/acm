package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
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

const SchemaSizeLimit = 16 << 20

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
		return "", unknownClient(id)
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
	if !knownSchemaClient(id) {
		return unknownClient(id)
	}
	if kind != "url" && kind != "command" {
		return fail(2, fmt.Sprintf("unknown schema source kind %q", kind), nothingChanged, "Use --url or --command")
	}
	if strings.TrimSpace(location) == "" {
		return fail(2, "the schema "+kind+" is empty", nothingChanged, "Run again with a non-empty --"+kind)
	}
	if kind == "url" {
		if err := ValidateSchemaSourceURL(location); err != nil {
			return err
		}
	}
	current, _ := readSchemaSource(home, id)
	current.Kind = kind
	current.Location = location
	current.Error = ""
	return writeSchemaSource(home, id, current)
}

// ClientSchema is a client's schema source as stored, or the built-in
// source when none is stored.
type ClientSchema struct {
	Client string
	Source SchemaSource
}

// SchemaOf reads one client's schema source.
func SchemaOf(home, id string) (ClientSchema, error) {
	if !knownSchemaClient(id) {
		return ClientSchema{}, unknownClient(id)
	}
	source, err := readSchemaSource(home, id)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ClientSchema{}, err
	}
	if source.Kind == "" {
		source = builtinSource(id)
	}
	return ClientSchema{Client: id, Source: publicSchemaSource(source)}, nil
}

// SchemaShow is the human form of one client's schema source.
func SchemaShow(home, id string) (string, error) {
	schema, err := SchemaOf(home, id)
	if err != nil {
		return "", err
	}
	source := schema.Source
	lines := []string{"client: " + id, "kind: " + source.Kind}
	if source.Location != "" {
		lines = append(lines, "location: "+source.Location)
	}
	version := source.Version
	if version == "" {
		version = "-"
	}
	lines = append(lines, "version: "+version)
	if !source.FetchedAt.IsZero() {
		lines = append(lines, "fetched: "+source.FetchedAt.UTC().Format(time.RFC3339))
	}
	if source.Error != "" {
		lines = append(lines, "last error: "+source.Error)
	}
	return strings.Join(lines, "\n"), nil
}

// Schemas lists every client's schema source.
func Schemas(home string) []ClientSchema {
	var out []ClientSchema
	for _, id := range []string{"codex", "claude", "gemini", "grok"} {
		source, err := readSchemaSource(home, id)
		if err != nil || source.Kind == "" {
			source = builtinSource(id)
		}
		out = append(out, ClientSchema{Client: id, Source: publicSchemaSource(source)})
	}
	return out
}

func publicSchemaSource(source SchemaSource) SchemaSource {
	switch source.Kind {
	case "command":
		source.Location = ""
		if source.Error != "" {
			source.Error = "schema command failed"
		}
	case "builtin", "url":
		source.Location = displayEndpoint(source.Location)
	}
	source.Error = RedactURLs(source.Error)
	return source
}

func SchemaList(home string) (string, error) {
	var lines []string
	for _, schema := range Schemas(home) {
		version := schema.Source.Version
		if version == "" {
			version = "-"
		}
		lines = append(lines, fmt.Sprintf("%s\t%s\t%s", schema.Client, schema.Source.Kind, version))
	}
	return strings.Join(lines, "\n"), nil
}

func updateOneSchema(home, id string, runtime SchemaRuntime) (string, error) {
	if !knownSchemaClient(id) {
		return "", unknownClient(id)
	}
	source, err := readSchemaSource(home, id)
	if err != nil {
		source = builtinSource(id)
	}
	if source.Kind == "file" {
		return fmt.Sprintf("Kept the imported %s schema.", id), nil
	}
	if source.Kind == "" {
		return "", fmt.Errorf("%s: no schema source is set", id)
	}
	now := time.Now().UTC()
	body, etag, err := fetchSchema(source, runtime)
	if err != nil {
		// A failed fetch changes nothing on disk.
		return "", fmt.Errorf("%s: %w", id, err)
	}
	if len(body) > SchemaSizeLimit {
		return "", fmt.Errorf("%s: schema exceeds the %d byte limit", id, SchemaSizeLimit)
	}
	if !json.Valid(body) {
		return "", fmt.Errorf("%s: schema source did not return valid JSON", id)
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
	return fmt.Sprintf("Updated the %s schema to %s.", id, version), nil
}

func fetchSchema(source SchemaSource, runtime SchemaRuntime) ([]byte, string, error) {
	switch source.Kind {
	case "builtin", "url":
		if err := ValidateSchemaSourceURL(source.Location); err != nil {
			return nil, "", err
		}
		if runtime.Get == nil {
			return nil, "", errors.New("schema fetch is unavailable")
		}
		body, etag, err := runtime.Get(source.Location)
		if err != nil {
			text := strings.ReplaceAll(err.Error(), source.Location, displayEndpoint(source.Location))
			return nil, "", errors.New(RedactURLs(text))
		}
		return body, etag, nil
	case "command":
		if runtime.Command == nil {
			return nil, "", errors.New("schema command is unavailable")
		}
		text, err := runtime.Command(source.Location)
		if err != nil {
			return nil, "", errors.New(strings.ReplaceAll(err.Error(), source.Location, "[schema command]"))
		}
		return []byte(text), "", nil
	default:
		return nil, "", fmt.Errorf("cannot fetch a %s source", source.Kind)
	}
}

// ValidateSchemaSourceURL also applies to redirect destinations and sources
// saved by older versions.
func ValidateSchemaSourceURL(location string) error {
	u, err := url.Parse(location)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("schema source must be a valid HTTP or HTTPS URL")
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		ip, _ := netip.ParseAddr(host)
		loopback := strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") || ip.Unmap().IsLoopback()
		if !loopback || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(location, "#") || !publicSchemaPath(u.EscapedPath()) {
			return errors.New("schema sources require HTTPS except for loopback HTTP with a plain API path or filename and no URL credentials")
		}
	}
	return nil
}

func publicSchemaPath(path string) bool {
	segments := strings.Split(path, "/")
	for i, escaped := range segments {
		segment, err := url.PathUnescape(escaped)
		if err == nil && publicAPIPathSegment(segment) {
			continue
		}
		base, extension, hasExtension := strings.Cut(segment, ".")
		if err != nil || i != len(segments)-1 || !hasExtension || base == "" || extension == "" ||
			strings.Contains(segment, "..") || strings.IndexFunc(segment, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r))
		}) >= 0 {
			return false
		}
	}
	return true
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
	base, _, _ := strings.Cut(strings.ToUpper(version), ".")
	reserved := base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" ||
		(len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9')
	if ValidateScopedName("schema version", version) != nil || reserved ||
		strings.EqualFold(version, "source") || strings.HasSuffix(version, ".") || len(version) > 240 {
		return errors.New("schema version is not a safe cache filename")
	}
	return writeAcmFile(home, filepath.Join(home, ".acm", "schema", id, version+".json"), append(bytesTrim(data), '\n'), 0o600)
}

func writeSchemaSource(home, id string, source SchemaSource) error {
	data, err := json.MarshalIndent(source, "", "  ")
	if err != nil {
		return err
	}
	return writeAcmFile(home, filepath.Join(home, ".acm", "schema", id, "source.json"), append(data, '\n'), 0o600)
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
