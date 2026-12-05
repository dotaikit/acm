package core

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	DefaultGitHubAPIBaseURL = "https://api.github.com"
	DefaultReleaseOwner     = "dotaikit"
	DefaultReleaseRepo      = "acm"
	upgradeQueryTimeout     = 10 * time.Second
	upgradeQueryNotice      = time.Second
	upgradeDownloadIdle     = 5 * time.Second
	upgradeDownloadTimeout  = 30 * time.Second
	upgradeChecksumLimit    = 1 << 20
	upgradeArchiveLimit     = 64 << 20
	upgradeBinaryLimit      = 64 << 20
	upgradeExpandedTarLimit = 96 << 20
)

var ErrSelfUpdateUnsupported = errors.New("self-update unsupported on this platform")
var ErrPackageManagedInstall = errors.New("package-manager-managed install")
var ErrUpgradeInstall = errors.New("installation failed: could not replace executable")
var ErrNoStableRelease = errors.New("no stable published release available")
var ErrUpgradeChannel = errors.New("invalid update channel settings")
var ErrUpgradeNetwork = errors.New("network request failed")
var ErrUpgradeQueryDeadline = fmt.Errorf("query deadline exceeded (%s)", upgradeQueryTimeout)
var ErrUpgradeDownload = errors.New("download failed")
var ErrUpgradeVerification = errors.New("verification failed")

var errUpgradeDownloadDeadline = fmt.Errorf("download deadline exceeded (%s)", upgradeDownloadTimeout)
var errUpgradeBinarySize = fmt.Errorf("expanded binary exceeds %d MiB limit", upgradeBinaryLimit>>20)

var releaseVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-pre\.([1-9][0-9]*))?$`)

type UpgradeOptions struct {
	APIBaseURL      string
	Owner           string
	Repo            string
	Current         string
	Channel         string
	GOOS            string
	GOARCH          string
	Executable      string
	TempDir         string
	Client          *http.Client
	SkipInstall     bool
	AllowDowngrade  bool
	QueryPending    func()
	DownloadPending func(name string)
}

type UpgradeResult struct {
	CurrentVersion string
	LatestVersion  string
	Channel        string
	AssetName      string
	AssetURL       string
	ChecksumURL    string
	Checksum       string
	Executable     string
	PackageManager string
	UpgradeCommand string
	Updated        bool
	AlreadyLatest  bool
	CheckOnly      bool
}

type PackageManagerInstall struct {
	Manager        string
	UpgradeCommand string
}

type releaseInfo struct {
	TagName     string         `json:"tag_name"`
	Draft       bool           `json:"draft"`
	Prerelease  bool           `json:"prerelease"`
	PublishedAt string         `json:"published_at"`
	Assets      []releaseAsset `json:"assets"`
}

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func CheckUpgrade(ctx context.Context, options UpgradeOptions) (UpgradeResult, error) {
	return queryUpgrade(ctx, options.withDefaults(), true)
}

func Upgrade(ctx context.Context, options UpgradeOptions) (UpgradeResult, error) {
	options = options.withDefaults()
	result, err := queryUpgrade(ctx, options, false)
	if err != nil {
		return result, err
	}
	return InstallUpgrade(ctx, options, result)
}

func queryUpgrade(ctx context.Context, options UpgradeOptions, checkOnly bool) (UpgradeResult, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, upgradeQueryTimeout, ErrUpgradeQueryDeadline)
	defer cancel()
	if options.QueryPending != nil {
		timer := time.AfterFunc(upgradeQueryNotice, options.QueryPending)
		defer timer.Stop()
	}
	release, newer, err := resolveUpgradeRelease(ctx, options)
	if err != nil {
		return UpgradeResult{}, upgradeQueryError(ctx, err)
	}
	if !newer {
		if checkOnly || !options.AllowDowngrade {
			return alreadyLatestResult(options, checkOnly), nil
		}
		release, err = fetchLatestRelease(ctx, options)
		if err != nil {
			return UpgradeResult{}, upgradeQueryError(ctx, err)
		}
	}
	result, err := buildUpgradeResult(options, release, checkOnly)
	if err != nil {
		return UpgradeResult{}, upgradeQueryError(ctx, err)
	}
	return result, nil
}

func upgradeQueryError(ctx context.Context, err error) error {
	if errors.Is(context.Cause(ctx), ErrUpgradeQueryDeadline) {
		return fmt.Errorf("release query failed: %w (%w)", err, ErrUpgradeQueryDeadline)
	}
	return fmt.Errorf("release query failed: %w", err)
}

// InstallUpgrade downloads and installs the exact release selected by CheckUpgrade.
func InstallUpgrade(ctx context.Context, options UpgradeOptions, result UpgradeResult) (UpgradeResult, error) {
	options = options.withDefaults()
	result.CheckOnly = false
	if result.AlreadyLatest && !options.AllowDowngrade {
		return result, nil
	}
	if result.PackageManager != "" {
		return result, ErrPackageManagedInstall
	}
	if options.GOOS == "windows" {
		return result, ErrSelfUpdateUnsupported
	}
	if options.SkipInstall {
		return result, nil
	}

	downloadCtx, cancelDownload := context.WithTimeoutCause(ctx, upgradeDownloadTimeout, errUpgradeDownloadDeadline)
	defer cancelDownload()
	var checksums bytes.Buffer
	err := downloadUpgradeAsset(downloadCtx, options, &checksums, result.ChecksumURL, "checksums.txt", upgradeChecksumLimit)
	if err != nil {
		return UpgradeResult{}, fmt.Errorf("%w (checksum): %w", ErrUpgradeDownload, err)
	}
	expected, err := checksumFor(checksums.Bytes(), result.AssetName)
	if err != nil {
		return UpgradeResult{}, fmt.Errorf("%w: %w", ErrUpgradeVerification, err)
	}
	archive, err := os.CreateTemp(options.TempDir, ".acm-release-*")
	if err != nil {
		return UpgradeResult{}, fmt.Errorf("%w (archive): could not create temporary file", ErrUpgradeDownload)
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	hash := sha256.New()
	err = downloadUpgradeAsset(downloadCtx, options, io.MultiWriter(archive, hash), result.AssetURL, result.AssetName, upgradeArchiveLimit)
	if err != nil {
		return UpgradeResult{}, fmt.Errorf("%w (archive): %w", ErrUpgradeDownload, err)
	}
	cancelDownload()
	actual := hex.EncodeToString(hash.Sum(nil))
	if actual != expected {
		return UpgradeResult{}, fmt.Errorf("%w: checksum mismatch", ErrUpgradeVerification)
	}
	result.Checksum = expected

	binary, err := extractBinary(archive, result.AssetName)
	if err != nil {
		if errors.Is(err, errUpgradeBinarySize) {
			return UpgradeResult{}, fmt.Errorf("%w: %w", ErrUpgradeVerification, err)
		}
		return UpgradeResult{}, fmt.Errorf("%w: invalid release archive", ErrUpgradeVerification)
	}
	executable := resolveExecutablePath(result.Executable)
	if executable == "" {
		return UpgradeResult{}, ErrUpgradeInstall
	}
	result.Executable = executable
	if err := replaceExecutable(executable, binary); err != nil {
		return UpgradeResult{}, ErrUpgradeInstall
	}
	result.Updated = true
	return result, nil
}

func (options UpgradeOptions) withDefaults() UpgradeOptions {
	if options.APIBaseURL == "" {
		options.APIBaseURL = DefaultGitHubAPIBaseURL
	}
	if options.Owner == "" {
		options.Owner = DefaultReleaseOwner
	}
	if options.Repo == "" {
		options.Repo = DefaultReleaseRepo
	}
	if options.Current == "" {
		options.Current = Version
	}
	if options.GOOS == "" {
		options.GOOS = runtime.GOOS
	}
	if options.GOARCH == "" {
		options.GOARCH = runtime.GOARCH
	}
	if options.Client == nil {
		options.Client = &http.Client{}
	}
	if options.Channel == "stable" {
		options.Channel = ""
	}
	return options
}

func (options UpgradeOptions) validateChannel() error {
	if options.Channel != "" && options.Channel != "pre" {
		return errors.New("invalid update channel")
	}
	return nil
}

func channelName(options UpgradeOptions) string {
	if options.Channel == "pre" {
		return "pre"
	}
	return "stable"
}

func alreadyLatestResult(options UpgradeOptions, checkOnly bool) UpgradeResult {
	current := normalizeVersion(options.Current)
	return UpgradeResult{
		CurrentVersion: current,
		LatestVersion:  current,
		Channel:        channelName(options),
		AlreadyLatest:  true,
		CheckOnly:      checkOnly,
	}
}

func resolveUpgradeRelease(ctx context.Context, options UpgradeOptions) (releaseInfo, bool, error) {
	if err := options.validateChannel(); err != nil {
		return releaseInfo{}, false, err
	}
	releases, err := listReleases(ctx, options)
	if err != nil {
		return releaseInfo{}, false, err
	}
	var release releaseInfo
	if options.Channel == "pre" {
		release, err = selectPreChannelRelease(releases)
	} else {
		release, err = fetchLatestRelease(ctx, options)
		if err == nil && !formalCandidate(release, preEpoch(releases)) {
			err = ErrNoStableRelease
		}
	}
	if err != nil {
		return releaseInfo{}, false, err
	}
	comparison, err := compareReleaseVersions(release.TagName, options.Current)
	if err != nil {
		return releaseInfo{}, false, err
	}
	return release, comparison > 0, nil
}

func listReleases(ctx context.Context, options UpgradeOptions) ([]releaseInfo, error) {
	var all []releaseInfo
	for page := 1; page <= 3; page++ {
		url := fmt.Sprintf("%s/repos/%s/%s/releases?per_page=100&page=%d", strings.TrimRight(options.APIBaseURL, "/"), options.Owner, options.Repo, page)
		var releases []releaseInfo
		if err := getJSON(ctx, options.Client, url, &releases); err != nil {
			return nil, fmt.Errorf("fetch releases: %w", err)
		}
		if len(releases) > 100 {
			return nil, errors.New("invalid GitHub release list response")
		}
		all = append(all, releases...)
		if len(releases) < 100 {
			break
		}
	}
	return all, nil
}

func selectPreChannelRelease(releases []releaseInfo) (releaseInfo, error) {
	epoch := preEpoch(releases)
	var best *releaseInfo
	for i := range releases {
		if !preChannelCandidate(releases[i], epoch) {
			continue
		}
		if best == nil {
			best = &releases[i]
			continue
		}
		comparison, err := compareReleaseVersions(releases[i].TagName, best.TagName)
		if err != nil {
			return releaseInfo{}, err
		}
		if comparison > 0 {
			best = &releases[i]
		}
	}
	if best == nil {
		return releaseInfo{}, errors.New("no release available in the pre-release channel")
	}
	return *best, nil
}

func preEpoch(releases []releaseInfo) string {
	epoch := ""
	for _, release := range releases {
		if !validPreRelease(release) || release.PublishedAt == "" {
			continue
		}
		if epoch == "" || release.PublishedAt < epoch {
			epoch = release.PublishedAt
		}
	}
	return epoch
}

func preChannelCandidate(release releaseInfo, epoch string) bool {
	if validPreRelease(release) {
		return true
	}
	return formalCandidate(release, epoch)
}

func formalCandidate(release releaseInfo, epoch string) bool {
	if !validStableRelease(release) {
		return false
	}
	if epoch == "" {
		return true
	}
	return release.PublishedAt != "" && release.PublishedAt >= epoch
}

func validPreRelease(release releaseInfo) bool {
	version := normalizeVersion(release.TagName)
	return !release.Draft && release.Prerelease && strings.Contains(version, "-pre.") && releaseVersionPattern.MatchString(version)
}

func validStableRelease(release releaseInfo) bool {
	version := normalizeVersion(release.TagName)
	return !release.Draft && !release.Prerelease && !strings.Contains(version, "-pre.") && releaseVersionPattern.MatchString(version)
}

func compareReleaseVersions(next, current string) (int, error) {
	nextParts := releaseVersionPattern.FindStringSubmatch(normalizeVersion(next))
	if nextParts == nil {
		return 0, fmt.Errorf("invalid release version %q", normalizeVersion(next))
	}
	currentParts := releaseVersionPattern.FindStringSubmatch(normalizeVersion(current))
	if currentParts == nil {
		return 1, nil
	}
	for index := 1; index <= 3; index++ {
		if comparison := compareVersionPart(nextParts[index], currentParts[index]); comparison != 0 {
			return comparison, nil
		}
	}
	if nextParts[4] == "" && currentParts[4] != "" {
		return 1, nil
	}
	if nextParts[4] != "" && currentParts[4] == "" {
		return -1, nil
	}
	return compareVersionPart(nextParts[4], currentParts[4]), nil
}

func compareVersionPart(next, current string) int {
	if len(next) != len(current) {
		if len(next) < len(current) {
			return -1
		}
		return 1
	}
	if next == current {
		return 0
	}
	if next < current {
		return -1
	}
	return 1
}

func fetchLatestRelease(ctx context.Context, options UpgradeOptions) (releaseInfo, error) {
	url := strings.TrimRight(options.APIBaseURL, "/") + "/repos/" + options.Owner + "/" + options.Repo + "/releases/latest"
	var release releaseInfo
	if err := getJSON(ctx, options.Client, url, &release); err != nil {
		return releaseInfo{}, fmt.Errorf("fetch latest release: %w", err)
	}
	if release.TagName == "" {
		return releaseInfo{}, errors.New("latest release missing tag_name")
	}
	return release, nil
}

func getJSON(ctx context.Context, client *http.Client, url string, dest any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return errors.New("invalid request")
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "acm")
	response, err := client.Do(request)
	if err != nil {
		return safeUpgradeNetworkError(ctx, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return &upgradeHTTPError{status: response.StatusCode}
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(dest); err != nil {
		if ctx.Err() != nil {
			return safeUpgradeNetworkError(ctx, err)
		}
		return errors.New("invalid release response")
	}
	return nil
}

type upgradeHTTPError struct{ status int }

func (err *upgradeHTTPError) Error() string { return fmt.Sprintf("HTTP status %d", err.status) }

func (err *upgradeHTTPError) Is(target error) bool { return target == ErrUpgradeNetwork }

type upgradeNetworkError string

func (err upgradeNetworkError) Error() string { return string(err) }

func (err upgradeNetworkError) Is(target error) bool { return target == ErrUpgradeNetwork }

func safeUpgradeNetworkError(ctx context.Context, err error) error {
	var network net.Error
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		return upgradeNetworkError("request timed out")
	case errors.Is(ctx.Err(), context.Canceled), errors.Is(err, context.Canceled):
		return errors.New("request cancelled")
	case errors.As(err, &network) && network.Timeout():
		return upgradeNetworkError("request timed out")
	default:
		return ErrUpgradeNetwork
	}
}

func ReadUpdateChannel(home string) (string, error) {
	if home == "" {
		return "", nil
	}
	data, err := os.ReadFile(filepath.Join(home, ".acm", "update.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", ErrUpgradeChannel
	}
	var settings struct {
		Channel string `json:"channel"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return "", ErrUpgradeChannel
	}
	if settings.Channel != "" && settings.Channel != "pre" {
		return "", ErrUpgradeChannel
	}
	return settings.Channel, nil
}

