package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"acm/internal/core"
)

type Options struct {
	Home       string
	Env        []string
	Getenv     func(string) string
	Stdin      io.Reader
	IsTerminal func() bool
	Upgrade    UpgradeOptions
	Client     core.ClientRuntime
	Schema     core.SchemaRuntime
}

type UpgradeOptions struct {
	APIBaseURL string
	GOOS       string
	GOARCH     string
	Executable string
	Client     *http.Client
}

func Run(args []string, stdout, stderr io.Writer) int {
	return RunWithOptions(args, stdout, stderr, Options{})
}

func RunWithOptions(args []string, stdout, stderr io.Writer, options Options) int {
	options = options.withDefaults()
	if len(args) > 0 {
		switch args[0] {
		case "list":
			return runList(args[1:], stdout, stderr, options)
		case "client":
			return runClient(args[1:], stdout, stderr, options)
		case "doctor":
			return runDoctor(args[1:], stdout, stderr, options)
		case "schema":
			return runSchema(args[1:], stdout, stderr, options)
		case "switch":
			return runSwitch(args[1:], stdout, stderr, options)
		case "upgrade":
			return runUpgrade(args[1:], stdout, stderr, options)
		}
	}

	plan, err := core.PlanCommand(args)
	if err == nil {
		printPlan(stdout, plan)
		return 0
	}

	switch err {
	case core.ErrHelp:
		fmt.Fprint(stdout, core.HelpText())
		return 0
	case core.ErrVersion:
		fmt.Fprintln(stdout, core.VersionText())
		return 0
	default:
		fmt.Fprintf(stderr, "acm: %v\n", err)
		fmt.Fprintln(stderr, "Run `acm help` to see available commands.")
		if len(args) > 0 {
			if hint := removedCommandHint(args[0]); hint != "" {
				fmt.Fprintln(stderr, hint)
			}
		}
		return 2
	}
}

func removedCommandHint(command string) string {
	switch command {
	case "new":
		return "hint: acm switch create <agent> <name>"
	case "use":
		return "hint: acm switch <agent> <name>"
	case "import":
		return "hint: acm switch import <agent> <name>"
	case "diff":
		return "hint: acm switch diff"
	case "current":
		return "hint: acm switch <agent> status"
	case "rm":
		return "hint: acm switch rm <agent> <name>"
	case "backup", "restore":
		return "hint: acm switch backs up every file it changes to ~/.acm/backups/switch/<agent>/; acm switch restore <agent> puts the client directory back"
	default:
		return ""
	}
}

func runUpgrade(args []string, stdout, stderr io.Writer, options Options) int {
	if len(args) > 0 && args[0] == "channel" {
		return runUpgradeChannel(args[1:], stdout, stderr, options)
	}
	args, assumeYes := consumeYes(args)
	checkOnly := false
	pre := false
	for _, arg := range args {
		switch arg {
		case "--check":
			checkOnly = true
		case "--pre":
			pre = true
		default:
			fmt.Fprintln(stderr, "acm: usage: acm upgrade [--check] [--pre] [--yes]")
			return 2
		}
	}

	diagnostics, finishDiagnostics := upgradeDiagnostics(stderr)
	defer finishDiagnostics()
	report := func(line string) { fmt.Fprintln(diagnostics, line) }

	channel := ""
	if pre {
		channel = "pre"
	} else {
		saved, err := core.ReadUpdateChannel(homeDir(options))
		if err != nil {
			return upgradeFailed(report, err, false)
		}
		channel = saved
	}
	upgradeOptions := core.UpgradeOptions{
		APIBaseURL:   options.Upgrade.APIBaseURL,
		Channel:      channel,
		GOOS:         options.Upgrade.GOOS,
		GOARCH:       options.Upgrade.GOARCH,
		Executable:   options.Upgrade.Executable,
		Client:       options.Upgrade.Client,
		QueryPending: func() { report("acm: checking the published version…") },
	}
	if file, ok := stderr.(*os.File); ok && isTerminalFile(file) {
		upgradeOptions.DownloadPending = func(name string) {
			report("acm: downloading " + name + "…")
		}
	}
	check, err := core.CheckUpgrade(context.Background(), upgradeOptions)
	if err != nil {
		return upgradeFailed(report, err, pre)
	}
	printUpgradeCheck(stdout, check)
	if checkOnly || check.AlreadyLatest {
		return 0
	}
	if check.PackageManager != "" {
		fmt.Fprintln(stdout, "package-managed install detected; use the package manager command above to upgrade.")
		return 0
	}
	if !assumeYes && !confirmDangerous(stdout, diagnostics, options.Stdin, fmt.Sprintf("replace the current acm binary with version %s", check.LatestVersion)) {
		report("acm: cancelled")
		return 1
	}

	result, err := core.InstallUpgrade(context.Background(), upgradeOptions, check)
	if err != nil {
		if err == core.ErrPackageManagedInstall {
			printUpgradeCheck(stdout, result)
			fmt.Fprintln(stdout, "package-managed install detected; use the package manager command above to upgrade.")
			return 0
		}
		if err == core.ErrSelfUpdateUnsupported {
			report("acm: self-update is not supported on Windows yet. Current version kept. Run acm upgrade --check, then install the release asset manually.")
			return 1
		}
		return upgradeFailed(report, err, pre)
	}
	if result.Updated {
		fmt.Fprintf(stdout, "updated acm to %s\n", result.LatestVersion)
		fmt.Fprintf(stdout, "executable: %s\n", result.Executable)
	}
	return 0
}

