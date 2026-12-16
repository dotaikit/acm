package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strings"

	"acm/internal/cliout"
	"acm/internal/core"
)

// Handlers receive arguments already checked by the command table: required
// positionals are present, clients are known, config names are valid, and
// flags are known and do not conflict. They call core directly.

// refreshShims rewrites stale launchers. The caller decides when it is safe
// to publish them, such as after an installation probe or confirmation.
func refreshShims(stderr io.Writer, options Options, id string) {
	home := homeDir(options)
	if home == "" {
		return
	}
	_, err := core.RefreshClientShim(home, id)
	if err != nil {
		fmt.Fprintln(stderr, "acm: warning: could not rewrite the client shims: "+publicErrorText(err))
	}
}

func runClientList(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	id := call.arg(0)
	infos, err := core.ManagedClientInfosFor(home, id, clientRuntime(options))
	if err != nil {
		return printCLIError(stderr, err)
	}
	exitCode := 0
	if id != "" && len(infos) > 0 && infos[0].Problem != "" {
		exitCode = 1
	}
	if call.boolFlag("json") {
		out := clientListJSON{Clients: []clientInfoJSON{}}
		for _, info := range infos {
			out.Clients = append(out.Clients, clientInfoJSON{info.Client, info.Installed, info.Version, info.Path, core.RedactURLs(info.Problem)})
		}
		return max(exitCode, writeJSON(stdout, out))
	}
	rows := [][]string{{"Client", "Status", "Version", "Path", "Problem"}}
	for _, info := range infos {
		state := "not installed"
		if info.Installed {
			state = "managed"
		}
		rows = append(rows, []string{info.Client, state, info.Version, core.RedactURLs(info.Path), publicText(info.Problem)})
	}
	cliout.Rows(stdout, rows, nil)
	return exitCode
}

func runClientInstall(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	id := call.arg(0)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	options.clientContext = ctx
	version, _ := call.flag("version")
	runtime := clientRuntime(options)
	progress, finish := clientStepOutput(stderr)
	runtime.Progress = progress
	result, err := core.InstallManagedClientResult(home, id, version, runtime, call.boolFlag("reinstall"))
	finish()
	if call.boolFlag("json") {
		writeClientUpdates(stdout, []core.ClientUpdate{result})
	}
	if err != nil {
		return printCLIError(stderr, explainClientInstall(err, result))
	}
	if !call.boolFlag("json") {
		if result.State == "current" {
			printOutcome(stdout, fmt.Sprintf("%s %s is already installed", id, result.Target))
		} else {
			printOutcome(stdout, fmt.Sprintf("Installed %s %s", id, result.Target))
		}
	}
	return 0
}

func runClientRemove(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	id, target := call.arg(0), call.arg(1)
	if err := core.RemoveInactiveClientVersion(home, id, target); err != nil {
		return printCLIError(stderr, err)
	}
	printOutcome(stdout, fmt.Sprintf("Removed inactive package %s %s", id, target))
	return 0
}

func runClientUpdateCommand(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	checkOnly := call.boolFlag("check")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	options.clientContext = ctx
	runtime := clientRuntime(options)
	progress, finish := clientStepOutput(stderr)
	runtime.Progress = progress
	updates, err := core.UpdateClients(home, call.arg(0), checkOnly, runtime)
	finish()
	if call.boolFlag("json") {
		writeClientUpdates(stdout, updates)
	} else {
		rows := [][]string{{"Client", "Current", "Target", "Status"}}
		for _, update := range updates {
			rows = append(rows, []string{update.Client, update.Current, update.Target, update.State})
		}
		if len(rows) > 1 {
			cliout.Rows(stdout, rows, nil)
		} else if len(updates) == 0 && err == nil {
			printOutcome(stdout, "No clients to update")
		}
	}
	if err != nil {
		action := "update"
		if id := call.arg(0); id != "" {
			action += " " + id
		}
		if checkOnly {
			action += " --check"
		}
		if call.boolFlag("json") {
			action += " --json"
		}
		return printCLIError(stderr, explainClientExec(err, action))
	}
	return 0
}

