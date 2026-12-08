package cli

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"

	"acm/internal/core"
)

func runSwitch(args []string, stdout, stderr io.Writer, options Options) int {
	home := homeDir(options)
	if home == "" {
		fmt.Fprintln(stderr, "acm: home directory is unavailable")
		return 1
	}
	if len(args) == 0 {
		overview, err := core.SwitchOverview(home)
		if err != nil {
			return printSwitchError(stderr, err)
		}
		fmt.Fprintln(stdout, overview)
		return 0
	}
	if args[0] == "add" {
		return runSwitchAdd(args[1:], stdout, stderr, home)
	}
	if args[0] == "rm" {
		return runSwitchRemove(args[1:], stdout, stderr, home)
	}
	if args[0] == "import" {
		return runSwitchImport(args[1:], stdout, stderr, home)
	}
	if args[0] == "create" {
		return runSwitchCreate(args[1:], stdout, stderr, options, home)
	}
	if args[0] == "show" {
		return runSwitchShow(args[1:], stdout, stderr, home)
	}
	if args[0] == "edit" {
		return runSwitchEdit(args[1:], stdout, stderr, options, home)
	}
	if args[0] == "diff" {
		return runSwitchDiff(args[1:], stdout, stderr, home)
	}
	if args[0] == "apply" {
		return runSwitchApply(args[1:], stdout, stderr, options, home)
	}
	if args[0] == "restore" {
		return runSwitchRestore(args[1:], stdout, stderr, options, home)
	}
	if args[0] == "field" {
		return runSwitchField(args[1:], stdout, stderr, home)
	}
	if args[0] == "mv" {
		return runSwitchMove(args[1:], stdout, stderr, home)
	}
	if args[0] == "status" || !core.KnownSwitchClient(args[0]) {
		fmt.Fprintln(stderr, "usage: acm switch [codex|claude|gemini|grok|import|create|add|rm|show|edit|diff|apply|restore|field|mv]")
		return 2
	}
	client := args[0]
	if len(args) >= 2 {
		tail := append([]string{client}, args[2:]...)
		switch args[1] {
		case "create":
			return runSwitchCreate(tail, stdout, stderr, options, home)
		case "show":
			return runSwitchShow(tail, stdout, stderr, home)
		case "edit":
			return runSwitchEdit(tail, stdout, stderr, options, home)
		case "rm":
			return runSwitchRemove(tail, stdout, stderr, home)
		case "add":
			return runSwitchAdd(tail, stdout, stderr, home)
		case "import":
			return runSwitchImport(tail, stdout, stderr, home)
		case "mv":
			return runSwitchMove(tail, stdout, stderr, home)
		}
	}
	if code := requireInstalledClient(home, client, stderr); code != 0 {
		return code
	}
	if len(args) == 1 {
		if !switchTerminal(options) {
			fmt.Fprintln(stderr, switchUsage(home, client))
			return 2
		}
		return runSwitchInteractive(home, client, stdout, stderr, options)
	}
	if len(args) != 2 {
		fmt.Fprintln(stderr, switchUsage(home, client))
		return 2
	}
	if args[1] == "status" {
		line, err := core.SwitchStatusLine(home, client)
		if err != nil {
			return printSwitchError(stderr, err)
		}
		fmt.Fprintln(stdout, line)
		return 0
	}
	text, err := core.ApplySwitch(home, client, args[1])
	return finishSwitchCommand(text, err, home, stdout, stderr, options)
}

func runSwitchImport(args []string, stdout, stderr io.Writer, home string) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, switchImportUsage())
		return 2
	}
	client, name, description, from, ok := parseSwitchAdd(args)
	if !ok {
		fmt.Fprintln(stderr, switchImportUsage())
		return 2
	}
	if code := requireInstalledClient(home, client, stderr); code != 0 {
		return code
	}
	if _, err := core.SwitchAdd(home, client, name, description, from); err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintf(stdout, "imported %s/%s\n", client, name)
	return 0
}

