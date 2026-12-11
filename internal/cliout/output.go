package cliout

import (
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Rows writes columns separated by at least two display cells. Render can
// add terminal styling after width has been calculated from the plain text.
func Rows(out io.Writer, rows [][]string, render func(row, column int, cell string) string) {
	var widths []int
	for _, row := range rows {
		for column, cell := range row {
			if column >= len(widths) {
				widths = append(widths, 0)
			}
			widths[column] = max(widths[column], Width(Text(cell)))
		}
	}
	for index, row := range rows {
		var line strings.Builder
		for column, cell := range row {
			cell = Text(cell)
			if render == nil {
				line.WriteString(cell)
			} else {
				line.WriteString(render(index, column, cell))
			}
			if column < len(row)-1 {
				line.WriteString(strings.Repeat(" ", widths[column]-Width(cell)+2))
			}
		}
		fmt.Fprintln(out, strings.TrimRight(line.String(), " "))
	}
}

func Record(out io.Writer, fields ...[2]string) {
	if len(fields) == 1 {
		fmt.Fprintf(out, "%s: %s\n", Text(Label(fields[0][0])), Text(fields[0][1]))
		return
	}
	rows := make([][]string, 0, len(fields))
	for _, field := range fields {
		rows = append(rows, []string{Label(field[0]) + ":", field[1]})
	}
	Rows(out, rows, nil)
}

// Label gives a record label in sentence case, as marlo's records do.
func Label(value string) string {
	first, size := utf8.DecodeRuneInString(value)
	if size == 0 {
		return value
	}
	return string(unicode.ToUpper(first)) + value[size:]
}

func Text(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return ' '
		}
		return r
	}, value)
}

func Width(value string) int {
	width, cluster := 0, 0
	var joined, regional bool
	for _, r := range value {
		switch {
		case r == 0x200D:
			joined = true
		case r == 0xFE0F || r == 0x20E3:
			cluster = max(cluster, 2)
		case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) ||
			r >= 0x1F3FB && r <= 0x1F3FF:
			continue
		default:
			flagLetter := r >= 0x1F1E6 && r <= 0x1F1FF
			size := runeWidth(r)
			if joined || flagLetter && regional {
				cluster = max(cluster, size)
			} else {
				width += cluster
				cluster = size
			}
			joined, regional = false, flagLetter && !regional
		}
	}
	return width + cluster
}

func runeWidth(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF && r != 0x303F,
		r >= 0xAC00 && r <= 0xD7A3, r >= 0xF900 && r <= 0xFAFF, r >= 0xFE30 && r <= 0xFE6F,
		r >= 0xFF00 && r <= 0xFF60, r >= 0xFFE0 && r <= 0xFFE6, r >= 0x1F1E6 && r <= 0x1F1FF,
		r >= 0x1F300 && r <= 0x1FAFF, r >= 0x20000 && r <= 0x3FFFD:
		return 2
	default:
		return 1
	}
}
