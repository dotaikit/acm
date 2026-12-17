package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"acm/internal/cliout"
	"unicode"
	"unicode/utf8"

	"acm/internal/core"
)

type completionCandidate struct {
	name, description string
}

type completionResult struct {
	candidates []completionCandidate
	files      bool
}

func runComplete(stdout, _ io.Writer, options Options, call *parsed) int {
	result := completeWords(call.rest, options)
	for _, candidate := range result.candidates {
		if cliout.Text(candidate.name) != candidate.name {
			continue
		}
		if candidate.name == ":0" || candidate.name == ":4" {
			candidate.description = "Name"
		}
		if candidate.description == "" {
			fmt.Fprintln(stdout, candidate.name)
		} else {
			fmt.Fprintf(stdout, "%s\t%s\n", candidate.name, candidate.description)
		}
	}
	// Cobra directives: 0 allows native file completion, 4 suppresses it.
	if result.files {
		fmt.Fprintln(stdout, ":0")
	} else {
		fmt.Fprintln(stdout, ":4")
	}
	return 0
}

func completeWords(words []string, options Options) completionResult {
	current := ""
	if len(words) > 0 {
		current = words[len(words)-1]
		words = words[:len(words)-1]
	}
	node := commands()
	// A flag already used also rules out every other member of its group.
	unavailable := map[string]bool{}
	var positionals []string
	var pending *flagSpec
	helpPath := false
	base := false
	for i, word := range words {
		switch {
		case word == "--":
			return completionResult{}
		case pending != nil:
			pending = nil
		case helpPath:
			node = node.child(word)
			if node == nil || node.hidden {
				return completionResult{}
			}
		case word == "help" && node == commands() && len(unavailable) == 0 && len(positionals) == 0:
			helpPath = true
		case word == "--help" || word == "-h":
			if node == commands() {
				helpPath = true
			} else {
				unavailable["help"] = true
			}
		case isFlagToken(word):
			if flag, _, assigned := splitFlag(node, word); flag != nil {
				group := node.groupFor(flag.name)
				if flag.value != "" && !assigned {
					if group != nil && unavailable[flag.name] && i == len(words)-1 {
						return completionResult{}
					}
					pending = flag
				}
				if flag.name == "base" {
					base = true
				}
				if !flag.repeat {
					unavailable[flag.name] = true
				}
				if group != nil {
					for _, name := range group.names {
						unavailable[name] = true
					}
				}
			}
		default:
			if child := node.child(word); child != nil && len(positionals) == 0 && len(unavailable) == 0 {
				if child.hidden {
					return completionResult{}
				}
				node = child
			} else {
				positionals = append(positionals, word)
			}
		}
	}
	if current == "--" {
		return completionResult{}
	}
	if helpPath {
		return completionMatches(childCompletions(node), current)
	}
	if pending != nil {
		return completeFlagValue(pending, current, "")
	}
	if node.commandPath() == "acm config show" && len(positionals) > 1 {
		unavailable["base"] = true
	}
	if strings.HasPrefix(current, "-") {
		if flag, value, assigned := splitFlag(node, current); assigned && flag != nil && flag.value != "" {
			if unavailable[flag.name] {
				return completionResult{}
			}
			return completeFlagValue(flag, value, current[:len(current)-len(value)])
		}
		return completionMatches(flagCompletions(node, unavailable), current)
	}

	if len(positionals) == 0 && len(unavailable) == 0 && len(node.children) > 0 {
		return completionMatches(childCompletions(node), current)
	}
	if base && len(positionals) == 1 {
		return completionMatches(flagCompletions(node, unavailable), current)
	}
	candidates := positionalCompletions(options, node, positionals)
	if len(candidates) == 0 {
		candidates = flagCompletions(node, unavailable)
	}
	return completionMatches(candidates, current)
}

func childCompletions(node *cmdNode) []completionCandidate {
	var candidates []completionCandidate
	for _, child := range node.children {
		if !child.hidden {
			candidates = append(candidates, completionCandidate{child.name, child.summary})
		}
	}
	return candidates
}

