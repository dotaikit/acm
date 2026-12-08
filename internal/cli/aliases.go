package cli

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// shellAliasTimeout bounds the one interactive shell 'acm doctor' starts.
var shellAliasTimeout = 3 * time.Second

// probeShellAliases runs '$SHELL -ic alias' once and returns the aliases
// named like one of names. Only bash and zsh are supported; any other
// shell, a missing $SHELL, a failure, or the timeout is an error that doctor
// reports as a skipped row.
func probeShellAliases(shell string, names []string) (map[string]string, error) {
	if shell == "" {
		return nil, errors.New("SHELL is not set")
	}
	base := filepath.Base(shell)
	if base != "bash" && base != "zsh" {
		return nil, fmt.Errorf("%s is not a supported shell (bash or zsh)", base)
	}
	ctx, cancel := context.WithTimeout(context.Background(), shellAliasTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, shell, "-ic", "alias")
	command.WaitDelay = 500 * time.Millisecond
	out, err := command.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s did not answer within %s", base, shellAliasTimeout)
	}
	if err != nil {
		return nil, fmt.Errorf("%s -ic alias failed: %v", base, err)
	}
	return parseShellAliases(string(out), names), nil
}

// parseShellAliases reads the output of 'alias' in bash (alias name='value')
// and zsh (name=value or name='value').
func parseShellAliases(text string, names []string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "alias ")
		name, value, ok := strings.Cut(line, "=")
		if !ok || !slices.Contains(names, name) {
			continue
		}
		value = strings.TrimPrefix(value, "$")
		value = strings.Trim(value, `'"`)
		if value != "" {
			out[name] = value
		}
	}
	return out
}
