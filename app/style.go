package app

import (
	"os"

	"github.com/mattn/go-isatty"
)

// Synapse uses the terminal's own colors, so it fits any theme.
var colorful = os.Getenv("NO_COLOR") == "" && isatty.IsTerminal(os.Stdout.Fd())

func paint(code, s string) string {
	if !colorful || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func bold(s string) string  { return paint("1", s) }
func dim(s string) string   { return paint("2", s) }
func spark(s string) string { return paint("33", s) }
func red(s string) string   { return paint("31", s) }
func green(s string) string { return paint("32", s) }
