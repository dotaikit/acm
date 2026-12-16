package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"acm/internal/core"
)

type posSpec struct {
	name     string
	required bool
	repeat   bool
}

type flagSpec struct {
	name      string
	alias     string
	value     string
	help      string
	oneOf     bool
	conflicts []string
}

const helpDescription = "Show this help."

type cmdNode struct {
	name    string
	summary string
	example string
	usage   string
	// note is a paragraph verb help prints under the summary.
	note        string
	hidden      bool
	rawArgs     bool
	clients     bool
	passthrough bool
	path        []string
	positionals []posSpec
	flags       []flagSpec
	children    []*cmdNode
	run         func(stdout, stderr io.Writer, options Options, call *parsed) int
}

type parsed struct {
	node        *cmdNode
	positionals []string
	flags       map[string]string
	rest        []string
	help        bool
}

type parseError struct {
	node *cmdNode
	what string
}

func (e *parseError) Error() string {
	if e == nil {
		return ""
	}
	return e.what
}

func (c *parsed) boolFlag(name string) bool {
	return c != nil && c.flags[name] == "true"
}

func (c *parsed) flag(name string) (string, bool) {
	if c == nil {
		return "", false
	}
	value, ok := c.flags[name]
	return value, ok
}

func (c *parsed) arg(index int) string {
	if c == nil || index < 0 || index >= len(c.positionals) {
		return ""
	}
	return c.positionals[index]
}

func (n *cmdNode) child(name string) *cmdNode {
	if n == nil {
		return nil
	}
	for _, child := range n.children {
		if child.name == name {
			return child
		}
	}
	return nil
}

func (n *cmdNode) flagSpec(name string) *flagSpec {
	if n == nil {
		return nil
	}
	for i := range n.flags {
		flag := &n.flags[i]
		if flag.name == name || (flag.alias != "" && name == flag.alias) {
			return flag
		}
	}
	return nil
}

func (n *cmdNode) commandPath() string {
	if n == nil || len(n.path) == 0 {
		return "acm"
	}
	return "acm " + strings.Join(n.path, " ")
}

func (n *cmdNode) helpInvocation() string {
	if n == nil || len(n.path) == 0 {
		return "acm help"
	}
	return n.commandPath() + " -h"
}

func (n *cmdNode) usageLine() string {
	if n == nil || len(n.path) == 0 {
		return "acm <command>"
	}
	if n.usage != "" {
		return n.usage
	}
	parts := []string{n.commandPath()}
	for _, pos := range n.positionals {
		token := pos.name
		if pos.repeat {
			token = pos.name + "..."
		}
		if pos.required && !pos.repeat {
			parts = append(parts, "<"+token+">")
			continue
		}
		parts = append(parts, "["+token+"]")
	}
	if n.passthrough {
		parts = append(parts, "[-- args]")
	}
	for _, flag := range n.flags {
		if flag.oneOf {
			continue
		}
		parts = append(parts, flag.bracket())
	}
	if one := n.oneOfText(); one != "" {
		parts = append(parts, one)
	}
	return strings.Join(parts, " ")
}

func (f flagSpec) bracket() string {
	text := "--" + f.name
	if f.alias != "" {
		text = "-" + f.alias + "|" + text
	}
	if f.value != "" {
		text += " <" + f.value + ">"
	}
	return "[" + text + "]"
}

func (n *cmdNode) oneOfText() string {
	var names []string
	for _, flag := range n.flags {
		if !flag.oneOf {
			continue
		}
		text := "--" + flag.name
		if flag.value != "" {
			text += " <" + flag.value + ">"
		}
		names = append(names, text)
	}
	if len(names) == 0 {
		return ""
	}
	return strings.Join(names, " | ")
}

func (n *cmdNode) conflicts() [][]string {
	var groups [][]string
	seen := map[string]bool{}
	for _, flag := range n.flags {
		if len(flag.conflicts) == 0 || seen[flag.name] {
			continue
		}
		group := append([]string{flag.name}, flag.conflicts...)
		for _, name := range group {
			seen[name] = true
		}
		groups = append(groups, group)
	}
	return groups
}

var commandTree *cmdNode

func init() {
	commandTree = buildCommands()
}

func commands() *cmdNode {
	return commandTree
}

