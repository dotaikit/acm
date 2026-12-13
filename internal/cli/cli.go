package cli

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"acm/internal/cliout"
	"acm/internal/core"
)

type Options struct {
	Home   string
	Env    []string
	Getenv func(string) string
	Stdin  io.Reader
	// IsTerminal reports whether stdin and stderr are terminals, so acm may
	// prompt. Tests set it; nil means check the real files.
	IsTerminal func() bool
	// StdoutTerminal reports whether stdout is a terminal, for color. Tests
	// set it; nil means check the real file.
	StdoutTerminal func() bool
	Upgrade        UpgradeOptions
	// ShellAliases finds shell aliases named like the client binaries for
	// 'acm doctor'. Tests set it; nil means run '$SHELL -ic alias' once.
	ShellAliases   func(names []string) (map[string]string, error)
	Client         core.ClientRuntime
	clientContext  context.Context
	Schema         core.SchemaRuntime
	schemaClient   *http.Client
	completionRead func() // Test hook for simulating slow local storage.
}

type UpgradeOptions struct {
	APIBaseURL        string
	GOOS              string
	GOARCH            string
	Executable        string
	Client            *http.Client
	ReleaseKey        ed25519.PublicKey
	withdrawnVersions []string
	// RefreshShims runs the new binary after an upgrade so it rewrites the
	// shims it generates. Tests set it; nil runs '<executable> __refresh-shims'.
	RefreshShims    func(executable string) error
	install         func(context.Context, core.UpgradeOptions, core.UpgradeResult) (core.UpgradeResult, error)
	downloadTimeout time.Duration
	downloadIdle    time.Duration
}

func Run(args []string, stdout, stderr io.Writer) int {
	return RunWithOptions(args, stdout, stderr, Options{})
}

func RunWithOptions(args []string, stdout, stderr io.Writer, options Options) int {
	if len(args) > 0 {
		if node := commands().child(args[0]); node != nil && node.rawArgs {
			return node.run(stdout, stderr, options, &parsed{node: node, rest: args[1:]})
		}
	}
	options = options.withDefaults()
	if line, ok := removedForm(args); ok {
		fmt.Fprintln(stderr, publicText(line))
		return 2
	}
	call, err := parseCommand(args)
	if err != nil {
		var perr *parseError
		if errorsAs(err, &perr) {
			writeUsageError(stderr, perr.node, perr.what)
			writeDiffUsageJSON(stdout, call)
			if call.boolFlag("json") && call.node.commandPath() == "acm upgrade" {
				writeJSON(stdout, upgradeJSON{Current: core.Version, Status: "failed", Error: perr.what, Timings: map[string]float64{}})
			} else if call.boolFlag("json") && call.node.commandPath() != "acm config diff" {
				writeJSON(stdout, commandFailureJSON{Error: perr.what})
			}
			return 2
		}
		return printCLIError(stderr, err)
	}
	if call.help || call.node.run == nil {
		if call.boolFlag("json") && call.node.commandPath() == "acm upgrade" {
			return writeJSON(stdout, upgradeJSON{Current: core.Version, Status: "help", Help: helpText(call.node), Timings: map[string]float64{}})
		}
		fmt.Fprint(stdout, helpText(call.node))
		return 0
	}
	if code := checkArguments(call, stderr); code != 0 {
		writeDiffUsageJSON(stdout, call)
		if call.boolFlag("json") && call.node.commandPath() != "acm config diff" {
			writeJSON(stdout, commandFailureJSON{Error: "Invalid arguments. See stderr for details."})
		}
		return code
	}
	var jsonResult *resultWriter
	if call.boolFlag("json") {
		jsonResult = &resultWriter{Writer: stdout}
		stdout = jsonResult
	}
	if len(call.node.path) > 0 && call.node.path[0] == "client" {
		switch call.node.commandPath() {
		case "acm client run", "acm client migrate", "acm client install", "acm client update":
		case "acm client list":
			refreshShims(stderr, options, call.arg(0))
		default:
			refreshShims(stderr, options, "")
		}
	}
	code := call.node.run(stdout, stderr, options, call)
	if code == cancelledStatus && !call.node.passthrough {
		return 0
	}
	if code != 0 && jsonResult != nil && !jsonResult.written {
		writeJSON(stdout, commandFailureJSON{Error: "Command failed. See stderr for details."})
	}
	return code
}

