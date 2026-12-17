package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// MetadataTimeout bounds each request for version metadata.
const MetadataTimeout = 15 * time.Second
const npmInstallTimeout = 5 * time.Minute

var ErrNPMInstall = errors.New("npm install failed")
var errNPMView = errors.New("npm view failed")
var errNPMPlatform = fmt.Errorf("%w (EBADPLATFORM)", ErrNPMInstall)

// NPMRegistryError records a network failure reported by npm without exposing its diagnostics.
type NPMRegistryError struct {
	Timeout bool
	cause   error
}

func (e *NPMRegistryError) Error() string { return e.cause.Error() }
func (e *NPMRegistryError) Unwrap() error { return e.cause }

const npmRegistryEnv = "ACM_NPM_REGISTRY"

func npmRegistry() (string, error) {
	value := os.Getenv(npmRegistryEnv)
	if value == "" {
		return "", nil
	}
	u, err := url.Parse(value)
	if err == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") && !strings.ContainsAny(value, " \t\n\r") {
		if u.Port() == "" {
			return value, nil
		}
		if _, err := strconv.ParseUint(u.Port(), 10, 16); err == nil {
			return value, nil
		}
	}
	return "", fail(1, npmRegistryEnv+" must be an absolute http or https URL", nothingChanged, "Correct or unset "+npmRegistryEnv+" and retry")
}

// NPMRegistryLabel describes the effective choice without exposing credentials.
func NPMRegistryLabel() string {
	value, err := npmRegistry()
	if err != nil {
		return ""
	}
	if value == "" {
		return "npm configured registry"
	}
	u, _ := url.Parse(value)
	u.User, u.RawQuery, u.ForceQuery, u.Fragment = nil, "", false, ""
	return RedactURLs(u.String())
}

func ManagedClientLatestContext(ctx context.Context, id string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, MetadataTimeout)
	defer cancel()
	pkg, ok := npmPackage(id)
	if !ok {
		return "", fmt.Errorf("%s: unknown client", id)
	}
	var output clientVersionOutput
	if err := runNPM(ctx, []string{"npm", "view", pkg + "@latest", "version"}, &output); err != nil {
		return "", err
	}
	version := strings.TrimSpace(output.String())
	if validateManagedVersion(version) != nil {
		return "", fmt.Errorf("%s latest has no exact version", pkg)
	}
	return version, nil
}

func FetchManagedClient(id, version, dest string) error {
	return FetchManagedClientContext(context.Background(), id, version, dest)
}

func FetchManagedClientContext(ctx context.Context, id, version, dest string) error {
	ctx, cancel := context.WithTimeout(ctx, npmInstallTimeout)
	defer cancel()
	return fetchManagedArchiveWithContext(ctx, id, version, dest)
}

func NPMPrefixArgs(id, version, dest string) ([]string, error) {
	pkg, ok := npmPackage(id)
	if !ok {
		return nil, fmt.Errorf("%s: not an npm-prefix install", id)
	}
	if version == "" {
		version = "latest"
	} else if err := validateManagedVersion(version); err != nil {
		return nil, err
	}
	return []string{"npm", "install", "--prefix", dest, "--no-fund", "--no-audit", pkg + "@" + version}, nil
}

func npmPackage(id string) (string, bool) {
	spec, ok := knownManagedClient(id)
	return spec.npmPackage, ok
}

func fetchManagedArchiveWithContext(ctx context.Context, id, version, dest string) error {
	args, err := NPMPrefixArgs(id, version, dest)
	if err != nil {
		return err
	}
	if err := runNPM(ctx, args, nil); err != nil {
		return err
	}
	return linkNPMBin(dest, id)
}