func buildCommands() *cmdNode {
	yes := flagSpec{name: "yes", alias: "y", help: "Answer yes to the confirmation. Declining exits 0 without changing anything."}
	jsonFlag := flagSpec{name: "json", alias: "j", help: "Print the result as JSON."}
	description := flagSpec{name: "description", value: "text", help: "Set the config description."}
	endpoint := flagSpec{name: "endpoint", value: "url", help: "Set the API endpoint.", conflicts: []string{"endpoint-stdin", "endpoint-file"}}
	endpointStdin := flagSpec{name: "endpoint-stdin", help: "Read the API endpoint from one line of standard input."}
	endpointFile := flagSpec{name: "endpoint-file", value: "path", help: "Read the API endpoint from a file containing one line."}
	model := flagSpec{name: "model", value: "name", help: "Set the model."}
	apiKey := flagSpec{name: "api-key-stdin", help: "Read the API key from standard input."}
	keep := flagSpec{name: "keep-live", help: "Keep live values that differ from the config.", conflicts: []string{"take-config"}}
	take := flagSpec{name: "take-config", help: "Take the config values over differing live values.", conflicts: []string{"keep-live"}}
	save := flagSpec{name: "save", help: "Save unsaved edits to the current config before switching.", conflicts: []string{"discard"}}
	discard := flagSpec{name: "discard", help: "Discard unsaved edits before switching.", conflicts: []string{"save"}}
	clientPos := posSpec{name: "client", required: true}
	optionalClient := posSpec{name: "client"}
	namePos := posSpec{name: "name", required: true}

	root := &cmdNode{
		summary: "Manage client configs.",
		example: "acm config list",
		children: []*cmdNode{
			{
				name: "help", summary: "Show help for a command.",
				positionals: []posSpec{{name: "command", repeat: true}},
				run:         runHelp,
				example:     "acm help config use",
			},
			{
				name: "version", summary: "Print the acm version.",
				flags: []flagSpec{jsonFlag}, run: runVersionCommand,
				example: "acm version",
			},
			{
				name: "completion", summary: "Print a shell completion script.",
				positionals: []posSpec{{name: "shell", required: true}},
				usage:       "acm completion bash|zsh|fish|powershell",
				note:        completionHelp,
				run:         runCompletion,
				example:     "acm completion bash",
			},
			{
				name: "doctor", summary: "Check acm paths, client config directories, and shell aliases.",
				flags: []flagSpec{jsonFlag}, run: runDoctorCommand,
				example: "acm doctor",
			},
			{
				name: "upgrade", summary: "Check for or install an acm release.",
				flags: []flagSpec{
					{name: "check", help: "Check release availability without installing."},
					{name: "pre", help: "Use the pre-release channel for this run. Package managers use formal releases only."},
					{name: "timing", help: "Print upgrade phase durations in milliseconds to stderr."},
					yes, jsonFlag,
				},
				run: runUpgradeCommand, example: "acm upgrade --check",
				children: []*cmdNode{{
					name: "channel", summary: "Show or set the release channel.",
					positionals: []posSpec{{name: "pre|stable"}},
					run:         runUpgradeChannelCommand, example: "acm upgrade channel pre",
				}},
			},
			{
				name: "client", summary: "Install and update the clients acm manages.",
				clients: true,
				children: []*cmdNode{
					{name: "list", summary: "List installed clients.", note: "Give a client name to validate its active package tree.", positionals: []posSpec{optionalClient}, flags: []flagSpec{jsonFlag}, run: runClientList, example: "acm client list"},
					{name: "install", summary: "Install a client under ~/.acm.", note: "Without an exact version or saved pin, acm looks up the latest version on the public npm registry. npm downloads packages from its configured registry. If public lookup fails, use 'acm client install <client> --version <version>' with a known version.", positionals: []posSpec{clientPos}, flags: []flagSpec{{name: "version", value: "version", help: "Install this exact version."}, {name: "reinstall", help: "Fetch a fresh copy even if the version already exists."}, jsonFlag}, run: runClientInstall, example: "acm client install codex"},
					{name: "remove", summary: "Remove an inactive package directory.", note: "Use the directory name printed in the upgrade warning. This keeps the selected version and pin.", positionals: []posSpec{clientPos, {name: "version", required: true}}, run: runClientRemove, example: "acm client remove codex 1.2.3"},
					{name: "update", summary: "Update an installed client, or every installed client.", positionals: []posSpec{optionalClient}, flags: []flagSpec{{name: "check", help: "Only check for newer versions."}, jsonFlag}, run: runClientUpdateCommand, example: "acm client update --check"},
					{name: "pin", summary: "Pin a client to a version.", positionals: []posSpec{clientPos, {name: "version", required: true}}, run: runClientPin, example: "acm client pin codex 1.2.3"},
					{name: "unpin", summary: "Remove a client's pin.", positionals: []posSpec{clientPos}, run: runClientUnpin, example: "acm client unpin codex"},
					{name: "run", summary: "Run the managed client binary.", positionals: []posSpec{clientPos}, passthrough: true, run: runClientRun, example: "acm client run codex -- --version"},
					{name: "shell", summary: "Print a PATH line for the shell.", run: runClientShell, example: "acm client shell"},
					{name: "migrate", summary: "Save live files as configs.", flags: []flagSpec{yes}, run: runClientMigrate, example: "acm client migrate"},
					{name: "prompt", summary: "Print a client update notice.", hidden: true, positionals: []posSpec{clientPos}, run: runClientPrompt, example: "acm client prompt codex"},
					{name: "npm-upgrade", summary: "Exit status for the npm wrapper.", hidden: true, passthrough: true, run: runClientNpmUpgrade, example: "acm client npm-upgrade -- install"},
					{name: "__refresh-notice", summary: "Refresh a client update notice.", hidden: true, positionals: []posSpec{clientPos}, run: runClientRefreshNotice, example: "acm client __refresh-notice codex"},
				},
			},
			{
				name: "config", summary: "Save configs and overlay one on the live files.",
				clients: true,
				children: []*cmdNode{
					{name: "list", summary: "List saved configs.", positionals: []posSpec{optionalClient}, flags: []flagSpec{jsonFlag}, run: runConfigList, example: "acm config list codex"},
					{name: "status", summary: "Show the current config.", note: "Finishes any pending recovery before reporting the state. A named client in the busy, missing config, or error state exits 1. Listing all clients includes those states and exits 0.", positionals: []posSpec{optionalClient}, flags: []flagSpec{jsonFlag}, run: runConfigStatus, example: "acm config status codex"},
					{name: "use", summary: "Overlay a saved config on the live files.", usage: "acm config use <client> [name] [--save | --discard] [--keep-live | --take-config]", positionals: []posSpec{clientPos, {name: "name"}}, flags: []flagSpec{save, discard, keep, take}, run: runConfigUse, example: "acm config use codex work"},
					{name: "show", summary: "Show a saved config.", positionals: []posSpec{clientPos, namePos}, flags: []flagSpec{jsonFlag}, run: runConfigShow, example: "acm config show codex work"},
					{name: "create", summary: "Create a config from an API key.", positionals: []posSpec{clientPos, {name: "name"}}, flags: []flagSpec{description, endpoint, endpointStdin, endpointFile, model, apiKey}, run: runConfigCreate, example: "acm config create codex work --model demo"},
					{name: "import", summary: "Import a config from the live files or a directory.", positionals: []posSpec{clientPos, namePos}, flags: []flagSpec{description, {name: "from", value: "dir", help: "Import from this directory instead of the live files."}}, run: runConfigImport, example: "acm config import codex work"},
					{name: "export", summary: "Write a saved config's files to a directory.", note: "Writes the client's own files for 'acm config import --from'. The files hold credentials. Choose a new or empty directory under an existing parent. On Unix, the directory has mode 0700 and the files have mode 0600. On Windows, access follows the parent directory's ACL.", usage: "acm config export <client> <name> --to <dir> [--json]", positionals: []posSpec{clientPos, namePos}, flags: []flagSpec{{name: "to", value: "dir", help: "Write the files into this new or empty directory (required)."}, jsonFlag}, run: runConfigExport, example: "acm config export codex work --to ./work-codex"},
					{name: "edit", summary: "Change a saved config.", usage: "acm config edit <client> <name> [--description <text>] [--endpoint <url> | --endpoint-stdin | --endpoint-file <path>] [--model <name>] [--api-key-stdin] [--keep-live | --take-config]", positionals: []posSpec{clientPos, namePos}, flags: []flagSpec{description, endpoint, endpointStdin, endpointFile, model, apiKey, keep, take}, run: runConfigEdit, example: "acm config edit codex work --description desk"},
					{name: "rename", summary: "Rename a saved config.", positionals: []posSpec{clientPos, {name: "old", required: true}, {name: "new", required: true}}, run: runConfigRename, example: "acm config rename codex work desk"},
					{name: "remove", summary: "Remove a saved config.", positionals: []posSpec{clientPos, namePos}, flags: []flagSpec{yes}, run: runConfigRemove, example: "acm config remove codex work"},
					{name: "diff", summary: "Show unsaved changes.", note: "--json writes one object to stdout, including an error field on failure. Exit 0 means the diff was read, even if there are changes. Exit 1 means a read failed or the named client is busy or has no current config. In a listing of all clients, busy clients are marked and clients with no current config are skipped. Invalid arguments exit 2.", positionals: []posSpec{optionalClient}, flags: []flagSpec{jsonFlag}, run: runConfigDiff, example: "acm config diff codex"},
					{name: "save", summary: "Write unsaved changes into the config or the base.", positionals: []posSpec{clientPos}, flags: []flagSpec{{name: "to", value: "config|base|all", help: "Save into the config, the base, or both."}, yes}, run: runConfigSave, example: "acm config save codex --to config"},
					{name: "discard", summary: "Put the live files back to the last written values.", positionals: []posSpec{clientPos}, flags: []flagSpec{yes}, run: runConfigDiscard, example: "acm config discard codex"},
					{name: "backups", summary: "List switch backups and removed configs.", note: "Newest first. acm keeps the newest 20 switch backups per client; removed configs are kept. To restore, copy files back by hand.", positionals: []posSpec{optionalClient}, flags: []flagSpec{jsonFlag}, run: runConfigBackups, example: "acm config backups codex"},
					{
						name: "field", summary: "Track extra fields.", clients: true,
						children: []*cmdNode{
							{name: "list", summary: "List tracked fields.", positionals: []posSpec{clientPos}, flags: []flagSpec{jsonFlag}, run: runFieldList, example: "acm config field list claude"},
							{name: "add", summary: "Track one more field.", positionals: []posSpec{clientPos, {name: "file", required: true}, {name: "key", required: true}}, run: runFieldAdd, example: "acm config field add claude settings.json env.HTTPS_PROXY"},
							{name: "remove", summary: "Stop tracking a field.", positionals: []posSpec{clientPos, {name: "file", required: true}, {name: "key", required: true}}, run: runFieldRemove, example: "acm config field remove claude settings.json env.HTTPS_PROXY"},
						},
					},
				},
			},
			{
				name: "schema", summary: "Fetch and store client config schemas.",
				clients: true,
				children: []*cmdNode{
					{name: "list", summary: "List stored schemas.", flags: []flagSpec{jsonFlag}, run: runSchemaList, example: "acm schema list"},
					{name: "show", summary: "Show one client's schema.", positionals: []posSpec{clientPos}, flags: []flagSpec{jsonFlag}, run: runSchemaShow, example: "acm schema show codex"},
					{name: "update", summary: "Fetch schemas.", positionals: []posSpec{optionalClient}, run: runSchemaUpdate, example: "acm schema update codex"},
					{
						name: "source", summary: "Set where a schema is fetched from.",
						positionals: []posSpec{clientPos},
						flags: []flagSpec{
							{name: "url", value: "url", help: "Fetch from this URL. For credentials, use HTTPS with --url-file or --url-stdin.", oneOf: true, conflicts: []string{"command", "url-file", "url-stdin"}},
							{name: "command", value: "command", help: "Run this command; its output is the schema.", oneOf: true, conflicts: []string{"url", "url-file", "url-stdin"}},
							{name: "url-file", value: "path", help: "Read a URL containing credentials from a file.", oneOf: true, conflicts: []string{"url", "command", "url-stdin"}},
							{name: "url-stdin", help: "Read a URL containing credentials from standard input.", oneOf: true, conflicts: []string{"url", "command", "url-file"}},
						},
						usage:   "acm schema source <client> --url <url> | --url-file <path> | --url-stdin | --command <command>",
						run:     runSchemaSource,
						example: "acm schema source codex --url https://example.test/schema.json",
					},
					{name: "import", summary: "Import a schema from a file.", usage: "acm schema import <client> --file <path> [--version <version>]", positionals: []posSpec{clientPos}, flags: []flagSpec{{name: "file", value: "path", help: "Read the schema from this file (required)."}, {name: "version", value: "version", help: "Record this schema version."}}, run: runSchemaImport, example: "acm schema import codex --file schema.json"},
				},
			},
			{name: "__prompt", summary: "Print a client update notice.", hidden: true, positionals: []posSpec{clientPos}, run: runClientPrompt, example: "acm __prompt codex"},
			{name: "__npm-guard", summary: "Exit status for the npm wrapper.", hidden: true, passthrough: true, run: runClientNpmUpgrade, example: "acm __npm-guard -- install"},
			{name: "__refresh-notice", summary: "Refresh a client update notice.", hidden: true, positionals: []posSpec{clientPos}, run: runClientRefreshNotice, example: "acm __refresh-notice codex"},
			{name: "__refresh-shims", summary: "Rewrite the client shims.", hidden: true, run: runRefreshShims, example: "acm __refresh-shims"},
			{name: "__audit-client-packages", summary: "Check managed client packages.", hidden: true, run: runAuditClientPackages},
			{name: "__prepare-rollback", summary: "Prepare managed client selectors for binary rollback.", hidden: true, run: runPrepareRollback},
			{name: "__install-lock", summary: "Take the install lock on the inherited descriptor.", hidden: true, run: runInstallLock, example: "acm __install-lock"},
			{name: "__complete", summary: "Print suggestions for the shell.", hidden: true, rawArgs: true, run: runComplete},
		},
	}
	indexCommands(root, nil)
	return root
}

