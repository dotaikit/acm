package cli

import (
	"context"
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
	APIBaseURL string
	GOOS       string
	GOARCH     string
	Executable string
	Client     *http.Client
	// RefreshShims runs the new binary after an upgrade so it rewrites the
	// shims it generates. Tests set it; nil runs '<executable> __refresh-shims'.
	RefreshShims     func(executable string) error
	install          func(context.Context, core.UpgradeOptions, core.UpgradeResult) (core.UpgradeResult, error)
	downloadTimeout  time.Duration
	progressInterval time.Duration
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
		return code
	}
	if len(call.node.path) > 0 && call.node.path[0] == "client" && call.node.commandPath() != "acm client run" &&
		!(len(call.node.path) == 2 && call.node.path[1] == "update" && call.boolFlag("check")) {
		if len(call.node.path) == 2 && call.node.path[1] == "list" {
			refreshShims(stderr, options, call.arg(0))
		} else {
			refreshShims(stderr, options, "")
		}
	}
	code := call.node.run(stdout, stderr, options, call)
	if code == cancelledStatus && !call.node.passthrough {
		return 0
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
	queryReport := report

	channel := ""
	if pre {
		channel = "pre"
	}
	failed := func(err error, result core.UpgradeResult) int {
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
		APIBaseURL:       options.Upgrade.APIBaseURL,
		Channel:          channel,
		GOOS:             options.Upgrade.GOOS,
		GOARCH:           options.Upgrade.GOARCH,
		Executable:       options.Upgrade.Executable,
		Client:           options.Upgrade.Client,
		DownloadTimeout:  options.Upgrade.downloadTimeout,
		ProgressInterval: options.Upgrade.progressInterval,
		QueryPending:     func() { queryReport("acm: checking the published version…") },
		PhaseComplete:    recordPhase,
	}
	if file, ok := stderr.(*os.File); ok && isTerminalFile(file) {
		upgradeOptions.DownloadPending = func(name string) {
			report("acm: downloading " + name + "…")
		}
		upgradeOptions.DownloadProgress = func(name string, received int64) {
			report(fmt.Sprintf("acm: downloading %s… %d bytes received", name, received))
		}
	}
	start := time.Now()
	check, err := core.CheckUpgrade(context.Background(), upgradeOptions)
	recordPhase("release_lookup", time.Since(start))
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
	if !checkOnly && !check.AlreadyLatest && check.PackageManager == "" && goos == "windows" {
		return failed(fmt.Errorf("%w: self-update is not supported on Windows. Current version kept. Run 'acm upgrade --check' with the same channel options, then follow the pinned Windows installer instructions in the README", core.ErrUpgradeInstall), check)
	}
	status := upgradeCheckStatus(check)
	if !checkOnly {
		for _, warning := range core.WritableExecutableAncestors(homeDir(options), options.Upgrade.Executable) {
			report("acm: warning: " + publicText(warning))
		}
	}
	if checkOnly || check.AlreadyLatest || check.PackageManager != "" {
		exitCode := 0
		if !checkOnly && check.AlreadyLatest {
			if home := homeDir(options); home != "" {
				start := time.Now()
				if _, err := core.RefreshShims(home); err != nil {
					exitCode = printCLIError(diagnostics, err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), packageAuditBudget)
				reportPackageRepairs(ctx, home, diagnostics)
				cancel()
				recordPhase("post_upgrade", time.Since(start))
			}
		}
		if asJSON {
			return max(exitCode, writeUpgradeJSON(upgradeToJSON(check, status)))
		}
		printUpgradeCheck(stdout, check)
		if check.PackageManager != "" && !checkOnly && !check.AlreadyLatest {
			fmt.Fprintln(stderr, "acm: hint: this acm is installed by a package manager; run the upgrade command above.")
		}
		return exitCode
	}
	statusOutput, finishOutput := upgradeDiagnostics(stdout)
	defer finishOutput()
	if !asJSON && !assumeYes && interactive {
		var text strings.Builder
		printUpgradeCheck(&text, check)
		io.WriteString(diagnostics, text.String())
	}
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
		question := fmt.Sprintf("This replaces %s (%s) with %s. The current binary is kept as %s.old. Continue?", check.Executable, check.CurrentVersion, check.LatestVersion, check.Executable)
		if !confirm(options, stderr, question) {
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
	report("acm: installing " + check.AssetName + "…")
	result, err := install(context.Background(), upgradeOptions, check)
	if err != nil && !result.Updated {
		if reportRecovery(err) {
			return 1
		}
		if err == core.ErrPackageManagedInstall {
			if asJSON {
				return writeUpgradeJSON(upgradeToJSON(result, "update available"))
			}
			printUpgradeCheck(stdout, result)
			fmt.Fprintln(stderr, "acm: hint: this acm is installed by a package manager; run the upgrade command above.")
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
	if result.Updated {
		start := time.Now()
		shims = "refreshed"
		if !refreshShimsAfterUpgrade(result.Executable, diagnostics, options) {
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
		if err != nil {
			output.Error = publicErrorText(err)
		}
		return max(exitCode, writeUpgradeJSON(output))
	}
	if result.Updated {
		printOutcome(statusOutput, "Updated acm to "+result.LatestVersion)
		cliout.Record(statusOutput, [2]string{"executable", publicText(result.Executable)}, [2]string{"shims", shims})
	}
	return exitCode
}

// refreshShimsAfterUpgrade asks the new binary to rewrite the shims, so they
// match what it generates rather than what this binary generated.
func refreshShimsAfterUpgrade(executable string, stderr io.Writer, options Options) bool {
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
		return false
	}
	return true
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

func printUpgradeCheck(stdout io.Writer, result core.UpgradeResult) {
	fields := [][2]string{{"current", result.CurrentVersion}, {"channel", result.Channel},
		{"latest", result.LatestVersion}, {"status", upgradeCheckStatus(result)}}
	if !result.AlreadyLatest {
		fields = append(fields, [2]string{"asset", result.AssetName})
	}
	if result.PackageManager != "" {
		fields = append(fields, [2]string{"managed-by", result.PackageManager}, [2]string{"upgrade-command", result.UpgradeCommand})
	}
	cliout.Record(stdout, fields...)
}

func upgradeCheckStatus(result core.UpgradeResult) string {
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

func printConfigList(out io.Writer, home string, statuses []core.SwitchStatus, style outputStyle) {
	rows := [][]string{{"Client", "Config", "Status", "Description"}}
	current := map[int]bool{}
	for _, status := range statuses {
		configs, err := core.SwitchConfigs(home, status.Client)
		if err != nil {
			rows = append(rows, []string{status.Client, "", "error", publicErrorText(err)})
			continue
		}
		if len(configs) == 0 {
			rows = append(rows, []string{status.Client, "", publicText(status.Word())})
			continue
		}
		for index, config := range configs {
			state := ""
			if status.State != core.StateCurrent && index == 0 {
				state = publicText(status.Word())
			}
			if status.State == core.StateCurrent && config.Name == status.Name {
				current[len(rows)] = true
				state = "current"
				if marks := status.Marks(); marks != "" {
					state += " (" + marks + ")"
				}
			}
			rows = append(rows, []string{status.Client, config.Name, state, core.RedactURLs(config.Description)})
		}
	}
	cliout.Rows(out, rows, func(row, column int, cell string) string {
		switch {
		case row == 0:
			return cell
		case column == 0:
			return style.agent(cell)
		case column == 1 && current[row]:
			return style.current(cell)
		case column == 3:
			return style.secondary(cell)
		default:
			return cell
		}
	})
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