func runSwitchCreate(args []string, stdout, stderr io.Writer, options Options, home string) int {
	if len(args) > 0 && core.KnownSwitchClient(args[0]) {
		if code := requireInstalledClient(home, args[0], stderr); code != 0 {
			return code
		}
	}
	if len(args) == 1 && core.KnownSwitchClient(args[0]) && createInputHidden(options) {
		fmt.Fprint(stderr, "name: ")
		name, err := readPromptLine(options.Stdin)
		if err != nil {
			fmt.Fprintln(stderr, "error: could not read input")
			return 1
		}
		name = strings.TrimSpace(name)
		if name == "" {
			fmt.Fprintln(stderr, "error: the name cannot be empty")
			return 2
		}
		args = append(args, name)
	}
	client, name, description, endpoint, model, provided, ok := parseSwitchCreate(args)
	if !ok {
		fmt.Fprintln(stderr, switchCreateUsage())
		return 2
	}
	if createInputHidden(options) {
		var code int
		description, endpoint, model, code = promptCreateFields(client, description, endpoint, model, provided, options, stderr)
		if code != 0 {
			return code
		}
	}
	hidden := createInputHidden(options)
	if hidden {
		fmt.Fprint(stderr, "API key: ")
	}
	apiKey, err := core.ReadSecretLine(options.Stdin)
	if hidden {
		fmt.Fprintln(stderr)
	}
	if err != nil {
		fmt.Fprintln(stderr, "error: could not read the API key")
		return 1
	}
	text, err := core.SwitchCreate(home, client, name, description, endpoint, model, apiKey)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, text)
	return 0
}

func runSwitchShow(args []string, stdout, stderr io.Writer, home string) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(stderr, core.SwitchShowUsage())
		return 2
	}
	name := ""
	if len(args) == 2 {
		name = args[1]
	}
	text, err := core.SwitchShow(home, args[0], name)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, text)
	return 0
}

func runSwitchEdit(args []string, stdout, stderr io.Writer, options Options, home string) int {
	client, name, edit, apiKey, ok := parseSwitchEdit(args)
	if !ok {
		fmt.Fprintln(stderr, core.SwitchEditUsage())
		return 2
	}
	if edit.Description == nil && edit.Endpoint == nil && edit.Model == nil && !apiKey {
		fmt.Fprintln(stderr, "error: nothing to change")
		return 2
	}
	if apiKey {
		hidden := createInputHidden(options)
		if hidden {
			fmt.Fprint(stderr, "API key: ")
		}
		key, err := core.ReadSecretLine(options.Stdin)
		if hidden {
			fmt.Fprintln(stderr)
		}
		if err != nil {
			fmt.Fprintln(stderr, "error: could not read the API key")
			return 1
		}
		edit.APIKey = &key
	}
	text, err := core.ApplySwitchEdit(home, client, name, edit)
	prompt, prompted := core.IsSwitchPrompt(err)
	if prompted && prompt.Kind == "edit" {
		fmt.Fprintln(stdout, prompt.ConflictText())
		fmt.Fprint(stderr, "Keep the live value: k. Take the new value: n. Enter cancels: ")
		line, readErr := readPromptLine(options.Stdin)
		if readErr != nil || strings.TrimSpace(line) == "" || strings.TrimSpace(line) == "k" {
			fmt.Fprintln(stdout, "Kept the live values. This edit did not apply.")
			return 1
		}
		if strings.TrimSpace(line) != "n" {
			return switchCancelled(stdout)
		}
		text, err = core.ApplySwitchEditAdopt(home, client, name, edit)
	}
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, text)
	return 0
}

func parseSwitchEdit(args []string) (client, name string, edit core.SwitchEdit, apiKey, ok bool) {
	if len(args) < 2 {
		return "", "", core.SwitchEdit{}, false, false
	}
	client, name = args[0], args[1]
	for i := 2; i < len(args); i++ {
		switch args[i] {
		case "--description", "--endpoint", "--model":
			if i+1 >= len(args) {
				return "", "", core.SwitchEdit{}, false, false
			}
			value := args[i+1]
			switch args[i] {
			case "--description":
				edit.Description = &value
			case "--endpoint":
				edit.Endpoint = &value
			case "--model":
				edit.Model = &value
			}
			i++
		case "--api-key":
			apiKey = true
		default:
			return "", "", core.SwitchEdit{}, false, false
		}
	}
	return client, name, edit, apiKey, true
}

func switchCreateUsage() string {
	flags := "[--description <text>] [--endpoint <url>] [--model <name>]"
	clients := "codex|claude|gemini|grok"
	return "usage: acm switch create <" + clients + "> [name] " + flags + "\n" +
		"usage: acm switch <" + clients + "> create [name] " + flags
}

func createInputHidden(options Options) bool {
	if options.IsTerminal != nil {
		return options.IsTerminal()
	}
	return core.SecretInputHidden(options.Stdin)
}

type createProvided struct {
	description bool
	endpoint    bool
	model       bool
}