func indexCommands(node *cmdNode, path []string) {
	node.path = append([]string(nil), path...)
	next := path
	if node.name != "" {
		next = append(append([]string(nil), path...), node.name)
		node.path = next
	}
	for _, child := range node.children {
		indexCommands(child, next)
	}
}

func parseCommand(args []string) (*parsed, error) {
	root := commands()
	if len(args) == 0 {
		return &parsed{node: root, help: true, flags: map[string]string{}}, nil
	}
	switch args[0] {
	case "-h", "--help":
		if len(args) == 1 {
			return &parsed{node: root, help: true, flags: map[string]string{}}, nil
		}
		return parsePath(root, args[1:], true)
	case "-v", "--version":
		version := root.child("version")
		if len(args) != 1 {
			return nil, &parseError{node: version, what: fmt.Sprintf("unexpected argument %q", args[1])}
		}
		return &parsed{node: version, flags: map[string]string{}}, nil
	}
	return parseAt(root, args)
}

func parsePath(node *cmdNode, args []string, help bool) (*parsed, error) {
	current := node
	for _, arg := range args {
		child := current.child(arg)
		if child == nil || child.hidden {
			return nil, &parseError{node: current, what: fmt.Sprintf("unknown command %q", arg)}
		}
		current = child
	}
	return &parsed{node: current, help: help, flags: map[string]string{}}, nil
}