func writeDiffUsageJSON(stdout io.Writer, call *parsed) {
	if call.boolFlag("json") && call.node.commandPath() == "acm config diff" {
		writeJSON(stdout, diffListJSON{Clients: []diffJSON{}, Error: "invalid arguments"})
	}
}

func runInstallLock(stdout, _ io.Writer, _ Options, _ *parsed) int {
	locked, err := core.LockInheritedInstallFile()
	if errors.Is(err, core.ErrSelfUpdateUnsupported) {
		return 2
	}
	if !locked {
		return 1
	}
	fmt.Fprintln(stdout, "locked")
	return 0
}

func runVersionCommand(stdout, _ io.Writer, _ Options, call *parsed) int {
	if call.boolFlag("json") {
		return writeJSON(stdout, versionJSON{Version: core.Version, Commit: core.Commit, BuildDate: core.BuildDate})
	}
	fmt.Fprintln(stdout, core.VersionText())
	return 0
}

func runUpgradeCommand(stdout, stderr io.Writer, options Options, call *parsed) int {
	checkOnly := call.boolFlag("check")
	pre := call.boolFlag("pre")
	assumeYes := call.boolFlag("yes")
	asJSON := call.boolFlag("json")
	timings := map[string]float64{}
	phases := []string{"release_lookup", "download", "verification", "replacement", "post_upgrade"}
	recordPhase := func(phase string, elapsed time.Duration) {
		timings[phase] = float64(elapsed) / float64(time.Millisecond)
	}
	writeUpgradeJSON := func(output upgradeJSON) int {
		output.Timings = timings
		if output.Error == "" {
			output.Timings = make(map[string]float64, len(phases))
			for _, phase := range phases {
				output.Timings[phase] = timings[phase]
			}
		}
		return writeJSON(stdout, output)
	}
	if call.boolFlag("timing") {
		defer func() {
			writer, finish := upgradeDiagnostics(stderr)
			defer finish()
			for _, phase := range phases {
				if elapsed, ok := timings[phase]; ok {
					writer.report(fmt.Sprintf("acm: %s %.3f ms", strings.ReplaceAll(phase, "_", " "), elapsed))
				}
			}
		}()
	}
	// The question is asked on the real stderr; progress and failures go
	// through the diagnostics writer so a blocked stderr cannot hang acm.
	interactive := canPrompt(options, stderr)

	diagnostics, finishDiagnostics := upgradeDiagnostics(stderr)
	defer finishDiagnostics()
	report := diagnostics.report
	terminal := false
	if file, ok := stderr.(*os.File); ok && isTerminalFile(file) {
		terminal = true
	}
	progress, endProgress := upgradeProgressOutput(func(text string) { io.WriteString(diagnostics, text) }, terminal)

	channel := ""
	if pre {
		channel = "pre"
	}
	failed := func(err error, result core.UpgradeResult) int {
		endProgress()
		if asJSON {
			output := upgradeToJSON(result, "failed")
			if output.Current == "" {
				output.Current = core.Version
			}
			if output.Channel == "" {
				output.Channel = channel
			}
			output.Error = publicErrorText(err)
			writeUpgradeJSON(output)
		}
		return upgradeFailed(report, err, checkOnly, pre)
	}
	reportRecovery := func(err error) bool {
		var recovery *core.UpgradeRecoveryError
		if !errors.As(err, &recovery) {
			return false
		}
		endProgress()
		report(formatErrorLine(recovery.Error()))
		if asJSON {
			writeUpgradeJSON(upgradeJSON{Current: core.Version, Channel: channel, Status: "recovery pending", Recovery: recovery.Path, Error: publicErrorText(err)})
		}
		return true
	}
	if recoveryErr := core.CheckUpgradeRecovery(options.Upgrade.Executable); recoveryErr != nil {
		if reportRecovery(recoveryErr) {
			return 1
		}
		return failed(recoveryErr, core.UpgradeResult{})
	}
	if !pre {
		saved, err := core.ReadUpdateChannel(homeDir(options))
		if err != nil {
			return failed(err, core.UpgradeResult{})
		}
		channel = saved
		if channel == "" {
			channel = "stable"
		}
	}
	upgradeOptions := core.UpgradeOptions{
		APIBaseURL:        options.Upgrade.APIBaseURL,
		Channel:           channel,
		GOOS:              options.Upgrade.GOOS,
		GOARCH:            options.Upgrade.GOARCH,
		Executable:        options.Upgrade.Executable,
		Client:            options.Upgrade.Client,
		ReleaseKey:        options.Upgrade.ReleaseKey,
		WithdrawnVersions: options.Upgrade.withdrawnVersions,
		DownloadTimeout:   options.Upgrade.downloadTimeout,
		DownloadIdle:      options.Upgrade.downloadIdle,
		Progress:          progress,
		PhaseComplete:     recordPhase,
	}
	if !checkOnly {
		progress(core.UpgradeProgress{Step: "check"})
	}
	start := time.Now()
	check, err := core.CheckUpgrade(context.Background(), upgradeOptions)
	recordPhase("release_lookup", time.Since(start))
	if err != nil && check.CurrentWithdrawn {
		endProgress()
		if asJSON {
			output := upgradeToJSON(check, upgradeCheckStatus(check))
			output.Error = publicErrorText(err)
			writeUpgradeJSON(output)
		} else {
			printUpgradeCheck(stdout, check)
			report(formatErrorLine(err.Error()))
		}
		return 1
	}
	if err != nil {
		if reportRecovery(err) {
			return 1
		}
		return failed(err, check)
	}
	goos := upgradeOptions.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	status := upgradeCheckStatus(check)
	if check.CurrentWithdrawn && (checkOnly || check.AssetURL == "" || goos == "windows") {
		endProgress()
		if asJSON {
			output := upgradeToJSON(check, status)
			output.Error = "The installed release was withdrawn."
			writeUpgradeJSON(output)
		} else {
			printUpgradeCheck(stdout, check)
		}
		return 1
	}
	if !checkOnly && !check.AlreadyLatest && check.PackageManager == "" && goos == "windows" {
		return failed(fmt.Errorf("%w: self-update is not supported on Windows. Current version kept. Run 'acm upgrade --check' with the same channel options, then follow the pinned Windows installer instructions in the README", core.ErrUpgradeInstall), check)
	}
	if !checkOnly {
		for _, warning := range core.WritableExecutableAncestors(homeDir(options), options.Upgrade.Executable) {
			report("acm: warning: " + publicText(warning))
		}
	}
	if checkOnly || check.AlreadyLatest || check.PackageManager != "" {
		exitCode := 0
		output := upgradeToJSON(check, status)
		if !checkOnly && check.AlreadyLatest {
			if home := homeDir(options); home != "" {
				start := time.Now()
				if _, err := core.RefreshShims(home); err != nil {
					exitCode = printCLIError(diagnostics, err)
					output.Shims = "failed"
					output.Error = publicErrorText(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), packageAuditBudget)
				reportPackageRepairs(ctx, home, diagnostics)
				cancel()
				recordPhase("post_upgrade", time.Since(start))
			}
		}
		if asJSON {
			return max(exitCode, writeUpgradeJSON(output))
		}
		printUpgradeCheck(stdout, check)
		if check.PackageManager != "" && !checkOnly && !check.AlreadyLatest {
			report("acm: hint: this acm is installed by a package manager; run the upgrade command above.")
		}
		return exitCode
	}
	statusOutput, finishOutput := upgradeDiagnostics(stdout)
	defer finishOutput()
	if !assumeYes {
		finishOutput()
		if !interactive {
			finishDiagnostics()
			if asJSON {
				output := upgradeToJSON(check, "confirmation required")
				output.Error = "Run again on a terminal or with --yes."
				writeUpgradeJSON(output)
			}
			return needAnswer(stderr, "replacing the acm binary needs confirmation", "--yes")
		}
		finishDiagnostics()
		cliout.Record(stderr, append(upgradeVersionFields(check),
			[2]string{"Executable", publicText(check.Executable)},
			[2]string{"Rollback copy", publicText(check.Executable + ".old")})...)
		if !confirm(options, stderr, "Upgrade now?") {
			if asJSON {
				writeUpgradeJSON(upgradeToJSON(check, "cancelled"))
			}
			return cancelled(stderr)
		}
		diagnostics, finishDiagnostics = upgradeDiagnostics(stderr)
		defer finishDiagnostics()
		report = diagnostics.report
		statusOutput, finishOutput = upgradeDiagnostics(stdout)
		defer finishOutput()
	}

	install := options.Upgrade.install
	if install == nil {
		install = core.InstallUpgrade
	}
	result, err := install(context.Background(), upgradeOptions, check)
	endProgress()
	if err != nil && !result.Updated {
		if reportRecovery(err) {
			return 1
		}
		if err == core.ErrPackageManagedInstall {
			if asJSON {
				return writeUpgradeJSON(upgradeToJSON(result, "update available"))
			}
			printUpgradeCheck(stdout, result)
			report("acm: hint: this acm is installed by a package manager; run the upgrade command above.")
			return 0
		}
		if result.CurrentVersion == "" {
			result = check
		}
		return failed(err, result)
	}
	exitCode := 0
	if err != nil {
		exitCode = upgradeFailed(report, err, false, pre)
	}
	shims := ""
	var shimErr error
	if result.Updated {
		start := time.Now()
		shims = "refreshed"
		shimErr = refreshShimsAfterUpgrade(result.Executable, diagnostics, options)
		if shimErr != nil {
			shims = "failed"
			exitCode = 1
		}
		if options.Upgrade.RefreshShims == nil {
			auditPackagesAfterUpgrade(result.Executable, diagnostics, options)
		}
		recordPhase("post_upgrade", time.Since(start))
	}
	if asJSON {
		state := "up-to-date"
		if result.Updated {
			state = "updated"
		}
		output := upgradeToJSON(result, state)
		output.Shims = shims
		if resultErr := errors.Join(err, shimErr); resultErr != nil {
			output.Error = publicErrorText(resultErr)
		}
		return max(exitCode, writeUpgradeJSON(output))
	}
	if result.Updated {
		printOutcome(statusOutput, "Updated acm to "+result.LatestVersion)
		cliout.Record(statusOutput, [2]string{"executable", publicText(result.Executable)}, [2]string{"shims", shims})
		if result.Rollback == "preserved" {
			fmt.Fprintf(statusOutput, "Kept acm.old. The withdrawn executable is saved in %s. See README Rollback to clear recovery.\n", publicText(result.Recovery))
		}
	}
	return exitCode
}