func parseSwitchCreate(args []string) (client, name, description, endpoint, model string, provided createProvided, ok bool) {
	if len(args) < 2 {
		return "", "", "", "", "", createProvided{}, false
	}
	client, name = args[0], args[1]
	for i := 2; i < len(args); i++ {
		value, found := switchFlagValue(args, &i)
		if !found {
			return "", "", "", "", "", createProvided{}, false
		}
		switch args[i-1] {
		case "--description":
			description = value
			provided.description = true
		case "--endpoint":
			endpoint = value
			provided.endpoint = true
		case "--model":
			model = value
			provided.model = true
		default:
			return "", "", "", "", "", createProvided{}, false
		}
	}
	return client, name, description, endpoint, model, provided, true
}

func promptCreateFields(client, description, endpoint, model string, provided createProvided, options Options, stderr io.Writer) (string, string, string, int) {
	askDescription := !provided.description
	askEndpoint := !provided.endpoint
	askModel := !provided.model
	if !askDescription && !askEndpoint && !askModel {
		return description, endpoint, model, 0
	}
	if hint := createPromptHint(client, askDescription, askEndpoint, askModel); hint != "" {
		fmt.Fprintln(stderr, hint)
	}
	var err error
	if askDescription {
		description, err = promptCreateLine(options.Stdin, stderr, "description: ")
	}
	if err == nil && askEndpoint {
		endpoint, err = promptCreateLine(options.Stdin, stderr, "endpoint: ")
	}
	if err == nil && askModel {
		model, err = promptCreateLine(options.Stdin, stderr, "model: ")
	}
	if err != nil {
		fmt.Fprintln(stderr, "error: could not read input")
		return "", "", "", 1
	}
	if client == "grok" && strings.TrimSpace(model) == "" {
		fmt.Fprintln(stderr, "error: creating a grok config needs a model")
		return "", "", "", 2
	}
	return strings.TrimSpace(description), strings.TrimSpace(endpoint), strings.TrimSpace(model), 0
}

func createPromptHint(client string, askDescription, askEndpoint, askModel bool) string {
	var optional []string
	if askDescription {
		optional = append(optional, "description")
	}
	if askEndpoint {
		optional = append(optional, "endpoint")
	}
	if askModel && client != "grok" {
		optional = append(optional, "model")
	}
	var parts []string
	if len(optional) > 0 {
		parts = append(parts, joinPromptLabels(optional)+" can be left blank.")
	}
	if askModel && client == "grok" {
		parts = append(parts, "Model is required.")
	}
	return strings.Join(parts, "")
}

func joinPromptLabels(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " and " + items[1]
	default:
		return strings.Join(items[:len(items)-1], ", ") + ", and " + items[len(items)-1]
	}
}

func promptCreateLine(r io.Reader, stderr io.Writer, label string) (string, error) {
	fmt.Fprint(stderr, label)
	return readPromptLine(r)
}

func readPromptLine(r io.Reader) (string, error) {
	var buf []byte
	one := make([]byte, 1)
	for {
		n, err := r.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				break
			}
			buf = append(buf, one[0])
			continue
		}
		if err != nil {
			if len(buf) == 0 {
				return "", err
			}
			break
		}
	}
	return strings.TrimRight(string(buf), "\r"), nil
}

func switchFlagValue(args []string, index *int) (string, bool) {
	i := *index
	switch args[i] {
	case "--description", "--endpoint", "--model", "--from":
		if i+1 >= len(args) {
			return "", false
		}
		*index = i + 1
		return args[i+1], true
	default:
		return "", false
	}
}

func runSwitchAdd(args []string, stdout, stderr io.Writer, home string) int {
	client, name, description, from, ok := parseSwitchAdd(args)
	if !ok {
		fmt.Fprintln(stderr, "usage: acm switch add <codex|claude|gemini|grok> <name> [--description <text>] [--from <dir>]")
		return 2
	}
	if code := requireInstalledClient(home, client, stderr); code != 0 {
		return code
	}
	text, err := core.SwitchAdd(home, client, name, description, from)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, text)
	return 0
}

func runSwitchRemove(args []string, stdout, stderr io.Writer, home string) int {
	if len(args) != 2 {
		fmt.Fprintln(stderr, "usage: acm switch rm <codex|claude|gemini|grok> <name>")
		return 2
	}
	text, err := core.SwitchRemove(home, args[0], args[1])
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, text)
	return 0
}