func WriteUpdateChannel(home, channel string) error {
	if home == "" {
		return errors.New("home directory is required")
	}
	if channel != "" && channel != "pre" && channel != "stable" {
		return errors.New("invalid update channel")
	}
	path := filepath.Join(home, ".acm", "update.json")
	if channel == "" || channel == "stable" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(path, []byte("{\"channel\":\"pre\"}\n"), 0o600)
}

func buildUpgradeResult(options UpgradeOptions, release releaseInfo, checkOnly bool) (UpgradeResult, error) {
	latest := normalizeVersion(release.TagName)
	if !releaseVersionPattern.MatchString(latest) {
		return UpgradeResult{}, errors.New("invalid release version")
	}
	assetName := artifactName(latest, options.GOOS, options.GOARCH)
	assetURL, err := findAssetURL(release, assetName)
	if err != nil {
		return UpgradeResult{}, err
	}
	checksumURL, err := findAssetURL(release, "checksums.txt")
	if err != nil {
		return UpgradeResult{}, err
	}
	executable := resolveExecutablePath(options.Executable)
	managedInstall := DetectPackageManagerInstall(executable)
	return UpgradeResult{
		CurrentVersion: normalizeVersion(options.Current),
		LatestVersion:  latest,
		Channel:        channelName(options),
		AssetName:      assetName,
		AssetURL:       assetURL,
		ChecksumURL:    checksumURL,
		Executable:     executable,
		PackageManager: managedInstall.Manager,
		UpgradeCommand: managedInstall.UpgradeCommand,
		AlreadyLatest:  normalizeVersion(options.Current) == latest,
		CheckOnly:      checkOnly,
	}, nil
}

