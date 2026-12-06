package cli

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"

	"acm/internal/core"
)

func runSchema(args []string, stdout, stderr io.Writer, options Options) int {
	home := homeDir(options)
	if home == "" {
		fmt.Fprintln(stderr, "acm: home directory is unavailable")
		return 1
	}
	runtime := schemaRuntime(options)
	if len(args) == 0 || args[0] == "list" {
		text, err := core.SchemaList(home)
		if err != nil {
			fmt.Fprintf(stderr, "acm: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, text)
		return 0
	}
	switch args[0] {
	case "show":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: acm schema show <codex|claude|gemini|grok>")
			return 2
		}
		text, err := core.SchemaShow(home, args[1])
		if err != nil {
			fmt.Fprintf(stderr, "acm: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, text)
		return 0
	case "update":
		if len(args) > 2 {
			fmt.Fprintln(stderr, "usage: acm schema update [<id>]")
			return 2
		}
		id := ""
		if len(args) == 2 {
			id = args[1]
		}
		text, err := core.SchemaUpdate(home, id, runtime)
		if text != "" {
			fmt.Fprintln(stdout, text)
		}
		if err != nil {
			fmt.Fprintf(stderr, "acm: %v\n", err)
			return 1
		}
		return 0
	case "source":
		if len(args) < 4 {
			fmt.Fprintln(stderr, "usage: acm schema source <id> --url <url> | --command <command>")
			return 2
		}
		kind, location := "", ""
		for i := 2; i < len(args); i++ {
			switch args[i] {
			case "--url":
				kind = "url"
				i++
				if i >= len(args) {
					fmt.Fprintln(stderr, "usage: acm schema source <id> --url <url>")
					return 2
				}
				location = args[i]
			case "--command":
				kind = "command"
				i++
				if i >= len(args) {
					fmt.Fprintln(stderr, "usage: acm schema source <id> --command <command>")
					return 2
				}
				location = args[i]
			default:
				fmt.Fprintln(stderr, "usage: acm schema source <id> --url <url> | --command <command>")
				return 2
			}
		}
		if err := core.SchemaSetSource(home, args[1], kind, location); err != nil {
			return printSwitchError(stderr, err)
		}
		fmt.Fprintf(stdout, "source %s %s\n", args[1], kind)
		return 0
	case "import":
		if len(args) < 4 || args[2] != "--file" {
			fmt.Fprintln(stderr, "usage: acm schema import <id> --file <path>")
			return 2
		}
		data, err := os.ReadFile(args[3])
		if err != nil {
			fmt.Fprintf(stderr, "acm: %v\n", err)
			return 1
		}
		version := ""
		if len(args) == 6 && args[4] == "--version" {
			version = args[5]
		}
		text, err := core.SchemaImport(home, args[1], version, data)
		if err != nil {
			return printSwitchError(stderr, err)
		}
		fmt.Fprintln(stdout, text)
		return 0
	default:
		fmt.Fprintln(stderr, "usage: acm schema [list|update|source|import|show]")
		return 2
	}
}

func schemaRuntime(options Options) core.SchemaRuntime {
	if options.Schema.Get != nil || options.Schema.Command != nil {
		return options.Schema
	}
	return core.SchemaRuntime{
		Get: func(url string) ([]byte, string, error) {
			response, err := http.Get(url)
			if err != nil {
				return nil, "", err
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				return nil, "", err
			}
			if response.StatusCode != http.StatusOK {
				return nil, "", fmt.Errorf("GET %s returned %s", url, response.Status)
			}
			return body, response.Header.Get("ETag"), nil
		},
		Command: func(line string) (string, error) {
			command := exec.Command("sh", "-c", line)
			out, err := command.Output()
			return string(out), err
		},
	}
}
