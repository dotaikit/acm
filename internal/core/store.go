package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type DoctorCheck struct {
	Name    string
	Status  string
	Message string
}

func Doctor(home string) ([]DoctorCheck, error) {
	if home == "" {
		return nil, errors.New("home directory cannot be empty")
	}

	checks := []DoctorCheck{
		checkDir("acm root", filepath.Join(home, ".acm")),
	}

	for _, spec := range switchClients() {
		checks = append(checks, checkDir(spec.id+" config", filepath.Join(home, spec.liveDir)))
	}

	return checks, nil
}

func readOptionalFile(path string) ([]byte, os.FileMode, error) {
	perm := os.FileMode(0o600)
	content, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, perm, nil
		}
		return nil, 0, err
	}
	if info, statErr := os.Stat(path); statErr == nil {
		perm = info.Mode().Perm()
	}
	return content, perm, nil
}

func checkDir(name, path string) DoctorCheck {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DoctorCheck{Name: name, Status: "missing", Message: path}
		}
		return DoctorCheck{Name: name, Status: "error", Message: fmt.Sprintf("%s: %v", path, err)}
	}
	if !info.IsDir() {
		return DoctorCheck{Name: name, Status: "error", Message: path + " is not a directory"}
	}
	return DoctorCheck{Name: name, Status: "ok", Message: path}
}
