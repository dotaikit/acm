package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"acm/internal/core"
)

type Options struct {
	Home       string
	Env        []string
	Getenv     func(string) string
	Stdin      io.Reader
	IsTerminal func() bool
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
		case "doctor":
			return runDoctor(args[1:], stdout, stderr, options)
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
		return 2
	}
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
