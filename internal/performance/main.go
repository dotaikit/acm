//go:build linux

// Command performance measures the acm CLI using local fixtures.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"acm/internal/core"
	"acm/internal/releasetest"
)

const samples = 25

var failed bool

type budget struct {
	median, p95, fixtureP95 time.Duration
}

var (
	readBudget         = budget{p95: 100 * time.Millisecond}
	writeBudget        = budget{p95: 300 * time.Millisecond}
	fixtureReadBudget  = budget{p95: readBudget.p95, fixtureP95: 50 * time.Millisecond}
	fixtureWriteBudget = budget{p95: writeBudget.p95, fixtureP95: 50 * time.Millisecond}
)

type client struct {
	id, modelFile, keyFile, framework string
	modelField, credentialField       string
}

var clients = []client{
	{"codex", ".codex/config.toml", "auth.json", `sandbox_mode = "read-only"`, "model = ", `"OPENAI_API_KEY": `},
	{"claude", ".claude/settings.json", "settings.json", `"additionalDirectories": ["fixture-local"]`, `"model": `, `"ANTHROPIC_API_KEY": `},
	{"gemini", ".gemini/settings.json", ".env", `"theme": "fixture-local"`, `"name": `, "GEMINI_API_KEY="},
	{"grok", ".grok/config.toml", "config.toml", `theme = "fixture-local"`, "default = ", "api_key = "},
}

type cli struct {
	home   string
	binary string
	proxy  *fixtureProxy
}

func main() {
	if filepath.Base(os.Args[0]) == "npm" {
		runFixtureNPM()
		return
	}
	run()
	if failed {
		os.Exit(1)
	}
}

func (c cli) binaryDir() string { return filepath.Dir(c.binary) }