func resolveExecutablePath(executable string) string {
	if executable == "" {
		var err error
		executable, err = os.Executable()
		if err != nil {
			return ""
		}
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		return resolved
	}
	return executable
}

func DetectPackageManagerInstall(executable string) PackageManagerInstall {
	normalized := strings.ReplaceAll(executable, "\\", "/")
	normalized = filepath.ToSlash(normalized)
	normalized = strings.ToLower(normalized)

	if strings.Contains(normalized, "/cellar/acm/") {
		return PackageManagerInstall{
			Manager:        "homebrew",
			UpgradeCommand: "brew update && brew upgrade acm",
		}
	}
	if strings.Contains(normalized, "/scoop/apps/acm/") || strings.HasSuffix(normalized, "/scoop/shims/acm.exe") {
		return PackageManagerInstall{
			Manager:        "scoop",
			UpgradeCommand: "scoop update acm",
		}
	}
	return PackageManagerInstall{}
}

func artifactName(version, goos, goarch string) string {
	extension := ".tar.gz"
	if goos == "windows" {
		extension = ".zip"
	}
	return fmt.Sprintf("acm_%s_%s_%s%s", version, goos, goarch, extension)
}

func normalizeVersion(version string) string {
	version = strings.TrimSpace(version)
	version = strings.TrimPrefix(version, "v")
	return version
}

