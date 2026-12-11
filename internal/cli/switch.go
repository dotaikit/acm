package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"acm/internal/cliout"
	"acm/internal/core"
)

// useChoice answers a prompt from flags. Zero values leave the prompt.
type useChoice struct {
	save       bool
	discard    bool
	keepLive   bool
	takeConfig bool
}

func (choice useChoice) fromCall(call *parsed) useChoice {
	if call == nil {
		return choice
	}
	choice.save = call.boolFlag("save")
	choice.discard = call.boolFlag("discard")
	choice.keepLive = call.boolFlag("keep-live")
	choice.takeConfig = call.boolFlag("take-config")
	return choice
}

type createProvided struct {
	description bool
	endpoint    bool
	model       bool
}

func createConfig(home string, call *parsed, stdout, stderr io.Writer, options Options) int {
	client, name := call.arg(0), call.arg(1)
	if code := requireInstalledClient(home, client, stderr); code != 0 {
		return code
	}
	interactive := canPrompt(options, stderr)
	if name == "" && !interactive {
		writeUsageError(stderr, call.node, "missing <name>")
		return 2
	}
	if !call.boolFlag("api-key-stdin") && !interactive {
		return needAnswer(stderr, "the API key needs an answer", "--api-key-stdin")
	}
	if name == "" {
		fmt.Fprint(stderr, "Name: ")
		line, err := readPromptLine(options.Stdin)
		if err != nil {
			return cancelled(stderr)
		}
		name = strings.TrimSpace(line)
		if name == "" {
			return cancelled(stderr)
		}
		if core.ValidateScopedName("config", name) != nil {
			fmt.Fprintln(stderr, formatErrorLine(core.InvalidConfigNameText(name)))
			return 2
		}
	}
	endpoint, providedEndpoint, code := readEndpoint(options, stderr, call)
	if code != 0 {
		return code
	}
	description, providedDescription := call.flag("description")
	model, providedModel := call.flag("model")
	if interactive {
		provided := createProvided{description: providedDescription, endpoint: providedEndpoint, model: providedModel}
		description, endpoint, model, code = promptCreateFields(client, description, endpoint, model, provided, options, stderr)
		if code != 0 {
			return code
		}
	}
	apiKey, code := readAPIKey(options, stderr, interactive)
	if code != 0 {
		return code
	}
	text, err := core.SwitchCreate(home, client, name, description, endpoint, model, apiKey)
	if err != nil {
		return printCLIError(stderr, err)
	}
	printResult(stdout, stderr, text)
	return 0
}

// readAPIKey reads one line. On a terminal the label goes to stderr and echo
// is off; from a pipe the caller has already required --api-key-stdin.
func readAPIKey(options Options, stderr io.Writer, interactive bool) (string, int) {
	if interactive {
		fmt.Fprint(stderr, "API key: ")
	}
	key, err := core.ReadSecretLine(options.Stdin)
	if interactive {
		fmt.Fprintln(stderr)
	}
	if err != nil {
		fmt.Fprintln(stderr, formatErrorLine("could not read the API key. Nothing was changed. Run again and give the key on one line"))
		return "", 1
	}
	return key, 0
}

const maxEndpointBytes = 64 << 10

