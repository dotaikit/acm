package core

import (
	"context"
	"encoding/json"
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

func ManagedClientLatest(id string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), MetadataTimeout)
	defer cancel()
	return latestManagedVersion(ctx, http.DefaultClient, id)
}

func FetchManagedClient(id, version, dest string) error {
	return fetchManagedArchive(id, version, dest)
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
	if version == "" || strings.Contains(version, "/") || strings.Contains(version, "..") {
		return nil, fmt.Errorf("invalid version %q", version)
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

func fetchManagedArchive(id, version, dest string) error {
	args, err := NPMPrefixArgs(id, version, dest)
	if err != nil {
		return err
	}
	command := exec.Command(args[0], args[1:]...)
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	if err := command.Run(); err != nil {
		return err
	}
	return linkNPMBin(dest, id)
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
	if payload.Version == "" {
		return "", fmt.Errorf("%s latest has no version", pkg)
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
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	source := filepath.Join(dest, "bin", spec.Binary)
	if _, err := os.Stat(source); err != nil {
		nested := filepath.Join(dest, "node_modules", ".bin", spec.Binary)
		if _, nestedErr := os.Stat(nested); nestedErr != nil {
			return fmt.Errorf("%s: %s is not in the npm prefix", id, spec.Binary)
		}
		if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(filepath.Join("..", "node_modules", ".bin", spec.Binary), source); err != nil {
			return err
		}
	}
	return os.Symlink(filepath.Join("bin", spec.Binary), target)
}