func parseAt(node *cmdNode, args []string) (*parsed, error) {
	call := &parsed{node: node, flags: map[string]string{}}
	var positionals []string
	var flagError error
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if node.passthrough {
				call.rest = append([]string(nil), args[i+1:]...)
			} else {
				positionals = append(positionals, args[i+1:]...)
			}
			break
		}
		if arg == "-h" || arg == "--help" {
			call.help = true
			continue
		}
		if isFlagToken(arg) {
			name, value, extra, err := takeFlag(node, args, i)
			if err != nil {
				switch node.commandPath() {
				case "acm config diff", "acm config export", "acm upgrade":
					// Keep parsing so --json works on either side of the error.
				default:
					return nil, err
				}
				if flagError == nil {
					flagError = err
				}
				continue
			}
			if _, exists := call.flags[name]; exists {
				if flagError == nil {
					flagError = &parseError{node: node, what: fmt.Sprintf("flag --%s was given twice", name)}
				}
				continue
			}
			call.flags[name] = value
			i += extra
			continue
		}
		if len(positionals) == 0 && len(call.flags) == 0 && !call.help {
			if child := node.child(arg); child != nil {
				return parseAt(child, args[i+1:])
			}
		}
		positionals = append(positionals, arg)
	}
	call.positionals = positionals
	if flagError != nil {
		return call, flagError
	}
	if call.help {
		if len(positionals) > 0 && len(call.flags) == 0 {
			if child := node.child(positionals[0]); child != nil {
				return parseAt(child, append([]string{"-h"}, positionals[1:]...))
			}
		}
		return call, nil
	}
	if err := validateParsed(call); err != nil {
		return call, err
	}
	return call, nil
}