func readEndpoint(options Options, stderr io.Writer, call *parsed) (string, bool, int) {
	var endpoint string
	var err error
	flag := "endpoint"
	if path, ok := call.flag("endpoint-file"); ok {
		flag = "endpoint-file"
		file, openErr := os.Open(path)
		if openErr != nil {
			return "", true, printCLIError(stderr, fmt.Errorf("--%s: %w", flag, openErr))
		}
		defer file.Close()
		var data []byte
		data, err = io.ReadAll(io.LimitReader(file, maxEndpointBytes+3))
		endpoint = strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	} else if call.boolFlag("endpoint-stdin") {
		flag = "endpoint-stdin"
		endpoint, err = readEndpointLine(options.Stdin, stderr, canPrompt(options, stderr))
	} else {
		var ok bool
		endpoint, ok = call.flag(flag)
		if !ok {
			return "", false, 0
		}
	}
	if err != nil || len(endpoint) > maxEndpointBytes || strings.ContainsAny(endpoint, "\r\n\x00") {
		fmt.Fprintln(stderr, formatErrorLine(fmt.Sprintf("could not read the endpoint from --%s. Nothing was changed. Give the endpoint on one line (up to 64 KiB)", flag)))
		return "", true, 1
	}
	if err := core.ValidateSwitchEndpoint(endpoint, call.node.name == "edit"); err != nil {
		fmt.Fprintln(stderr, formatErrorLine(fmt.Sprintf("%s. Nothing was changed. Supply a valid URL using --%s", err, flag)))
		return "", true, 1
	}
	return strings.TrimSpace(endpoint), true, 0
}

func readEndpointLine(input io.Reader, stderr io.Writer, prompt bool) (string, error) {
	if prompt {
		fmt.Fprint(stderr, "Endpoint: ")
		defer fmt.Fprintln(stderr)
	}
	if file, ok := input.(*os.File); ok && isTerminalFile(file) {
		if !core.SecretInputHidden(file) {
			return "", fmt.Errorf("could not disable terminal echo")
		}
		return core.ReadSecretLine(file)
	}
	// Leave the next line available for --api-key-stdin or another prompt.
	return readPromptLine(io.LimitReader(input, maxEndpointBytes+2))
}

func editConfig(home, client, name string, edit core.SwitchEdit, readKey bool, choice useChoice, stdout, stderr io.Writer, options Options) int {
	if readKey {
		key, code := readAPIKey(options, stderr, canPrompt(options, stderr))
		if code != 0 {
			return code
		}
		edit.APIKey = &key
	}
	text, err := core.ApplySwitchEdit(home, client, name, edit)
	prompt, prompted := core.IsSwitchPrompt(err)
	if prompted && prompt.Kind == "edit" {
		take, code := chooseConflict(prompt, choice, stderr, options)
		if code != 0 {
			return code
		}
		if !take {
			fmt.Fprintln(stderr, "Kept the live values. This edit did not apply.")
			return 1
		}
		text, err = core.ApplySwitchEditAdopt(home, client, name, edit)
	}
	if err != nil {
		return printCLIError(stderr, err)
	}
	printResult(stdout, stderr, text)
	return 0
}

