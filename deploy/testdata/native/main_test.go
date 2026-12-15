package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"acm/internal/releaseauth"
)

func TestVersionMatches(t *testing.T) {
	const version = "0.1.0-pre.1"
	const line = "acm " + version
	const metadata = " (commit 1111111111111111111111111111111111111111, built 2023-11-14T22:13:20Z)"
	for _, test := range []struct {
		name, output string
		match        bool
	}{
		{"plain", line + "\n", true},
		{"release", line + metadata + "\n", true},
		{"Windows line ending", line + metadata + "\r\n", true},
		{"wrong plain version", "acm 0.1.0\n", false},
		{"longer preview version", line + "0" + metadata + "\n", false},
		{"unexpected suffix", line + " (unexpected)\n", false},
		{"missing build date", line + " (commit 1111111)\n", false},
		{"trailing text", line + metadata + " extra\n", false},
		{"extra line", line + metadata + "\nextra\n", false},
		{"extra blank line", line + metadata + "\n\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := versionMatches(test.output, version); got != test.match {
				t.Errorf("versionMatches(%q, %q) = %t, want %t", test.output, version, got, test.match)
			}
		})
	}
}

func TestPredecessor(t *testing.T) {
	const all = `[{"name":"checksums.txt"},{"name":"checksums.txt.sig"},{"name":"checksums.txt.sshsig"}]`
	input := `[
		{"tag_name":"v0.2.0","draft":true,"assets":` + all + `},
		{"tag_name":"v0.1.1","assets":` + all + `},
		{"tag_name":"v0.1.0-pre.15","prerelease":true,"assets":` + all + `},
		{"tag_name":"v0.1.0-pre.14","prerelease":true,"assets":[{"name":"checksums.txt"}]},
		{"tag_name":"v0.1.0-pre.13","prerelease":true,"assets":` + all + `},
		{"tag_name":"v0.1.0-pre.2","prerelease":true,"assets":` + all + `},
		{"tag_name":"v0.1.0-pre.10","prerelease":true,"assets":` + all + `}
	]`
	var releases []release
	if err := json.Unmarshal([]byte(input), &releases); err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]string{
		"v0.1.0-pre.2":  "",
		"v0.1.0-pre.15": "v0.1.0-pre.13",
		"v0.1.0":        "v0.1.0-pre.15",
		"v0.2.1":        "v0.1.1",
	} {
		if got := predecessor(releases, target); got != want {
			t.Errorf("predecessor of %s = %s, want %s", target, got, want)
		}
	}
}

func TestDigestRequiresOneMatchingEntry(t *testing.T) {
	asset := []byte("package metadata")
	line := fmt.Sprintf("%x  acm.rb\n", sha256.Sum256(asset))
	if !matchDigest([]byte(line), "acm.rb", asset) {
		t.Fatal("valid checksum was rejected")
	}
	for _, manifest := range []string{"", line + line, strings.Replace(line, "acm.rb", "other.rb", 1)} {
		if matchDigest([]byte(manifest), "acm.rb", asset) {
			t.Fatal("missing or ambiguous checksum was accepted")
		}
	}
	if matchDigest([]byte(line), "acm.rb", []byte("changed package metadata")) {
		t.Fatal("changed metadata was accepted")
	}
}

func TestRequestSendsTokenOnlyToTheGitHubAPI(t *testing.T) {
	const token = "fixture-token"
	for _, test := range []struct {
		url  string
		auth bool
	}{
		{"https://api.github.com/repos/fixture/acm/releases?per_page=100&page=1", true},
		{"https://github.com/fixture/acm/releases/download/v0.1.0/checksums.txt", false},
		{"https://api.github.com.example/repos/fixture/acm/releases", false},
		{"http://api.github.com/repos/fixture/acm/releases", false},
	} {
		request, err := newRequest(test.url, "application/json", token)
		if err != nil {
			t.Fatalf("%s: %v", test.url, err)
		}
		want := ""
		if test.auth {
			want = "Bearer " + token
		}
		if got := request.Header.Get("Authorization"); got != want {
			t.Errorf("%s: Authorization = %q, want %q", test.url, got, want)
		}
		if got := request.Header.Get("X-GitHub-Api-Version") != ""; got != test.auth {
			t.Errorf("%s: API version header present = %v, want %v", test.url, got, test.auth)
		}
	}
	request, err := newRequest("https://api.github.com/repos/fixture/acm/releases", "application/json", "")
	if err != nil {
		t.Fatal(err)
	}
	if request.Header.Get("Authorization") != "" {
		t.Fatal("an anonymous API request carried an Authorization header")
	}
}

