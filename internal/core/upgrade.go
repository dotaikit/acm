package core

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"acm/internal/releaseauth"
)

const (
	DefaultGitHubAPIBaseURL = "https://api.github.com"
	DefaultReleaseOwner     = "dotaikit"
	DefaultReleaseRepo      = "acm"
	upgradeQueryTimeout     = 10 * time.Second
	upgradeDownloadIdle     = 45 * time.Second
	upgradeDownloadWaiting  = 10 * time.Second
	// A full 64 MiB archive and 1 MiB checksum file take under 57 minutes at 20 KB/s.
	upgradeDownloadTimeout  = time.Hour
	upgradeChecksumLimit    = 1 << 20
	upgradeArchiveLimit     = 64 << 20
	upgradeBinaryLimit      = 64 << 20
	upgradeExpandedTarLimit = 96 << 20
	upgradeChannelLimit     = 4 << 10
)

var ErrSelfUpdateUnsupported = errors.New("self-update unsupported on this platform")
var ErrPackageManagedInstall = errors.New("package-manager-managed install")
var ErrUpgradeInstall = errors.New("installation failed: could not replace executable")
var ErrNoStableRelease = errors.New("no stable published release available with signed assets")
var ErrUpgradeChannel = errors.New("invalid update channel settings")
var ErrUpgradeNetwork = errors.New("network request failed")
var ErrUpgradeQueryDeadline = fmt.Errorf("query deadline exceeded (%s)", upgradeQueryTimeout)
var ErrUpgradeDownload = errors.New("download failed")
var ErrUpgradeVerification = errors.New("verification failed")

var errUpgradeDownloadDeadline = errors.New("total download time limit exceeded")
var errNoPreRelease = errors.New("no signed release available in the pre-release channel; see the README for signed install instructions")
var errUpgradeBinarySize = fmt.Errorf("expanded binary exceeds %d MiB limit", upgradeBinaryLimit>>20)

var releaseVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-pre\.([1-9][0-9]*))?$`)

type UpgradeOptions struct {
	APIBaseURL        string
	Owner             string
	Repo              string
	Current           string
	Channel           string
	GOOS              string
	GOARCH            string
	runningGOARCH     string
	Executable        string
	TempDir           string
	Client            *http.Client
	SkipInstall       bool
	AllowDowngrade    bool
	Progress          func(UpgradeProgress)
	DownloadTimeout   time.Duration
	DownloadIdle      time.Duration
	PhaseComplete     func(phase string, elapsed time.Duration)
	ReleaseKey        ed25519.PublicKey // Overrides the trust root in in-process fixtures.
	WithdrawnVersions []string          // A non-nil slice supplies withdrawal policy to fixtures.
}

// UpgradeProgress is one step or download report of an upgrade. Step is check, download, verify, or install.
type UpgradeProgress struct {
	Step       string
	BytesDone  int64
	BytesTotal int64
	Target     string
	Rate       float64
	ETA        float64
	Waiting    bool
}

func (options UpgradeOptions) report(progress UpgradeProgress) {
	if options.Progress != nil {
		options.Progress(progress)
	}
}

type UpgradeResult struct {
	CurrentVersion           string
	LatestVersion            string
	Channel                  string
	AssetName                string
	AssetURL                 string
	AssetSize                int64
	ChecksumURL              string
	signatureURL             string
	Checksum                 string
	Executable               string
	PackageManager           string
	UpgradeCommand           string
	RequestedChannel         string
	NoStableRelease          bool
	Updated                  bool
	AlreadyLatest            bool
	ReinstallForArchitecture bool
	CurrentIsNewer           bool
	CurrentWithdrawn         bool
	CheckOnly                bool
	Rollback                 string
	Recovery                 string
	original                 os.FileInfo
}

type PackageManagerInstall struct {
	Manager        string
	UpgradeCommand string
}

type releaseInfo struct {
	TagName    string         `json:"tag_name"`
	Draft      *bool          `json:"draft"`
	Prerelease *bool          `json:"prerelease"`
	Assets     []releaseAsset `json:"assets"`
}

type releaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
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
	verifyRunning := options.Executable == ""
	options.Executable = resolveExecutablePath(options.Executable)
	original, _ := os.Stat(options.Executable)
	if err := checkUpgradeRecovery(options.Executable); err != nil {
		return UpgradeResult{}, err
	}
	if verifyRunning && (options.Executable != processExecutable.path || original == nil ||
		processExecutable.info == nil || !sameUpgradeExecutable(original, processExecutable.info)) {
		return UpgradeResult{}, fmt.Errorf("%w: the executable changed before the release query; restart acm from its install path", ErrUpgradeInstall)
	}
	ctx, cancel := context.WithTimeoutCause(ctx, upgradeQueryTimeout, ErrUpgradeQueryDeadline)
	defer cancel()
	if err := options.validateChannel(); err != nil {
		return UpgradeResult{}, upgradeQueryError(ctx, err)
	}
	requested := channelName(options)
	managed := DetectPackageManagerInstall(options.Executable)
	if managed.Manager != "" {
		options.Channel = "stable"
	}
	withdrawn, err := withdrawnReleaseVersions(ctx, options)
	if err != nil {
		return UpgradeResult{}, upgradeQueryError(ctx, fmt.Errorf("fetch withdrawal policy: %w", err))
	}
	current := normalizeVersion(options.Current)
	currentWithdrawn := withdrawn[current]
	release, comparison, err := resolveUpgradeRelease(ctx, options, withdrawn)
	noStable := errors.Is(err, ErrNoStableRelease)
	result := UpgradeResult{
		CurrentVersion:   current,
		LatestVersion:    normalizeVersion(release.TagName),
		Channel:          channelName(options),
		RequestedChannel: requested,
		Executable:       options.Executable,
		PackageManager:   managed.Manager,
		UpgradeCommand:   managed.UpgradeCommand,
		NoStableRelease:  noStable,
		AlreadyLatest:    !currentWithdrawn && err == nil && comparison <= 0,
		CurrentIsNewer:   !currentWithdrawn && err == nil && comparison < 0,
		CurrentWithdrawn: currentWithdrawn,
		CheckOnly:        checkOnly,
	}
	noReplacement := noStable || errors.Is(err, errNoPreRelease)
	if err != nil && !(managed.Manager != "" && noStable) && !(currentWithdrawn && noReplacement) {
		if currentWithdrawn {
			return result, upgradeQueryError(ctx, err)
		}
		return UpgradeResult{}, upgradeQueryError(ctx, err)
	}
	reinstall := comparison == 0 && options.GOOS == "darwin" && options.runningGOARCH != options.GOARCH
	if (currentWithdrawn && (err != nil || comparison <= 0)) || managed.Manager != "" ||
		(result.AlreadyLatest && !reinstall && (checkOnly || !options.AllowDowngrade)) {
		return result, nil
	}
	installable, err := buildUpgradeResult(options, release, result)
	if err != nil {
		if currentWithdrawn {
			result.LatestVersion = ""
			return result, upgradeQueryError(ctx, err)
		}
		return UpgradeResult{}, upgradeQueryError(ctx, err)
	}
	result = installable
	if verifyRunning {
		original = processExecutable.info
	}
	result.original = original
	result.ReinstallForArchitecture = reinstall
	result.AlreadyLatest = comparison == 0 && !reinstall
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
	if result.CurrentWithdrawn && result.AssetURL == "" {
		return result, fmt.Errorf("%w: installed version %s was withdrawn; see README Rollback", ErrUpgradeInstall, result.CurrentVersion)
	}
	if (result.AlreadyLatest && !options.AllowDowngrade) || result.NoStableRelease {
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
	// Check again after confirmation, before requesting the release files.
	if err := checkUpgradeRecovery(result.Executable); err != nil {
		return result, fmt.Errorf("%w: %w", ErrUpgradeInstall, err)
	}

	preserveBackup := result.CurrentWithdrawn
	recheckPolicy := func(ctx context.Context) error {
		policyCtx, cancel := context.WithTimeoutCause(ctx, upgradeQueryTimeout, ErrUpgradeQueryDeadline)
		defer cancel()
		withdrawn, err := withdrawnReleaseVersions(policyCtx, options)
		if err != nil {
			return fmt.Errorf("could not recheck release withdrawal policy: %w", err)
		}
		if withdrawn[result.LatestVersion] {
			return fmt.Errorf("release %s was withdrawn; check the selected channel again", result.LatestVersion)
		}
		preserveBackup = preserveBackup || withdrawn[result.CurrentVersion]
		return nil
	}
	if err := recheckPolicy(ctx); err != nil {
		return result, fmt.Errorf("%w: %w", ErrUpgradeInstall, err)
	}

	deadline := fmt.Errorf("%w (%s)", errUpgradeDownloadDeadline, options.DownloadTimeout)
	downloadCtx, cancelDownload := context.WithTimeoutCause(ctx, options.DownloadTimeout, deadline)
	defer cancelDownload()
	var checksums bytes.Buffer
	options.report(UpgradeProgress{Step: "download", BytesTotal: result.AssetSize, Target: result.LatestVersion})
	start := time.Now()
	err := downloadUpgradeAsset(downloadCtx, options, &checksums, result.ChecksumURL, upgradeChecksumLimit, nil)
	downloadElapsed := time.Since(start)
	if options.PhaseComplete != nil {
		defer func() { options.PhaseComplete("download", downloadElapsed) }()
	}
	if err != nil {
		return UpgradeResult{}, fmt.Errorf("%w (checksum): %w", ErrUpgradeDownload, err)
	}
	var signature bytes.Buffer
	start = time.Now()
	err = downloadUpgradeAsset(downloadCtx, options, &signature, result.signatureURL, ed25519.SignatureSize, nil)
	downloadElapsed += time.Since(start)
	if err != nil {
		return UpgradeResult{}, fmt.Errorf("%w: could not download release manifest signature: %w", ErrUpgradeVerification, err)
	}
	start = time.Now()
	key := options.ReleaseKey
	if key == nil {
		key, err = releaseauth.PublicKey()
		if err != nil {
			return UpgradeResult{}, fmt.Errorf("%w: %w", ErrUpgradeVerification, err)
		}
	}
	if err := releaseauth.Verify(key, checksums.Bytes(), signature.Bytes(), "v"+result.LatestVersion); err != nil {
		return UpgradeResult{}, fmt.Errorf("%w: %w", ErrUpgradeVerification, err)
	}
	expected, err := checksumFor(checksums.Bytes(), result.AssetName)
	verificationElapsed := time.Since(start)
	verificationFinished := err != nil
	if options.PhaseComplete != nil {
		defer func() {
			if verificationFinished {
				options.PhaseComplete("verification", verificationElapsed)
			}
		}()
	}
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
	start = time.Now()
	// The callback runs on the reporter goroutine; it reads only copies.
	var previous int64
	started, lastData := start, start
	assetSize, target := result.AssetSize, result.LatestVersion
	err = downloadUpgradeAsset(downloadCtx, options, io.MultiWriter(archive, hash), result.AssetURL, upgradeArchiveLimit, func(done, total int64) {
		if assetSize > 0 {
			total = assetSize
		}
		done = max(done, previous)
		if done > previous {
			lastData = time.Now()
		}
		previous = done
		rate := float64(done) / max(time.Since(started).Seconds(), 0.001)
		eta := float64(0)
		if rate > 0 {
			eta = float64(max(int64(0), total-done)) / rate
		}
		options.report(UpgradeProgress{Step: "download", BytesDone: done, BytesTotal: total, Target: target, Rate: rate, ETA: eta, Waiting: time.Since(lastData) >= upgradeDownloadWaiting})
	})
	downloadElapsed += time.Since(start)
	if err != nil {
		return UpgradeResult{}, fmt.Errorf("%w (archive): %w", ErrUpgradeDownload, err)
	}
	cancelDownload()
	if size, err := archive.Seek(0, io.SeekCurrent); err == nil {
		total := result.AssetSize
		if total <= 0 {
			total = size
		}
		options.report(UpgradeProgress{Step: "download", BytesDone: size, BytesTotal: total, Target: result.LatestVersion})
	}
	options.report(UpgradeProgress{Step: "verify", Target: result.LatestVersion})
	verificationFinished = true
	start = time.Now()
	actual := hex.EncodeToString(hash.Sum(nil))
	if actual != expected {
		verificationElapsed += time.Since(start)
		return UpgradeResult{}, fmt.Errorf("%w: checksum mismatch", ErrUpgradeVerification)
	}
	result.Checksum = expected

	binary, err := extractBinary(archive, result.AssetName)
	verificationElapsed += time.Since(start)
	if err != nil {
		if errors.Is(err, errUpgradeBinarySize) {
			return UpgradeResult{}, fmt.Errorf("%w: %w", ErrUpgradeVerification, err)
		}
		return UpgradeResult{}, fmt.Errorf("%w: invalid release archive", ErrUpgradeVerification)
	}
	if result.original == nil || !result.original.Mode().IsRegular() {
		return UpgradeResult{}, fmt.Errorf("%w: current executable is unavailable", ErrUpgradeInstall)
	}
	options.report(UpgradeProgress{Step: "install", Target: result.LatestVersion})
	start = time.Now()
	ops := executableReplacement()
	ops.beforePromotion = recheckPolicy
	ops.preserveBackup = &preserveBackup
	err = ops.replace(ctx, result.Executable, binary, result.LatestVersion, result.original)
	if options.PhaseComplete != nil {
		options.PhaseComplete("replacement", time.Since(start))
	}
	var backupErr *upgradeBackupError
	var cleanupErr *upgradeCleanupError
	result.Updated = err == nil || errors.As(err, &backupErr) || errors.As(err, &cleanupErr)
	if result.Updated {
		result.Rollback = "published"
		if preserveBackup {
			result.Rollback = "preserved"
			result.Recovery = upgradeRecoveryDir(result.Executable)
		}
		if backupErr != nil {
			if !preserveBackup {
				result.Rollback = "failed"
			}
			result.Recovery = backupErr.recoveryDir
		}
		if cleanupErr != nil {
			result.Recovery = cleanupErr.path
		}
	}
	if err != nil {
		return result, fmt.Errorf("%w: %w", ErrUpgradeInstall, err)
	}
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
	options.runningGOARCH = runtime.GOARCH
	if options.GOARCH == "" {
		options.GOARCH, options.runningGOARCH = upgradeArchitectures(options.GOOS)
	}
	if options.Client == nil {
		options.Client = &http.Client{}
	}
	if options.DownloadTimeout <= 0 {
		options.DownloadTimeout = upgradeDownloadTimeout
	}
	if options.DownloadIdle <= 0 {
		options.DownloadIdle = upgradeDownloadIdle
	}
	if options.Channel == "stable" {
		options.Channel = ""
	}
	return options
}

// hostArchProbe reports whether a darwin process is translated and whether
// the machine can run arm64. Tests set it. Production leaves it nil and
// reads sysctl.proc_translated and hw.optional.arm64.
var hostArchProbe func() (translated bool, arm64 bool)

// Darwin selects the native arm64 asset even when acm is running under Rosetta.
func upgradeArchitectures(goos string) (asset, running string) {
	if goos != "darwin" {
		return runtime.GOARCH, runtime.GOARCH
	}
	translated, arm64 := false, false
	if hostArchProbe != nil {
		translated, arm64 = hostArchProbe()
	} else {
		translated, arm64 = probeDarwinHostArch()
	}
	if translated {
		return "arm64", "amd64"
	}
	if arm64 {
		return "arm64", runtime.GOARCH
	}
	return runtime.GOARCH, runtime.GOARCH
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

func resolveUpgradeRelease(ctx context.Context, options UpgradeOptions, withdrawn map[string]bool) (releaseInfo, int, error) {
	var (
		release releaseInfo
		err     error
	)
	pre := options.Channel == "pre"
	if !pre {
		release, err = fetchLatestRelease(ctx, options)
		if err == nil && !validStableRelease(release) {
			err = ErrNoStableRelease
		}
	}
	if pre || err == nil && (withdrawn[normalizeVersion(release.TagName)] || !hasSignatureAssets(release)) {
		releases, listErr := listReleases(ctx, options)
		if listErr != nil {
			return releaseInfo{}, 0, listErr
		}
		release, err = selectChannelRelease(releases, withdrawn, pre)
	}
	if err != nil {
		return releaseInfo{}, 0, err
	}
	comparison, err := compareReleaseVersions(release.TagName, options.Current)
	if err != nil {
		return releaseInfo{}, 0, err
	}
	return release, comparison, nil
}

func listReleases(ctx context.Context, options UpgradeOptions) ([]releaseInfo, error) {
	var all []releaseInfo
	for page := 1; page <= 3; page++ {
		url := fmt.Sprintf("%s/repos/%s/%s/releases?per_page=100&page=%d", strings.TrimRight(options.APIBaseURL, "/"), options.Owner, options.Repo, page)
		var releases []releaseInfo
		if err := getReleaseJSON(ctx, options, url, &releases); err != nil {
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

func withdrawnReleaseVersions(ctx context.Context, options UpgradeOptions) (map[string]bool, error) {
	lines := options.WithdrawnVersions
	if lines == nil {
		location := fmt.Sprintf("%s/repos/%s/%s/contents/deploy/withdrawn-versions.txt?ref=main", strings.TrimRight(options.APIBaseURL, "/"), options.Owner, options.Repo)
		data, err := getReleaseData(ctx, options, location, releasePolicyAccept, 64<<10)
		var responseErr *upgradeHTTPError
		if err != nil && !(errors.As(err, &responseErr) && responseErr.status == http.StatusNotFound) {
			return nil, err
		}
		lines = strings.Split(string(data), "\n")
	}
	withdrawn := make(map[string]bool)
	for _, line := range lines {
		tag := strings.TrimSpace(line)
		if tag == "" || strings.HasPrefix(tag, "#") {
			continue
		}
		version := normalizeVersion(tag)
		if !strings.HasPrefix(tag, "v") || !releaseVersionPattern.MatchString(version) {
			return nil, errors.New("invalid withdrawn release tag")
		}
		withdrawn[version] = true
	}
	return withdrawn, nil
}

func selectChannelRelease(releases []releaseInfo, withdrawn map[string]bool, pre bool) (releaseInfo, error) {
	var best *releaseInfo
	for i := range releases {
		if withdrawn[normalizeVersion(releases[i].TagName)] || !hasSignatureAssets(releases[i]) ||
			(!validStableRelease(releases[i]) && (!pre || !validPreRelease(releases[i]))) {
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
		if !pre {
			return releaseInfo{}, ErrNoStableRelease
		}
		return releaseInfo{}, errNoPreRelease
	}
	return *best, nil
}

func hasSignatureAssets(release releaseInfo) bool {
	_, rawErr := findAssetURL(release, "checksums.txt.sig")
	_, sshErr := findAssetURL(release, "checksums.txt.sshsig")
	return rawErr == nil && sshErr == nil
}

func validPreRelease(release releaseInfo) bool {
	version := normalizeVersion(release.TagName)
	return release.Draft != nil && !*release.Draft && release.Prerelease != nil && *release.Prerelease &&
		strings.Contains(version, "-pre.") && releaseVersionPattern.MatchString(version)
}

func validStableRelease(release releaseInfo) bool {
	version := normalizeVersion(release.TagName)
	return release.Draft != nil && !*release.Draft && release.Prerelease != nil && !*release.Prerelease &&
		!strings.Contains(version, "-pre.") && releaseVersionPattern.MatchString(version)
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
	if err := getReleaseJSON(ctx, options, url, &release); err != nil {
		var responseErr *upgradeHTTPError
		if errors.As(err, &responseErr) && responseErr.status == http.StatusNotFound {
			return releaseInfo{}, ErrNoStableRelease
		}
		return releaseInfo{}, fmt.Errorf("fetch latest release: %w", err)
	}
	if release.TagName == "" {
		return releaseInfo{}, errors.New("latest release missing tag_name")
	}
	return release, nil
}

const releaseMetadataLimit = 4 << 20
const releasePolicyAccept = "application/vnd.github.raw+json"

var errUpgradeAPIOrigin = errors.New("release metadata requires HTTPS on the release API origin")

func getReleaseJSON(ctx context.Context, options UpgradeOptions, location string, dest any) error {
	data, err := getReleaseData(ctx, options, location, "application/vnd.github+json", releaseMetadataLimit)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return errors.New("invalid release response")
	}
	return nil
}

func getReleaseData(ctx context.Context, options UpgradeOptions, location, accept string, limit int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return nil, errors.New("invalid request")
	}
	origin, err := url.Parse(options.APIBaseURL)
	if err != nil || !sameHTTPSOrigin(request.URL, origin) {
		return nil, errUpgradeAPIOrigin
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("User-Agent", "acm")
	if accept == releasePolicyAccept {
		request.Header.Set("Cache-Control", "no-cache")
	}
	client := releaseHTTPClient(options.Client, func(target *url.URL) error {
		if accept == releasePolicyAccept {
			return http.ErrUseLastResponse
		}
		if !sameHTTPSOrigin(target, origin) {
			return errUpgradeAPIOrigin
		}
		return nil
	})
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, errUpgradeAPIOrigin) {
			return nil, errUpgradeAPIOrigin
		}
		return nil, safeUpgradeNetworkError(ctx, err, request.URL, &client)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, &upgradeHTTPError{status: response.StatusCode}
	}
	sizeError := errors.New("release metadata exceeds its size limit")
	if response.ContentLength > limit {
		return nil, sizeError
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	// A cancelled response can reach EOF before the transport reports the error.
	if contextErr := ctx.Err(); contextErr != nil {
		err = contextErr
	}
	if err != nil {
		return nil, safeUpgradeNetworkError(ctx, err, response.Request.URL, &client)
	}
	if int64(len(data)) > limit {
		return nil, sizeError
	}
	return data, nil
}

func sameHTTPSOrigin(target, origin *url.URL) bool {
	return validReleaseHTTPSURL(target) && validReleaseHTTPSURL(origin) &&
		strings.EqualFold(target.Hostname(), origin.Hostname()) &&
		releaseHTTPSPort(target) == releaseHTTPSPort(origin)
}

func validReleaseHTTPSURL(target *url.URL) bool {
	return target.Scheme == "https" && target.Hostname() != "" && target.User == nil && target.Opaque == ""
}

func releaseHTTPSPort(target *url.URL) string {
	if port := target.Port(); port != "" {
		return port
	}
	return "443"
}

func releaseHTTPClient(client *http.Client, validate func(*url.URL) error) http.Client {
	bounded := *client
	bounded.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		request.Header.Del("Referer")
		if err := validate(request.URL); err != nil {
			return err
		}
		if len(via) >= 10 {
			return errors.New("too many release redirects")
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(request, via)
		}
		return nil
	}
	return bounded
}

type upgradeHTTPError struct{ status int }

func (err *upgradeHTTPError) Error() string { return fmt.Sprintf("HTTP status %d", err.status) }

func (err *upgradeHTTPError) Is(target error) bool { return target == ErrUpgradeNetwork }

type upgradeNetworkError string

func (err upgradeNetworkError) Error() string { return string(err) }

func (err upgradeNetworkError) Is(target error) bool { return target == ErrUpgradeNetwork }

func safeUpgradeNetworkError(ctx context.Context, err error, target *url.URL, client *http.Client) error {
	var requestError *url.Error
	if errors.As(err, &requestError) {
		if address, parseErr := url.Parse(requestError.URL); parseErr == nil && address.Hostname() != "" {
			target = address
		}
	}
	host := " for " + target.Hostname()
	var network net.Error
	var certificate *tls.CertificateVerificationError
	var tlsHeader tls.RecordHeaderError
	var operation *net.OpError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		return upgradeNetworkError("request timed out" + host)
	case errors.Is(ctx.Err(), context.Canceled), errors.Is(err, context.Canceled):
		return errors.New("request cancelled" + host)
	case errors.As(err, &operation) && operation.Op == "proxyconnect":
		return upgradeNetworkError("proxy connection failed" + host)
	case errors.As(err, &certificate), errors.As(err, &tlsHeader), strings.Contains(err.Error(), "tls:"):
		return upgradeNetworkError("TLS connection failed" + host)
	case errors.Is(err, syscall.ECONNRESET):
		transport := client.Transport
		if transport == nil {
			transport = http.DefaultTransport
		}
		if requestTransport, ok := transport.(*http.Transport); ok && requestTransport.Proxy != nil {
			proxy, proxyErr := requestTransport.Proxy(&http.Request{URL: target})
			if proxyErr == nil && proxy != nil {
				return upgradeNetworkError("proxy connection reset" + host)
			}
		}
		return upgradeNetworkError("connection reset" + host)
	case errors.As(err, &network) && network.Timeout():
		return upgradeNetworkError("request timed out" + host)
	default:
		return upgradeNetworkError("network request failed" + host)
	}
}

func ReadUpdateChannel(home string) (string, error) {
	if home == "" {
		return "", nil
	}
	path := filepath.Join(home, ".acm", "update.json")
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", ErrUpgradeChannel
	}
	if !info.Mode().IsRegular() || info.Size() > upgradeChannelLimit {
		return "", ErrUpgradeChannel
	}
	data := readNoticeFile(path, upgradeChannelLimit)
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
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return nil
		} else if err != nil {
			return err
		}
		if err := makeAcmDir(home, filepath.Dir(path)); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return writeAcmFile(home, path, []byte("{\"channel\":\"pre\"}\n"), 0o600)
}

func buildUpgradeResult(options UpgradeOptions, release releaseInfo, result UpgradeResult) (UpgradeResult, error) {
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
	signatureURL, err := findAssetURL(release, "checksums.txt.sig")
	if err != nil {
		return UpgradeResult{}, err
	}
	for _, location := range []string{assetURL, checksumURL, signatureURL} {
		if _, err := releaseAssetURL(location, options.APIBaseURL); err != nil {
			return UpgradeResult{}, err
		}
	}
	result.AssetName = assetName
	result.AssetURL = assetURL
	result.AssetSize = assetSize(release, assetName)
	result.ChecksumURL = checksumURL
	result.signatureURL = signatureURL
	return result, nil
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

// WritableExecutableAncestors reports writable directories above the
// executable directory, stopping at the user's home.
func WritableExecutableAncestors(home, executable string) []string {
	if home == "" || runtime.GOOS == "windows" {
		return nil
	}
	if executable == "" {
		executable, _ = exec.LookPath(os.Args[0])
	}
	if executable == "" {
		return nil
	}
	home, errHome := filepath.Abs(home)
	executable, errExecutable := filepath.Abs(executable)
	if errHome != nil || errExecutable != nil {
		return nil
	}
	var warnings []string
	seen := map[string]bool{}
	check := func(home, dir string) {
		relative, err := filepath.Rel(home, dir)
		if err != nil || !filepath.IsLocal(relative) {
			return
		}
		for {
			if !seen[dir] {
				if info, err := os.Stat(dir); err == nil && info.IsDir() && info.Mode().Perm()&0o022 != 0 {
					quoted := "'" + strings.ReplaceAll(dir, "'", "'\"'\"'") + "'"
					warnings = append(warnings, fmt.Sprintf("%s is group- or other-writable. Run chmod go-w %s.", dir, quoted))
				}
				seen[dir] = true
			}
			if dir == home {
				break
			}
			dir = filepath.Dir(dir)
		}
	}
	check(home, filepath.Dir(executable))
	if resolvedHome, err := filepath.EvalSymlinks(home); err == nil {
		check(resolvedHome, filepath.Dir(resolveExecutablePath(executable)))
	}
	return warnings
}

// Capture the identity before callers can reach the upgrade command.
var processExecutable = snapshotProcessExecutable()

type executableSnapshot struct {
	path string
	info os.FileInfo
}

func snapshotProcessExecutable() executableSnapshot {
	path := resolveExecutablePath("")
	if runtime.GOOS == "linux" {
		// /proc still identifies the original inode if the name was replaced
		// before Go package initialization.
		if running, err := os.Stat("/proc/self/exe"); err == nil {
			return executableSnapshot{path, running}
		}
	}
	info, _ := os.Stat(path)
	return executableSnapshot{path, info}
}

func sameUpgradeExecutable(current, original os.FileInfo) bool {
	return os.SameFile(current, original) && current.Size() == original.Size() &&
		current.ModTime().Equal(original.ModTime())
}

func upgradeRecoveryDir(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".upgrade-recovery")
}

// UpgradeRecoveryError identifies saved state from an interrupted replacement.
type UpgradeRecoveryError struct{ Path string }

func (e *UpgradeRecoveryError) Error() string {
	return fmt.Sprintf("install recovery is pending in %q. After the other installer exits, follow README Rollback to finish publishing acm.old or move the recovery directory aside to discard it", e.Path)
}

// CheckUpgradeRecovery lets the CLI report pending recovery before channel settings.
func CheckUpgradeRecovery(executable string) error {
	return checkUpgradeRecovery(resolveExecutablePath(executable))
}

func checkUpgradeRecovery(path string) error {
	if path == "" {
		return nil
	}
	recovery := upgradeRecoveryDir(path)
	if _, err := os.Lstat(recovery); err == nil {
		return &UpgradeRecoveryError{Path: recovery}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: could not inspect the install recovery path", ErrUpgradeInstall)
	}
	return nil
}

func DetectPackageManagerInstall(executable string) PackageManagerInstall {
	normalized := packageManagerPath(executable)

	_, cellarPath, inCellar := strings.Cut(normalized, "/cellar/")
	formula, _, hasKeg := strings.Cut(cellarPath, "/")
	if inCellar && hasKeg {
		if formula == "acm" {
			return PackageManagerInstall{Manager: "homebrew", UpgradeCommand: "brew update && brew upgrade acm"}
		}
		if strings.HasPrefix(formula, "acm@") {
			return PackageManagerInstall{
				Manager:        "homebrew",
				UpgradeCommand: "follow Homebrew rollback in README to unlink the versioned keg and link acm",
			}
		}
	}
	_, scoopPath, inScoop := strings.Cut(normalized, "/scoop/")
	global := strings.Contains(normalized, "/programdata/scoop/")
	roots := readScoopRoots()
	for _, scope := range []struct{ env, config, fallback string }{
		{"SCOOP_GLOBAL", roots.Global, os.Getenv("ProgramData")},
		{"SCOOP", roots.User, os.Getenv("USERPROFILE")},
	} {
		root := os.Getenv(scope.env)
		if root == "" {
			root = scope.config
		}
		if root == "" && scope.fallback != "" {
			root = filepath.Join(scope.fallback, "scoop")
		}
		root = strings.TrimRight(packageManagerPath(root), "/")
		if root != "" && strings.HasPrefix(normalized, root+"/") {
			scoopPath, inScoop = strings.TrimPrefix(normalized, root+"/"), true
			global = scope.env == "SCOOP_GLOBAL"
			break
		}
	}
	if inScoop && (strings.HasPrefix(scoopPath, "apps/acm-rollback/") || scoopPath == "shims/acm-rollback.exe") {
		return PackageManagerInstall{Manager: "scoop", UpgradeCommand: "follow Scoop rollback in README to return to the standard acm installation"}
	}
	if inScoop && (strings.HasPrefix(scoopPath, "apps/acm/") || scoopPath == "shims/acm.exe") {
		if global {
			return PackageManagerInstall{Manager: "scoop", UpgradeCommand: "scoop update; if ($?) { scoop update -g acm }"}
		}
		return PackageManagerInstall{
			Manager:        "scoop",
			UpgradeCommand: "scoop update; if ($?) { scoop update acm }",
		}
	}
	return PackageManagerInstall{}
}

type scoopRoots struct {
	User   string `json:"root_path"`
	Global string `json:"global_path"`
}

func readScoopRoots() scoopRoots {
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		profile := os.Getenv("USERPROFILE")
		if profile == "" {
			return scoopRoots{}
		}
		configHome = filepath.Join(profile, ".config")
	}
	config := filepath.Join(configHome, "scoop", "config.json")
	const limit = 64 << 10
	if info, err := os.Stat(config); err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return scoopRoots{}
	}
	file, err := os.Open(config)
	if err != nil {
		return scoopRoots{}
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	var roots scoopRoots
	if err != nil || len(data) > limit || json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &roots) != nil {
		return scoopRoots{}
	}
	return roots
}

func packageManagerPath(path string) string {
	return strings.ToLower(filepath.ToSlash(strings.ReplaceAll(path, "\\", "/")))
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

func assetSize(release releaseInfo, name string) int64 {
	for _, asset := range release.Assets {
		if asset.Name == name && asset.Size > 0 {
			return asset.Size
		}
	}
	return 0
}

func findAssetURL(release releaseInfo, name string) (string, error) {
	for _, asset := range release.Assets {
		if asset.Name == name {
			if asset.BrowserDownloadURL == "" {
				return "", fmt.Errorf("asset %s has no download URL", name)
			}
			if !isHTTPSAssetURL(asset.BrowserDownloadURL) {
				return "", errUpgradeAssetHTTPS
			}
			return asset.BrowserDownloadURL, nil
		}
	}
	return "", fmt.Errorf("release asset %s not found", name)
}

var errUpgradeDownloadIdle = errors.New("no bytes received")
var errUpgradeAssetHTTPS = errors.New("release asset downloads require HTTPS")
var errUpgradeAssetOrigin = errors.New("release asset download origin was refused")

func isHTTPSAssetURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && validReleaseHTTPSURL(parsed)
}

func releaseAssetURL(location, apiBase string) (*url.URL, error) {
	target, err := url.Parse(location)
	if err != nil || !validReleaseHTTPSURL(target) {
		return nil, errUpgradeAssetHTTPS
	}
	host := strings.ToLower(target.Hostname())
	if releaseHTTPSPort(target) == "443" {
		switch host {
		case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
			return target, nil
		}
	}
	// The injected API origin can host releases for loopback fixtures.
	api, err := url.Parse(apiBase)
	ip := net.ParseIP(host)
	if err == nil && ip.IsLoopback() && sameHTTPSOrigin(target, api) {
		return target, nil
	}
	return nil, errUpgradeAssetOrigin
}

// downloadUpgradeAsset copies one release file to dest. A monitor
// cancels the request when no byte arrives for the idle limit and
// reports the byte count once a second; every read reports it too.
func downloadUpgradeAsset(ctx context.Context, options UpgradeOptions, dest io.Writer, url string, limit int64, progress func(done, total int64)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := options.DownloadIdle
	idleErr := fmt.Errorf("%w for %s", errUpgradeDownloadIdle, idle)
	var downloaded, total, lastByte atomic.Int64
	lastByte.Store(time.Now().UnixNano())
	report, stopReporting := upgradeProgressReporter(progress)
	defer stopReporting()
	monitorDone := make(chan struct{})
	var monitor sync.WaitGroup
	monitor.Add(1)
	go func() {
		defer monitor.Done()
		ticker := time.NewTicker(min(time.Second, idle/2))
		defer ticker.Stop()
		for {
			select {
			case <-monitorDone:
				return
			case <-ticker.C:
				if time.Since(time.Unix(0, lastByte.Load())) >= idle {
					cancel(idleErr)
					return
				}
				report(downloaded.Load(), total.Load())
			}
		}
	}()
	defer func() { close(monitorDone); monitor.Wait() }()

	response, err := startUpgradeDownload(ctx, options.Client, url, options.APIBaseURL)
	if err == nil {
		defer response.Body.Close()
		sizeError := fmt.Errorf("response exceeds %d MiB limit", limit>>20)
		if response.ContentLength > limit {
			return sizeError
		}
		total.Store(max(response.ContentLength, 0))
		lastByte.Store(time.Now().UnixNano())
		body := &progressReader{reader: response.Body, report: func(done int64) {
			if done > downloaded.Swap(done) {
				lastByte.Store(time.Now().UnixNano())
			}
			report(done, total.Load())
		}}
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
		err = safeUpgradeNetworkError(ctx, err, response.Request.URL, options.Client)
	}
	if cause := context.Cause(ctx); errors.Is(cause, errUpgradeDownloadIdle) || errors.Is(cause, errUpgradeDownloadDeadline) {
		return cause
	}
	return err
}

func startUpgradeDownload(ctx context.Context, client *http.Client, assetURL, apiBase string) (*http.Response, error) {
	target, err := releaseAssetURL(assetURL, apiBase)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return nil, errors.New("invalid request")
	}
	request.Header.Set("User-Agent", "acm")
	assetClient := releaseHTTPClient(client, func(target *url.URL) error {
		_, err := releaseAssetURL(target.String(), apiBase)
		return err
	})
	response, err := assetClient.Do(request)
	if err != nil {
		for _, rejected := range []error{errUpgradeAssetHTTPS, errUpgradeAssetOrigin} {
			if errors.Is(err, rejected) {
				return nil, rejected
			}
		}
		return nil, safeUpgradeNetworkError(ctx, err, target, client)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("HTTP status %d", response.StatusCode)
	}
	return response, nil
}

type progressReader struct {
	reader io.Reader
	report func(done int64)
	done   int64
}

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 {
		r.done += int64(n)
		r.report(r.done)
	}
	return n, err
}

// Keep at most one pending report. A callback that blocks can delay its own
// reports, but cannot delay a read, the idle limit, or exit.
func upgradeProgressReporter(callback func(done, total int64)) (func(done, total int64), func()) {
	if callback == nil {
		return func(int64, int64) {}, func() {}
	}
	notices := make(chan [2]int64, 1)
	go func() {
		for notice := range notices {
			callback(notice[0], notice[1])
		}
	}()
	return func(done, total int64) {
		select {
		case notices <- [2]int64{done, total}:
		default:
		}
	}, func() { close(notices) }
}

func checksumFor(content []byte, assetName string) (string, error) {
	lines := strings.Split(string(content), "\n")
	checksum := ""
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if strings.TrimPrefix(fields[1], "*") == assetName {
			if checksum != "" {
				return "", fmt.Errorf("duplicate checksum for %s", assetName)
			}
			if _, err := hex.DecodeString(fields[0]); len(fields) != 2 || len(fields[0]) != sha256.Size*2 || err != nil {
				return "", fmt.Errorf("invalid checksum for %s", assetName)
			}
			checksum = fields[0]
		}
	}
	if checksum != "" {
		return checksum, nil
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

type upgradeReplacement struct {
	stage           func(dir string, content []byte) (string, error)
	validate        func(ctx context.Context, executable, version string) error
	link            func(oldPath, newPath string) error
	rename          func(oldPath, newPath string) error
	syncDir         func(path string) error
	removeRecovery  func(path string) error
	beforePromotion func(ctx context.Context) error
	preserveBackup  *bool
}

type upgradeBackupError struct{ recoveryDir string }

func (e *upgradeBackupError) Error() string {
	return fmt.Sprintf("the new executable is installed, but rollback publication could not be completed. Inspect %q and acm.old using README Rollback", e.recoveryDir)
}

type upgradeCleanupError struct {
	path string
}

func (e *upgradeCleanupError) Error() string {
	if e.path == "" {
		return "the new executable and acm.old are installed, but the install directory could not be synced after recovery cleanup"
	}
	return fmt.Sprintf("the new executable and acm.old are installed, but recovery remains in %q. Follow README Rollback", e.path)
}

func executableReplacement() upgradeReplacement {
	return upgradeReplacement{stage: stageUpgradeExecutable, validate: validateUpgradeExecutable, link: os.Link, rename: os.Rename}
}

func (ops upgradeReplacement) replace(ctx context.Context, path string, content []byte, version string, original os.FileInfo) (retErr error) {
	dir := filepath.Dir(path)
	if err := tightenManagedDir(dir); err != nil {
		return err
	}
	if ops.syncDir == nil {
		ops.syncDir = syncUpgradeDirectory
	}
	if ops.removeRecovery == nil {
		ops.removeRecovery = os.RemoveAll
	}
	if err := checkUpgradeRecovery(path); err != nil {
		return err
	}
	lockPath := filepath.Join(dir, "."+filepath.Base(path)+".upgrade.lock")
	lockDir := lockPath + ".d"
	if err := os.Mkdir(lockDir, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("another upgrade holds the install lock %q; see README Rollback if the installer was interrupted", lockDir)
		}
		return errors.New("could not create the install lock directory")
	}
	defer os.RemoveAll(lockDir)
	if err := os.WriteFile(filepath.Join(lockDir, "pid"), []byte(fmt.Sprintln(os.Getpid())), 0o600); err != nil {
		return errors.New("could not record the install lock owner")
	}
	lock, acquired, err := tryLockFile(lockPath)
	if err != nil {
		return errors.New("could not open the upgrade lock")
	}
	if !acquired {
		return errors.New("another upgrade holds the install lock; retry after it finishes")
	}
	defer lock.Close()
	if err := checkUpgradeRecovery(path); err != nil {
		return err
	}
	current, err := os.Stat(path)
	if err != nil || !sameUpgradeExecutable(current, original) {
		return errors.New("the executable changed after the upgrade started; run 'acm upgrade --check' again")
	}
	if err := checkManagedOwner(path, current); err != nil {
		return err
	}
	if current.Mode()&0o022 != 0 {
		if err := os.Chmod(path, current.Mode()&^0o022); err != nil {
			return err
		}
	}

	staged, err := ops.stage(dir, content)
	if err != nil {
		return errors.New("could not stage the new executable; current executable kept")
	}
	defer os.Remove(staged)
	if err := ops.validate(ctx, staged, version); err != nil {
		return fmt.Errorf("%w; current executable kept", err)
	}

	recoveryDir := upgradeRecoveryDir(path)
	if err := os.Mkdir(recoveryDir, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return &UpgradeRecoveryError{Path: recoveryDir}
		}
		return fmt.Errorf("could not create the recovery directory %q; current executable kept", recoveryDir)
	}
	promoted := false
	defer func() {
		if !promoted {
			if err := ops.removeRecovery(recoveryDir); err != nil {
				retErr = errors.Join(retErr, &UpgradeRecoveryError{Path: recoveryDir})
			} else if err := ops.syncDir(dir); err != nil {
				retErr = errors.Join(retErr, errors.New("could not sync the install directory after recovery cleanup"))
			}
		}
	}()
	if ops.beforePromotion != nil {
		if err := ops.beforePromotion(ctx); err != nil {
			return fmt.Errorf("%w; current executable and .old kept", err)
		}
	}
	preserveBackup := ops.preserveBackup != nil && *ops.preserveBackup
	backup := path + ".old"
	previous := filepath.Join(recoveryDir, "previous")
	if info, err := os.Lstat(backup); err == nil {
		if !preserveBackup && (!info.Mode().IsRegular() || ops.link(backup, previous) != nil) {
			return errors.New("could not preserve the existing rollback copy; current executable kept")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.New("could not inspect the existing rollback copy; current executable kept")
	}

	nextBackup := filepath.Join(recoveryDir, "current")
	if preserveBackup {
		nextBackup = filepath.Join(recoveryDir, "repair")
	}
	if err := ops.link(path, nextBackup); err != nil {
		return errors.New("could not link the current executable for rollback; current executable kept")
	}
	if err := errors.Join(ops.syncDir(recoveryDir), ops.syncDir(dir)); err != nil {
		return errors.New("could not sync the rollback copies; current executable kept")
	}
	if err := ops.rename(staged, path); err != nil {
		return errors.New("could not replace the executable; current executable and .old kept")
	}
	promoted = true
	if err := ops.syncDir(dir); err != nil {
		return &upgradeBackupError{recoveryDir: recoveryDir}
	}
	if preserveBackup {
		return nil
	}
	if err := ops.rename(nextBackup, backup); err != nil {
		return &upgradeBackupError{recoveryDir: recoveryDir}
	}
	if err := errors.Join(ops.syncDir(dir), ops.syncDir(recoveryDir)); err != nil {
		return &upgradeBackupError{recoveryDir: recoveryDir}
	}
	if err := ops.removeRecovery(recoveryDir); err != nil {
		return &upgradeCleanupError{path: recoveryDir}
	}
	if err := ops.syncDir(dir); err != nil {
		return &upgradeCleanupError{}
	}
	return nil
}

func syncUpgradeDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func stageUpgradeExecutable(dir string, content []byte) (string, error) {
	temp, err := os.CreateTemp(dir, ".acm-upgrade-*")
	if err != nil {
		return "", err
	}
	_, err = temp.Write(content)
	if err == nil {
		err = temp.Chmod(0o755)
	}
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(temp.Name())
		return "", err
	}
	return temp.Name(), nil
}

func validateUpgradeExecutable(ctx context.Context, executable, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable, "version")
	command.WaitDelay = 100 * time.Millisecond
	output, err := command.Output()
	if err != nil {
		return errors.New("the new executable could not run 'version'")
	}
	fields := strings.Fields(string(output))
	if len(fields) < 2 || fields[0] != "acm" || fields[1] != version {
		return errors.New("the new executable reported an unexpected version")
	}
	return nil
}
