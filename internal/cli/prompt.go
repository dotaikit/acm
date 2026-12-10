package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Prompts follow one style: a question that says what will change, then
// "[a/b/C]" with the safe default capitalised. Enter and "n" always cancel.
// acm asks only when stdin and stderr are terminals; otherwise the answer
// must come from a flag, and a missing answer exits 2 naming that flag.
// Prompts, menus, and the cancellation line go to stderr.

const cancelledLine = "Cancelled. Nothing was changed."
const cancelledStatus = -1

// canPrompt reports whether stdin and stderr are both terminals.
func canPrompt(options Options, stderr io.Writer) bool {
	if options.IsTerminal != nil {
		return options.IsTerminal()
	}
	in, ok := options.Stdin.(*os.File)
	if !ok || !isTerminalFile(in) {
		return false
	}
	out, ok := stderr.(*os.File)
	return ok && isTerminalFile(out)
}

// ask prints the question on stderr and returns the answer, lower case and
// trimmed. A read error or end of input is an empty answer, which cancels.
func ask(options Options, stderr io.Writer, question, choices string) string {
	fmt.Fprintf(stderr, "%s [%s] ", publicText(question), choices)
	line, err := readPromptLine(options.Stdin)
	if err != nil {
		fmt.Fprintln(stderr)
		return ""
	}
	return strings.ToLower(strings.TrimSpace(line))
}

// confirm asks a yes/no question whose default is no.
func confirm(options Options, stderr io.Writer, question string) bool {
	answer := ask(options, stderr, question, "y/N")
	return answer == "y" || answer == "yes"
}

// needAnswer ends a command that would have asked, but cannot: there is no
// terminal and no flag gave the answer.
func needAnswer(stderr io.Writer, what, flags string) int {
	fmt.Fprintln(stderr, formatErrorLine(fmt.Sprintf("%s. Nothing was changed. Run again on a terminal or with %s", what, flags)))
	return 2
}

// cancelled ends a command whose prompt was cancelled. Nothing was changed;
// the exit code is 1 so scripts can tell it did not take effect.
func cancelled(stderr io.Writer) int {
	fmt.Fprintln(stderr, cancelledLine)
	return cancelledStatus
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