func writeClientUpdates(stdout io.Writer, updates []core.ClientUpdate) {
	out := clientUpdateListJSON{Clients: []clientUpdateJSON{}}
	for _, update := range updates {
		out.Clients = append(out.Clients, clientUpdateJSON{update.Client, update.State, update.Current, update.Target})
	}
	writeJSON(stdout, out)
}

func runClientPin(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	id, version := call.arg(0), call.arg(1)
	if err := core.PinManagedClient(home, id, version); err != nil {
		return printCLIError(stderr, err)
	}
	printOutcome(stdout, fmt.Sprintf("Pinned %s to %s", id, version))
	return 0
}

func runClientUnpin(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	id := call.arg(0)
	if err := core.UnpinManagedClient(home, id); err != nil {
		return printCLIError(stderr, err)
	}
	printOutcome(stdout, "Unpinned "+id)
	return 0
}

// runClientRun passes the client's exit code through. It exits 127 when the
// binary is missing and 126 when it cannot be executed, as a shell does.
func runClientRun(_, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	id := call.arg(0)
	cmdArgs := append([]string{}, call.rest...)
	if err := core.PrepareClientLaunch(home, id); err != nil {
		printCLIError(stderr, err)
		return 126
	}
	path, err := core.ManagedClientBinary(home, id)
	if err != nil {
		var ownerErr *core.ManagedOwnerError
		if errors.As(err, &ownerErr) {
			fmt.Fprintln(stderr, formatErrorLine(core.JoinSentences(err.Error(), "Nothing was run", "Repair the path or run 'acm client install "+id+" --reinstall'")))
			return 1
		}
		if path != "" {
			problem := "could not resolve " + path + " (" + strings.TrimSuffix(err.Error(), ".") + ")"
			if errors.Is(err, fs.ErrNotExist) {
				fmt.Fprintln(stderr, formatErrorLine(core.JoinSentences(path+" is missing", "Nothing was run", "Reinstall the client with 'acm client install "+id+"'")))
				return 127
			}
			fmt.Fprintln(stderr, formatErrorLine(core.JoinSentences(problem, "Nothing was run", "Repair the path or run 'acm client install "+id+" --reinstall'")))
			return 126
		}
		return printCLIError(stderr, err)
	}
	if code := checkClientBinary(id, path, stderr); code != 0 {
		return code
	}
	if core.ManagedClientBlocked(id, cmdArgs) {
		fmt.Fprintln(stderr, core.UpdateBlockedMessage(id))
		return 1
	}
	env := os.Environ()
	if options.Getenv(core.ClientShimNoticeEnv) == "1" {
		// The installed shim treats update notices as advisory.
		_ = emitClientPrompt(home, id, stderr)
		env = slices.DeleteFunc(env, func(entry string) bool {
			return strings.HasPrefix(entry, core.ClientShimNoticeEnv+"=")
		})
	}
	cmdArgs = core.ManagedClientArgs(id, cmdArgs)
	for _, warning := range core.AccountEnvShadow(id, env) {
		fmt.Fprintln(stderr, warning)
	}
	runtime := clientRuntime(options)
	if runtime.Run != nil {
		if err := runtime.Run(path, cmdArgs); err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				return exitErr.ExitCode()
			}
			return printCLIError(stderr, err)
		}
		return 0
	}
	env = core.PrependPath(env, core.NpmWrapperDir(home))
	if extra := core.ManagedClientEnv(id, nil); len(extra) > 0 {
		env = append(env, extra...)
	}
	code, err = core.LaunchManagedClient(path, cmdArgs, env)
	if err != nil {
		fmt.Fprintln(stderr, formatErrorLine(core.JoinSentences("could not start "+path+" ("+strings.TrimSuffix(err.Error(), ".")+")", "Nothing was run", "Reinstall the client with 'acm client install "+id+"'")))
		if errors.Is(err, fs.ErrNotExist) {
			return 127
		}
		return 126
	}
	return code
}