func run() {
	var binary string
	if len(os.Args) == 3 && os.Args[1] == "--launch-chain" {
		runLaunchChain(os.Args[2])
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--binary" && os.Args[2] != "" {
		binary = os.Args[2]
	} else {
		interfaces, err := net.Interfaces()
		must(err)
		for _, iface := range interfaces {
			if iface.Flags&net.FlagLoopback == 0 {
				panic("run in the Dockerfile.test image with --network=none")
			}
		}
	}
	enableChildReaping()

	fmt.Println("summary_ms\tcase\tn\tmin\tmedian\tp95\tp99\tmax\tmedian_target\tp95_target\tfixture_p95_target\tthreshold\tverdict")
	fmt.Println("single_sample_ms\tcase\ttime\tlimit\tverdict")
	if binary == "" && len(os.Args) > 1 {
		defer finishChildren()
		if len(os.Args) != 2 || !runHarnessProbe(os.Args[1]) {
			panic("usage: performance [--binary <path>|--launch-chain <path>|--probe-delay|--probe-pipe]")
		}
		return
	}

	root, err := os.MkdirTemp("", "acm-performance-")
	must(err)
	root, err = filepath.Abs(root)
	must(err)
	defer os.RemoveAll(root)
	var proxy *fixtureProxy
	if binary != "" {
		proxy = newFixtureProxy()
		defer proxy.server.Close()
		defer func() {
			if err := proxy.check(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				failed = true
			}
		}()
		proxy.guard = guardNetwork(proxy.server.Listener.Addr().(*net.TCPAddr).Port, proxy.reject)
		defer proxy.guard.close()
	}
	defer finishChildren()
	acm := cli{home: filepath.Join(root, "home"), binary: filepath.Join(root, "acm"), proxy: proxy}
	populated := cli{home: filepath.Join(root, "populated-home"), binary: acm.binary, proxy: proxy}
	missing := cli{home: filepath.Join(root, "missing-client-home"), binary: acm.binary, proxy: proxy}
	must(os.Mkdir(acm.home, 0o700))
	must(os.Mkdir(missing.home, 0o700))
	must(os.Mkdir(populated.home, 0o700))

	versionText, release := "acm 0.1.0", "0.2.0"
	if binary != "" {
		stageBinary(binary, acm.binary)
		result := acm.execute("", nil, "version")
		if proxy.check() != nil {
			return
		}
		result.expect("read binary version", 0, result.stdout, "acm ")
		versionText = strings.TrimSpace(result.stdout)
		release = fixtureReleaseVersion(versionText)
		digest, err := os.ReadFile(acm.binary)
		must(err)
		fmt.Printf("binary\t%s\tsha256=%x\n", versionText, sha256.Sum256(digest))
	} else {
		flags := fmt.Sprintf("-s -w -X acm/internal/core.Version=0.1.0 -X acm/internal/releaseauth.publicKey=%x", releasetest.PublicKey())
		build := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags="+flags, "-o", acm.binary, "./cmd/acm")
		build.Env = append(os.Environ(), "HOME="+acm.home, "CGO_ENABLED=0", "GOTOOLCHAIN=local", "GOPROXY=off")
		buildResult := captureCommand(build, "", 2*time.Minute)
		buildResult.expect("build fixture acm", 0, "")
	}

	measure("version", readBudget, func() time.Duration {
		return acm.run("version", "", nil, 0, []string{versionText}, "version")
	})

	// With only Codex active, the argument-free diff has an unambiguous target.
	installFixture(acm, clients[0], 2)
	restore := editLiveModel(acm, clients[0], "a-model")
	measure("config diff", fixtureReadBudget, func() time.Duration {
		return acm.run("config diff", "", nil, 0, []string{"live-model"}, "config", "diff")
	})
	restore()
	for _, c := range clients[1:] {
		installFixture(acm, c, 2)
	}
	measure("config list", fixtureReadBudget, func() time.Duration {
		return acm.run("config list", "", nil, 0, []string{"codex", "claude", "gemini", "grok"}, "config", "list")
	})
	measureReadCases(acm, "", "a")
	for _, c := range clients {
		measureClient(acm, missing, c)
	}
	measurePopulated(populated)
	measurePackageTrees(acm, root)
	// The fixtures were installed in-process, so the shims carry this
	// driver's version line. The binary under test rewrites them once, as
	// it would after 'acm upgrade', before the launches are timed.
	acm.run("refresh shims", "", nil, 0, nil, "__refresh-shims")
	// Real Node may attempt to initialize io_uring for filesystem work.
	// Keep this fixture in the network-disabled container path. The
	// --binary mode can also run on a host and uses a stricter syscall guard.
	if node := os.Getenv("ACM_PERFORMANCE_NODE"); node != "" && binary == "" {
		measureLaunchChain(acm, root, node)
	}
	measureShims(acm, root)
	measureUpgrade(acm, root, versionText, release, binary == "")
}

func measurePackageTrees(acm cli, root string) {
	fixture := acm
	fixture.home = filepath.Join(root, "npm-tree-home")
	for _, client := range clients {
		_, err := core.InstallManagedClient(fixture.home, client.id, "1.0.0", core.ClientRuntime{
			Probe: func(_, _, _ string) error { return nil },
			Fetch: func(id, _ string, dest string) error {
				for packageIndex := 0; packageIndex < 80; packageIndex++ {
					dir := filepath.Join(dest, "node_modules", fmt.Sprintf("fixture-package-%03d", packageIndex), "dist")
					must(os.MkdirAll(dir, 0o755))
					for fileIndex := 0; fileIndex < 40; fileIndex++ {
						path := filepath.Join(dir, fmt.Sprintf("module-%02d.js", fileIndex))
						must(os.WriteFile(path, []byte("export const value = 1;\n"), 0o644))
					}
				}
				return os.WriteFile(filepath.Join(dest, id), []byte("#!/bin/sh\nprintf 'fixture-launch\\n'\n"), 0o755)
			},
		})
		must(err)
	}
	fixture.run("npm tree refresh shims", "", nil, 0, nil, "__refresh-shims")
	measure("npm trees client list", fixtureReadBudget, func() time.Duration {
		return fixture.run("npm trees client list", "", nil, 0, []string{"codex", "claude", "gemini", "grok", "1.0.0"}, "client", "list")
	})
	measure("npm tree client list gemini", fixtureReadBudget, func() time.Duration {
		return fixture.run("npm tree client list gemini", "", nil, 0, []string{"gemini", "1.0.0"}, "client", "list", "gemini")
	})
	measure("npm tree client run", fixtureReadBudget, func() time.Duration {
		return fixture.run("npm tree client run", "", nil, 0, []string{"fixture-launch"}, "client", "run", "gemini")
	})
}

