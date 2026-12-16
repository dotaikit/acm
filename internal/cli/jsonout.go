package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"

	"acm/internal/core"
)

var jsonOutputString = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

type resultWriter struct {
	io.Writer
	written bool
}

func (writer *resultWriter) Write(data []byte) (int, error) {
	n, err := writer.Writer.Write(data)
	writer.written = writer.written || n != 0
	return n, err
}

type commandFailureJSON struct {
	Error string `json:"error"`
}

// JSON output: one object per command on stdout, no color, no arrows. Every
// key is always present so a consumer can rely on the shape; strings are
// empty and lists are [] when there is nothing to report.

func writeJSON(stdout io.Writer, value any) int {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		fmt.Fprintln(stdout, "{}")
		return 1
	}
	if bytes.Contains(data, []byte("://")) {
		data = jsonOutputString.ReplaceAllFunc(data, func(raw []byte) []byte {
			var value string
			if !bytes.Contains(raw, []byte("://")) || json.Unmarshal(raw, &value) != nil {
				return raw
			}
			public := core.RedactURLs(value)
			if public == value {
				return raw
			}
			encoded, _ := json.Marshal(public)
			return encoded
		})
	}
	// JSON encoding escapes ASCII controls. Some terminal controls above
	// ASCII can still be emitted verbatim in strings.
	fmt.Fprintln(stdout, strings.Map(func(r rune) rune {
		if r >= 0x7f && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r)) {
			return ' '
		}
		return r
	}, string(data)))
	return 0
}

type configExportJSON struct {
	Client string   `json:"client"`
	Name   string   `json:"name"`
	Dir    string   `json:"dir"`
	Files  []string `json:"files"`
}

type versionJSON struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
}

type doctorJSON struct {
	Checks []doctorCheckJSON `json:"checks"`
}

type doctorCheckJSON struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type upgradeJSON struct {
	Current          string             `json:"current"`
	Channel          string             `json:"channel"`
	Latest           string             `json:"latest"`
	Status           string             `json:"status"`
	Asset            string             `json:"asset"`
	ManagedBy        string             `json:"managed_by"`
	UpgradeCommand   string             `json:"upgrade_command"`
	RequestedChannel string             `json:"requested_channel,omitempty"`
	ReleasePolicy    string             `json:"release_policy,omitempty"`
	Executable       string             `json:"executable"`
	Shims            string             `json:"shims"`
	Rollback         string             `json:"rollback"`
	Recovery         string             `json:"recovery"`
	Error            string             `json:"error,omitempty"`
	Help             string             `json:"help,omitempty"`
	Timings          map[string]float64 `json:"timings_ms"`
}

func upgradeToJSON(result core.UpgradeResult, status string) upgradeJSON {
	out := upgradeJSON{
		Current:        result.CurrentVersion,
		Channel:        result.Channel,
		Latest:         result.LatestVersion,
		Status:         status,
		ManagedBy:      result.PackageManager,
		UpgradeCommand: result.UpgradeCommand,
		Rollback:       result.Rollback,
		Recovery:       result.Recovery,
	}
	if result.PackageManager != "" {
		out.RequestedChannel = result.RequestedChannel
		out.ReleasePolicy = packageReleasePolicy
	}
	if result.CurrentIsNewer {
		out.Help = pinnedInstallHelp
	}
	if status != "up-to-date" {
		out.Asset = result.AssetName
	}
	if status == "updated" {
		out.Executable = result.Executable
	}
	return out
}

type clientListJSON struct {
	Clients []clientInfoJSON `json:"clients"`
}

type clientInfoJSON struct {
	Client    string `json:"client"`
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
	Path      string `json:"path"`
	Problem   string `json:"problem,omitempty"`
}

type clientUpdateListJSON struct {
	Clients []clientUpdateJSON `json:"clients"`
}

type clientUpdateJSON struct {
	Client  string `json:"client"`
	State   string `json:"state"`
	Current string `json:"current"`
	Target  string `json:"target"`
}

type statusJSON struct {
	Client     string `json:"client"`
	State      string `json:"state"`
	Config     string `json:"config"`
	Edited     bool   `json:"edited"`
	BaseEdited bool   `json:"base_edited"`
	Problem    string `json:"problem"`
}

