package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	switchConfigRoot = "configs"
	switchActiveFile = "active.json"
	switchMetaFile   = "meta.json"
)

type SwitchFailure struct {
	Code int
	Text string
}

func (e *SwitchFailure) Error() string {
	if e == nil {
		return ""
	}
	return e.Text
}

type SwitchConfig struct {
	Name        string
	Description string
	Dir         string
}

type switchClientSpec struct {
	id          string
	liveDir     string
	files       []string
	order       []string
	nameWidth   int
	statusName  string
	missingLine string
	promptVerb  string
	promptTail  string
}

// switchMeta is the config's meta.json. Success is accepted from older
// files and ignored: the switch line is built at run time.
type switchMeta struct {
	Description string `json:"description,omitempty"`
	Success     string `json:"success,omitempty"`
}

func switchClients() []switchClientSpec {
	return []switchClientSpec{codexSwitchSpec(), claudeSwitchSpec(), geminiSwitchSpec(), grokSwitchSpec()}
}

func geminiSwitchSpec() switchClientSpec {
	return switchClientSpec{
		id:          "gemini",
		liveDir:     ".gemini",
		files:       []string{"settings.json", ".env", "oauth_creds.json"},
		statusName:  "current config: ",
		missingLine: "current config: not configured",
		promptVerb:  "Choose a config",
		promptTail:  ", Enter cancels",
	}
}

func grokSwitchSpec() switchClientSpec {
	return switchClientSpec{
		id:          "grok",
		liveDir:     ".grok",
		files:       []string{"auth.json", "config.toml"},
		statusName:  "current config: ",
		missingLine: "current config: not configured",
		promptVerb:  "Choose a config",
		promptTail:  ", Enter cancels",
	}
}

func switchCommandUsage() string {
	return "usage: acm switch [" + strings.Join(SwitchClientIDs(), "|") + "|import|create|add|rm|show|edit|diff|apply|restore|field|mv]"
}

func optionalAccountFiles(id string) bool {
	return id == "gemini" || id == "grok"
}

func jsonAccountFile(id, file string) bool {
	return (id == "claude" || id == "gemini") && file == "settings.json" || id == "grok" && file == "auth.json"
}

func codexSwitchSpec() switchClientSpec {
	return switchClientSpec{
		id:          "codex",
		liveDir:     ".codex",
		files:       []string{"auth.json", "config.toml"},
		order:       []string{"apikey", "chatgpt"},
		nameWidth:   9,
		statusName:  "current config: ",
		missingLine: "current config: not configured",
		promptVerb:  "Choose a config",
		promptTail:  "",
	}
}

func claudeSwitchSpec() switchClientSpec {
	return switchClientSpec{
		id:          "claude",
		liveDir:     ".claude",
		files:       []string{"settings.json"},
		nameWidth:   10,
		statusName:  "current config: ",
		missingLine: "current config: not configured (settings.json is missing)",
		promptVerb:  "Choose a config",
		promptTail:  ", Enter cancels",
	}
}

func KnownSwitchClient(client string) bool {
	_, ok := switchSpec(client)
	return ok
}

func SwitchClientIDs() []string {
	specs := switchClients()
	ids := make([]string, 0, len(specs))
	for _, spec := range specs {
		ids = append(ids, spec.id)
	}
	return ids
}

func SwitchUsageNames(client string) []string {
	spec, ok := switchSpec(client)
	if !ok {
		return nil
	}
	return append([]string(nil), spec.order...)
}

func SwitchConfigs(home, client string) ([]SwitchConfig, error) {
	spec, ok := switchSpec(client)
	if !ok {
		return nil, switchUsageFailure(client)
	}
	return listSwitchConfigs(home, spec)
}

func reservedSwitchName(name string) bool {
	switch name {
	case "status", "import", "add", "rm", "show", "edit", "create", "diff", "apply", "restore", "field", "mv":
		return true
	default:
		return false
	}
}

// ignoredSwitchConfigName reports a directory that is not a config. field and
// mv joined the reserved list later; a directory that already uses one of
// those names is still a config and can be switched, shown, or removed.
func ignoredSwitchConfigName(name string) bool {
	return reservedSwitchName(name) && name != "field" && name != "mv"
}

func switchSpec(client string) (switchClientSpec, bool) {
	for _, spec := range switchClients() {
		if spec.id == client {
			return spec, true
		}
	}
	return switchClientSpec{}, false
}

func switchUsageFailure(client string) error {
	if client == "" {
		return &SwitchFailure{Code: 2, Text: switchCommandUsage()}
	}
	spec, ok := switchSpec(client)
	if !ok {
		return &SwitchFailure{Code: 2, Text: switchCommandUsage()}
	}
	names := SwitchUsageNames(client)
	if len(names) == 0 {
		return &SwitchFailure{Code: 2, Text: fmt.Sprintf("usage: acm switch %s [name|status]", spec.id)}
	}
	return &SwitchFailure{Code: 2, Text: fmt.Sprintf("usage: acm switch %s [%s|status]", spec.id, strings.Join(names, "|"))}
}

func listSwitchConfigs(home string, spec switchClientSpec) ([]SwitchConfig, error) {
	dir := switchClientDir(home, spec.id)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	byName := map[string]SwitchConfig{}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || ignoredSwitchConfigName(entry.Name()) {
			continue
		}
		config := SwitchConfig{Name: entry.Name(), Dir: filepath.Join(dir, entry.Name())}
		if meta, err := readSwitchMeta(filepath.Join(config.Dir, switchMetaFile)); err == nil {
			config.Description = meta.Description
		}
		byName[config.Name] = config
	}
	var ordered []SwitchConfig
	seen := map[string]bool{}
	for _, name := range spec.order {
		config, ok := byName[name]
		if !ok {
			continue
		}
		ordered = append(ordered, config)
		seen[name] = true
	}
	var rest []string
	for name := range byName {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		ordered = append(ordered, byName[name])
	}
	return ordered, nil
}

func readSwitchMeta(path string) (switchMeta, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return switchMeta{}, err
	}
	var meta switchMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return switchMeta{}, err
	}
	return meta, nil
}

func switchClientDir(home, client string) string {
	return filepath.Join(home, ".acm", switchConfigRoot, client)
}

func SwitchOverview(home string) (string, error) {
	var lines []string
	for _, spec := range switchClients() {
		lines = append(lines, spec.id+"\tnot installed")
	}
	return strings.Join(lines, "\n"), nil
}

// writePrivateFile replaces path with a 0600 file atomically.
func writePrivateFile(path string, data []byte) error {
	return writeFileAtomic(path, data, 0o600)
}