func isFlagToken(arg string) bool {
	return strings.HasPrefix(arg, "-") && arg != "-"
}

func takeFlag(node *cmdNode, args []string, index int) (name, value string, extra int, err error) {
	raw := args[index]
	spec, inline, hasInline := splitFlag(node, raw)
	if spec == nil {
		return "", "", 0, &parseError{node: node, what: fmt.Sprintf("unknown flag %q", displayFlag(raw))}
	}
	name = spec.name
	if spec.value == "" {
		if hasInline {
			if name != "json" {
				return "", "", 0, &parseError{node: node, what: fmt.Sprintf("flag --%s does not take a value", name)}
			}
			enabled, err := strconv.ParseBool(inline)
			if err != nil {
				return "", "", 0, &parseError{node: node, what: "flag --json needs a boolean value"}
			}
			return name, strconv.FormatBool(enabled), 0, nil
		}
		return name, "true", 0, nil
	}
	if hasInline {
		return name, inline, 0, nil
	}
	if index+1 >= len(args) || args[index+1] == "--" ||
		(name == "to" && node.name == "export" && isFlagToken(args[index+1])) {
		return "", "", 0, &parseError{node: node, what: fmt.Sprintf("flag --%s needs a value", name)}
	}
	return name, args[index+1], 1, nil
}