// refreshShimsAfterUpgrade asks the new binary to rewrite the shims, so they
// match what it generates rather than what this binary generated.
func refreshShimsAfterUpgrade(executable string, stderr io.Writer, options Options) error {
	refresh := options.Upgrade.RefreshShims
	if refresh == nil {
		refresh = func(executable string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			command := upgradeHandoff(ctx, executable, "__refresh-shims", options)
			command.Stderr = stderr
			return command.Run()
		}
	}
	if err := refresh(executable); err != nil {
		fmt.Fprintln(stderr, "acm: warning: the new acm could not rewrite the client shims. Run 'acm client list' to rewrite them.")
		return fmt.Errorf("could not rewrite the client shims: %w. Run 'acm client list' to rewrite them", err)
	}
	return nil
}

const packageAuditBudget = 3 * time.Second

func upgradeHandoff(ctx context.Context, executable, action string, options Options) *exec.Cmd {
	command := exec.CommandContext(ctx, executable, action)
	if options.Home != "" {
		command.Env = append(os.Environ(), "HOME="+options.Home)
	}
	return command
}

func auditPackagesAfterUpgrade(executable string, stderr io.Writer, options Options) {
	ctx, cancel := context.WithTimeout(context.Background(), packageAuditBudget+time.Second)
	defer cancel()
	command := upgradeHandoff(ctx, executable, "__audit-client-packages", options)
	var output strings.Builder
	command.Stderr = &output
	command.WaitDelay = 100 * time.Millisecond
	if err := command.Run(); err != nil {
		fmt.Fprintln(&output, "acm: warning: could not finish checking managed packages. Run 'acm upgrade' again to retry the package audit.")
	}
	io.WriteString(stderr, output.String())
}