func runNPM(ctx context.Context, args []string, stdout io.Writer) error {
	registry, err := npmRegistry()
	if err != nil {
		return err
	}
	requested := args[len(args)-1]
	failure := ErrNPMInstall
	if args[1] == "view" {
		requested = args[2]
		failure = errNPMView
	}
	if registry != "" {
		args = append(args, "--registry", registry)
	}
	command := exec.CommandContext(ctx, args[0], args[1:]...)
	command.Stdout = stdout
	command.WaitDelay = 100 * time.Millisecond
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
			return fmt.Errorf("%w: deadline reached: %w", failure, ctx.Err())
		case context.Canceled:
			return fmt.Errorf("%w: %w", failure, ctx.Err())
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return npmCommandError(diagnostics, requested, fmt.Errorf("%w: %s", failure, exit.ProcessState))
		}
		return fmt.Errorf("%w: could not start npm", failure)
	}
	return nil
}

func npmCommandError(diagnostics *os.File, requested string, failure error) error {
	if _, err := diagnostics.Seek(0, io.SeekStart); err != nil {
		return failure
	}
	lines := bufio.NewScanner(io.LimitReader(diagnostics, 64<<10))
	code, missingVersion, missingPackage := "", false, false
	var registryErr *NPMRegistryError
	var cause string
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		message := strings.TrimPrefix(strings.TrimPrefix(line, "npm error "), "npm ERR! ")
		if message != line {
			switch message {
			case "code EBADPLATFORM":
				if errors.Is(failure, ErrNPMInstall) {
					return errNPMPlatform
				}
			case "code ENETUNREACH", "code EHOSTUNREACH", "code ECONNREFUSED", "code ECONNRESET", "code ENOTFOUND", "code EAI_AGAIN",
				"code ETIMEDOUT", "code ESOCKETTIMEDOUT", "code ERR_SOCKET_TIMEOUT":
				registryErr = &NPMRegistryError{
					Timeout: message == "code ETIMEDOUT" || message == "code ESOCKETTIMEDOUT" || message == "code ERR_SOCKET_TIMEOUT",
					cause:   fmt.Errorf("%w (%s)", failure, strings.TrimPrefix(message, "code ")),
				}
			case "code EPIPE", "code ECONNABORTED", "code EPROTO", "code ERR_TLS_CERT_ALTNAME_INVALID",
				"code CERT_HAS_EXPIRED", "code UNABLE_TO_GET_ISSUER_CERT_LOCALLY", "code SELF_SIGNED_CERT_IN_CHAIN", "code DEPTH_ZERO_SELF_SIGNED_CERT":
				cause = strings.TrimPrefix(message, "code ")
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
	if code != "" {
		// Only suggest changing a pin when npm named the requested package,
		// since a missing dependency can also cause E404 or ETARGET.
		if (code == "ETARGET" && missingVersion) || (code == "E404" && missingPackage) {
			failure = ErrClientVersionResolution
		}
		return fmt.Errorf("%w (%s from %s). Retry once with ACM_NPM_REGISTRY=<url>", failure, code, NPMRegistryLabel())
	}
	if cause != "" {
		return fmt.Errorf("%w (%s)", failure, cause)
	}
	if registryErr != nil {
		return registryErr
	}
	return failure
}

// stagedClientVersion reads the package npm actually selected for @latest.
// Keep manifest resolution inside the stage, just like launcher resolution.
func stagedClientVersion(dir string, spec ManagedClient) (string, error) {
	path, err := managedLauncher(dir, filepath.Join("node_modules", filepath.FromSlash(spec.npmPackage), "package.json"))
	if err != nil {
		return "", fmt.Errorf("%s: cannot read the staged package.json: %w", spec.ID, err)
	}
	data, err := os.ReadFile(path)
	var manifest struct {
		Version string `json:"version"`
	}
	if err != nil || json.Unmarshal(data, &manifest) != nil || validateManagedVersion(manifest.Version) != nil {
		return "", fmt.Errorf("%s: staged package.json must contain an exact SemVer version", spec.ID)
	}
	return manifest.Version, nil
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
