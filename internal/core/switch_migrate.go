package core

import (
	"errors"
	"fmt"
	"strings"
)

func MigrateLiveAccounts(home string) (string, error) {
	var lines []string
	for _, spec := range switchClients() {
		installed, err := ManagedClientInstalled(home, spec.id)
		if err != nil {
			return "", err
		}
		if !installed {
			lines = append(lines, spec.id+"\tnot installed")
			continue
		}
		line, err := migrateLiveAccount(home, spec)
		if err != nil {
			return "", err
		}
		lines = append(lines, line)
	}
	lines = append(lines, ClientEnvLine(home), "Aliases and functions were not changed.")
	return strings.Join(lines, "\n"), nil
}

func migrateLiveAccount(home string, spec switchClientSpec) (string, error) {
	unlock, err := lockSwitchClient(home, spec.id)
	if err != nil {
		return "", err
	}
	defer unlock()
	missing, err := switchLiveMissing(home, spec)
	if err != nil {
		return "", err
	}
	if missing {
		return spec.id + "\tno live account", nil
	}
	token, err := switchToken(home, spec)
	if err != nil {
		return "", err
	}
	if savedConfigName(token) {
		return spec.id + "\tsaved\t" + token, nil
	}
	name, err := nextLiveConfigName(home, spec)
	if err != nil {
		return "", err
	}
	if _, err := SwitchAdd(home, spec.id, name, "", ""); err != nil {
		return "", err
	}
	return spec.id + "\tsaved\t" + name, nil
}

func savedConfigName(token string) bool {
	if token == "" || token == "not imported" || token == "not configured" || strings.HasPrefix(token, "custom or changed") || strings.Contains(token, " (changed)") {
		return false
	}
	return true
}

func nextLiveConfigName(home string, spec switchClientSpec) (string, error) {
	for i := 1; i < 1000; i++ {
		name := "live"
		if i > 1 {
			name = fmt.Sprintf("live-%d", i)
		}
		if _, ok := findSwitchConfig(home, spec, name); !ok {
			return name, nil
		}
	}
	return "", errors.New("no free config name")
}
