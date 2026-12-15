// The native drill verifies published inputs and substitutes a damaged manifest
// on the negative installer run. It never imports credentials or signs releases.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"acm/internal/releaseauth"
)

var (
	tagPattern  = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-pre\.([1-9][0-9]*))?$`)
	repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	buildSuffix = regexp.MustCompile(`^ \(commit [0-9a-fA-F]+, built [0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z\)$`)
	fences      = regexp.MustCompile("(?ms)^```(sh|powershell)\\r?\\n(.*?)^```[ \\t]*\\r?$")
	client      = &http.Client{Timeout: 90 * time.Second, CheckRedirect: keepTokenOnAPI}
)

type release struct {
	Tag        string                  `json:"tag_name"`
	Draft      bool                    `json:"draft"`
	Prerelease bool                    `json:"prerelease"`
	Assets     []struct{ Name string } `json:"assets"`
}

func (r release) hasAsset(name string) bool {
	for _, asset := range r.Assets {
		if asset.Name == name {
			return true
		}
	}
	return false
}

func (r release) signed() bool {
	return tagPattern.MatchString(r.Tag) && !r.Draft &&
		r.Prerelease == strings.Contains(r.Tag, "-pre.") &&
		r.hasAsset("checksums.txt") && r.hasAsset("checksums.txt.sig") && r.hasAsset("checksums.txt.sshsig")
}

func compareTags(a, b string) int {
	first, second := tagPattern.FindStringSubmatch(a), tagPattern.FindStringSubmatch(b)
	for i := 1; i <= 4; i++ {
		if i == 4 && (first[i] == "" || second[i] == "") {
			return strings.Compare(second[i], first[i]) // Formal releases follow their previews.
		}
		if len(first[i]) != len(second[i]) {
			return len(first[i]) - len(second[i])
		}
		if cmp := strings.Compare(first[i], second[i]); cmp != 0 {
			return cmp
		}
	}
	return 0
}

func predecessor(releases []release, tag string) string {
	older := ""
	for _, candidate := range releases {
		if candidate.signed() && compareTags(candidate.Tag, tag) < 0 &&
			(older == "" || compareTags(candidate.Tag, older) > 0) {
			older = candidate.Tag
		}
	}
	return older
}

func isGitHubAPI(url string) bool {
	return strings.HasPrefix(url, "https://api.github.com/")
}

// keepTokenOnAPI drops the token when a redirect leaves the HTTPS API origin.
// Go forwards Authorization to the same host even after a downgrade to HTTP.
func keepTokenOnAPI(request *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if !isGitHubAPI(request.URL.String()) {
		request.Header.Del("Authorization")
	}
	return nil
}

// newRequest authenticates only REST API calls, so shared runner addresses do
// not exhaust the anonymous rate limit. Asset downloads stay anonymous.
func newRequest(url, accept, token string) (*http.Request, error) {
	request, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("Cache-Control", "no-cache")
	if token != "" && isGitHubAPI(url) {
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
	return request, nil
}

func get(url, label, accept string, limit int64) ([]byte, error) {
	request, err := newRequest(url, accept, os.Getenv("GH_TOKEN"))
	if err != nil {
		return nil, fmt.Errorf("invalid request for %s", label)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("could not download %s", label)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned HTTP %d", label, response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, fmt.Errorf("could not read %s within its download limit", label)
	}
	return data, nil
}

func write(dir, name string, data []byte) error {
	return os.WriteFile(filepath.Join(dir, name), data, 0600)
}

func matchDigest(manifest []byte, name string, data []byte) bool {
	count := 0
	for _, line := range strings.Split(string(manifest), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			if !strings.EqualFold(fields[0], fmt.Sprintf("%x", sha256.Sum256(data))) {
				return false
			}
			count++
		}
	}
	return count == 1
}

func downloadRelease(repo, tag, dir string, assets ...string) error {
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	key, err := releaseauth.PublicKey()
	if err != nil {
		return err
	}
	if err := write(dir, "allowed_signers", []byte(releaseauth.SSHSignerLine(key)+"\n")); err != nil {
		return err
	}
	fetch := func(name string, limit int64) ([]byte, error) {
		base := "https://github.com/" + repo + "/releases/download/" + tag + "/"
		return get(base+name, tag+" "+name, "application/octet-stream", limit)
	}
	manifest, err := fetch("checksums.txt", 1<<20)
	if err != nil {
		return err
	}
	signature, err := fetch("checksums.txt.sig", 4096)
	if err != nil {
		return err
	}
	if err := releaseauth.Verify(key, manifest, signature, tag); err != nil {
		return fmt.Errorf("%s: %w", tag, err)
	}
	sshSignature, err := fetch("checksums.txt.sshsig", 4096)
	if err != nil {
		return err
	}
	if err := write(dir, "checksums.txt", manifest); err != nil {
		return err
	}
	if err := write(dir, "checksums.txt.sshsig", sshSignature); err != nil {
		return err
	}
	for _, name := range assets {
		data, err := fetch(name, 64<<20)
		if err != nil {
			return err
		}
		if !matchDigest(manifest, name, data) {
			return fmt.Errorf("%s %s does not match the signed manifest", tag, name)
		}
		if err := write(dir, name, data); err != nil {
			return err
		}
	}
	return nil
}

func prepare(repo, tag, work string) error {
	if !repoPattern.MatchString(repo) || !tagPattern.MatchString(tag) {
		return fmt.Errorf("expected a repository and a release tag such as v0.1.0-pre.14")
	}
	api := "https://api.github.com/repos/" + repo
	var releases []release
	for page := 1; ; page++ {
		data, err := get(fmt.Sprintf("%s/releases?per_page=100&page=%d", api, page),
			"published release list", "application/vnd.github+json", 8<<20)
		if err != nil {
			return err
		}
		var batch []release
		if err := json.Unmarshal(data, &batch); err != nil || batch == nil {
			return fmt.Errorf("invalid published release list")
		}
		releases = append(releases, batch...)
		if len(batch) < 100 {
			break
		}
	}
	published := false
	for _, candidate := range releases {
		if candidate.Tag == tag && candidate.signed() {
			published = true
			break
		}
	}
	if !published {
		return fmt.Errorf("requested tag is not a published signed release")
	}

	manager, installer := "acm.rb", "install.sh"
	assets := []string{}
	if runtime.GOOS == "windows" {
		manager, installer = "scoop-acm.json", "install.ps1"
		assets = append(assets, "acm_"+tag[1:]+"_windows_"+runtime.GOARCH+".zip")
	}
	if err := downloadRelease(repo, tag, filepath.Join(work, "release"), append(assets, manager, installer)...); err != nil {
		return err
	}
	older := predecessor(releases, tag)
	if older != "" {
		if err := downloadRelease(repo, older, filepath.Join(work, "older"), manager); err != nil {
			return err
		}
	}
	return write(work, "older-tag", []byte(older))
}

func readmeBlock(readme, language, marker string) (string, error) {
	var block string
	for _, match := range fences.FindAllStringSubmatch(readme, -1) {
		if match[1] == language && strings.Contains(match[2], marker) {
			if block != "" {
				return "", fmt.Errorf("duplicate README block for %s", marker)
			}
			block = strings.ReplaceAll(match[2], "\r\n", "\n")
		}
	}
	if block == "" {
		return "", fmt.Errorf("missing README block for %s", marker)
	}
	return block, nil
}

// Only replace values that README tells the operator to set.
func renderReadme(path, dir, platform, tag, arch string) error {
	if !tagPattern.MatchString(tag) || (arch != "amd64" && arch != "arm64") {
		return fmt.Errorf("invalid README drill version or architecture")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	type example struct {
		name, marker string
		values       []string
	}
	language := "sh"
	examples := []example{
		{"probe.sh", "acm_probe() (", nil},
		{"lock.sh", "acm_with_install_lock() (", nil},
		{"rollback.sh", "rollback_acm() (", []string{"requested=0.1.0\n", "requested=0.0.0\n"}},
	}
	if platform == "windows" {
		language = "powershell"
		examples = []example{
			{"probe.ps1", "function Assert-AcmPrivateExecutable", nil},
			{"manual.ps1", "Set Requested to a published signed release.", []string{
				`$Requested = "FIRST_SIGNED_VERSION"`, `$Requested = "` + tag[1:] + `"`,
				`$Arch = "amd64"`, `$Arch = "` + arch + `"`,
			}},
			{"rollback.ps1", `$Rollback = Join-Path $Acmdir "acm.old"`, []string{
				`$Requested = "0.1.0"`, `$Requested = "0.0.0"`,
			}},
		}
	}
	for _, example := range examples {
		block, err := readmeBlock(string(body), language, example.marker)
		if err != nil {
			return err
		}
		values := example.values
		for len(values) > 0 {
			if strings.Count(block, values[0]) != 1 {
				return fmt.Errorf("expected one documented value %q in %s", values[0], example.name)
			}
			block = strings.Replace(block, values[0], values[1], 1)
			values = values[2:]
		}
		if err := write(dir, example.name, []byte(block)); err != nil {
			return err
		}
	}
	return nil
}

// These entry points are placed first on PATH only for the tampering run.
func serveAsset(name string, out io.Writer) error {
	if name != "checksums.txt" && name != "checksums.txt.sshsig" {
		return fmt.Errorf("unexpected asset request in the tampering drill")
	}
	dir := os.Getenv("ACM_NATIVE_RELEASE")
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	if name == "checksums.txt" {
		data = append(data, []byte("\n# altered by native drill\n")...)
		if err := write(dir, "tamper-served", []byte("yes\n")); err != nil {
			return err
		}
	}
	_, err = out.Write(data)
	return err
}

func fakeCurl(args []string) error {
	base := "https://github.com/" + os.Getenv("GITHUB_REPOSITORY") +
		"/releases/download/" + os.Getenv("ACM_NATIVE_TAG") + "/"
	for i, arg := range args {
		if strings.HasPrefix(arg, base) && i == len(args)-3 && args[i+1] == "-o" {
			out, err := os.Create(args[i+2])
			if err != nil {
				return err
			}
			defer out.Close()
			return serveAsset(strings.TrimPrefix(arg, base), out)
		}
	}
	command := exec.Command(os.Getenv("ACM_NATIVE_REAL_CURL"), args...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	return command.Run()
}

func versionMatches(output, expected string) bool {
	if line, ok := strings.CutSuffix(output, "\n"); ok {
		output = strings.TrimSuffix(line, "\r")
	}
	suffix, ok := strings.CutPrefix(output, "acm "+expected)
	return ok && (suffix == "" || buildSuffix.MatchString(suffix))
}

func checkVersion(binary, expected string) error {
	output, err := exec.Command(binary, "version").Output()
	if err != nil {
		return fmt.Errorf("acm version failed: %w", err)
	}
	if !versionMatches(string(output), expected) {
		return fmt.Errorf("expected acm version %s", expected)
	}
	return nil
}

func run(args []string) error {
	switch strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") {
	case "gh":
		if len(args) == 9 && args[0] == "release" && args[1] == "download" &&
			args[2] == os.Getenv("ACM_NATIVE_TAG") && args[3] == "-R" &&
			args[4] == "github.com/"+os.Getenv("GITHUB_REPOSITORY") &&
			args[5] == "-p" && args[7] == "--output" && args[8] == "-" {
			return serveAsset(args[6], os.Stdout)
		}
		return fmt.Errorf("the tampering fixture supplies only release assets")
	case "curl":
		return fakeCurl(args)
	}
	switch {
	case len(args) == 2 && args[0] == "prepare":
		return prepare(os.Getenv("GITHUB_REPOSITORY"), os.Getenv("ACM_NATIVE_TAG"), args[1])
	case len(args) == 2 && args[0] == "readme":
		return renderReadme("README.md", args[1], runtime.GOOS, os.Getenv("ACM_NATIVE_TAG"), runtime.GOARCH)
	case len(args) == 3 && args[0] == "version-is":
		return checkVersion(args[1], args[2])
	}
	return fmt.Errorf("expected prepare or readme with a work directory, or version-is with a binary and version")
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		if exited, ok := err.(*exec.ExitError); ok {
			os.Exit(exited.ExitCode())
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
