package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/synapse-terminal/synapse/config"
	"github.com/synapse-terminal/synapse/ui"
)

func main() {
	// Prevent the OS from suspending Synapse when Ctrl+Z is pressed inside
	// the TUI. Bubble Tea owns the terminal; OS job-control signals should
	// not be able to background the process unexpectedly.
	signal.Ignore(syscall.SIGTSTP)

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "synapse: failed to load config: %v\n", err)
		os.Exit(1)
	}

	var initialModel tea.Model
	if !cfg.OnboardingComplete {
		initialModel = ui.NewOnboardingModel(cfg)
	} else {
		initialModel = ui.NewAppModel(cfg)
	}

	p := tea.NewProgram(
		initialModel,
		tea.WithAltScreen(),       // use the alternate screen buffer — restores terminal on exit
		tea.WithMouseCellMotion(), // enables mouse scroll in viewports
	)

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "synapse: %v\n", err)
		os.Exit(1)
	}
}