func findAssetURL(release releaseInfo, name string) (string, error) {
	for _, asset := range release.Assets {
		if asset.Name == name {
			if asset.BrowserDownloadURL == "" {
				return "", fmt.Errorf("asset %s has no download URL", name)
			}
			return asset.BrowserDownloadURL, nil
		}
	}
	return "", fmt.Errorf("release asset %s not found", name)
}

var errUpgradeDownloadIdle = fmt.Errorf("no download progress for %s", upgradeDownloadIdle)

func downloadUpgradeAsset(ctx context.Context, options UpgradeOptions, dest io.Writer, url, name string, limit int64) error {
	if options.DownloadPending != nil {
		timer := time.AfterFunc(upgradeQueryNotice, func() { options.DownloadPending(name) })
		defer timer.Stop()
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	progress := &downloadProgress{deadline: time.Now().Add(upgradeDownloadIdle)}
	progress.mu.Lock()
	progress.timer = time.AfterFunc(upgradeDownloadIdle, func() {
		progress.mu.Lock()
		defer progress.mu.Unlock()
		if progress.deadline.IsZero() {
			return
		}
		if remaining := time.Until(progress.deadline); remaining > 0 {
			progress.timer.Reset(remaining)
			return
		}
		cancel(errUpgradeDownloadIdle)
	})
	progress.mu.Unlock()
	defer progress.stop()

	response, err := startUpgradeDownload(ctx, options.Client, url)
	if err == nil {
		defer response.Body.Close()
		sizeError := fmt.Errorf("response exceeds %d MiB limit", limit>>20)
		if response.ContentLength > limit {
			return sizeError
		}
		progress.advance()
		body := progressReader{Reader: response.Body, progress: progress}
		var written int64
		written, err = io.Copy(dest, io.LimitReader(body, limit+1))
		if written > limit {
			return sizeError
		}
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		if err == nil {
			return nil
		}
		err = safeUpgradeNetworkError(ctx, err)
	}
	switch cause := context.Cause(ctx); cause {
	case errUpgradeDownloadIdle, errUpgradeDownloadDeadline:
		return cause
	default:
		return err
	}
}

func startUpgradeDownload(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.New("invalid request")
	}
	request.Header.Set("User-Agent", "acm")
	response, err := client.Do(request)
	if err != nil {
		return nil, safeUpgradeNetworkError(ctx, err)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("HTTP status %d", response.StatusCode)
	}
	return response, nil
}

