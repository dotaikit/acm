package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"acm/internal/core"
)

func runClient(args []string, stdout, stderr io.Writer, options Options) int {
	home := homeDir(options)
	if home == "" {
		fmt.Fprintln(stderr, "acm: home directory is unavailable")
		return 1
	}
	runtime := clientRuntime(options)
	if len(args) == 0 || args[0] == "list" {
		if len(args) > 1 {
			fmt.Fprintln(stderr, "usage: acm client list")
			return 2
		}
		lines, err := core.ListManagedClients(home, runtime)
		if err != nil {
			fmt.Fprintf(stderr, "acm: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, strings.Join(lines, "\n"))
		return 0
	}
	switch args[0] {
	case "install":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: acm client install <codex|claude|gemini|grok>")
			return 2
		}
		text, err := core.InstallManagedClient(home, args[1], "", runtime)
		if err != nil {
			return printSwitchError(stderr, err)
		}
		fmt.Fprintln(stdout, text)
		warnSchemaFetch(home, args[1], stderr, options)
		return 0
	case "prompt":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: acm client prompt <codex|claude|gemini|grok>")
			return 2
		}
		return emitClientPrompt(home, args[1], stderr)
	case "__refresh-notice":
		if len(args) != 2 {
			return 2
		}
		core.RefreshClientNotice(home, args[1])
		return 0
	case "npm-upgrade":
		if len(args) < 2 || args[1] != "--" {
			fmt.Fprintln(stderr, "usage: acm client npm-upgrade -- <npm args>")
			return 2
		}
		id, ok := core.NpmManagedGlobalUpgrade(args[2:])
		if !ok {
			return 10
		}
		fmt.Fprintln(stderr, core.UpdateBlockedMessage(id))
		return 1
	case "update":
		checkOnly := false
		if len(args) == 2 && args[1] == "--check" {
			checkOnly = true
		} else if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: acm client update [--check]")
			return 2
		}
		lines, err := core.UpdateManagedClients(home, checkOnly, runtime)
		for _, line := range lines {
			fmt.Fprintln(stdout, line)
			if !checkOnly && strings.HasPrefix(line, "updated ") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					warnSchemaFetch(home, fields[1], stderr, options)
				}
			}
		}
		if err != nil {
			fmt.Fprintf(stderr, "acm: %v\n", err)
			return 1
		}
		return 0
	case "run":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "usage: acm client run <codex|claude|gemini|grok> -- [args]")
			return 2
		}
		id := args[1]
		cmdArgs := []string{}
		if len(args) > 2 {
			if args[2] != "--" {
				fmt.Fprintln(stderr, "usage: acm client run <codex|claude|gemini|grok> -- [args]")
				return 2
			}
			cmdArgs = args[3:]
		}
		path, err := core.ManagedClientBinary(home, id)
		if err != nil {
			return printSwitchError(stderr, err)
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
		if runtime.Run != nil {
			if err := runtime.Run(path, cmdArgs); err != nil {
				fmt.Fprintf(stderr, "acm: %v\n", err)
				return 1
			}
			return 0
		}
		env = core.PrependPath(env, filepath.Join(home, ".acm", "libexec"))
		if extra := core.ManagedClientEnv(id, nil); len(extra) > 0 {
			env = append(env, extra...)
		}
		code, err := core.LaunchManagedClient(path, cmdArgs, env)
		if err != nil {
			fmt.Fprintf(stderr, "acm: %v\n", err)
			return 127
		}
		return code
	case "env":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: acm client env")
			return 2
		}
		fmt.Fprintln(stdout, core.ClientEnvLine(home))
		return 0
	case "pin":
		if len(args) != 3 {
			fmt.Fprintln(stderr, "usage: acm client pin <codex|claude|gemini|grok> <version>")
			return 2
		}
		if err := core.PinManagedClient(home, args[1], args[2]); err != nil {
			return printSwitchError(stderr, err)
		}
		fmt.Fprintf(stdout, "pinned %s %s\n", args[1], args[2])
		return 0
	case "unpin":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: acm client unpin <codex|claude|gemini|grok>")
			return 2
		}
		if err := core.UnpinManagedClient(home, args[1]); err != nil {
			return printSwitchError(stderr, err)
		}
		fmt.Fprintf(stdout, "unpinned %s\n", args[1])
		return 0
	case "migrate":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: acm client migrate")
			return 2
		}
		text, err := core.MigrateLiveAccounts(home)
		if err != nil {
			return printSwitchError(stderr, err)
		}
		fmt.Fprintln(stdout, text)
		return 0
	default:
		fmt.Fprintln(stderr, "usage: acm client [list|install|update|run|env|pin|unpin|migrate]")
		return 2
	}
}

func emitClientPrompt(home, id string, stderr io.Writer) int {
	text, refresh, err := core.ClientPrompt(home, id)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	if text != "" {
		fmt.Fprintln(stderr, text)
	}
	if refresh {
		core.StartClientNoticeRefresh(home, id)
	}
	return 0
}

func warnSchemaFetch(home, id string, stderr io.Writer, options Options) {
	if _, err := core.SchemaUpdate(home, id, schemaRuntime(options)); err != nil {
		fmt.Fprintf(stderr, "acm: schema: %v\n", err)
	}
}

func clientRuntime(options Options) core.ClientRuntime {
	if options.Client.LookPath != nil || options.Client.Fetch != nil || options.Client.Latest != nil || options.Client.Run != nil || options.Client.Alias != nil {
		return options.Client
	}
	return core.ClientRuntime{
		LookPath: exec.LookPath,
		Latest:   core.ManagedClientLatest,
		Fetch:    core.FetchManagedClient,
		Alias:    shellAlias,
	}
}

func shellAlias(name string) (string, bool) {
	command := exec.Command("zsh", "-ic", "whence -v "+name)
	out, err := command.Output()
	if err != nil {
		return "", false
	}
	text := string(out)
	marker := "is an alias for "
	if !strings.Contains(text, marker) {
		return "", false
	}
	alias := strings.TrimSpace(strings.Split(text, marker)[1])
	alias = strings.Trim(alias, "\"'")
	return alias, alias != ""
}
