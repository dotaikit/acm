package core

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

var (
	Version   = "0.1.0-dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)

var ErrHelp = errors.New("help requested")
var ErrVersion = errors.New("version requested")

type CommandSpec struct {
	Name    string
	Usage   string
	Summary string
}

type Plan struct {
	Command   string
	Args      []string
	Summary   string
	NextSteps []string
	Mutates   bool
}

var commandSpecs = map[string]CommandSpec{
	"list": {
		Name:    "list",
		Usage:   "acm list [agent]",
		Summary: "List saved accounts and client status.",
	},
	"doctor": {
		Name:    "doctor",
		Usage:   "acm doctor",
		Summary: "Check ACM paths and supported agent default config paths.",
	},
	"upgrade": {
		Name:    "upgrade",
		Usage:   "acm upgrade [--check] [--pre] [--yes]",
		Summary: "Check for or install an ACM release from the selected channel.",
	},
	"client": {
		Name:    "client",
		Usage:   "acm client [list|install|update|run|env|pin|unpin|migrate]",
		Summary: "Install agent clients under ~/.acm and update those copies.",
	},
	"schema": {
		Name:    "schema",
		Usage:   "acm schema [list|update|source|import|show]",
		Summary: "Fetch and store client config schemas.",
	},
	"switch": {
		Name:    "switch",
		Usage:   "acm switch [codex|claude|gemini|grok|import|create|add|rm|show|edit|diff|apply|restore|field|mv]",
		Summary: "Overlay a saved agent account on the client directory; compare, save, or restore its fields.",
	},
}

func Specs() []CommandSpec {
	specs := make([]CommandSpec, 0, len(commandSpecs))
	for _, spec := range commandSpecs {
		specs = append(specs, spec)
	}
	sort.Slice(specs, func(i, j int) bool {
		return specs[i].Name < specs[j].Name
	})
	return specs
}

func PlanCommand(args []string) (Plan, error) {
	if len(args) == 0 {
		return Plan{}, ErrHelp
	}

	command := args[0]
	if command == "-h" || command == "--help" || command == "help" {
		return Plan{}, ErrHelp
	}
	if command == "-v" || command == "--version" || command == "version" {
		return Plan{}, ErrVersion
	}

	spec, ok := commandSpecs[command]
	if !ok {
		return Plan{}, fmt.Errorf("unknown command %q", command)
	}

	return Plan{
		Command:   command,
		Args:      append([]string(nil), args[1:]...),
		Summary:   spec.Summary,
		Mutates:   mutatesConfig(command),
		NextSteps: nextStepsFor(command),
	}, nil
}

func HelpText() string {
	var builder strings.Builder
	builder.WriteString("acm - Agent Config Manager\n\n")
	builder.WriteString("Usage:\n")
	builder.WriteString("  acm <command> [args]\n\n")
	builder.WriteString("Commands:\n")

	for _, spec := range Specs() {
		builder.WriteString(fmt.Sprintf("  %-8s %s\n", spec.Name, spec.Summary))
	}

	builder.WriteString("\nExamples:\n")
	builder.WriteString("  acm list\n")
	builder.WriteString("  acm upgrade --check\n")
	builder.WriteString("  acm switch import gemini studio\n")
	builder.WriteString("  acm switch create gemini studio\n")
	builder.WriteString("  acm switch gemini create\n")
	builder.WriteString("  acm switch codex apikey\n")
	builder.WriteString("  acm switch claude status\n")
	builder.WriteString("  acm client list\n")
	builder.WriteString("  acm client install codex\n")
	builder.WriteString("  acm client update --check\n")
	builder.WriteString("  acm switch add codex proxy --description example\n")
	builder.WriteString("  acm switch rm codex proxy\n")
	builder.WriteString("  acm switch mv codex proxy work\n")
	builder.WriteString("  acm switch diff\n")
	builder.WriteString("  acm switch field claude add settings.json env.HTTPS_PROXY\n")

	return builder.String()
}

func Usage(command string) (string, bool) {
	spec, ok := commandSpecs[command]
	if !ok {
		return "", false
	}
	return spec.Usage, true
}

func VersionText() string {
	text := "acm " + Version
	if Commit != "unknown" || BuildDate != "unknown" {
		text += " ("
		if Commit != "unknown" {
			text += "commit " + Commit
		}
		if Commit != "unknown" && BuildDate != "unknown" {
			text += ", "
		}
		if BuildDate != "unknown" {
			text += "built " + BuildDate
		}
		text += ")"
	}
	return text
}

func mutatesConfig(command string) bool {
	switch command {
	case "client", "switch", "upgrade":
		return true
	default:
		return false
	}
}

func nextStepsFor(command string) []string {
	switch command {
	case "list":
		return []string{"List saved switch accounts and the current account for each client."}
	case "doctor":
		return []string{"Check the ACM root.", "Check supported agent default config directories."}
	case "upgrade":
		return []string{"Check the saved release channel, or the pre-release channel when --pre is set.", "Download, verify, and replace the current binary when confirmed."}
	case "switch":
		return []string{"Import an existing account or create one from an API key.", "Show or edit a saved account, then overlay the fields it sets on the client directory.", "Track extra fields with acm switch field."}
	case "client":
		return []string{"Inspect installed agent clients.", "Install a missing client or update installed clients."}
	default:
		return nil
	}
}