func splitFlag(node *cmdNode, raw string) (*flagSpec, string, bool) {
	if long, ok := strings.CutPrefix(raw, "--"); ok {
		name, value, hasValue := strings.Cut(long, "=")
		return node.flagSpec(name), value, hasValue
	}
	if len(raw) == 2 && raw[0] == '-' {
		if flag := node.flagSpec(raw[1:]); flag != nil && flag.alias == raw[1:] {
			return flag, "", false
		}
	}
	return nil, "", false
}

func displayFlag(raw string) string {
	if raw == "-y" {
		return "--yes"
	}
	if strings.HasPrefix(raw, "--") {
		raw, _, _ = strings.Cut(raw, "=")
	}
	return raw
}

func validateParsed(call *parsed) error {
	node := call.node
	if node.run == nil && len(call.positionals) > 0 && node.child(call.positionals[0]) == nil {
		return &parseError{node: node, what: fmt.Sprintf("unknown command %q", call.positionals[0])}
	}
	for _, group := range node.conflicts() {
		var set []string
		for _, name := range group {
			if _, ok := call.flags[name]; ok {
				set = append(set, "--"+name)
			}
		}
		if len(set) > 1 {
			return &parseError{node: node, what: "conflicting flags " + strings.Join(set, " and ")}
		}
	}
	oneOf := 0
	oneCount := 0
	for _, flag := range node.flags {
		if !flag.oneOf {
			continue
		}
		oneOf++
		if _, ok := call.flags[flag.name]; ok {
			oneCount++
		}
	}
	if oneOf > 0 && oneCount == 0 {
		return &parseError{node: node, what: "missing " + node.oneOfText()}
	}
	if from, present := call.flag("from"); present && from == "" {
		return &parseError{node: node, what: "flag --from needs a non-empty directory path"}
	}
	if value, ok := call.flags["to"]; ok && node.flagSpec("to").value == "config|base|all" {
		switch value {
		case "config", "base", "all":
		default:
			return &parseError{node: node, what: fmt.Sprintf("invalid value %q for --to", value)}
		}
	}
	required := 0
	for _, pos := range node.positionals {
		if pos.required {
			required++
		}
	}
	if len(call.positionals) < required {
		missing := node.positionals[len(call.positionals)]
		return &parseError{node: node, what: "missing <" + missing.name + ">"}
	}
	limit := len(node.positionals)
	repeat := false
	for _, pos := range node.positionals {
		if pos.repeat {
			repeat = true
		}
	}
	if !repeat && len(call.positionals) > limit {
		return &parseError{node: node, what: fmt.Sprintf("unexpected argument %q", call.positionals[limit])}
	}
	if spec := node.flagSpec("file"); spec != nil && spec.value != "" && node.name == "import" {
		if _, ok := call.flags["file"]; !ok {
			return &parseError{node: node, what: "missing --file <path>"}
		}
	}
	return nil
}

func helpText(node *cmdNode) string {
	if node == nil {
		node = commands()
	}
	if len(node.path) == 0 {
		return topHelp(node)
	}
	if len(node.children) > 0 && node.run == nil {
		return nounHelp(node)
	}
	return verbHelp(node)
}