func parseSwitchAdd(args []string) (client, name, description, from string, ok bool) {
	if len(args) < 2 {
		return "", "", "", "", false
	}
	client, name = args[0], args[1]
	for i := 2; i < len(args); i++ {
		switch args[i] {
		case "--description":
			if i+1 >= len(args) {
				return "", "", "", "", false
			}
			i++
			description = args[i]
		case "--from":
			if i+1 >= len(args) {
				return "", "", "", "", false
			}
			i++
			from = args[i]
		default:
			return "", "", "", "", false
		}
	}
	return client, name, description, from, true
}

func runSwitchInteractive(home, client string, stdout, stderr io.Writer, options Options) int {
	review, err := core.SwitchNeedsReview(home, client)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	if review {
		return runSwitchReviewMenu(home, client, stdout, stderr, options)
	}
	prompt, err := core.SwitchPrompt(home, client)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprint(stdout, prompt)
	reader := bufio.NewReader(options.Stdin)
	choice, err := reader.ReadString('\n')
	if err != nil && choice == "" {
		return switchCancelled(stdout)
	}
	name, err := core.SwitchSelect(home, client, choice)
	if err != nil {
		if core.SwitchCancelled(err) {
			return switchCancelled(stdout)
		}
		return printSwitchError(stderr, err)
	}
	text, err := core.ApplySwitch(home, client, name)
	return finishSwitchCommand(text, err, home, stdout, stderr, options)
}

func runSwitchDiff(args []string, stdout, stderr io.Writer, home string) int {
	client, name, ok := parseSwitchTarget(args)
	if !ok {
		fmt.Fprintln(stderr, "usage: acm switch diff [<codex|claude|gemini|grok> [name]]")
		return 2
	}
	text, err := core.SwitchDiff(home, client, name)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, text)
	return 0
}

func runSwitchApply(args []string, stdout, stderr io.Writer, options Options, home string) int {
	client, name, ok := parseSwitchTarget(args)
	if !ok {
		fmt.Fprintln(stderr, "usage: acm switch apply [<codex|claude|gemini|grok> [name]]")
		return 2
	}
	text, trackedCount, untrackedCount, err := core.SwitchDiffCounts(home, client, name)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, text)
	// Offer only the groups that have changes; numbers follow what is shown.
	var actions []string
	if trackedCount > 0 {
		actions = append(actions, "tracked")
		fmt.Fprintf(stderr, "%d) Merge into the current config\n", len(actions))
	}
	if untrackedCount > 0 {
		actions = append(actions, "untracked")
		fmt.Fprintf(stderr, "%d) Change the base\n", len(actions))
	}
	if len(actions) == 0 {
		fmt.Fprintln(stdout, "Nothing to save.")
		return 0
	}
	fmt.Fprint(stderr, "Enter numbers separated by spaces. Enter cancels: ")
	line, err := readPromptLine(options.Stdin)
	if err != nil || strings.TrimSpace(line) == "" {
		return switchCancelled(stdout)
	}
	tracked, untracked := false, false
	for _, part := range strings.Fields(line) {
		index, convErr := strconv.Atoi(part)
		if convErr != nil || index < 1 || index > len(actions) {
			fmt.Fprintln(stderr, "error: no change was accepted")
			return 2
		}
		if actions[index-1] == "tracked" {
			tracked = true
		} else {
			untracked = true
		}
	}
	saved, err := core.SaveSwitch(home, client, name, tracked, untracked)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, saved)
	return 0
}

func runSwitchRestore(args []string, stdout, stderr io.Writer, options Options, home string) int {
	client, name, ok := parseSwitchTarget(args)
	if !ok {
		fmt.Fprintln(stderr, "usage: acm switch restore [<codex|claude|gemini|grok> [name]]")
		return 2
	}
	preview, err := core.RestorePreview(home, client, name)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, preview)
	if preview == "Nothing to discard." {
		return 0
	}
	fmt.Fprint(stderr, "Enter y to restore. Enter cancels: ")
	line, err := readPromptLine(options.Stdin)
	if err != nil || strings.TrimSpace(line) != "y" {
		return switchCancelled(stdout)
	}
	text, err := core.RestoreSwitch(home, client, name)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, text)
	return 0
}

func parseSwitchTarget(args []string) (client, name string, ok bool) {
	switch len(args) {
	case 0:
		return "", "", true
	case 1:
		if !core.KnownSwitchClient(args[0]) {
			return "", "", false
		}
		return args[0], "", true
	case 2:
		if !core.KnownSwitchClient(args[0]) {
			return "", "", false
		}
		return args[0], args[1], true
	default:
		return "", "", false
	}
}