func TestRedirectDropsTokenOutsideTheGitHubAPI(t *testing.T) {
	for _, test := range []struct {
		url  string
		keep bool
	}{
		{"https://api.github.com/repositories/1/releases?page=2", true},
		{"http://api.github.com/repos/fixture/acm/releases", false},
		{"https://uploads.api.github.com/repos/fixture/acm/releases", false},
		{"https://api.github.com:8443/repos/fixture/acm/releases", false},
		{"https://objects.example/release", false},
	} {
		request, err := http.NewRequest("GET", test.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer fixture-token")
		if err := keepTokenOnAPI(request, make([]*http.Request, 1)); err != nil {
			t.Fatalf("%s: %v", test.url, err)
		}
		if kept := request.Header.Get("Authorization") != ""; kept != test.keep {
			t.Errorf("%s: token kept = %v, want %v", test.url, kept, test.keep)
		}
	}
	request, err := http.NewRequest("GET", "https://api.github.com/repos/fixture/acm/releases", nil)
	if err != nil {
		t.Fatal(err)
	}
	if keepTokenOnAPI(request, make([]*http.Request, 10)) == nil {
		t.Fatal("the helper followed more than 10 redirects")
	}
}

func TestClientFollowsRedirectsWithoutForwardingTheToken(t *testing.T) {
	var reached bool
	var forwarded string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		forwarded = r.Header.Get("Authorization")
	}))
	defer target.Close()
	origin := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer origin.Close()
	request, err := http.NewRequest("GET", origin.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer fixture-token")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if !reached || response.StatusCode != http.StatusOK {
		t.Fatalf("the helper client did not follow the redirect: status %d", response.StatusCode)
	}
	if forwarded != "" {
		t.Fatal("the helper client forwarded the token across a redirect")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestPrepareAuthenticatesTheReleaseListFromTheEnvironment(t *testing.T) {
	t.Setenv("GH_TOKEN", "fixture-token")
	var seen []string
	saved := client.Transport
	t.Cleanup(func() { client.Transport = saved })
	client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		seen = append(seen, request.URL.String()+" "+request.Header.Get("Authorization"))
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader("[]")), Request: request}, nil
	})
	err := prepare("fixture/acm", "v0.1.0", t.TempDir())
	if err == nil || err.Error() != "requested tag is not a published signed release" {
		t.Fatalf("prepare error = %v", err)
	}
	want := "https://api.github.com/repos/fixture/acm/releases?per_page=100&page=1 Bearer fixture-token"
	if strings.Join(seen, "\n") != want {
		t.Fatalf("requests = %q, want %q", seen, want)
	}
}