func statusToJSON(status core.SwitchStatus) statusJSON {
	return statusJSON{
		Client:     status.Client,
		State:      string(status.State),
		Config:     status.Name,
		Edited:     status.Edited,
		BaseEdited: status.BaseEdited,
		Problem:    status.Problem,
	}
}

type statusListJSON struct {
	Clients []statusJSON `json:"clients"`
}

type configListJSON struct {
	Clients []configClientJSON `json:"clients"`
}

type configClientJSON struct {
	statusJSON
	Configs []configEntryJSON `json:"configs"`
}

type configEntryJSON struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Current     bool   `json:"current"`
}

type configShowJSON struct {
	Client      string `json:"client"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Login       string `json:"login"`
	Identity    string `json:"identity"`
	Endpoint    string `json:"endpoint"`
	Model       string `json:"model"`
	KeySet      bool   `json:"key_set"`
	Credentials bool   `json:"credentials"`
	Current     bool   `json:"current"`
}

type diffListJSON struct {
	Clients []diffJSON `json:"clients"`
	Error   string     `json:"error,omitempty"`
}

type diffJSON struct {
	Client        string       `json:"client"`
	Config        string       `json:"config"`
	Busy          bool         `json:"busy"`
	ConfigChanges []changeJSON `json:"config_changes"`
	BaseChanges   []changeJSON `json:"base_changes"`
	Warnings      []string     `json:"warnings"`
}

type changeJSON struct {
	File   string `json:"file"`
	Key    string `json:"key"`
	Label  string `json:"label"`
	From   string `json:"from"`
	To     string `json:"to"`
	Secret bool   `json:"secret"`
}

// busyDiffJSON is the entry for a client another acm command held locked.
func busyDiffJSON(client string) diffJSON {
	return diffJSON{Client: client, Busy: true, ConfigChanges: []changeJSON{}, BaseChanges: []changeJSON{}, Warnings: []string{}}
}

func diffToJSON(diff core.ConfigDiff) diffJSON {
	convert := func(changes []core.FieldChange) []changeJSON {
		out := make([]changeJSON, 0, len(changes))
		for _, change := range changes {
			out = append(out, changeJSON{change.File, change.Key, change.Label, change.From, change.To, change.Secret})
		}
		return out
	}
	warnings := make([]string, len(diff.Warnings))
	for i, warning := range diff.Warnings {
		warnings[i] = "note: " + warning
	}
	return diffJSON{
		Client:        diff.Client,
		Config:        diff.Config,
		ConfigChanges: convert(diff.ConfigChanges),
		BaseChanges:   convert(diff.BaseChanges),
		Warnings:      warnings,
	}
}

type backupListJSON struct {
	Backups []backupJSON `json:"backups"`
}

type backupJSON struct {
	Client string `json:"client"`
	Time   string `json:"time"`
	Reason string `json:"reason"`
	Path   string `json:"path"`
}

type fieldListJSON struct {
	Client string      `json:"client"`
	Fields []fieldJSON `json:"fields"`
}

type fieldJSON struct {
	File   string `json:"file"`
	Key    string `json:"key"`
	Scope  string `json:"scope"`
	Custom bool   `json:"custom"`
}

type schemaListJSON struct {
	Schemas []schemaJSON `json:"schemas"`
}

type schemaJSON struct {
	Client    string `json:"client"`
	Kind      string `json:"kind"`
	Location  string `json:"location"`
	Version   string `json:"version"`
	FetchedAt string `json:"fetched_at"`
	Error     string `json:"error"`
}

func schemaToJSON(schema core.ClientSchema) schemaJSON {
	fetched := ""
	if !schema.Source.FetchedAt.IsZero() {
		fetched = schema.Source.FetchedAt.UTC().Format(time.RFC3339)
	}
	return schemaJSON{
		Client:    schema.Client,
		Kind:      schema.Source.Kind,
		Location:  schema.Source.Location,
		Version:   schema.Source.Version,
		FetchedAt: fetched,
		Error:     schema.Source.Error,
	}
}