// chooseConflict shows the differing values and returns true to take the
// new values, false to keep the live ones. A non-zero code ends the command.
func chooseConflict(prompt *core.SwitchAction, choice useChoice, stderr io.Writer, options Options) (bool, int) {
	switch {
	case choice.keepLive:
		return false, 0
	case choice.takeConfig:
		return true, 0
	}
	if !canPrompt(options, stderr) {
		return false, needAnswer(stderr, "the live values differ from the config and need an answer", "--keep-live or --take-config")
	}
	fmt.Fprintln(stderr, prompt.ConflictText())
	switch ask(options, stderr, "Keep the live values, or take the config values? Taking them overwrites the live values.", "k/t/C") {
	case "k":
		return false, 0
	case "t":
		return true, 0
	default:
		return false, cancelled(stderr)
	}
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
		description, err = promptCreateLine(options.Stdin, stderr, "Description: ")
	}
	if err == nil && askEndpoint {
		endpoint, err = readEndpointLine(options.Stdin, stderr, true)
	}
	if err == nil && askModel {
		model, err = promptCreateLine(options.Stdin, stderr, "Model: ")
	}
	if err != nil {
		return "", "", "", cancelled(stderr)
	}
	if client == "grok" && strings.TrimSpace(model) == "" {
		fmt.Fprintln(stderr, formatErrorLine("creating a grok config needs a model. Nothing was changed. Run again with --model <name>"))
		return "", "", "", 1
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

// pickConfig shows the saved configs on stderr and switches to the chosen
// one. It runs only on a terminal.
func pickConfig(home, client string, stdout, stderr io.Writer, options Options, choice useChoice) int {
	configs, err := core.SwitchConfigs(home, client)
	if err != nil {
		return printCLIError(stderr, err)
	}
	if len(configs) == 0 {
		fmt.Fprintln(stderr, formatErrorLine(fmt.Sprintf("no %s config is saved. Nothing was changed. Run 'acm config import %s <name>' or 'acm config create %s'", client, client, client)))
		return 1
	}
	status, err := core.SwitchStatusOf(home, client)
	if err != nil {
		return printCLIError(stderr, err)
	}
	fmt.Fprintf(stderr, "current config: %s\n\n", publicText(status.Word()))
	numbers := make([]string, 0, len(configs))
	var rows [][]string
	for i, config := range configs {
		numbers = append(numbers, strconv.Itoa(i+1))
		rows = append(rows, []string{fmt.Sprintf("  %d)", i+1), config.Name, core.RedactURLs(config.Description)})
	}
	cliout.Rows(stderr, rows, nil)
	fmt.Fprintln(stderr)
	answer := ask(options, stderr, "Switch to which config? Enter cancels.", strings.Join(numbers, "/"))
	index, convErr := strconv.Atoi(answer)
	if convErr != nil || index < 1 || index > len(configs) {
		return cancelled(stderr)
	}
	text, err := core.ApplySwitch(home, client, configs[index-1].Name)
	return finishSwitchCommand(text, err, home, stdout, stderr, options, choice)
}

func showConfigDiff(home, client string, stdout, stderr io.Writer) int {
	text, err := readConfigDiff(home, client, stderr)
	if err != nil {
		return printCLIError(stderr, err)
	}
	fmt.Fprintln(stdout, text)
	return 0
}

func readConfigDiff(home, client string, stderr io.Writer) (string, error) {
	text, config, base, err := core.ReadSwitchDiffCounts(home, client)
	if err != nil {
		return "", err
	}
	if config+base == 0 {
		return "No unsaved changes.", nil
	}
	body, notes, hasNotes := strings.Cut(text, "\nnote: ")
	if hasNotes {
		for _, note := range strings.Split(notes, "\nnote: ") {
			fmt.Fprintln(stderr, "acm: warning: "+publicText(note))
		}
	}
	return body, nil
}

// saveConfig writes unsaved edits into the config, the base, or both. target
// is "config", "base", "all", or "" to ask.
func saveConfig(home, client, target string, assumeYes bool, stdout, stderr io.Writer, options Options) int {
	text, trackedCount, untrackedCount, err := core.SwitchDiffCounts(home, client, "")
	if err != nil {
		return printCLIError(stderr, err)
	}
	if trackedCount+untrackedCount == 0 || target == "config" && trackedCount == 0 || target == "base" && untrackedCount == 0 {
		fmt.Fprintln(stdout, core.NoSaveResult(trackedCount, untrackedCount))
		return 0
	}
	status, err := core.SwitchStatusOf(home, client)
	if err != nil {
		return printCLIError(stderr, err)
	}
	where := map[string]string{
		"config": client + "/" + status.Name,
		"base":   "the base",
		"all":    client + "/" + status.Name + " and the base",
	}
	interactive := canPrompt(options, stderr)
	switch {
	case target == "":
		if !interactive {
			return needAnswer(stderr, "saving needs a target", "--to config, --to base, or --to all")
		}
		fmt.Fprintln(stderr, text)
		var code int
		if target, code = chooseSaveTarget(trackedCount, untrackedCount, where, stderr, options); code != 0 {
			return code
		}
	case !assumeYes:
		if !interactive {
			return needAnswer(stderr, "saving needs confirmation", "--yes")
		}
		fmt.Fprintln(stderr, text)
		if !confirm(options, stderr, "Save these changes into "+where[target]+"?") {
			return cancelled(stderr)
		}
	}
	tracked := target == "config" || target == "all"
	untracked := target == "base" || target == "all"
	saved, err := core.SaveSwitch(home, client, "", tracked, untracked)
	if err != nil {
		return printCLIError(stderr, err)
	}
	printResult(stdout, stderr, saved)
	return 0
}

// chooseSaveTarget asks where to save on a terminal. When only one kind of
// change is pending, the target is implied and the question is [y/N].
func chooseSaveTarget(trackedCount, untrackedCount int, where map[string]string, stderr io.Writer, options Options) (string, int) {
	if trackedCount > 0 && untrackedCount > 0 {
		switch ask(options, stderr, fmt.Sprintf("Save into %s (c), the base (b), or both (a)?", where["config"]), "c/b/a/N") {
		case "c":
			return "config", 0
		case "b":
			return "base", 0
		case "a":
			return "all", 0
		default:
			return "", cancelled(stderr)
		}
	}
	target := "base"
	if trackedCount > 0 {
		target = "config"
	}
	if !confirm(options, stderr, "Save these changes into "+where[target]+"?") {
		return "", cancelled(stderr)
	}
	return target, 0
}

// discardConfig puts the live files back to the last written values.
func discardConfig(home, client string, assumeYes bool, stdout, stderr io.Writer, options Options) int {
	review, err := core.PrepareRestore(home, client)
	if err != nil {
		return printCLIError(stderr, err)
	}
	if review.Preview == "Nothing to discard." {
		fmt.Fprintln(stdout, review.Preview)
		return 0
	}
	if !assumeYes {
		if !canPrompt(options, stderr) {
			return needAnswer(stderr, "discarding needs confirmation", "--yes")
		}
		fmt.Fprintln(stderr, review.Preview)
		if !confirm(options, stderr, "Discard these changes?") {
			return cancelled(stderr)
		}
	}
	text, err := review.Apply()
	if err != nil {
		return printCLIError(stderr, err)
	}
	printResult(stdout, stderr, text)
	return 0
}

// removeConfig moves a config to the backups. Removing the current config
// rewrites the live files, so it asks first, after checking that there are
// no unsaved changes the removal would refuse.
func removeConfig(home, client, name string, assumeYes bool, stdout, stderr io.Writer, options Options) int {
	at := time.Now()
	review, err := core.PrepareSwitchRemoval(home, client, name, at)
	if err != nil {
		return printCLIError(stderr, err)
	}
	if review.Preview != "" {
		if !assumeYes {
			if !canPrompt(options, stderr) {
				return needAnswer(stderr, fmt.Sprintf("removing the current config %s/%s rewrites the live files and needs confirmation", client, name), "--yes")
			}
			cliout.Record(stderr, [2]string{"live files", "back to the base"}, [2]string{"backup", review.Preview})
			question := fmt.Sprintf("Remove the current config %s/%s?", client, name)
			if !confirm(options, stderr, question) {
				return cancelled(stderr)
			}
		}
	}
	text, err := review.Apply()
	if err != nil {
		return printCLIError(stderr, err)
	}
	printResult(stdout, stderr, text)
	return 0
}

// finishSwitchCommand prints a switch result, or answers the prompt core
// returned and carries the switch on.
func finishSwitchCommand(text string, err error, home string, stdout, stderr io.Writer, options Options, choice useChoice) int {
	prompt, ok := core.IsSwitchPrompt(err)
	if !ok {
		if err != nil {
			return printCLIError(stderr, err)
		}
		printResult(stdout, stderr, text)
		return 0
	}
	if prompt.Kind == "edit" {
		return finishConflict(prompt, home, stdout, stderr, options, choice)
	}
	// The current config has unsaved edits: save or discard them first.
	save, code := chooseSaveOrDiscard(prompt, home, stderr, options, choice)
	if code != 0 {
		return code
	}
	var result string
	if save {
		result, err = core.SaveSwitch(home, prompt.Client, prompt.Name, true, true)
	} else {
		result, err = core.RestoreSwitch(home, prompt.Client, prompt.Name)
	}
	if err != nil {
		return printCLIError(stderr, err)
	}
	if prompt.Target == "" || prompt.Target == prompt.Name {
		printResult(stdout, stderr, result)
		return 0
	}
	printResult(stderr, stderr, result)
	text, err = core.ApplySwitch(home, prompt.Client, prompt.Target)
	return finishSwitchCommand(text, err, home, stdout, stderr, options, choice)
}

// finishConflict answers a conflict between live values and the config.
func finishConflict(prompt *core.SwitchAction, home string, stdout, stderr io.Writer, options Options, choice useChoice) int {
	take, code := chooseConflict(prompt, choice, stderr, options)
	if code != 0 {
		return code
	}
	if !take {
		fmt.Fprintln(stderr, "Kept the live values. The switch did not apply.")
		return 1
	}
	choices := map[string]bool{}
	for _, id := range prompt.ChoiceIDs() {
		choices[id] = true
	}
	text, err := core.FinishSwitch(home, prompt.Client, prompt.Name, choices)
	if err != nil {
		return printCLIError(stderr, err)
	}
	printResult(stdout, stderr, text)
	return 0
}

// chooseSaveOrDiscard answers the unsaved-edits question from the flags or
// on a terminal. It returns true to save, false to discard.
func chooseSaveOrDiscard(prompt *core.SwitchAction, home string, stderr io.Writer, options Options, choice useChoice) (bool, int) {
	if choice.save || choice.discard {
		return choice.save, 0
	}
	if !canPrompt(options, stderr) {
		return false, needAnswer(stderr, fmt.Sprintf("%s/%s has unsaved changes that need an answer", prompt.Client, prompt.Name), "--save or --discard")
	}
	diff, err := core.SwitchDiff(home, prompt.Client, prompt.Name)
	if err != nil {
		return false, printCLIError(stderr, err)
	}
	fmt.Fprintf(stderr, "%s/%s has unsaved changes.\n%s\n", prompt.Client, prompt.Name, diff)
	for _, warning := range prompt.SaveWarnings {
		fmt.Fprintln(stderr, warning)
	}
	fmt.Fprintf(stderr, "Save writes them into %s/%s and the base. Discard puts the live files back.\n", prompt.Client, prompt.Name)
	switch ask(options, stderr, "Save, discard, or cancel?", "s/d/C") {
	case "s":
		return true, 0
	case "d":
		return false, 0
	default:
		return false, cancelled(stderr)
	}
}

// printResult prints command results and routes notices to stderr.
func printResult(stdout, stderr io.Writer, text string) {
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(line, "backed up: "):
			fmt.Fprintln(stderr, "acm: note: backed up to "+publicText(strings.TrimPrefix(line, "backed up: ")))
		case strings.HasPrefix(line, "Run '"), strings.HasPrefix(line, "Restart "):
			fmt.Fprintln(stderr, "acm: hint: "+publicText(line))
		case strings.HasPrefix(line, "Note:"):
			fmt.Fprintln(stderr, "acm: note: "+publicText(strings.TrimSpace(strings.TrimPrefix(line, "Note:"))))
		case strings.HasPrefix(line, "Warning:"):
			fmt.Fprintln(stderr, "acm: warning: "+publicText(strings.TrimSpace(strings.TrimPrefix(line, "Warning:"))))
		case line != "":
			printOutcome(stdout, line)
		}
	}
}

func printOutcome(out io.Writer, text string) {
	text = strings.TrimSpace(publicText(text))
	if text == "" {
		return
	}
	first, size := utf8.DecodeRuneInString(text)
	line := string(unicode.ToUpper(first)) + text[size:]
	fmt.Fprintln(out, strings.TrimSuffix(line, ".")+".")
}

func requireInstalledClient(home, id string, stderr io.Writer) int {
	installed, err := core.ManagedClientInstalled(home, id)
	if err != nil {
		return printCLIError(stderr, err)
	}
	if installed {
		return 0
	}
	fmt.Fprintln(stderr, formatErrorLine(fmt.Sprintf("%s is not installed. Nothing was changed. Run 'acm client install %s'", id, id)))
	return 1
}