// The shims find acm on PATH, and the upgrade probes must run against a
// disposable executable. A copy gives both modes the same fixture layout.
func stageBinary(source, dest string) {
	in, err := os.Open(source)
	must(err)
	defer in.Close()
	info, err := in.Stat()
	must(err)
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		panic("--binary must point to a regular executable")
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	must(err)
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	must(copyErr)
	must(closeErr)
}

func installFixture(acm cli, c client, count int) {
	_, err := core.InstallManagedClient(acm.home, c.id, "1.0.0", core.ClientRuntime{
		Probe: func(_, _, _ string) error { return nil },
		Fetch: func(id, _ string, dest string) error {
			return os.WriteFile(filepath.Join(dest, id), []byte(fixtureClient), 0o755)
		},
	})
	must(err)
	for i := 0; i < count; i++ {
		account := fixtureAccount(i)
		acm.run(c.id+" setup", "fixture-input-"+account+"\n", nil, 0, []string{"Created " + c.id + "/" + account},
			"config", "create", c.id, account, "--model", account+"-model", "--api-key-stdin")
	}
	switchTo(acm, c, "a")
	addLiveFramework(acm, c)
	// The framework field is a live edit the record has not seen. Saving it
	// to the base lets later switches run without the unsaved-edits prompt
	// and keeps the field live across switches.
	acm.run(c.id+" setup base", "", nil, 0, nil, "config", "save", c.id, "--to", "base", "--yes")
	verifyAccount(acm, c, "a", true)
}

func fixtureAccount(i int) string {
	switch i {
	case 0:
		return "a"
	case 1:
		return "b"
	default:
		return fmt.Sprintf("config-%02d", i)
	}
}

func switchTo(acm cli, c client, name string) time.Duration {
	return acm.run(c.id+" config use", "", nil, 0, []string{"Switched to " + name}, "config", "use", c.id, name)
}

func addLiveFramework(acm cli, c client) {
	path := filepath.Join(acm.home, c.modelFile)
	data, err := os.ReadFile(path)
	must(err)
	switch c.id {
	case "claude":
		data = []byte(strings.Replace(string(data), "{", `{"permissions": {`+c.framework+`},`, 1))
	case "gemini":
		data = []byte(strings.Replace(string(data), "{", `{"ui": {`+c.framework+`},`, 1))
	default:
		data = append([]byte(c.framework+"\n"), data...)
	}
	must(os.WriteFile(path, data, 0o600))
}

func verifyAccount(acm cli, c client, name string, live bool) {
	root := filepath.Join(acm.home, ".acm", "configs", c.id, name)
	model := name + "-model"
	if live {
		data, err := os.ReadFile(filepath.Join(acm.home, ".acm", "applied", c.id, "stack.json"))
		must(err)
		var record struct {
			Name string `json:"name"`
		}
		must(json.Unmarshal(data, &record))
		if record.Name != name {
			panic(c.id + " current config mismatch")
		}
		root = filepath.Join(acm.home, filepath.Dir(c.modelFile))
	} else if name == "created" {
		model = "fixture-model"
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.Base(c.modelFile)))
	must(err)
	// JSON rendering can put whitespace between a key and its value.
	if !strings.Contains(string(data), c.modelField+`"`+model+`"`) ||
		live && !strings.Contains(string(data), strings.Split(c.framework, ":")[0]) {
		panic(c.id + " model or live framework field mismatch")
	}
	if live && (c.id == "claude" || c.id == "gemini") && !strings.Contains(string(data), "fixture-local") {
		panic(c.id + " live framework value mismatch")
	}
	key, err := os.ReadFile(filepath.Join(root, c.keyFile))
	must(err)
	if !strings.Contains(string(key), c.credentialField+`"fixture-input-`+name+`"`) {
		panic(c.id + " config credential field mismatch")
	}
}