type downloadProgress struct {
	mu       sync.Mutex
	deadline time.Time
	timer    *time.Timer
}

func (p *downloadProgress) advance() {
	p.mu.Lock()
	p.deadline = time.Now().Add(upgradeDownloadIdle)
	p.mu.Unlock()
}

func (p *downloadProgress) stop() {
	p.mu.Lock()
	p.deadline = time.Time{}
	p.timer.Stop()
	p.mu.Unlock()
}

type progressReader struct {
	io.Reader
	progress *downloadProgress
}

func (r progressReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n > 0 {
		r.progress.advance()
	}
	return n, err
}

func checksumFor(content []byte, assetName string) (string, error) {
	lines := strings.Split(string(content), "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[1] == assetName {
			if len(fields[0]) != sha256.Size*2 {
				return "", fmt.Errorf("invalid checksum for %s", assetName)
			}
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("checksum for %s not found", assetName)
}

func extractBinary(archive *os.File, assetName string) ([]byte, error) {
	if strings.HasSuffix(assetName, ".zip") {
		info, err := archive.Stat()
		if err != nil {
			return nil, err
		}
		return extractZipBinary(archive, info.Size())
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return extractTarGzipBinary(archive)
}

func extractTarGzipBinary(archive io.Reader) ([]byte, error) {
	gzipReader, err := gzip.NewReader(archive)
	if err != nil {
		return nil, err
	}
	defer gzipReader.Close()
	tarReader := tar.NewReader(io.LimitReader(gzipReader, upgradeExpandedTarLimit))
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if header.Typeflag == tar.TypeReg && filepath.Base(header.Name) == "acm" {
			if header.Size > upgradeBinaryLimit {
				return nil, errUpgradeBinarySize
			}
			return readUpgradeBinary(tarReader)
		}
	}
	return nil, errors.New("acm binary not found in tar.gz")
}

func extractZipBinary(archive io.ReaderAt, size int64) ([]byte, error) {
	reader, err := zip.NewReader(archive, size)
	if err != nil {
		return nil, err
	}
	for _, file := range reader.File {
		if filepath.Base(file.Name) != "acm.exe" || !file.Mode().IsRegular() {
			continue
		}
		if file.UncompressedSize64 > upgradeBinaryLimit {
			return nil, errUpgradeBinarySize
		}
		handle, err := file.Open()
		if err != nil {
			return nil, err
		}
		defer handle.Close()
		return readUpgradeBinary(handle)
	}
	return nil, errors.New("acm.exe binary not found in zip")
}

func readUpgradeBinary(reader io.Reader) ([]byte, error) {
	binary, err := io.ReadAll(io.LimitReader(reader, upgradeBinaryLimit+1))
	if len(binary) > upgradeBinaryLimit {
		return nil, errUpgradeBinarySize
	}
	return binary, err
}

func replaceExecutable(path string, content []byte) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".acm-upgrade-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err := temp.Write(content); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Chmod(0o755); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}

	backup := path + ".old"
	_ = os.Remove(backup)
	if err := os.Rename(path, backup); err != nil {
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Rename(backup, path)
		return err
	}
	return nil
}