func runSwitchReviewMenu(home, client string, stdout, stderr io.Writer, options Options) int {
	status, err := core.SwitchStatusLine(home, client)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	configs, err := core.SwitchConfigs(home, client)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintf(stdout, "%s\n\n", status)
	fmt.Fprintln(stdout, "  1) Show changes")
	fmt.Fprintln(stdout, "  2) Save live changes")
	fmt.Fprintln(stdout, "  3) Restore the saved config")
	for i, config := range configs {
		label := fmt.Sprintf("  %d) %s", i+4, config.Name)
		if config.Description != "" {
			label += " (" + config.Description + ")"
		}
		fmt.Fprintln(stdout, label)
	}
	fmt.Fprintln(stdout)
	numbers := make([]string, 0, len(configs)+3)
	for i := 1; i <= len(configs)+3; i++ {
		numbers = append(numbers, fmt.Sprintf("%d", i))
	}
	fmt.Fprintf(stdout, "Choose [%s]: ", strings.Join(numbers, "/"))
	line, err := readPromptLine(options.Stdin)
	if err != nil || strings.TrimSpace(line) == "" {
		return switchCancelled(stdout)
	}
	switch strings.TrimSpace(line) {
	case "1":
		return runSwitchDiff([]string{client}, stdout, stderr, home)
	case "2":
		return runSwitchApply([]string{client}, stdout, stderr, options, home)
	case "3":
		return runSwitchRestore([]string{client}, stdout, stderr, options, home)
	}
	index := 0
	if _, scanErr := fmt.Sscan(strings.TrimSpace(line), &index); scanErr != nil || index < 4 || index-4 >= len(configs) {
		return switchCancelled(stdout)
	}
	name := configs[index-4].Name
	text, err := core.ApplySwitch(home, client, name)
	return finishSwitchCommand(text, err, home, stdout, stderr, options)
}

func finishSwitchCommand(text string, err error, home string, stdout, stderr io.Writer, options Options) int {
	prompt, ok := core.IsSwitchPrompt(err)
	if !ok {
		if err != nil {
			return printSwitchError(stderr, err)
		}
		fmt.Fprintln(stdout, text)
		return 0
	}
	if prompt.Kind == "conflict" {
		return resolveSwitchConflict(prompt, home, stdout, stderr, options)
	}
	if prompt.Target != "" && prompt.Target != prompt.Name {
		for _, warning := range prompt.SaveWarnings {
			fmt.Fprintln(stderr, warning)
		}
		fmt.Fprint(stderr, "There are unsaved changes. Save: y. Discard: n. Enter cancels: ")
		line, readErr := readPromptLine(options.Stdin)
		if readErr != nil || strings.TrimSpace(line) == "" {
			return switchCancelled(stdout)
		}
		switch strings.TrimSpace(line) {
		case "y":
			if _, err := core.SaveSwitch(home, prompt.Client, prompt.Name, true, true); err != nil {
				return printSwitchError(stderr, err)
			}
		case "n":
			if _, err := core.RestoreSwitch(home, prompt.Client, prompt.Name); err != nil {
				return printSwitchError(stderr, err)
			}
		default:
			return switchCancelled(stdout)
		}
		text, err := core.ApplySwitch(home, prompt.Client, prompt.Target)
		return finishSwitchCommand(text, err, home, stdout, stderr, options)
	}
	fmt.Fprintln(stderr, "1) Show changes")
	fmt.Fprintln(stderr, "2) Save live changes")
	fmt.Fprintln(stderr, "3) Restore the saved config")
	fmt.Fprint(stderr, "Enter a number. Enter cancels: ")
	line, readErr := readPromptLine(options.Stdin)
	if readErr != nil || strings.TrimSpace(line) == "" {
		return switchCancelled(stdout)
	}
	switch strings.TrimSpace(line) {
	case "1":
		return runSwitchDiff([]string{prompt.Client, prompt.Name}, stdout, stderr, home)
	case "2":
		return runSwitchApply([]string{prompt.Client, prompt.Name}, stdout, stderr, options, home)
	case "3":
		return runSwitchRestore([]string{prompt.Client, prompt.Name}, stdout, stderr, options, home)
	default:
		return switchCancelled(stdout)
	}
}

