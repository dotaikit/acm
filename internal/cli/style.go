package cli

import (
	"io"
	"os"
)

const (
	ansiReset = "\x1b[0m"
	ansiBold  = "\x1b[1m"
	ansiDim   = "\x1b[2m"
	ansiGreen = "\x1b[32m"
	ansiCyan  = "\x1b[36m"
	ansiAmber = "\x1b[33m"
)

type outputStyle struct {
	color bool
}

func styleFor(options Options, stdout io.Writer) outputStyle {
	if value := options.Getenv("NO_COLOR"); value != "" {
		return outputStyle{}
	}
	if options.StdoutTerminal != nil {
		return outputStyle{color: options.StdoutTerminal()}
	}
	file, ok := stdout.(*os.File)
	if !ok {
		return outputStyle{}
	}
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return outputStyle{}
	}
	return outputStyle{color: isTerminalFile(file)}
}

func (style outputStyle) agent(agent string) string {
	switch agent {
	case "claude":
		return style.paint(agent, ansiAmber+ansiBold)
	case "codex":
		return style.paint(agent, ansiCyan+ansiBold)
	default:
		return style.paint(agent, ansiBold)
	}
}

func (style outputStyle) current(value string) string {
	return style.paint(value, ansiGreen+ansiBold)
}

func (style outputStyle) secondary(value string) string {
	return style.paint(value, ansiDim)
}

func (style outputStyle) paint(value, code string) string {
	if !style.color || value == "" {
		return value
	}
	return code + value + ansiReset
}