// runRefreshShims is 'acm __refresh-shims', run by 'acm upgrade' with the new
// binary.
func runRefreshShims(_, stderr io.Writer, options Options, _ *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	if _, err := core.RefreshShims(home); err != nil {
		return printCLIError(stderr, err)
	}
	return 0
}

func runPrepareRollback(_, stderr io.Writer, options Options, _ *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	if err := core.PrepareClientRollback(home); err != nil {
		return printCLIError(stderr, err)
	}
	return 0
}

func runAuditClientPackages(_, stderr io.Writer, options Options, _ *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), packageAuditBudget)
	defer cancel()
	reportPackageRepairs(ctx, home, stderr)
	return 0
}

func reportPackageRepairs(ctx context.Context, home string, stderr io.Writer) {
	warnings, err := core.RepairClientPackages(ctx, home)
	for _, warning := range warnings {
		fmt.Fprintln(stderr, "acm: warning: "+publicText(warning))
	}
	if err != nil {
		fmt.Fprintln(stderr, "acm: warning: could not finish checking managed packages: "+publicErrorText(err))
	}
}

func runUpgradeChannelCommand(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	channel := ""
	if value := call.arg(0); value != "" {
		switch value {
		case "pre", "stable":
			channel = value
		default:
			writeUsageError(stderr, call.node, fmt.Sprintf("invalid channel %q: use pre or stable", value))
			return 2
		}
		if err := core.WriteUpdateChannel(home, channel); err != nil {
			return printCLIError(stderr, err)
		}
	} else {
		saved, err := core.ReadUpdateChannel(home)
		if err != nil {
			return printCLIError(stderr, err)
		}
		channel = saved
	}
	if channel == "" {
		channel = "stable"
	}
	if call.arg(0) != "" {
		printOutcome(stdout, "Set release channel to "+channel)
	} else {
		cliout.Record(stdout, [2]string{"channel", channel})
	}
	return 0
}