func resolveSwitchConflict(prompt *core.SwitchAction, home string, stdout, stderr io.Writer, options Options) int {
	fmt.Fprintln(stdout, prompt.ConflictText())
	fmt.Fprint(stderr, "Keep every live value: k. Take this config for all: n. Or enter the numbers to take from this config. Enter cancels: ")
	line, err := readPromptLine(options.Stdin)
	if err != nil || strings.TrimSpace(line) == "" {
		return switchCancelled(stdout)
	}
	ids := prompt.ChoiceIDs()
	choices := map[string]bool{}
	switch strings.TrimSpace(line) {
	case "k":
		for _, id := range ids {
			choices[id] = false
		}
	case "n":
		for _, id := range ids {
			choices[id] = true
		}
	default:
		selected := map[int]bool{}
		for _, part := range strings.Fields(line) {
			number := 0
			if _, scanErr := fmt.Sscan(part, &number); scanErr != nil || number < 1 || number > len(ids) {
				return switchCancelled(stdout)
			}
			selected[number] = true
		}
		for i, id := range ids {
			choices[id] = selected[i+1]
		}
	}
	text, err := core.FinishSwitch(home, prompt.Client, prompt.Name, choices)
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, text)
	return 0
}

func runSwitchMove(args []string, stdout, stderr io.Writer, home string) int {
	if len(args) != 3 || !core.KnownSwitchClient(args[0]) {
		fmt.Fprintln(stderr, "usage: acm switch mv <codex|claude|gemini|grok> <old> <new>")
		return 2
	}
	text, err := core.SwitchMove(home, args[0], args[1], args[2])
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintln(stdout, text)
	return 0
}

func runSwitchField(args []string, stdout, stderr io.Writer, home string) int {
	if len(args) != 4 || (args[1] != "add" && args[1] != "rm") {
		fmt.Fprintln(stderr, "usage: acm switch field <codex|claude|gemini|grok> <add|rm> <file> <key>")
		return 2
	}
	var err error
	notice := ""
	if args[1] == "add" {
		notice, err = core.AddSwitchField(home, args[0], args[2], args[3])
	} else {
		err = core.RemoveSwitchField(home, args[0], args[2], args[3])
	}
	if err != nil {
		return printSwitchError(stderr, err)
	}
	fmt.Fprintf(stdout, "updated %s field %s %s\n", args[0], args[2], args[3])
	if notice != "" {
		fmt.Fprintln(stdout, notice)
	}
	return 0
}

// switchCancelled ends a command whose prompt was cancelled or could not be
// answered (stdin closed or not a terminal). Nothing was changed; the exit
// code is 1 so scripts can tell it did not take effect.
func switchCancelled(stdout io.Writer) int {
	fmt.Fprintln(stdout, "Cancelled. Nothing was changed.")
	return 1
}

func requireInstalledClient(home, id string, stderr io.Writer) int {
	installed, err := core.ManagedClientInstalled(home, id)
	if err != nil {
		fmt.Fprintf(stderr, "acm: %v\n", err)
		return 1
	}
	if installed {
		return 0
	}
	fmt.Fprintf(stderr, "error: %s is not installed. Run acm client install %s\n", id, id)
	return 1
}

func switchImportUsage() string {
	return "usage: acm switch import <" + strings.Join(core.SwitchClientIDs(), "|") + "> <name> [--description <text>] [--from <dir>]"
}

func printSwitchError(stderr io.Writer, err error) int {
	var failure *core.SwitchFailure
	if ok := errorAsSwitch(err, &failure); ok {
		fmt.Fprintln(stderr, failure.Text)
		return failure.Code
	}
	fmt.Fprintf(stderr, "acm: %v\n", err)
	return 1
}

func errorAsSwitch(err error, target **core.SwitchFailure) bool {
	failure, ok := err.(*core.SwitchFailure)
	if !ok || failure == nil {
		return false
	}
	*target = failure
	return true
}

func switchUsage(home, client string) string {
	names := savedSwitchNames(home, client)
	if len(names) == 0 {
		return fmt.Sprintf("usage: acm switch %s [name|status]", client)
	}
	return fmt.Sprintf("usage: acm switch %s [%s|status]", client, strings.Join(names, "|"))
}

func savedSwitchNames(home, client string) []string {
	configs, err := core.SwitchConfigs(home, client)
	if err != nil || len(configs) == 0 {
		return nil
	}
	names := make([]string, 0, len(configs))
	for _, config := range configs {
		names = append(names, config.Name)
	}
	return names
}

func switchTerminal(options Options) bool {
	return createInputHidden(options)
}
