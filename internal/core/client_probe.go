package core

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var clientProbeTimeout = 3 * time.Second

func probeClientVersion(id, version, path string) error {
	home, err := os.MkdirTemp("", "acm-client-version-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	ctx, cancel := context.WithTimeout(context.Background(), clientProbeTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, path, ManagedClientArgs(id, []string{"--version"})...)
	command.Dir = home
	command.Env = []string{
		"HOME=" + home, "USERPROFILE=" + home, "PATH=" + os.Getenv("PATH"),
		"XDG_CONFIG_HOME=" + filepath.Join(home, "config"),
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"),
		"XDG_DATA_HOME=" + filepath.Join(home, "data"),
		"XDG_STATE_HOME=" + filepath.Join(home, "state"),
		"DISABLE_AUTOUPDATER=1", "CI=1",
	}
	if root := os.Getenv("SystemRoot"); root != "" {
		command.Env = append(command.Env, "SystemRoot="+root)
	}
	command.WaitDelay = 100 * time.Millisecond
	setChildProcessGroup(command)
	out := &clientVersionOutput{}
	command.Stdout = out
	err = command.Run()
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("%s %s version probe timed out", id, version)
	case err != nil:
		return fmt.Errorf("%s %s version probe could not run: %w", id, version, err)
	case !clientVersionMatches(id, version, out.String()):
		return fmt.Errorf("%s version probe did not report %s", id, version)
	default:
		return nil
	}
}

type clientVersionOutput struct{ strings.Builder }

func (out *clientVersionOutput) Write(data []byte) (int, error) {
	if remaining := 4096 - out.Len(); remaining > 0 {
		out.Builder.Write(data[:min(remaining, len(data))])
	}
	return len(data), nil
}

func clientVersionMatches(id, version, output string) bool {
	fields := strings.Fields(output)
	if len(fields) > 1 && (fields[0] == id || fields[0] == id+"-cli") {
		fields = fields[1:]
	}
	return len(fields) > 0 && strings.TrimPrefix(fields[0], "v") == version
}