// Diagnostics are best effort so a blocked stderr cannot stall the updater.
type upgradeOutput chan string

func (out upgradeOutput) report(line string) { fmt.Fprintln(out, line) }

func (out upgradeOutput) Write(data []byte) (int, error) {
	select {
	case out <- string(data):
	default:
	}
	return len(data), nil
}

func upgradeDiagnostics(stderr io.Writer) (upgradeOutput, func()) {
	lines := make(upgradeOutput, 5)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case line := <-lines:
				io.WriteString(stderr, line)
			case <-stop:
				for len(lines) > 0 {
					io.WriteString(stderr, <-lines)
				}
				return
			}
		}
	}()
	return lines, sync.OnceFunc(func() {
		close(stop)
		timer := time.NewTimer(100 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
		}
	})
}

func upgradeFailed(report func(string), err error, checkOnly, pre bool) int {
	if errors.Is(err, core.ErrUpgradeInstall) {
		report(formatErrorLine(err.Error()))
		return 1
	}
	check := "acm upgrade --check"
	if pre {
		check += " --pre"
	}
	command := "acm upgrade"
	if pre {
		command += " --pre"
	}
	if checkOnly {
		command = check
	}
	var next string
	switch {
	case errors.Is(err, core.ErrUpgradeChannel):
		next = "Reset the channel with 'acm upgrade channel stable' or 'acm upgrade channel pre'."
	case errors.Is(err, core.ErrUpgradeVerification):
		next = "The release files may be invalid. Report the failure before attempting another installation."
	case errors.Is(err, core.ErrNoStableRelease):
		next = "Check the pre-release channel with 'acm upgrade --pre --check'."
	case errors.Is(err, core.ErrUpgradeDownload):
		next = "Check the network connection, then retry '" + command + "'. For a verified manual install, see 'GitHub CLI' in the README."
	case errors.Is(err, core.ErrUpgradeNetwork), errors.Is(err, core.ErrUpgradeQueryDeadline):
		next = "Check the network connection, then retry '" + command + "'."
	default:
		next = "Check for an available release with '" + check + "'."
	}
	report(formatErrorLine(fmt.Sprintf("%s. Current version kept. %s", err, next)))
	return 1
}