func runUpgradeChannel(args []string, stdout, stderr io.Writer, options Options) int {
	if len(args) > 1 {
		fmt.Fprintln(stderr, "acm: usage: acm upgrade channel [pre|stable]")
		return 2
	}
	home := homeDir(options)
	channel := ""
	if len(args) == 1 {
		switch args[0] {
		case "pre", "stable":
			channel = args[0]
		default:
			fmt.Fprintln(stderr, "acm: usage: acm upgrade channel [pre|stable]")
			return 2
		}
		if err := core.WriteUpdateChannel(home, channel); err != nil {
			fmt.Fprintf(stderr, "acm: %v\n", err)
			return 1
		}
	} else {
		saved, err := core.ReadUpdateChannel(home)
		if err != nil {
			fmt.Fprintf(stderr, "acm: %v\n", err)
			return 1
		}
		channel = saved
	}
	if channel == "" {
		channel = "stable"
	}
	fmt.Fprintf(stdout, "channel: %s\n", channel)
	return 0
}

// Serialize progress and failure output, allowing the command to return even
// when stderr is blocked. A run can emit one query, two assets and one failure.
type upgradeOutput chan string

func (out upgradeOutput) Write(data []byte) (int, error) {
	out <- string(data)
	return len(data), nil
}

func upgradeDiagnostics(stderr io.Writer) (upgradeOutput, func()) {
	lines := make(upgradeOutput, 5)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			line := <-lines
			if line == "" {
				return
			}
			io.WriteString(stderr, line)
		}
	}()
	return lines, func() {
		lines <- ""
		timer := time.NewTimer(100 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
		}
	}
}

func upgradeFailed(report func(string), err error, pre bool) int {
	if errors.Is(err, core.ErrUpgradeInstall) {
		report(fmt.Sprintf("acm: %s. Check the executable and its .old backup, then run acm upgrade --check.", err))
		return 1
	}
	command, check := "acm upgrade", "acm upgrade --check"
	if pre {
		command += " --pre"
		check += " --pre"
	}
	var next string
	switch {
	case errors.Is(err, core.ErrUpgradeChannel):
		next = "Reset the channel with acm upgrade channel stable or acm upgrade channel pre."
	case errors.Is(err, core.ErrUpgradeVerification):
		next = "The release files may be invalid. Report the failure before attempting another installation."
	case errors.Is(err, core.ErrNoStableRelease):
		next = "Check the pre-release channel with acm upgrade --pre --check."
	case errors.Is(err, core.ErrUpgradeDownload), errors.Is(err, core.ErrUpgradeNetwork), errors.Is(err, core.ErrUpgradeQueryDeadline):
		next = "Check the network connection, then retry " + command + "."
	default:
		next = "Check for an available release with " + check + "."
	}
	report(fmt.Sprintf("acm: %s. Current version kept. %s", err, next))
	return 1
}

func printUpgradeCheck(stdout io.Writer, result core.UpgradeResult) {
	fmt.Fprintf(stdout, "current: %s\n", result.CurrentVersion)
	fmt.Fprintf(stdout, "channel: %s\n", result.Channel)
	fmt.Fprintf(stdout, "latest: %s\n", result.LatestVersion)
	if result.AlreadyLatest {
		fmt.Fprintln(stdout, "status: up-to-date")
		return
	}
	fmt.Fprintln(stdout, "status: update available")
	fmt.Fprintf(stdout, "asset: %s\n", result.AssetName)
	if result.PackageManager != "" {
		fmt.Fprintf(stdout, "managed-by: %s\n", result.PackageManager)
		fmt.Fprintf(stdout, "upgrade-command: %s\n", result.UpgradeCommand)
	}
}