func TestTamperTransport(t *testing.T) {
	dir := t.TempDir()
	tag := "v0.1.0-pre.14"
	t.Setenv("ACM_NATIVE_TAG", tag)
	t.Setenv("ACM_NATIVE_RELEASE", dir)
	t.Setenv("GITHUB_REPOSITORY", "fixture/acm")
	key, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte("# acm-version " + tag + "\n")
	raw := ed25519.Sign(private, manifest)
	ssh := releaseauth.SSHSignature(private, manifest)
	if err := releaseauth.Verify(key, manifest, raw, tag); err != nil {
		t.Fatal(err)
	}
	for file, data := range map[string][]byte{"checksums.txt": manifest, "checksums.txt.sshsig": ssh} {
		if err := write(dir, file, data); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(dir, "unix-manifest")
	url := "https://github.com/fixture/acm/releases/download/" + tag + "/checksums.txt"
	if err := fakeCurl([]string{"-q", "-fsSL", url, "-o", out}); err != nil {
		t.Fatal(err)
	}
	unix, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var windows, sshOut bytes.Buffer
	if err := serveAsset("checksums.txt", &windows); err != nil {
		t.Fatal(err)
	}
	if err := serveAsset("checksums.txt.sshsig", &sshOut); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(unix, windows.Bytes()) || !bytes.Equal(ssh, sshOut.Bytes()) ||
		releaseauth.Verify(key, unix, raw, tag) == nil {
		t.Fatal("the transports must alter the manifest and preserve the signature")
	}
	if _, err := os.Stat(filepath.Join(dir, "tamper-served")); err != nil {
		t.Fatal(err)
	}
	if err := serveAsset("acm.zip", &windows); err == nil {
		t.Fatal("the negative fixture unexpectedly served an archive")
	}
}

func TestReadmeExamples(t *testing.T) {
	readme := filepath.Join("..", "..", "..", "README.md")
	for kind, files := range map[string]map[string]string{
		"windows": {
			"probe.ps1":    "function Assert-AcmPrivateExecutable",
			"manual.ps1":   `$Requested = "0.1.0-pre.14"`,
			"rollback.ps1": `$Requested = "0.0.0"`,
		},
		"darwin": {
			"probe.sh":    "acm_probe() (",
			"lock.sh":     "acm_with_install_lock() (",
			"rollback.sh": "requested=0.0.0\n",
		},
	} {
		dir := t.TempDir()
		if err := renderReadme(readme, dir, kind, "v0.1.0-pre.14", "arm64"); err != nil {
			t.Fatal(err)
		}
		for name, want := range files {
			path := filepath.Join(dir, name)
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(body), want) {
				t.Errorf("%s is missing the expected code", name)
			}
			// The extracted shell text is checked on every host. Bash syntax
			// checking belongs to the Unix toolchain.
			if runtime.GOOS != "windows" && strings.HasSuffix(name, ".sh") {
				if out, err := exec.Command("bash", "-n", path).CombinedOutput(); err != nil {
					t.Errorf("%s: %v\n%s", name, err, out)
				}
			}
		}
	}
}

func TestUnixDrillReportsBoundedSanitizedFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executes the macOS Bash harness and a shell fixture")
	}
	dir := t.TempDir()
	runner := filepath.Join(dir, "runner")
	if err := os.Mkdir(runner, 0o700); err != nil {
		t.Fatal(err)
	}
	goFixture := "#!/bin/sh\n" +
		"printf 'first diagnostic from %s as %s\\n' \"$GITHUB_WORKSPACE\" \"$USER\" >&2\n" +
		"printf '%s\\n' 'https://fixture.invalid/url-canary' 'password=assignment-canary' '::error::fixture command'\n" +
		"printf '%s\\n' '-----BEGIN OPENSSH PRIVATE KEY-----' 'private-key-canary' '-----END OPENSSH PRIVATE KEY-----'\n" +
		"i=0; while [ \"$i\" -lt 205 ]; do echo fixture-detail-$i; i=$((i+1)); done\n" +
		"exit 23\n"
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(goFixture), 0o700); err != nil {
		t.Fatal(err)
	}
	summary := filepath.Join(dir, "summary")
	workspace := filepath.Join(dir, "fixture workspace")
	command := exec.Command("bash", "unix.sh")
	command.Env = drillEnv(dir,
		"RUNNER_TEMP="+runner, "GITHUB_STEP_SUMMARY="+summary, "GITHUB_WORKSPACE="+workspace,
		"USER=fixture-person", "GITHUB_REPOSITORY=fixture/acm", "ACM_NATIVE_TAG=v0.1.0-pre.1",
		// Hosted runners log in as runner, which also occurs in the [runner] placeholder.
		"LOGNAME=runner", "RUNNER_NAME=runner")
	output, err := command.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("drill exit = %v, output = %s", err, output)
	}
	log := string(output)
	for _, want := range []string{
		"FAIL Verify the published release inputs",
		"  | first diagnostic from [runner] as [runner]",
		"  | [URL]",
		"  | [credential data redacted]",
		"  | ::error::fixture command",
		"  | Further command output omitted",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("job output is missing %q", want)
		}
	}
	for _, hidden := range []string{workspace, "fixture-person", "url-canary", "assignment-canary", "private-key-canary", "fixture-detail-204"} {
		if strings.Contains(log, hidden) {
			t.Errorf("job output exposed %q", hidden)
		}
	}
	if got := strings.Count(log, "\n  | "); got != 201 {
		t.Errorf("excerpt length = %d lines, want 200 lines and a truncation notice", got)
	}
	body, err := os.ReadFile(summary)
	if err != nil || !strings.Contains(string(body), "| Verify the published release inputs | FAIL |") {
		t.Fatalf("summary = %q, %v", body, err)
	}
}

