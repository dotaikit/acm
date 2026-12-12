package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// MetadataTimeout bounds each HTTP request for version metadata and
// schemas.
const MetadataTimeout = 15 * time.Second
const npmInstallTimeout = 5 * time.Minute

var ErrNPMInstall = errors.New("npm install failed")

// NPMRegistryError records a network failure reported by npm without exposing its diagnostics.
type NPMRegistryError struct {
	Timeout bool
	cause   error
}

func (e *NPMRegistryError) Error() string { return e.cause.Error() }
func (e *NPMRegistryError) Unwrap() error { return e.cause }

func ManagedClientLatest(id string) (string, error) {
	return ManagedClientLatestContext(context.Background(), id)
}

func ManagedClientLatestContext(ctx context.Context, id string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, MetadataTimeout)
	defer cancel()
	return latestManagedVersion(ctx, http.DefaultClient, id)
}

func FetchManagedClient(id, version, dest string) error {
	return FetchManagedClientContext(context.Background(), id, version, dest)
}

func FetchManagedClientContext(ctx context.Context, id, version, dest string) error {
	ctx, cancel := context.WithTimeout(ctx, npmInstallTimeout)
	defer cancel()
	return fetchManagedArchiveWithContext(ctx, id, version, dest)
}

func latestManagedVersion(ctx context.Context, client *http.Client, id string) (string, error) {
	pkg, ok := npmPackage(id)
	if !ok {
		return "", fmt.Errorf("%s: unknown client", id)
	}
	return npmLatest(ctx, client, pkg)
}

func NPMPrefixArgs(id, version, dest string) ([]string, error) {
	pkg, ok := npmPackage(id)
	if !ok {
		return nil, fmt.Errorf("%s: not an npm-prefix install", id)
	}
	if err := validateManagedVersion(version); err != nil {
		return nil, err
	}
	return []string{"npm", "install", "--prefix", dest, "--no-fund", "--no-audit", pkg + "@" + version}, nil
}

func npmPackage(id string) (string, bool) {
	switch id {
	case "codex":
		return "@openai/codex", true
	case "claude":
		return "@anthropic-ai/claude-code", true
	case "gemini":
		return "@google/gemini-cli", true
	case "grok":
		return "@xai-official/grok", true
	default:
		return "", false
	}
}

func fetchManagedArchiveWithContext(ctx context.Context, id, version, dest string) error {
	args, err := NPMPrefixArgs(id, version, dest)
	if err != nil {
		return err
	}
	command := exec.CommandContext(ctx, args[0], args[1:]...)
	if command.Err != nil {
		return command.Err
	}
	logs, err := os.MkdirTemp("", "acm-npm-logs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(logs)
	diagnostics, err := os.Create(filepath.Join(logs, "stderr"))
	if err != nil {
		return err
	}
	defer diagnostics.Close()
	command.Stderr = diagnostics
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToLower(key) {
		case "npm_config_logs_dir", "npm_config_logs_max":
			continue
		}
		command.Env = append(command.Env, entry)
	}
	command.Env = append(command.Env, "npm_config_logs_dir="+logs, "npm_config_logs_max=0")
	setChildProcessGroup(command)
	// npm diagnostics stay private and outside the package tree. Only known
	// error identifiers are read back. A file avoids waiting on inherited pipes.
	if err = command.Start(); err == nil {
		err = command.Wait()
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		if command.Process != nil {
			// The group can still have members after npm itself exits.
			_ = command.Cancel()
		}
		switch ctx.Err() {
		case context.DeadlineExceeded:
			return fmt.Errorf("%w: deadline reached: %w", ErrNPMInstall, ctx.Err())
		case context.Canceled:
			return fmt.Errorf("%w: %w", ErrNPMInstall, ctx.Err())
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return npmInstallError(diagnostics, args[len(args)-1], fmt.Errorf("%w: %s", ErrNPMInstall, exit.ProcessState))
		}
		return fmt.Errorf("%w: could not start npm", ErrNPMInstall)
	}
	return linkNPMBin(dest, id)
}

func npmInstallError(diagnostics *os.File, requested string, failure error) error {
	if _, err := diagnostics.Seek(0, io.SeekStart); err != nil {
		return failure
	}
	lines := bufio.NewScanner(io.LimitReader(diagnostics, 64<<10))
	code, missingVersion, missingPackage := "", false, false
	var registryErr *NPMRegistryError
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		message := strings.TrimPrefix(strings.TrimPrefix(line, "npm error "), "npm ERR! ")
		if message != line {
			switch message {
			case "code ENETUNREACH", "code EHOSTUNREACH", "code ECONNREFUSED", "code ECONNRESET", "code ENOTFOUND", "code EAI_AGAIN":
				registryErr = &NPMRegistryError{cause: failure}
			case "code ETIMEDOUT", "code ESOCKETTIMEDOUT", "code ERR_SOCKET_TIMEOUT":
				registryErr = &NPMRegistryError{Timeout: true, cause: failure}
			}
		}
		switch message {
		case "code ETARGET", "code E404":
			code = strings.TrimPrefix(message, "code ")
		case "notarget No matching version found for " + requested + ".":
			missingVersion = true
		case "404  '" + requested + "' is not in this registry.", "404 '" + requested + "' is not in this registry.":
			missingPackage = true
		}
	}
	if (code == "ETARGET" && missingVersion) || (code == "E404" && missingPackage) {
		return ErrClientVersionResolution
	}
	if registryErr != nil {
		return registryErr
	}
	return failure
}

func npmLatest(ctx context.Context, client *http.Client, pkg string) (string, error) {
	url := "https://registry.npmjs.org/" + strings.ReplaceAll(pkg, "/", "%2f") + "/latest"
	body, err := getBody(ctx, client, url)
	if err != nil {
		return "", err
	}
	var payload struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", err
	}
	if err := validateManagedVersion(payload.Version); err != nil {
		return "", fmt.Errorf("%s latest has no exact version", pkg)
	}
	return payload.Version, nil
}

func getBody(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	if client == nil {
		client = http.DefaultClient
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s returned %s", url, response.Status)
	}
	return io.ReadAll(io.LimitReader(response.Body, 1<<20))
}

func linkNPMBin(dest, id string) error {
	spec, ok := knownManagedClient(id)
	if !ok {
		return fmt.Errorf("%s: unknown client", id)
	}
	target := filepath.Join(dest, spec.Binary)
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		_, err = managedLauncher(dest, spec.Binary)
		return err
	}
	bin := filepath.Join(dest, "bin")
	if info, err := os.Lstat(bin); err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s: npm bin path must be a directory within the version directory", id)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	source := filepath.Join("bin", spec.Binary)
	if _, err := os.Lstat(filepath.Join(dest, source)); errors.Is(err, os.ErrNotExist) {
		nested := filepath.Join("node_modules", ".bin", spec.Binary)
		if _, err := managedLauncher(dest, nested); err != nil {
			return fmt.Errorf("%s: %s is not a valid launcher in the npm prefix: %w", id, spec.Binary, err)
		}
		if err := makeManagedDir(dest, bin); err != nil {
			return err
		}
		if err := os.Symlink(filepath.Join("..", nested), filepath.Join(dest, source)); err != nil {
			return err
		}
	} else if _, err := managedLauncher(dest, source); err != nil {
		return err
	}
	return os.Symlink(source, target)
}