func topHelp(node *cmdNode) string {
	var b strings.Builder
	b.WriteString("acm\n\n")
	b.WriteString("Usage:\n")
	b.WriteString("  acm <command> [args]\n\n")
	b.WriteString("Commands:\n")
	writeCommandList(&b, node)
	b.WriteString("\nExamples:\n")
	for _, example := range []string{
		"acm config list",
		"acm client install codex",
		"acm config use codex work",
		"acm config diff",
		"acm upgrade --check",
	} {
		b.WriteString("  " + example + "\n")
	}
	b.WriteString("\nRun 'acm <command> -h' for details.\n")
	return b.String()
}

func nounHelp(node *cmdNode) string {
	var lines []string
	var described []struct{ usage, summary string }
	for _, child := range node.children {
		if child.hidden {
			continue
		}
		described = append(described, struct{ usage, summary string }{child.usageLine(), child.summary})
	}
	width := 0
	for _, line := range described {
		if len(line.usage) > width {
			width = len(line.usage)
		}
	}
	// Long usage lines stay readable: the description goes on the next line
	// instead of being padded out to the longest form.
	pad := width <= 56
	for _, line := range described {
		if pad {
			lines = append(lines, fmt.Sprintf("  %-*s  %s", width, line.usage, line.summary))
			continue
		}
		lines = append(lines, "  "+line.usage+"\n      "+line.summary)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n", node.summary)
	b.WriteString("Usage:\n")
	b.WriteString(strings.Join(lines, "\n"))
	b.WriteString("\n")
	if node.clients {
		b.WriteString("\nClients:\n")
		b.WriteString("  " + strings.Join(core.SwitchClientIDs(), ", ") + "\n")
	}
	fmt.Fprintf(&b, "\nRun '%s <verb> -h' for details.\n", node.commandPath())
	return b.String()
}

func verbHelp(node *cmdNode) string {
	var b strings.Builder
	if node.summary != "" {
		fmt.Fprintf(&b, "%s\n\n", node.summary)
	}
	if node.note != "" {
		fmt.Fprintf(&b, "%s\n\n", node.note)
	}
	b.WriteString("Usage:\n")
	fmt.Fprintf(&b, "  %s\n", node.usageLine())
	for _, child := range node.children {
		if !child.hidden {
			fmt.Fprintf(&b, "  %s\n", child.usageLine())
		}
	}
	b.WriteString("\nFlags:\n")
	type row struct{ name, help string }
	rows := make([]row, 0, len(node.flags)+1)
	for _, flag := range node.flags {
		name := "    --" + flag.name
		if flag.alias != "" {
			name = "-" + flag.alias + ", --" + flag.name
		}
		if flag.value != "" {
			name += " <" + flag.value + ">"
		}
		rows = append(rows, row{name, flag.help})
	}
	rows = append(rows, row{"-h, --help", helpDescription})
	width := 0
	for _, r := range rows {
		if len(r.name) > width {
			width = len(r.name)
		}
	}
	for _, r := range rows {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, r.name, r.help)
	}
	example := node.example
	if example == "" {
		example = node.usageLine()
	}
	fmt.Fprintf(&b, "\nExample:\n  %s\n", example)
	return b.String()
}

func writeCommandList(b *strings.Builder, node *cmdNode) {
	width := 0
	var visible []*cmdNode
	for _, child := range node.children {
		if child.hidden {
			continue
		}
		visible = append(visible, child)
		if len(child.name) > width {
			width = len(child.name)
		}
	}
	if width < 8 {
		width = 8
	}
	for _, child := range visible {
		fmt.Fprintf(b, "  %-*s %s\n", width, child.name, child.summary)
	}
}

func runHelp(stdout, stderr io.Writer, _ Options, call *parsed) int {
	if len(call.positionals) == 0 {
		fmt.Fprint(stdout, topHelp(commands()))
		return 0
	}
	found, err := parsePath(commands(), call.positionals, true)
	if err != nil {
		var perr *parseError
		if errorsAs(err, &perr) {
			writeUsageError(stderr, perr.node, perr.what)
			return 2
		}
		return printCLIError(stderr, err)
	}
	fmt.Fprint(stdout, helpText(found.node))
	return 0
}

func errorsAs(err error, target **parseError) bool {
	perr, ok := err.(*parseError)
	if !ok || perr == nil {
		return false
	}
	*target = perr
	return true
}