// checkClientBinary refuses a missing (127) or non-executable (126) binary.
func checkClientBinary(id, path string, stderr io.Writer) int {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(stderr, formatErrorLine(core.JoinSentences(path+" is missing", "Nothing was run", "Reinstall the client with 'acm client install "+id+"'")))
		return 127
	}
	if err != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
		fmt.Fprintln(stderr, formatErrorLine(core.JoinSentences(path+" is not executable", "Nothing was run", "Reinstall the client with 'acm client install "+id+"'")))
		return 126
	}
	return 0
}

func runClientShell(stdout, stderr io.Writer, options Options, _ *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	fmt.Fprintln(stdout, core.ClientEnvLine(home))
	return 0
}

// runClientMigrate saves live files that no config holds yet. It asks before
// writing; edited configs are left for 'config save' or 'config discard'.
func runClientMigrate(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	steps, err := core.PlanMigrate(home)
	if err != nil {
		return printCLIError(stderr, err)
	}
	var creates []string
	for _, step := range steps {
		if step.Action == core.MigrateCreate {
			creates = append(creates, step.Client+"/"+step.Name)
		}
	}
	if len(creates) > 0 && !call.boolFlag("yes") {
		if !canPrompt(options, stderr) {
			return needAnswer(stderr, "migrate saves new configs and needs confirmation", "--yes")
		}
		cliout.Record(stderr, [2]string{"new configs", strings.Join(creates, ", ")}, [2]string{"live files", "unchanged"})
		question := "Save the live files as " + creates[0] + "?"
		if len(creates) > 1 {
			question = fmt.Sprintf("Save the live files as %d new configs?", len(creates))
		}
		if !confirm(options, stderr, question) {
			return cancelled(stderr)
		}
	}
	refreshShims(stderr, options, "")
	done, err := core.ApplyMigrate(home, steps)
	failed := 0
	rows := [][]string{{"Client", "Status", "Config"}}
	for _, step := range done {
		switch step.Action {
		case core.MigrateSaved, core.MigrateCreate:
			rows = append(rows, []string{step.Client, "saved", step.Name})
		case core.MigrateRefuse:
			failed++
			fmt.Fprintln(stderr, formatErrorLine(fmt.Sprintf("%s has unsaved changes to %s. Nothing was saved for %s. Run 'acm config save %s' or 'acm config discard %s', then retry", step.Client, step.Name, step.Client, step.Client, step.Client)))
		default:
			word := step.Status.Word()
			if step.Status.State == core.StateNotImported {
				word = "no live files"
			}
			rows = append(rows, []string{step.Client, word})
		}
	}
	if len(rows) > 1 {
		cliout.Rows(stdout, rows, nil)
	}
	if err != nil {
		return printCLIError(stderr, err)
	}
	fmt.Fprintln(stderr, "acm: hint: run 'acm client shell' for the PATH statement.")
	fmt.Fprintln(stderr, "acm: hint: aliases and functions were not changed.")
	if failed > 0 {
		return 1
	}
	return 0
}

func runClientPrompt(_, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	return emitClientPrompt(home, call.arg(0), stderr)
}

func runClientNpmUpgrade(_, stderr io.Writer, _ Options, call *parsed) int {
	id, ok := core.NpmManagedGlobalUpgrade(call.rest)
	if !ok {
		// The npm wrapper runs the real npm on this status.
		return 10
	}
	fmt.Fprintln(stderr, core.UpdateBlockedMessage(id))
	return 1
}

func runClientRefreshNotice(_, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	core.RefreshClientNotice(home, call.arg(0))
	return 0
}

func runConfigList(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	statuses := selectStatuses(home, call.arg(0))
	code = busyCode(call.arg(0), statuses)
	if call.boolFlag("json") {
		out := configListJSON{Clients: []configClientJSON{}}
		for _, status := range statuses {
			entry := configClientJSON{statusJSON: statusToJSON(status), Configs: []configEntryJSON{}}
			configs, err := core.SwitchConfigs(home, status.Client)
			if err != nil && entry.Problem == "" {
				entry.State, entry.Problem = string(core.StateProblem), publicErrorText(err)
			}
			for _, config := range configs {
				entry.Configs = append(entry.Configs, configEntryJSON{config.Name, config.Description, status.State == core.StateCurrent && config.Name == status.Name})
			}
			out.Clients = append(out.Clients, entry)
		}
		return max(writeJSON(stdout, out), code)
	}
	printConfigList(stdout, home, statuses, styleFor(options, stdout))
	return code
}

