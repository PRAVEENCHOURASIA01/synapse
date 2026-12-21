package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/synapse-terminal/synapse/config"
	"github.com/synapse-terminal/synapse/ui"
)

var version = "dev"

const usage = `Synapse: a terminal with an optional local AI assistant.

Usage:
  synapse            start Synapse
  synapse --setup    run the first-time setup again (for example to set up the AI)
  synapse --version  show the version
  synapse --help     show this help
`

func main() {
	setup := false
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--setup", "setup":
			setup = true
		case "--version", "-v", "version":
			fmt.Println("synapse " + version)
			return
		case "--help", "-h", "help":
			fmt.Print(usage)
			return
		default:
			fmt.Fprintf(os.Stderr, "synapse: unknown option %q\n\n%s", arg, usage)
			os.Exit(2)
		}
	}

	signal.Ignore(syscall.SIGTSTP)

	notice := ""
	cfg, err := config.Load()
	var damaged *config.DamagedError
	switch {
	case errors.As(err, &damaged):
		notice = "Your settings file could not be read, so Synapse will ask its setup questions again."
		if damaged.Backup != "" {
			notice = "Your settings file could not be read. Synapse kept a copy at " + tildePath(damaged.Backup) + " and will ask its setup questions again."
		}
	case err != nil:
		fmt.Fprintf(os.Stderr, "Synapse could not read its settings: %v\n", err)
		os.Exit(1)
	}

	var initialModel tea.Model
	if setup || notice != "" || !cfg.OnboardingComplete {
		onboarding := ui.NewOnboardingModel(cfg)
		onboarding.SetNotice(notice)
		initialModel = onboarding
	} else {
		initialModel = ui.NewAppModel(cfg)
	}

	p := tea.NewProgram(initialModel, tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "synapse: %v\n", err)
		os.Exit(1)
	}
}

func tildePath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if rel, err := filepath.Rel(home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.Join("~", rel)
	}
	return path
}
