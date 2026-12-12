package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"acm/internal/cliout"
	"acm/internal/core"
)

func formatErrorLine(text string) string {
	text = strings.TrimSpace(publicText(text))
	text = strings.TrimPrefix(text, "acm: error: ")
	text = strings.TrimPrefix(text, "acm: ")
	text = strings.TrimPrefix(text, "error: ")
	if text == "" {
		text = "the command failed"
	}
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return "acm: error: " + text
}

func publicText(text string) string {
	return cliout.Text(core.RedactURLs(text))
}

func publicErrorText(err error) string {
	if err == nil {
		return ""
	}
	var failure *core.SwitchFailure
	if errors.As(err, &failure) && failure != nil {
		return publicText(failure.Text)
	}
	text := publicText(err.Error())
	if core.HasErrorShape(text) {
		return text
	}
	if errors.Is(err, core.ErrNPMInstall) {
		return text
	}
	if npmMissing(text) {
		return "npm was not found. Nothing was installed. Install npm, then retry"
	}
	if networkFailed(text) {
		return "the network request failed. Nothing was changed. Check the network connection, then retry, or pin a version with 'acm client pin <client> <version>'"
	}
	return text
}

func npmMissing(text string) bool {
	return strings.Contains(text, "executable file not found") && strings.Contains(text, "npm") ||
		strings.Contains(text, "npm not found") ||
		strings.Contains(text, "npm was not found")
}

func networkFailed(text string) bool {
	for _, part := range []string{
		"network request failed",
		"network is unreachable",
		"no such host",
		"dial tcp",
		"i/o timeout",
		"connection refused",
		"context deadline exceeded",
		"Client.Timeout exceeded",
		"Temporary failure in name resolution",
	} {
		if strings.Contains(text, part) {
			return true
		}
	}
	return false
}

func printCLIError(stderr io.Writer, err error) int {
	var failure *core.SwitchFailure
	if errors.As(err, &failure) && failure != nil {
		text := strings.TrimSpace(failure.Text)
		code := failure.Code
		if code != 1 && code != 2 {
			code = 1
		}
		fmt.Fprintln(stderr, formatErrorLine(text))
		return code
	}
	parts := unwrapJoined(err)
	if len(parts) <= 1 {
		parts = []error{err}
	}
	for _, part := range parts {
		fmt.Fprintln(stderr, formatErrorLine(shapedErrorText(publicErrorText(part))))
	}
	return 1
}

// shapedErrorText wraps a plain error (an I/O error, for example) that does
// not say whether anything changed or what to do next. acm stops at the
// first such error, so the files it had not reached are as they were.
func shapedErrorText(text string) string {
	if core.HasErrorShape(text) {
		return text
	}
	return core.JoinSentences(text, "Files acm had not reached were not changed", "Fix the cause, then retry; run 'acm config status' to see the result")
}

func unwrapJoined(err error) []error {
	type joined interface{ Unwrap() []error }
	group, ok := err.(joined)
	if !ok || group == nil {
		return nil
	}
	return group.Unwrap()
}

func explainClientInstall(err error, result core.ClientUpdate) error {
	var cause string
	var registryErr *core.NPMRegistryError
	switch {
	case errors.Is(err, core.ErrNPMInstall) && errors.Is(err, context.DeadlineExceeded):
		cause = "npm install timed out"
	case errors.As(err, &registryErr):
		cause = "could not reach the npm registry"
		if registryErr.Timeout {
			cause = "the request to the npm registry timed out"
		}
	default:
		return explainClientExec(err, "install "+result.Client)
	}
	state := "Nothing was installed"
	if result.Current != "" {
		state = "The active version was kept"
	}
	return errors.New(core.JoinSentences(cause, state, "Check npm's registry setting and network connection, then retry the install"))
}

func explainClientExec(err error, action string) error {
	if err == nil {
		return nil
	}
	parts := unwrapJoined(err)
	if len(parts) == 0 {
		parts = []error{err}
	}
	var out []error
	for _, part := range parts {
		text := part.Error()
		switch {
		case core.HasErrorShape(text):
			out = append(out, part)
		case errors.Is(part, core.ErrNoClientVersionChecked):
			out = append(out, errors.New(text+". Managed versions were kept. Check the npm registry connection, then retry 'acm client "+action+"'"))
		case errors.Is(part, core.ErrNoInstalledClientToCheck):
			out = append(out, errors.New(text+". Managed versions were kept. Run 'acm client list' or 'acm client install <client>'"))
		case errors.Is(part, core.ErrNPMInstall):
			out = append(out, fmt.Errorf("%w. The active version was kept. Check npm, then retry 'acm client %s'", part, action))
		case errors.Is(part, core.ErrClientUpdateChanged):
			out = append(out, fmt.Errorf("%w. The active version was kept. Retry 'acm client %s'", part, action))
		case npmMissing(text):
			out = append(out, fmt.Errorf("npm was not found while trying to %s. Nothing was installed. Install npm, then retry", action))
		case networkFailed(text):
			out = append(out, fmt.Errorf("the network request failed while trying to %s. Nothing was installed. Check the network connection, then retry, or pin a version with 'acm client pin <client> <version>'", action))
		default:
			out = append(out, fmt.Errorf("%w. The active version was kept. Check the cause and retry 'acm client %s'. Run 'acm client list' for the active version", part, action))
		}
	}
	return errors.Join(out...)
}

func writeUsageError(stderr io.Writer, node *cmdNode, what string) {
	fmt.Fprintln(stderr, formatErrorLine(what))
	if node == nil {
		fmt.Fprintln(stderr, "Usage: acm <command>")
		fmt.Fprintln(stderr, "Run 'acm help' for details.")
		return
	}
	fmt.Fprintln(stderr, "Usage: "+node.usageLine())
	fmt.Fprintf(stderr, "Run '%s' for details.\n", node.helpInvocation())
}

func unknownClientLine(name string) string {
	return publicText(fmt.Sprintf("acm: error: unknown client %q. Nothing was changed. Use codex, claude, gemini, or grok.", name))
}

func needHome(options Options, stderr io.Writer) (string, int) {
	home := homeDir(options)
	if home == "" {
		fmt.Fprintln(stderr, formatErrorLine("the home directory is unavailable. Nothing was changed. Set HOME, then retry"))
		return "", 1
	}
	return home, 0
}
