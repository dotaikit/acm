package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// CompletionConfigNames lists saved directories without opening their files.
func CompletionConfigNames(home, client string) ([]string, error) {
	entries, err := os.ReadDir(switchClientDir(home, client))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// CompletionVersions lists version directories published by the installer.
func CompletionVersions(home, client string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Dir(currentLink(home, client)))
	if err != nil {
		return nil, err
	}
	var versions []string
	for _, entry := range entries {
		if entry.IsDir() && validateManagedVersion(entry.Name()) == nil {
			versions = append(versions, entry.Name())
		}
	}
	return versions, nil
}

func SwitchConfigFiles(client string) []string {
	spec, _ := switchSpec(client)
	return spec.files
}

// CompletionCustomFields projects the applied record onto its field names.
// Covered and seen values are deliberately excluded from the decoded data.
func CompletionCustomFields(home, client string) ([]TrackedField, error) {
	path := filepath.Join(switchAppliedDir(home, client), stackStateFile)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("the applied record is not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var names struct {
		Custom []string `json:"custom"`
	}
	if err := json.NewDecoder(file).Decode(&names); err != nil {
		return nil, err
	}
	var fields []TrackedField
	for _, id := range names.Custom {
		if file, key, ok := strings.Cut(id, "\x00"); ok && file != "" && key != "" {
			fields = append(fields, TrackedField{File: file, Key: key})
		}
	}
	return fields, nil
}