// upgradeProgressOutput renders upgrade steps and the download line: one
// label per step, and a download line that a
// terminal redraws in place at most every 250 ms, while other output gets a
// line per 10 percent or 5 seconds. end closes an open terminal line.
func upgradeProgressOutput(write func(string), terminal bool) (func(core.UpgradeProgress), func()) {
	var mu sync.Mutex
	previous := ""
	last := time.Time{}
	lastPercent := -10
	open := false
	labels := map[string]string{"check": "Checking version", "download": "Downloading", "verify": "Verifying checksum", "install": "Installing"}
	end := func() {
		if open {
			write("\n")
			open = false
		}
	}
	report := func(progress core.UpgradeProgress) {
		mu.Lock()
		defer mu.Unlock()
		if progress.Step == "download" && previous != "" && previous != "check" && previous != "download" {
			return // a late report after the download finished
		}
		if progress.Step != previous {
			end()
			if label := labels[progress.Step]; label != "" {
				write(label + "\n")
			}
			previous = progress.Step
		}
		if progress.Step != "download" {
			return
		}
		percent := 0
		if progress.BytesTotal > 0 {
			percent = int(100 * progress.BytesDone / progress.BytesTotal)
		}
		if terminal && time.Since(last) < 250*time.Millisecond && progress.BytesDone != progress.BytesTotal || !terminal && percent < lastPercent+10 && time.Since(last) < 5*time.Second {
			return
		}
		last = time.Now()
		lastPercent = percent
		prefix, suffix := "", "\n"
		if terminal {
			prefix, suffix = "\r", "\033[K"
			open = true
		}
		waiting := ""
		if progress.Waiting {
			waiting = " · waiting for data"
		}
		write(fmt.Sprintf("%sDownloading: %.2f / %.2f MB (%d%%) · %.2f MB/s · ETA %.0fs%s%s", prefix, float64(progress.BytesDone)/1048576, float64(progress.BytesTotal)/1048576, percent, progress.Rate/1048576, progress.ETA, waiting, suffix))
	}
	return report, func() {
		mu.Lock()
		defer mu.Unlock()
		end()
	}
}

// printUpgradeCheck prints a Current version row, a New version row
// when a release is available, and a sentence when there is none.
func printUpgradeCheck(stdout io.Writer, result core.UpgradeResult) {
	cliout.Record(stdout, upgradeVersionFields(result)...)
	switch {
	case result.CurrentWithdrawn:
		fmt.Fprintln(stdout, "Installed version was withdrawn. "+withdrawnInstallHelp(result))
	case result.NoStableRelease:
		fmt.Fprintln(stdout, "No formal release available.")
	case result.CurrentIsNewer:
		fmt.Fprintln(stdout, "Installed version is newer than the latest release. "+pinnedInstallHelp)
	case result.AlreadyLatest:
		fmt.Fprintln(stdout, "Already up to date.")
	}
	if result.PackageManager != "" {
		fmt.Fprintln(stdout, packageReleasePolicy)
	}
}

const pinnedInstallHelp = "See the pinned install instructions in the README to install the selected version."

func withdrawnInstallHelp(result core.UpgradeResult) string {
	if result.LatestVersion == "" {
		return "No signed replacement was found on this channel. See the withdrawal runbook in the README."
	}
	return "See the withdrawal runbook in the README to install the replacement."
}

const packageReleasePolicy = "This install method receives formal releases only. See the standalone installer in the README for previews."

func upgradeVersionFields(result core.UpgradeResult) [][2]string {
	fields := [][2]string{{"Current version", result.CurrentVersion}}
	if result.CurrentWithdrawn && result.LatestVersion != "" {
		fields = append(fields, [2]string{"Replacement version", result.LatestVersion})
	} else if result.CurrentIsNewer {
		fields = append(fields, [2]string{"Selected version", result.LatestVersion})
	}
	if !result.CurrentWithdrawn && !result.AlreadyLatest && !result.NoStableRelease {
		target := result.LatestVersion
		if strings.Contains(target, "-") {
			target += " (pre-release)"
		}
		if result.ReinstallForArchitecture {
			target += " (native build)"
		}
		fields = append(fields, [2]string{"New version", target})
	}
	if result.PackageManager != "" {
		fields = append(fields, [2]string{"Managed by", result.PackageManager}, [2]string{"Upgrade command", result.UpgradeCommand})
	}
	return fields
}