func flagCompletions(node *cmdNode, unavailable map[string]bool) []completionCandidate {
	var candidates []completionCandidate
	for _, flag := range node.flags {
		if unavailable[flag.name] {
			continue
		}
		candidates = append(candidates, completionCandidate{"--" + flag.name, flag.help})
		if flag.alias != "" {
			candidates = append(candidates, completionCandidate{"-" + flag.alias, flag.help})
		}
	}
	if !unavailable["help"] {
		candidates = append(candidates, completionCandidate{"--help", helpDescription}, completionCandidate{"-h", helpDescription})
	}
	if node == commands() {
		candidates = append(candidates, completionCandidate{"--version", node.child("version").summary}, completionCandidate{"-v", node.child("version").summary})
	}
	return candidates
}

func completeFlagValue(flag *flagSpec, value, prefix string) completionResult {
	switch {
	case flag.value == "path" || flag.value == "dir":
		return completionResult{files: true}
	case strings.Contains(flag.value, "|"):
		result := completionMatches(namedCompletions(strings.Split(flag.value, "|")), value)
		for i := range result.candidates {
			result.candidates[i].name = prefix + result.candidates[i].name
		}
		return result
	default:
		return completionResult{}
	}
}

func positionalCompletions(options Options, node *cmdNode, args []string) []completionCandidate {
	index := len(args)
	if index >= len(node.positionals) {
		return nil
	}
	switch name := node.positionals[index].name; {
	case name == "client":
		return namedCompletions(core.SwitchClientIDs())
	case name == "shell":
		return namedCompletions(completionShells[:])
	case strings.Contains(name, "|"):
		return namedCompletions(strings.Split(name, "|"))
	}
	if index == 0 || !core.KnownSwitchClient(args[0]) {
		return nil
	}
	client := args[0]
	switch strings.Join(node.path, " ") {
	case "config field add":
		if index == 1 {
			return namedCompletions(core.SwitchConfigFiles(client))
		}
	case "config field remove":
		return readCompletions(options, func(home string) ([]string, error) {
			fields, err := core.CompletionCustomFields(home, client)
			var names []string
			for _, field := range fields {
				if index == 1 {
					names = append(names, field.File)
				} else if field.File == args[1] {
					names = append(names, field.Key)
				}
			}
			return names, err
		})
	case "client pin":
		return readCompletions(options, func(home string) ([]string, error) {
			return core.CompletionVersions(home, client)
		})
	case "config use", "config show", "config edit", "config rename", "config remove", "config import", "config export", "config diff":
		if index == 1 || node.name == "diff" {
			return readCompletions(options, func(home string) ([]string, error) {
				return core.CompletionConfigNames(home, client)
			})
		}
	}
	return nil
}

func readCompletions(options Options, read func(home string) ([]string, error)) []completionCandidate {
	home := homeDir(options)
	if home == "" {
		return nil
	}
	// A filesystem call can block even on a read-only operation. The buffered
	// result lets the CLI exit at the deadline and a late reader return.
	result := make(chan []string, 1)
	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()
	go func() {
		if options.completionRead != nil {
			options.completionRead()
		}
		names, err := read(home)
		if err != nil {
			names = nil
		}
		result <- names
	}()
	select {
	case names := <-result:
		return namedCompletions(names)
	case <-timer.C:
		return nil
	}
}

func namedCompletions(names []string) []completionCandidate {
	var candidates []completionCandidate
	for _, name := range names {
		candidates = append(candidates, completionCandidate{name: name})
	}
	return candidates
}

func completionMatches(candidates []completionCandidate, prefix string) completionResult {
	var result completionResult
	seen := map[string]bool{}
	for _, candidate := range candidates {
		name := candidate.name
		if name == "" || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) ||
			!strings.HasPrefix(name, prefix) || seen[name] {
			continue
		}
		seen[name] = true
		result.candidates = append(result.candidates, candidate)
	}
	return result
}