// drillEnv gives the harness a fixed environment, so host variables cannot
// change what it redacts or which tools it runs.
func drillEnv(dir string, extra ...string) []string {
	return append([]string{"PATH=" + dir + string(os.PathListSeparator) + "/usr/bin:/bin",
		"HOME=" + filepath.Join(dir, "home")}, extra...)
}

func TestUnixDrillGivesTheTokenOnlyToPrepare(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executes the macOS Bash harness and shell fixtures")
	}
	realMktemp, err := exec.LookPath("mktemp")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	runner := filepath.Join(dir, "runner")
	if err := os.Mkdir(runner, 0o700); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(dir, "record")
	fixtures := map[string]string{
		"mktemp": "#!/bin/sh\n" +
			"printf 'mktemp:%s:%s\\n' \"${GH_TOKEN-unset}\" \"${GITHUB_TOKEN-unset}\" >> \"$ACM_TEST_RECORD\"\n" +
			"exec '" + realMktemp + "' \"$@\"\n",
		// The fake build writes a helper that records its environment and fails.
		"go": "#!/bin/sh\n" +
			"printf 'go:%s:%s\\n' \"${GH_TOKEN-unset}\" \"${GITHUB_TOKEN-unset}\" >> \"$ACM_TEST_RECORD\"\n" +
			"[ \"$1\" = build ] && [ \"$2\" = -o ] || exit 1\n" +
			"printf '%s\\n' '#!/bin/sh' " +
			"'printf \"%s:%s:%s\\\\n\" \"$1\" \"${GH_TOKEN-unset}\" \"${GITHUB_TOKEN-unset}\" >> \"$ACM_TEST_RECORD\"' 'exit 1' > \"$3\"\n" +
			"chmod +x \"$3\"\n",
	}
	for name, body := range fixtures {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command("bash", "unix.sh")
	command.Env = drillEnv(dir,
		"RUNNER_TEMP="+runner, "GITHUB_STEP_SUMMARY="+filepath.Join(dir, "summary"),
		"GITHUB_WORKSPACE="+dir, "GITHUB_REPOSITORY=fixture/acm", "ACM_NATIVE_TAG=v0.1.0-pre.1",
		"ACM_TEST_RECORD="+record, "GH_TOKEN=fixture-token", "GITHUB_TOKEN=fixture-other-token")
	output, err := command.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(output), "FAIL Verify the published release inputs") {
		t.Fatalf("drill exit = %v, output = %s", err, output)
	}
	if strings.Contains(string(output), "fixture-token") || strings.Contains(string(output), "fixture-other-token") {
		t.Fatalf("job output exposed a token: %s", output)
	}
	got, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	want := "mktemp:unset:unset\ngo:unset:unset\nprepare:fixture-token:unset\n"
	if string(got) != want {
		t.Fatalf("token visibility = %q, want %q", got, want)
	}
}