// busyCode is 1 when the named client was busy: a read command did not look
// because another acm command held its lock. Busy rows in a listing of every
// client do not fail the command.
func busyCode(client string, statuses []core.SwitchStatus) int {
	if client != "" && len(statuses) == 1 && statuses[0].State == core.StateBusy {
		return 1
	}
	return 0
}

// selectStatuses reads every client's status, or one client's.
func selectStatuses(home, client string) []core.SwitchStatus {
	statuses := core.SwitchStatuses(home)
	if client == "" {
		return statuses
	}
	for _, status := range statuses {
		if status.Client == client {
			return []core.SwitchStatus{status}
		}
	}
	return nil
}

func runConfigStatus(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	client := call.arg(0)
	var statuses []core.SwitchStatus
	if client == "" {
		statuses = core.SwitchStatuses(home)
	} else {
		status, err := core.ReadSwitchStatus(home, client)
		if err != nil {
			return printCLIError(stderr, err)
		}
		statuses = []core.SwitchStatus{status}
	}
	code = busyCode(client, statuses)
	if client != "" && (statuses[0].State == core.StateProblem || statuses[0].State == core.StateMissingConfig) {
		code = 1
	}
	if call.boolFlag("json") {
		out := statusListJSON{Clients: []statusJSON{}}
		for _, status := range statuses {
			out.Clients = append(out.Clients, statusToJSON(status))
		}
		return max(writeJSON(stdout, out), code)
	}
	if client != "" {
		cliout.Record(stdout, [2]string{"current config", publicText(statuses[0].Word())})
		return code
	}
	rows := [][]string{{"Client", "Current config"}}
	for _, status := range statuses {
		rows = append(rows, []string{status.Client, publicText(status.Word())})
	}
	cliout.Rows(stdout, rows, nil)
	return 0
}

func runConfigUse(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	client := call.arg(0)
	if code := requireInstalledClient(home, client, stderr); code != 0 {
		return code
	}
	name := call.arg(1)
	choice := useChoice{}.fromCall(call)
	if name == "" {
		if !canPrompt(options, stderr) {
			writeUsageError(stderr, call.node, "missing <name>")
			return 2
		}
		return pickConfig(home, client, stdout, stderr, options, choice)
	}
	text, err := core.ApplySwitch(home, client, name)
	return finishSwitchCommand(text, err, home, stdout, stderr, options, choice)
}

func runConfigShow(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	detail, err := core.SwitchShowDetail(home, call.arg(0), call.arg(1))
	if err != nil {
		if call.boolFlag("json") {
			writeJSON(stdout, commandFailureJSON{Error: publicErrorText(err)})
		}
		return printCLIError(stderr, err)
	}
	if call.boolFlag("json") {
		return writeJSON(stdout, configShowJSON{
			Client: detail.Client, Name: detail.Name, Description: detail.Description,
			Login: detail.Login, Identity: detail.Identity, Endpoint: detail.Endpoint, Model: detail.Model,
			KeySet: detail.KeySet, Credentials: detail.Credentials, Current: detail.Current,
		})
	}
	fmt.Fprintln(stdout, core.FormatConfigDetail(detail))
	return 0
}

func runConfigCreate(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	return createConfig(home, call, stdout, stderr, options)
}

func runConfigImport(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	client, name := call.arg(0), call.arg(1)
	if code := requireInstalledClient(home, client, stderr); code != 0 {
		return code
	}
	description, _ := call.flag("description")
	from, _ := call.flag("from")
	if _, err := core.SwitchAdd(home, client, name, description, from); err != nil {
		return printCLIError(stderr, err)
	}
	printOutcome(stdout, fmt.Sprintf("Imported %s/%s", client, name))
	return 0
}