func measureSwitch(acm cli, c client, label, first, second string) string {
	account := first
	measure(label, fixtureWriteBudget, func() time.Duration {
		if account == first {
			account = second
		} else {
			account = first
		}
		elapsed := switchTo(acm, c, account)
		verifyAccount(acm, c, account, true)
		return elapsed
	})
	return account
}

func measurePopulated(acm cli) {
	for _, c := range clients {
		installFixture(acm, c, 20)
		for i := 1; i < 20; i++ {
			name := fixtureAccount(i)
			switchTo(acm, c, name)
			verifyAccount(acm, c, name, true)
		}
		// Switches over files that match the record write no backup, so
		// the history of earlier discards is seeded up to the 20 kept.
		root := filepath.Join(acm.home, ".acm", "backups", "switch", c.id)
		for i := 0; i < 20; i++ {
			dir := filepath.Join(root, fmt.Sprintf("20200101T0000%02d.000000000Z", i))
			must(os.MkdirAll(dir, 0o700))
			must(os.WriteFile(filepath.Join(dir, "seed"), []byte("history\n"), 0o600))
		}
		backups, err := os.ReadDir(root)
		must(err)
		if len(backups) < 20 {
			panic(c.id + " populated fixture lacks switch history")
		}
	}
	measure("populated config list", fixtureReadBudget, func() time.Duration {
		return acm.run("populated config list", "", nil, 0, []string{"codex", "claude", "gemini", "grok", "config-19"}, "config", "list")
	})
	measureReadCases(acm, "populated ", "config-19")
	for _, c := range clients {
		restore := editLiveModel(acm, c, "config-19-model")
		// account-19 is the current config here, so the client diff covers it.
		label := "populated " + c.id + " config diff"
		measure(label, fixtureReadBudget, func() time.Duration {
			return acm.run(label, "", nil, 0, []string{"live-model"}, "config", "diff", c.id)
		})
		restore()
		measureSwitch(acm, c, "populated "+c.id+" config use", "config-19", "a")
		if c.id == "codex" {
			measureCreate(acm, c, "populated codex create")
		}
	}
}

func measureReadCases(acm cli, prefix, current string) {
	measure(prefix+"config status", readBudget, func() time.Duration {
		return acm.run(prefix+"config status", "", nil, 0, []string{"codex", "claude", "gemini", "grok", current}, "config", "status")
	})
	measure(prefix+"client list", fixtureReadBudget, func() time.Duration {
		return acm.run(prefix+"client list", "", nil, 0, []string{"codex", "claude", "gemini", "grok", "1.0.0"}, "client", "list")
	})
}

func measureClient(acm, missing cli, c client) {
	// installFixture leaves "a" current.
	measure(c.id+" config show", fixtureReadBudget, func() time.Duration {
		return acm.run(c.id+" config show", "", nil, 0, []string{"a-model"}, "config", "show", c.id, "a")
	})
	account := measureSwitch(acm, c, c.id+" config use", "a", "b")
	next := "a"
	if account == "a" {
		next = "b"
	}
	restore := editLiveModel(acm, c, account+"-model")
	before := treeDigest(acm.home)
	// An unsaved live edit stops a non-interactive switch: it exits 2 and
	// names the flags that answer the save-or-discard prompt.
	// Without an answer the command cancels, exits 1, and writes nothing.
	measure(c.id+" unsaved edits", fixtureWriteBudget, func() time.Duration {
		duration := acm.run(c.id+" unsaved edits", "", nil, 2, []string{"has unsaved changes", "--save or --discard", "Nothing was changed"}, "config", "use", c.id, next)
		if treeDigest(acm.home) != before {
			panic(c.id + " cancelled switch changed the fixture HOME")
		}
		return duration
	})
	restore()

	measureCreate(acm, c, c.id+" create")
	before = treeDigest(missing.home)
	measure(c.id+" create missing client", fixtureWriteBudget, func() time.Duration {
		duration := missing.run(c.id+" create missing client", "", nil, 1, []string{"is not installed", "acm client install " + c.id}, createFixtureArgs(c)...)
		if treeDigest(missing.home) != before {
			panic(c.id + " missing client changed the fixture HOME")
		}
		return duration
	})
}

