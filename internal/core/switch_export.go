package core

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ConfigExport lists the exported files in client order. Custom fields are
// destination setup hints and are never written into the exported directory.
type ConfigExport struct {
	Client                 string
	Name                   string
	Dir                    string
	Files                  []string
	CustomFields           []TrackedField
	CustomFieldsUnreadable bool
}

// SwitchExport writes a saved config's account files into dir, in the layout
// 'acm config import --from' reads. dir must be new or empty and its parent
// must already exist. The files are staged in a sibling directory and
// published by one rename. acm's own files (meta.json, patch.json) stay behind.
func SwitchExport(home, client, name, dir string) (ConfigExport, error) {
	unlock, lockErr := lockSwitchClientNow(home, client)
	if lockErr != nil {
		return ConfigExport{}, lockErr
	}
	defer unlock()
	spec, ok := switchSpec(client)
	if !ok {
		return ConfigExport{}, unknownClient(client)
	}
	if err := ValidateScopedName("config", name); err != nil {
		return ConfigExport{}, invalidConfigName(name)
	}
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return ConfigExport{}, missingConfig(spec.id, name)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return ConfigExport{}, err
	}

	result := ConfigExport{Client: spec.id, Name: name, Dir: dir, Files: []string{}}
	payloads := map[string][]byte{}
	for _, file := range spec.files {
		path := filepath.Join(config.Dir, file)
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			if optionalAccountFiles(spec.id) {
				continue
			}
			return ConfigExport{}, savedFileMissing(path)
		}
		if err != nil {
			return ConfigExport{}, err
		}
		payloads[file] = data
		result.Files = append(result.Files, file)
	}
	if len(result.Files) == 0 {
		return ConfigExport{}, fail(1, spec.id+"/"+name+" holds no account files", nothingChanged,
			"Import the config again with 'acm config import'")
	}

	// Read only field names under the same lock. A saved config can still be
	// exported if the applied record is unavailable.
	result.CustomFields, err = CompletionCustomFields(home, spec.id)
	result.CustomFieldsUnreadable = err != nil && !errors.Is(err, os.ErrNotExist)
	targetErr := checkEmptyExportDir(dir, dir)
	if targetErr != nil && !errors.Is(targetErr, os.ErrNotExist) {
		return ConfigExport{}, targetErr
	}
	return result, exportToNewDir(spec, dir, targetErr == nil, payloads)
}

// Report the requested name even when rechecking the moved directory.
func checkEmptyExportDir(path, dir string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fail(1, dir+" is not a directory", nothingChanged, "Choose a new or empty directory with --to")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fail(1, dir+" is not empty", nothingChanged, "Choose a new or empty directory with --to")
	}
	return nil
}

// Stage next to dir so publication stays on the same filesystem.
func exportToNewDir(spec switchClientSpec, dir string, replace bool, payloads map[string][]byte) error {
	parent := filepath.Dir(dir)
	tmp, err := os.MkdirTemp(parent, ".acm-export-")
	if err != nil {
		return exportWriteFailure(dir, err)
	}
	published := false
	defer func() {
		if !published {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err := os.Chmod(tmp, 0o700); err != nil {
		return exportWriteFailure(dir, err)
	}
	for _, file := range spec.files {
		data, ok := payloads[file]
		if !ok {
			continue
		}
		if err := replaceFileAtomic(filepath.Join(tmp, file), data, 0o600); err != nil {
			return exportWriteFailure(dir, err)
		}
	}
	if err := syncSwitchDirectory(tmp); err != nil {
		return exportWriteFailure(dir, err)
	}
	if err := publishExport(tmp, dir, replace); err != nil {
		return err
	}
	published = true
	// The directory is published; a failed parent sync only weakens
	// durability and does not make the export partial.
	_ = syncSwitchDirectory(parent)
	return nil
}

// Move an existing target aside before checking it again. A file or a
// populated directory may have taken its place while the stage was written.
func publishExport(tmp, dir string, replace bool) error {
	var old string
	if replace {
		old = filepath.Join(filepath.Dir(dir), ".acm-export-old-"+rand.Text())
		if err := os.Rename(dir, old); err != nil {
			return exportWriteFailure(dir, err)
		}
		if err := checkEmptyExportDir(old, dir); err != nil {
			return restoreExportTarget(old, dir, err)
		}
	}
	if err := os.Rename(tmp, dir); err != nil {
		failure := exportWriteFailure(dir, err)
		if replace {
			return restoreExportTarget(old, dir, failure)
		}
		return failure
	}
	if replace {
		// The export is complete even if the old directory cannot be removed.
		_ = os.Remove(old)
	}
	return nil
}

// Tests can reoccupy the target after the absence check.
var exportBeforeRestore func(string)

func restoreExportTarget(old, dir string, cause error) error {
	_, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if exportBeforeRestore != nil {
			exportBeforeRestore(dir)
		}
		err = restoreExportEntry(old, dir)
		if err == nil {
			return cause
		}
	} else if err == nil {
		err = os.ErrExist
	}
	return fail(1, fmt.Sprintf("could not restore %s: %v", dir, err),
		"The export was not written", "Check "+dir+" and restore the original from "+old)
}

func restoreExportEntry(old, dir string) error {
	info, err := os.Lstat(old)
	if err != nil {
		return err
	}
	if info.IsDir() {
		// A directory rename cannot replace a regular file.
		return os.Rename(old, dir)
	}
	// Linking creates the destination only if it is still absent. If the
	// filesystem cannot do that, leave the original at its recovery path.
	if err := os.Link(old, dir); err != nil {
		return err
	}
	return os.Remove(old)
}

// exportWriteFailure is a failure before the staged directory was
// published. The staged copy is removed, so nothing is left behind.
func exportWriteFailure(dir string, err error) error {
	return fail(1, fmt.Sprintf("could not write %s: %v", dir, err), nothingChanged,
		"Check the parent directory, then run the export again")
}