func runConfigExport(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	to, _ := call.flag("to")
	if to == "" {
		writeUsageError(stderr, call.node, "--to <dir> is required")
		return 2
	}
	asJSON := call.boolFlag("json")
	result, err := core.SwitchExport(home, call.arg(0), call.arg(1), to)
	if err != nil {
		if asJSON {
			writeJSON(stdout, commandFailureJSON{Error: publicErrorText(err)})
		}
		return printCLIError(stderr, err)
	}
	fmt.Fprintln(stderr, "acm: warning: "+publicText(result.Dir+" holds credentials. Keep it private and delete it after importing."))
	if result.CustomFieldsUnreadable {
		fmt.Fprintln(stderr, "acm: warning: Could not read custom field registrations. Check the destination's tracked fields before importing.")
	} else if len(result.CustomFields) > 0 {
		fmt.Fprintln(stderr, "acm: note: Run these commands on the destination before importing to track the same custom fields.")
		for _, field := range result.CustomFields {
			fmt.Fprintf(stderr, "  acm config field add %s %s %s\n", result.Client, exportFieldArg(field.File), exportFieldArg(field.Key))
		}
	}
	if asJSON {
		return writeJSON(stdout, configExportJSON{Client: result.Client, Name: result.Name, Dir: result.Dir, Files: result.Files})
	}
	printOutcome(stdout, fmt.Sprintf("Exported %s/%s to %s", result.Client, result.Name, result.Dir))
	return 0
}

// Keep simple field names readable and quote shell punctuation in custom keys.
func exportFieldArg(value string) string {
	value = publicText(value)
	prefix := ""
	if isFlagToken(value) {
		prefix = "-- "
	}
	if strings.Trim(value, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.-") == "" {
		return prefix + value
	}
	quote := "'\\''"
	if runtime.GOOS == "windows" {
		quote = "''" // PowerShell
	}
	return prefix + "'" + strings.ReplaceAll(value, "'", quote) + "'"
}

func runConfigEdit(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	var edit core.SwitchEdit
	if value, ok := call.flag("description"); ok {
		edit.Description = &value
	}
	if value, ok, code := readEndpoint(options, stderr, call); code != 0 {
		return code
	} else if ok {
		edit.Endpoint = &value
	}
	if value, ok := call.flag("model"); ok {
		edit.Model = &value
	}
	readKey := call.boolFlag("api-key-stdin")
	if edit.Description == nil && edit.Endpoint == nil && edit.Model == nil && !readKey {
		writeUsageError(stderr, call.node, "nothing to change: give --description, --endpoint, --endpoint-stdin, --endpoint-file, --model, or --api-key-stdin")
		return 2
	}
	return editConfig(home, call.arg(0), call.arg(1), edit, readKey, useChoice{}.fromCall(call), stdout, stderr, options)
}

func runConfigRename(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	text, err := core.SwitchMove(home, call.arg(0), call.arg(1), call.arg(2))
	if err != nil {
		return printCLIError(stderr, err)
	}
	printResult(stdout, stderr, text)
	return 0
}

func runConfigRemove(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	return removeConfig(home, call.arg(0), call.arg(1), call.boolFlag("yes"), stdout, stderr, options)
}

