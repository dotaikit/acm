package core

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// TrackedField is one field (or file) a switch covers for a client.
type TrackedField struct {
	File string
	// Key is the field, empty when the whole file or every key is covered.
	Key string
	// Scope is "field", "whole file", or "every key".
	Scope  string
	Custom bool
}

// ListSwitchFields reports the tracked fields for one client.
func ListSwitchFields(home, client string) (string, error) {
	fields, err := SwitchFields(home, client)
	if err != nil {
		return "", err
	}
	var lines []string
	for _, field := range fields {
		switch {
		case field.Scope != "field":
			lines = append(lines, field.File+"\t"+field.Scope)
		case field.Custom:
			lines = append(lines, field.File+"\t"+field.Key+"\tcustom")
		default:
			lines = append(lines, field.File+"\t"+field.Key)
		}
	}
	return strings.Join(lines, "\n"), nil
}

// SwitchFields lists the tracked fields for one client. Custom fields come
// from the applied record. A missing record still lists the built-in fields.
func SwitchFields(home, client string) ([]TrackedField, error) {
	spec, ok := switchSpec(client)
	if !ok {
		return nil, unknownClient(client)
	}
	var out []TrackedField
	for _, file := range spec.files {
		if stackWholeFile(client, file) {
			out = append(out, TrackedField{File: file, Scope: "whole file"})
			continue
		}
		patterns, all := builtinFieldPatterns(client, file)
		if all {
			out = append(out, TrackedField{File: file, Scope: "every key"})
			continue
		}
		for _, pattern := range patterns {
			out = append(out, TrackedField{File: file, Key: pattern, Scope: "field"})
		}
	}
	if state, err := loadStackState(home, client); err == nil {
		for _, id := range state.Custom {
			file, key, ok := strings.Cut(id, "\x00")
			if !ok {
				continue
			}
			out = append(out, TrackedField{File: file, Key: key, Scope: "field", Custom: true})
		}
	}
	return out, nil
}

// ListConfigBackups lists switch backups and removed configs, newest first.
// Restoring a backup is a manual copy.
func ListConfigBackups(home, client string) (string, error) {
	rows, err := ConfigBackups(home, client)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&b, "%s  %s  %s  %s\n", row.Client, row.Time, row.Reason, row.Path)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// ConfigBackup is one switch backup or removed config.
type ConfigBackup struct {
	Client string
	// Time is the UTC timestamp in the directory name.
	Time string
	// Reason is "switch" or "removed".
	Reason string
	Path   string
}

// ConfigBackups lists switch backups and removed configs, newest first.
func ConfigBackups(home, client string) ([]ConfigBackup, error) {
	if client != "" {
		if _, ok := switchSpec(client); !ok {
			return nil, unknownClient(client)
		}
	}
	var rows []ConfigBackup
	add := func(id, stamp, reason, path string) {
		if client != "" && id != client {
			return
		}
		rows = append(rows, ConfigBackup{id, stamp, reason, path})
	}
	switchRoot := filepath.Join(home, ".acm", "backups", "switch")
	if clientDirs, err := os.ReadDir(switchRoot); err == nil {
		for _, clientDir := range clientDirs {
			if !clientDir.IsDir() {
				continue
			}
			id := clientDir.Name()
			stamps, err := os.ReadDir(filepath.Join(switchRoot, id))
			if err != nil {
				continue
			}
			for _, stamp := range stamps {
				if !stamp.IsDir() || strings.HasPrefix(stamp.Name(), ".") {
					continue
				}
				add(id, stamp.Name(), "switch", filepath.Join(switchRoot, id, stamp.Name()))
			}
		}
	}
	removedRoot := filepath.Join(home, ".acm", "backups", "configs")
	if clientDirs, err := os.ReadDir(removedRoot); err == nil {
		for _, clientDir := range clientDirs {
			if !clientDir.IsDir() {
				continue
			}
			names, err := os.ReadDir(filepath.Join(removedRoot, clientDir.Name()))
			if err != nil {
				continue
			}
			for _, name := range names {
				if !name.IsDir() {
					continue
				}
				stamps, err := os.ReadDir(filepath.Join(removedRoot, clientDir.Name(), name.Name()))
				if err != nil {
					continue
				}
				for _, stamp := range stamps {
					if !stamp.IsDir() || !strings.HasSuffix(stamp.Name(), "-removed") {
						continue
					}
					raw := strings.TrimSuffix(stamp.Name(), "-removed")
					add(clientDir.Name(), raw, "removed", filepath.Join(removedRoot, clientDir.Name(), name.Name(), stamp.Name()))
				}
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Time != rows[j].Time {
			return rows[i].Time > rows[j].Time
		}
		return rows[i].Path > rows[j].Path
	})
	return rows, nil
}