func removedForm(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	switch args[0] {
	case "list":
		next := "acm config list"
		if len(args) > 1 && core.KnownSwitchClient(args[1]) {
			next += " " + args[1]
		}
		return removedLine(invocation(args), next), true
	case "switch":
		return removedLine(invocation(args), switchReplacement(args)), true
	case "client":
		if len(args) > 1 && args[1] == "env" {
			return removedLine(invocation(args), "acm client shell"), true
		}
	}
	return "", false
}

func invocation(args []string) string {
	return "acm " + strings.Join(args, " ")
}

func removedLine(old, next string) string {
	return fmt.Sprintf("acm: error: '%s' was removed. Nothing was changed. Run '%s'.", old, next)
}

// switchVerbs maps each verb of the removed 'acm switch' command to its
// replacement under 'acm config', with the arguments it takes after the
// client.
var switchVerbs = map[string]struct{ verb, rest string }{
	"create":  {"create", "[name]"},
	"import":  {"import", "<name>"},
	"add":     {"import", "<name>"},
	"show":    {"show", "<name>"},
	"edit":    {"edit", "<name>"},
	"rm":      {"remove", "<name>"},
	"mv":      {"rename", "<old> <new>"},
	"status":  {"status", ""},
	"diff":    {"diff", ""},
	"apply":   {"save", ""},
	"restore": {"discard", ""},
}

// switchReplacement names the 'acm config' form of a removed 'acm switch'
// invocation, in either old order (verb then client, or client then verb),
// carrying over the arguments that were given.
func switchReplacement(args []string) string {
	if len(args) < 2 {
		return "acm config status"
	}
	if args[1] == "field" {
		return fieldReplacement(args[2:])
	}
	if mapped, ok := switchVerbs[args[1]]; ok {
		return replacementLine(mapped.verb, args[2:], "<client>", mapped.rest)
	}
	if !core.KnownSwitchClient(args[1]) {
		return "acm config -h"
	}
	client := args[1]
	if len(args) < 3 {
		return "acm config use " + client
	}
	if args[2] == "field" {
		return fieldReplacement(append([]string{client}, args[3:]...))
	}
	if mapped, ok := switchVerbs[args[2]]; ok {
		return replacementLine(mapped.verb, append([]string{client}, args[3:]...), "<client>", mapped.rest)
	}
	return "acm config use " + client + " " + args[2]
}

// replacementLine builds 'acm config <verb>' with the given arguments, or
// with placeholders when none were given.
func replacementLine(verb string, given []string, client, rest string) string {
	line := "acm config " + verb
	switch {
	case len(given) > 0:
		line += " " + strings.Join(given, " ")
		if len(given) == 1 && rest != "" && verb != "create" {
			line += " " + rest
		}
	case verb == "status" || verb == "diff":
		line += " [client]"
	default:
		line += " " + client
		if rest != "" {
			line += " " + rest
		}
	}
	return line
}

// fieldReplacement maps the arguments after 'field' in 'switch field
// <client> add|rm ...' (or the reordered 'switch <client> field add|rm ...')
// to 'acm config field <op> <client> ...'.
func fieldReplacement(args []string) string {
	if len(args) < 2 || !core.KnownSwitchClient(args[0]) {
		return "acm config field -h"
	}
	op := args[1]
	if op == "rm" {
		op = "remove"
	}
	if op != "add" && op != "remove" && op != "list" {
		return "acm config field -h"
	}
	return strings.TrimSpace("acm config field " + op + " " + args[0] + " " + strings.Join(args[2:], " "))
}

// checkArguments validates the positional values the table names: a client
// must be one acm manages, and a config name must be usable as a directory.
// Both are invocation errors, so they exit 2 and name the bad argument.
func checkArguments(call *parsed, stderr io.Writer) int {
	for i, pos := range call.node.positionals {
		value := call.arg(i)
		if value == "" || pos.repeat {
			continue
		}
		switch pos.name {
		case "client":
			if !core.KnownSwitchClient(value) {
				fmt.Fprintln(stderr, unknownClientLine(value))
				return 2
			}
		case "name", "old", "new":
			if core.ValidateScopedName("config", value) != nil {
				fmt.Fprintln(stderr, formatErrorLine(core.InvalidConfigNameText(value)))
				return 2
			}
		}
	}
	return 0
}