func runConfigDiff(stdout, stderr io.Writer, options Options, call *parsed) int {
	asJSON := call.boolFlag("json")
	out := diffListJSON{Clients: []diffJSON{}}
	home, code := needHome(options, stderr)
	if code != 0 {
		if asJSON {
			out.Error = "could not find the home directory"
			writeJSON(stdout, out)
		}
		return code
	}
	client := call.arg(0)
	if asJSON {
		ids := core.SwitchClientIDs()
		if client != "" {
			ids = []string{client}
		}
		for _, id := range ids {
			diff, err := core.SwitchDiffDetail(home, id)
			if err != nil {
				if client == "" && core.NoSelectedConfig(err) {
					continue
				}
				if core.IsBusy(err) {
					out.Clients = append(out.Clients, busyDiffJSON(id))
					if client == "" {
						continue
					}
				}
				out.Error = publicErrorText(err)
				writeJSON(stdout, out)
				return printCLIError(stderr, err)
			}
			out.Clients = append(out.Clients, diffToJSON(diff))
		}
		return writeJSON(stdout, out)
	}
	if client != "" {
		return showConfigDiff(home, client, stdout, stderr)
	}
	var sections []string
	for _, id := range core.SwitchClientIDs() {
		text, err := readConfigDiff(home, id, stderr)
		if core.IsBusy(err) {
			sections = append(sections, id+"\n  busy")
			continue
		}
		if err != nil {
			if core.NoSelectedConfig(err) {
				continue
			}
			return printCLIError(stderr, err)
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		sections = append(sections, id+"\n"+text)
	}
	if len(sections) > 0 {
		fmt.Fprintln(stdout, strings.Join(sections, "\n"))
	} else {
		printOutcome(stdout, "No current configs to compare")
	}
	return 0
}

func runConfigSave(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	target, _ := call.flag("to")
	return saveConfig(home, call.arg(0), target, call.boolFlag("yes"), stdout, stderr, options)
}

func runConfigDiscard(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	return discardConfig(home, call.arg(0), call.boolFlag("yes"), stdout, stderr, options)
}

func runConfigBackups(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	rows, err := core.ConfigBackups(home, call.arg(0))
	if err != nil {
		return printCLIError(stderr, err)
	}
	if call.boolFlag("json") {
		out := backupListJSON{Backups: []backupJSON{}}
		for _, row := range rows {
			out.Backups = append(out.Backups, backupJSON{row.Client, row.Time, row.Reason, row.Path})
		}
		return writeJSON(stdout, out)
	}
	if len(rows) == 0 {
		printOutcome(stdout, "No backups found")
		return 0
	}
	table := [][]string{{"Client", "UTC time", "Reason", "Path"}}
	for _, row := range rows {
		table = append(table, []string{row.Client, row.Time, row.Reason, core.RedactURLs(row.Path)})
	}
	cliout.Rows(stdout, table, nil)
	return 0
}

func runFieldList(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	fields, err := core.SwitchFields(home, call.arg(0))
	if err != nil {
		return printCLIError(stderr, err)
	}
	if call.boolFlag("json") {
		out := fieldListJSON{Client: call.arg(0), Fields: []fieldJSON{}}
		for _, field := range fields {
			out.Fields = append(out.Fields, fieldJSON{field.File, field.Key, field.Scope, field.Custom})
		}
		return writeJSON(stdout, out)
	}
	if len(fields) == 0 {
		printOutcome(stdout, "No fields tracked")
		return 0
	}
	rows := [][]string{{"File", "Key", "Scope", "Source"}}
	for _, field := range fields {
		source := "built-in"
		if field.Custom {
			source = "custom"
		}
		rows = append(rows, []string{field.File, core.RedactURLs(field.Key), field.Scope, source})
	}
	cliout.Rows(stdout, rows, nil)
	return 0
}

func runFieldAdd(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	client, file, key := call.arg(0), call.arg(1), call.arg(2)
	notice, err := core.AddSwitchField(home, client, file, key)
	if err != nil {
		return printCLIError(stderr, err)
	}
	printOutcome(stdout, fmt.Sprintf("Updated %s field %s %s", client, file, key))
	if notice != "" {
		fmt.Fprintln(stderr, publicText(notice))
	}
	return 0
}

func runFieldRemove(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	client, file, key := call.arg(0), call.arg(1), call.arg(2)
	if err := core.RemoveSwitchField(home, client, file, key); err != nil {
		return printCLIError(stderr, err)
	}
	printOutcome(stdout, fmt.Sprintf("Updated %s field %s %s", client, file, key))
	return 0
}

func runSchemaList(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	schemas := core.Schemas(home)
	if call.boolFlag("json") {
		out := schemaListJSON{Schemas: []schemaJSON{}}
		for _, schema := range schemas {
			out.Schemas = append(out.Schemas, schemaToJSON(schema))
		}
		return writeJSON(stdout, out)
	}
	rows := [][]string{{"Client", "Kind", "Version", "Location", "Last error"}}
	for _, schema := range schemas {
		row := schemaToJSON(schema)
		if row.Kind == "" {
			row.Kind = "not set"
		}
		rows = append(rows, []string{row.Client, row.Kind, row.Version, row.Location, row.Error})
	}
	cliout.Rows(stdout, rows, nil)
	return 0
}

func runSchemaShow(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	schema, err := core.SchemaOf(home, call.arg(0))
	if err != nil {
		return printCLIError(stderr, err)
	}
	row := schemaToJSON(schema)
	if call.boolFlag("json") {
		return writeJSON(stdout, row)
	}
	if row.Kind == "" {
		row.Kind = "not set"
	}
	fields := [][2]string{{"client", row.Client}, {"kind", row.Kind}}
	for _, field := range [][2]string{{"location", row.Location}, {"version", row.Version}, {"fetched", row.FetchedAt}, {"last error", row.Error}} {
		if field[1] != "" {
			fields = append(fields, field)
		}
	}
	cliout.Record(stdout, fields...)
	return 0
}

func runSchemaUpdate(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	text, err := core.SchemaUpdate(home, call.arg(0), schemaRuntime(options, stderr))
	printResult(stdout, stderr, text)
	if err != nil {
		var failure *core.SwitchFailure
		if !errors.As(err, &failure) && networkFailed(err.Error()) {
			retry := strings.TrimSpace("acm schema update " + call.arg(0))
			fmt.Fprintln(stderr, formatErrorLine("the schema download failed: the network request failed. The stored schema and its source were not changed. Check the network connection, then retry '"+retry+"'"))
			return 1
		}
		return printCLIError(stderr, err)
	}
	return 0
}

func runSchemaSource(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	id := call.arg(0)
	kind := "url"
	location, directURL := call.flag("url")
	sourceFile, fromFile := call.flag("url-file")
	switch {
	case fromFile || call.boolFlag("url-stdin"):
		input := options.Stdin
		if fromFile {
			file, err := os.Open(sourceFile)
			if err != nil {
				return printCLIError(stderr, err)
			}
			defer file.Close()
			input = file
		}
		const maxSourceURL = 64 << 10
		data, err := io.ReadAll(io.LimitReader(input, maxSourceURL+1))
		if err != nil {
			return printCLIError(stderr, err)
		}
		if len(data) > maxSourceURL || strings.TrimSpace(string(data)) == "" {
			writeUsageError(stderr, call.node, "give one non-empty URL up to 64 KiB")
			return 2
		}
		location = strings.TrimSpace(string(data))
	case !directURL:
		kind = "command"
		location, _ = call.flag("command")
	}
	if strings.TrimSpace(location) == "" {
		writeUsageError(stderr, call.node, "flag --"+kind+" needs a value")
		return 2
	}
	if err := core.SchemaSetSource(home, id, kind, location); err != nil {
		return printCLIError(stderr, err)
	}
	printOutcome(stdout, fmt.Sprintf("Set %s schema source to %s", id, kind))
	return 0
}

func runSchemaImport(stdout, stderr io.Writer, options Options, call *parsed) int {
	home, code := needHome(options, stderr)
	if code != 0 {
		return code
	}
	file, _ := call.flag("file")
	data, err := os.ReadFile(file)
	if err != nil {
		return printCLIError(stderr, err)
	}
	version, _ := call.flag("version")
	text, err := core.SchemaImport(home, call.arg(0), version, data)
	if err != nil {
		return printCLIError(stderr, err)
	}
	printOutcome(stdout, text)
	return 0
}

func emitClientPrompt(home, id string, stderr io.Writer) int {
	text, refresh, err := core.ClientPrompt(home, id)
	if err != nil {
		return printCLIError(stderr, err)
	}
	if text != "" {
		fmt.Fprintln(stderr, text)
	}
	if refresh {
		core.StartClientNoticeRefresh(home, id)
	}
	return 0
}

func clientRuntime(options Options) core.ClientRuntime {
	if options.Client.LookPath != nil || options.Client.Fetch != nil || options.Client.Latest != nil || options.Client.Run != nil {
		return options.Client
	}
	ctx := options.clientContext
	if ctx == nil {
		ctx = context.Background()
	}
	return core.ClientRuntime{
		LookPath: exec.LookPath,
		Latest:   func(id string) (string, error) { return core.ManagedClientLatestContext(ctx, id) },
		Fetch:    func(id, version, dest string) error { return core.FetchManagedClientContext(ctx, id, version, dest) },
	}
}