func consumeYes(args []string) ([]string, bool) {
	filtered := make([]string, 0, len(args))
	assumeYes := false
	for _, arg := range args {
		if arg == "--yes" || arg == "-y" {
			assumeYes = true
			continue
		}
		filtered = append(filtered, arg)
	}
	return filtered, assumeYes
}

func confirmDangerous(stdout, stderr io.Writer, stdin io.Reader, action string) bool {
	fmt.Fprintf(stdout, "This will %s.\n", action)
	fmt.Fprintln(stdout, "A safety backup will be created first when an existing default config is present.")
	fmt.Fprint(stdout, "Continue? [y/N] ")

	reader := bufio.NewReader(stdin)
	answer, err := reader.ReadString('\n')
	if err != nil && len(answer) == 0 {
		fmt.Fprintf(stderr, "acm: read confirmation: %v\n", err)
		return false
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

func runList(args []string, stdout, stderr io.Writer, options Options) int {
	if len(args) > 1 {
		fmt.Fprintln(stderr, "acm: usage: acm list [agent]")
		return 2
	}

	agent := ""
	if len(args) == 1 {
		agent = args[0]
		if !core.KnownSwitchClient(agent) {
			fmt.Fprintf(stderr, "acm: unsupported agent %q\n", agent)
			return 1
		}
	}
	home := homeDir(options)
	ids := core.SwitchClientIDs()
	if agent != "" {
		ids = []string{agent}
	}

	switchText, _, err := formatSwitchAccounts(home, ids, styleFor(options, stdout))
	if err != nil {
		fmt.Fprintf(stderr, "acm: %v\n", err)
		return 1
	}
	if switchText != "" {
		fmt.Fprintln(stdout, switchText)
	}
	return 0
}

func formatSwitchAccounts(home string, ids []string, style outputStyle) (string, bool, error) {
	if len(ids) == 0 {
		return "", false, nil
	}
	overview, err := core.SwitchOverview(home)
	if err != nil {
		return "", false, err
	}
	tokens := map[string]string{}
	for _, line := range strings.Split(overview, "\n") {
		id, token, ok := strings.Cut(line, "\t")
		if ok {
			tokens[id] = token
		}
	}
	var sections []string
	any := false
	for _, id := range ids {
		configs, err := core.SwitchConfigs(home, id)
		if err != nil {
			sections = append(sections, fmt.Sprintf("%s  error: %s. Check that client's config directory and retry.", style.agent(id), err.Error()))
			continue
		}
		if len(configs) > 0 {
			any = true
		}
		token := tokens[id]
		if token == "" {
			token = "not imported"
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%s  %s\n", style.agent(id), token)
		current := listedCurrent(token)
		for _, config := range configs {
			if config.Name == current {
				fmt.Fprintf(&b, "  %s %s\n", style.current("->"), style.current(config.Name))
				continue
			}
			fmt.Fprintf(&b, "     %s\n", style.secondary(config.Name))
		}
		sections = append(sections, strings.TrimRight(b.String(), "\n"))
	}
	return strings.Join(sections, "\n\n"), any, nil
}

func listedCurrent(token string) string {
	if token == "" || token == "not imported" || token == "not configured" || token == "not installed" || strings.HasPrefix(token, "custom or changed") || strings.Contains(token, "error:") {
		return ""
	}
	name, _, _ := strings.Cut(token, " (")
	return name
}

func runDoctor(args []string, stdout, stderr io.Writer, options Options) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "acm: usage: acm doctor")
		return 2
	}

	checks, err := core.Doctor(homeDir(options))
	if err != nil {
		fmt.Fprintf(stderr, "acm: %v\n", err)
		return 1
	}
	for _, check := range checks {
		fmt.Fprintf(stdout, "%s\t%s\t%s\n", check.Status, check.Name, check.Message)
	}
	return 0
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

func printPlan(w io.Writer, plan core.Plan) {
	fmt.Fprintf(w, "acm %s\n", plan.Command)
	fmt.Fprintf(w, "  %s\n", plan.Summary)
	fmt.Fprintln(w, "status: planned")
	fmt.Fprintf(w, "mutates: %s\n", yesNo(plan.Mutates))
	if len(plan.Args) > 0 {
		fmt.Fprintf(w, "args: %s\n", strings.Join(plan.Args, " "))
	}
	if len(plan.NextSteps) > 0 {
		fmt.Fprintln(w, "next:")
		for _, step := range plan.NextSteps {
			fmt.Fprintf(w, "  - %s\n", step)
		}
	}
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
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