func createFixtureArgs(c client) []string {
	return []string{"config", "create", c.id, "created", "--model", "fixture-model", "--api-key-stdin"}
}

func measureCreate(acm cli, c client, label string) {
	created := filepath.Join(acm.home, ".acm", "configs", c.id, "created")
	args := createFixtureArgs(c)
	measure(label, fixtureWriteBudget, func() time.Duration {
		duration := acm.run(label, "fixture-input-created\n", nil, 0, []string{"Created " + c.id + "/created"}, args...)
		verifyAccount(acm, c, "created", false)
		must(os.RemoveAll(created))
		return duration
	})
}

func editLiveModel(acm cli, c client, model string) func() {
	path := filepath.Join(acm.home, c.modelFile)
	original, err := os.ReadFile(path)
	must(err)
	edited := strings.ReplaceAll(string(original), model, "live-model")
	if edited == string(original) {
		panic(c.id + " live fixture has no model to edit")
	}
	must(os.WriteFile(path, []byte(edited), 0o600))
	return func() { must(os.WriteFile(path, original, 0o600)) }
}

func measure(label string, target budget, sample func() time.Duration) {
	times := make([]time.Duration, samples)
	for i := range times {
		times[i] = sample()
	}
	printSamples(label, times, target)
}

func milliseconds(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func printSamples(label string, times []time.Duration, target budget) {
	n := len(times)
	fmt.Printf("raw_ns\t%s", label)
	for _, duration := range times {
		fmt.Printf("\t%d", duration.Nanoseconds())
	}
	fmt.Println()
	limit := target.p95
	if target.fixtureP95 > 0 {
		limit = min(limit, target.fixtureP95)
	}
	if n == 1 {
		verdict := "pass"
		if target.median > 0 {
			limit = min(limit, target.median)
		}
		if times[0] > limit {
			failed, verdict = true, "fail"
		}
		fmt.Printf("single_sample_ms\t%s\t%.3f\t%.3f\t%s\n", label, milliseconds(times[0]), milliseconds(limit), verdict)
		return
	}
	sorted := slices.Clone(times)
	slices.Sort(sorted)
	median := (sorted[(n-1)/2] + sorted[n/2]) / 2
	p95 := sorted[(95*n+99)/100-1]
	p99 := sorted[(99*n+99)/100-1]
	verdict := "pass"
	if target.median > 0 && median > target.median || p95 > limit {
		failed = true
		verdict = "fail"
	}
	threshold := fmt.Sprintf("p95 <= %.3f", milliseconds(limit))
	if target.median > 0 {
		threshold += fmt.Sprintf(", median <= %.3f", milliseconds(target.median))
	}
	fmt.Printf("summary_ms\t%s\t%d\t%.3f\t%.3f\t%.3f\t%.3f\t%.3f\t%.3f\t%.3f\t%.3f\t%s\t%s\n",
		label, n, milliseconds(sorted[0]), milliseconds(median), milliseconds(p95), milliseconds(p99), milliseconds(sorted[n-1]),
		milliseconds(target.median), milliseconds(target.p95), milliseconds(target.fixtureP95), threshold, verdict)
}

// Compare every path, permission, modification time, file hash and symlink
// target. WalkDir does not follow symlinks or print any of the fixture contents.
func treeDigest(root string) string {
	hash := sha256.New()
	must(filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(hash, "%q %v %v\n", path, info.Mode(), info.ModTime().UnixNano())
		switch {
		case info.Mode().IsRegular():
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(hash, "%x\n", sha256.Sum256(data))
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(hash, "%q\n", target)
		}
		return nil
	}))
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