func upgradeCheckStatus(result core.UpgradeResult) string {
	if result.CurrentWithdrawn {
		return "installed version withdrawn"
	}
	if result.NoStableRelease {
		return "no formal release"
	}
	if result.ReinstallForArchitecture {
		return "native reinstall available"
	}
	if result.CurrentIsNewer {
		return "installed version is newer"
	}
	if result.AlreadyLatest {
		return "up-to-date"
	}
	return "update available"
}

// printConfigList groups saved configs under their client. The heading carries
// state that the current-config marker cannot show.
func printConfigList(out io.Writer, home string, statuses []core.SwitchStatus, style outputStyle) {
	for index, status := range statuses {
		if index > 0 {
			fmt.Fprintln(out)
		}
		heading := style.agent(status.Client)
		configs, err := core.SwitchConfigs(home, status.Client)
		if err != nil {
			fmt.Fprintf(out, "%s  error: %s\n", heading, publicErrorText(err))
			continue
		}
		rows := make([][]string, 0, len(configs))
		current := -1
		for row, config := range configs {
			if status.State == core.StateCurrent && config.Name == status.Name {
				current = row
			}
			cells := []string{config.Name}
			if description := publicText(config.Description); strings.TrimSpace(description) != "" {
				cells = append(cells, description)
			}
			rows = append(rows, cells)
		}
		if current < 0 {
			heading += "  " + publicText(status.Word())
		} else if marks := status.Marks(); marks != "" {
			heading += "  (" + marks + ")"
		}
		fmt.Fprintln(out, heading)
		cliout.Rows(out, rows, func(row, column int, cell string) string {
			if column == 1 {
				return style.secondary(cell)
			}
			if row == current {
				return "  " + style.current("->") + " " + style.current(cell)
			}
			return "     " + style.secondary(cell)
		})
	}
}

// runDoctorCommand exits 1 when any check is an error. A missing path is
// normal before first use and keeps exit 0.
func runDoctorCommand(stdout, stderr io.Writer, options Options, call *parsed) int {
	checks, err := core.Doctor(homeDir(options))
	if err != nil {
		return printCLIError(stderr, err)
	}
	probe := options.ShellAliases
	if probe == nil {
		probe = func(names []string) (map[string]string, error) {
			return probeShellAliases(options.Getenv("SHELL"), names)
		}
	}
	checks = append(checks, core.DoctorAliases(probe(core.ClientBinaries()))...)
	code := 0
	for _, check := range checks {
		if check.Status == "error" {
			code = 1
		}
	}
	if call.boolFlag("json") {
		out := doctorJSON{Checks: []doctorCheckJSON{}}
		for _, check := range checks {
			out.Checks = append(out.Checks, doctorCheckJSON{check.Name, check.Status, check.Message})
		}
		writeJSON(stdout, out)
		return code
	}
	fields := make([][2]string, 0, len(checks))
	for _, check := range checks {
		fields = append(fields, [2]string{check.Name, check.Status + "  " + publicText(check.Message)})
	}
	cliout.Record(stdout, fields...)
	return code
}

func (options Options) withDefaults() Options {
	if options.Env == nil {
		options.Env = os.Environ()
	}
	if options.Getenv == nil {
		env := envSliceMap(options.Env)
		options.Getenv = func(key string) string {
			return env[key]
		}
	}
	if options.Stdin == nil {
		options.Stdin = os.Stdin
	}
	return options
}

func envSliceMap(env []string) map[string]string {
	values := map[string]string{}
	for _, item := range env {
		index := strings.IndexByte(item, '=')
		if index >= 0 {
			values[item[:index]] = item[index+1:]
		}
	}
	return values
}

func homeDir(options Options) string {
	if options.Home != "" {
		return options.Home
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}
