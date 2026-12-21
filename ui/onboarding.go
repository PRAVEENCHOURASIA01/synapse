package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/synapse-terminal/synapse/config"
	"github.com/synapse-terminal/synapse/onboarding"
)

// ─── Message types ────────────────────────────────────────────────────────────

// onboardingDoneMsg signals that onboarding completed and carries the saved config.
type onboardingDoneMsg struct {
	cfg *config.Config
}

// progressTickMsg is used to request a UI refresh during download.
type progressTickMsg struct{}

// ─── Model ────────────────────────────────────────────────────────────────────

// OnboardingModel is the Bubble Tea model for the first-launch onboarding flow.
type OnboardingModel struct {
	state  *onboarding.State
	input  textinput.Model
	cfg    *config.Config
	cursor int
	err    string
	width  int
	height int

	// Download state
	progressCh chan onboarding.DownloadProgressMsg
	pipLineCh  chan string
	pipDoneCh  chan error
	dlProgress onboarding.DownloadProgressMsg
	pipLines   []string // last N pip output lines shown in UI
	dlDone     bool
	pipDone    bool
	dlErr      error
	pipErr     error
	spinFrame  int
}

// spinner frames for the indeterminate animation used while pip runs.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// ─── Styles ───────────────────────────────────────────────────────────────────

var (
	promptStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#00D9FF")).Bold(true)
	normalStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#CCCCCC"))
	selectedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#00FF88")).Bold(true)
	dimStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("#555555"))
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF4444"))
	hintStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#888888"))
	successStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#00FF88")).Bold(true)
	spinnerStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#00D9FF")).Bold(true)
	barFillStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#00D9FF"))
	barEmptyStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#333333"))
	pipLineStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#666666"))
)

// ─── Constructor ──────────────────────────────────────────────────────────────

// NewOnboardingModel creates and returns a fresh onboarding model.
func NewOnboardingModel(cfg *config.Config) *OnboardingModel {
	ti := textinput.New()
	ti.Placeholder = "your name"
	ti.Focus()
	ti.CharLimit = 64

	return &OnboardingModel{
		state: onboarding.NewState(),
		input: ti,
		cfg:   cfg,
	}
}

// ─── Init ─────────────────────────────────────────────────────────────────────

func (m OnboardingModel) Init() tea.Cmd {
	return textinput.Blink
}

// ─── Update ───────────────────────────────────────────────────────────────────

func (m OnboardingModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	// ── Window resize ──────────────────────────────────────────────────────────
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	// ── Download progress from the streaming goroutine ─────────────────────────
	case onboarding.DownloadProgressMsg:
		m.dlProgress = msg
		return m, m.waitForProgress()

	// ── Pip output line ────────────────────────────────────────────────────────
	case onboarding.PipStatusMsg:
		m.pipLines = appendCapped(m.pipLines, msg.Line, 5)
		return m, m.waitForPipLine()

	// ── Pip install finished ───────────────────────────────────────────────────
	case onboarding.PipDoneMsg:
		if msg.Err != nil {
			m.pipErr = msg.Err
		}
		m.pipDone = true
		return m, m.checkBothDone()

	// ── GGUF download finished ─────────────────────────────────────────────────
	case onboarding.DownloadDoneMsg:
		if msg.Err != nil {
			m.dlErr = msg.Err
		}
		m.dlDone = true
		return m, m.checkBothDone()

	// ── Spinner/progress bar tick ──────────────────────────────────────────────
	case progressTickMsg:
		m.spinFrame = (m.spinFrame + 1) % len(spinnerFrames)
		if !m.dlDone || !m.pipDone {
			return m, tickProgress()
		}
		return m, nil

	// ── Keyboard ───────────────────────────────────────────────────────────────
	case tea.KeyMsg:
		if parts := splitKeyBurst(msg); parts != nil {
			var model tea.Model = m
			var cmds []tea.Cmd
			for _, part := range parts {
				var cmd tea.Cmd
				model, cmd = model.Update(part)
				cmds = append(cmds, cmd)
			}
			return model, tea.Batch(cmds...)
		}
		if msg.String() == "ctrl+c" || msg.String() == "ctrl+q" {
			return m, tea.Quit
		}

		switch m.state.Step {

		case onboarding.StepWelcome:
			if msg.String() == "enter" || msg.String() == " " {
				m.state.Step = onboarding.StepAskName
				m.input.Placeholder = "your name"
				m.input.SetValue("")
				m.input.Focus()
				return m, textinput.Blink
			}

		case onboarding.StepAskName:
			if msg.String() == "enter" {
				name := strings.TrimSpace(m.input.Value())
				if name == "" {
					m.err = "Name cannot be empty."
					return m, nil
				}
				m.err = ""
				m.state.UserName = name
				m.state.Step = onboarding.StepAskAI
				m.input.Blur()
				return m, nil
			}

		case onboarding.StepAskAI:
			switch msg.String() {
			case "y", "Y":
				m.state.AIEnabled = true
				if len(m.state.Models) > 0 {
					m.state.SelectedModel = m.state.Models[0]
				}
				m.state.Step = onboarding.StepSelectModel
				m.cursor = 0
				return m, nil
			case "n", "N":
				m.state.AIEnabled = false
				m.state.Step = onboarding.StepConfirm
				return m, nil
			}

		case onboarding.StepSelectModel:
			switch msg.String() {
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
					m.state.SelectedModel = m.state.Models[m.cursor]
				}
			case "down", "j":
				if m.cursor < len(m.state.Models)-1 {
					m.cursor++
					m.state.SelectedModel = m.state.Models[m.cursor]
				}
			case "enter":
				// Kick off download + pip install in parallel.
				m.state.SelectedModel = m.state.Models[m.cursor]
				m.state.Step = onboarding.StepDownloading
				m.dlDone = false
				m.pipDone = false
				m.dlErr = nil
				m.pipErr = nil
				m.pipLines = nil
				m.dlProgress = onboarding.DownloadProgressMsg{}

				// Allocate channels.
				m.progressCh = make(chan onboarding.DownloadProgressMsg, 64)
				m.pipLineCh = make(chan string, 64)
				m.pipDoneCh = make(chan error, 1)

				return m, tea.Batch(
					// Start GGUF download.
					onboarding.StreamModelDownload(m.state.SelectedModel, m.progressCh),
					// Start pip install.
					m.startPip(),
					// Begin polling both channels for updates.
					m.waitForProgress(),
					m.waitForPipLine(),
					// Kick the spinner.
					tickProgress(),
				)
			}

		case onboarding.StepDownloading:
			// Allow retry on error.
			if (m.dlErr != nil || m.pipErr != nil) && msg.String() == "r" {
				m.state.Step = onboarding.StepSelectModel
				m.dlErr = nil
				m.pipErr = nil
				return m, nil
			}
			// Allow skipping AI if download fails.
			if (m.dlErr != nil || m.pipErr != nil) && msg.String() == "s" {
				m.state.AIEnabled = false
				m.state.Step = onboarding.StepConfirm
				return m, nil
			}

		case onboarding.StepConfirm:
			switch msg.String() {
			case "enter":
				return m, m.saveConfig()
			case "b", "B":
				m.state.Step = onboarding.StepAskAI
				return m, nil
			}
		}

	// ── Onboarding complete — hand off to app ──────────────────────────────────
	case onboardingDoneMsg:
		app := NewAppModel(msg.cfg)
		size := tea.WindowSizeMsg{Width: m.width, Height: m.height}
		return app, tea.Batch(app.Init(), func() tea.Msg { return size })

	case errMsg:
		m.err = msg.err.Error()
		return m, nil
	}

	// Delegate text input updates.
	if m.state.Step == onboarding.StepAskName {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}

	return m, nil
}

// ─── Channel polling commands ─────────────────────────────────────────────────

// waitForProgress reads one DownloadProgressMsg from the channel (non-blocking).
func (m *OnboardingModel) waitForProgress() tea.Cmd {
	ch := m.progressCh
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case p, ok := <-ch:
			if !ok {
				return nil
			}
			return p
		case <-time.After(150 * time.Millisecond):
			return progressTickMsg{}
		}
	}
}

// waitForPipLine reads one pip output line from the channel (non-blocking).
func (m *OnboardingModel) waitForPipLine() tea.Cmd {
	ch := m.pipLineCh
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case line, ok := <-ch:
			if !ok {
				return nil
			}
			return onboarding.PipStatusMsg{Line: line}
		case <-time.After(200 * time.Millisecond):
			return progressTickMsg{}
		}
	}
}

// startPip launches llama-cpp-python installation and bridges the channels.
func (m *OnboardingModel) startPip() tea.Cmd {
	lineCh := m.pipLineCh
	doneCh := m.pipDoneCh
	return func() tea.Msg {
		go onboarding.InstallLlamaCpp(lineCh, doneCh)
		// Wait for the done signal so we can send it back as a tea.Msg.
		err := <-doneCh
		return onboarding.PipDoneMsg{Err: err}
	}
}

// checkBothDone advances to StepConfirm once both tasks have finished.
func (m *OnboardingModel) checkBothDone() tea.Cmd {
	if !m.dlDone || !m.pipDone {
		return nil
	}
	// If either failed, stay on StepDownloading to show the error.
	if m.dlErr != nil || m.pipErr != nil {
		return nil
	}
	// All good — advance.
	m.state.Step = onboarding.StepConfirm
	return nil
}

// tickProgress schedules a UI redraw after a short delay.
func tickProgress() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg {
		return progressTickMsg{}
	})
}

// ─── Save config ──────────────────────────────────────────────────────────────

func (m OnboardingModel) saveConfig() tea.Cmd {
	return func() tea.Msg {
		cfg, err := onboarding.BuildConfig(m.state)
		if err != nil {
			return errMsg{err}
		}
		if err := config.Save(cfg); err != nil {
			return errMsg{err}
		}
		return onboardingDoneMsg{cfg}
	}
}

// ─── View ─────────────────────────────────────────────────────────────────────

func (m OnboardingModel) View() string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(RenderWelcomeBanner())
	b.WriteString("\n\n")

	switch m.state.Step {

	case onboarding.StepWelcome:
		b.WriteString(promptStyle.Render("  → Welcome to Synapse!"))
		b.WriteString("\n\n")
		b.WriteString(normalStyle.Render("  This is a one-time setup. It takes about a minute."))
		b.WriteString("\n\n")
		b.WriteString(hintStyle.Render("  Press ENTER to continue..."))

	case onboarding.StepAskName:
		b.WriteString(promptStyle.Render("  What should Synapse call you?"))
		b.WriteString("\n\n")
		b.WriteString("  " + m.input.View())
		b.WriteString("\n\n")
		b.WriteString(hintStyle.Render("  Press ENTER to continue"))
		if m.err != "" {
			b.WriteString("\n  " + errorStyle.Render(m.err))
		}

	case onboarding.StepAskAI:
		b.WriteString(promptStyle.Render(fmt.Sprintf("  Hi %s! Want to enable local AI?", m.state.UserName)))
		b.WriteString("\n\n")
		b.WriteString(normalStyle.Render("  Synapse runs AI entirely on your machine — no data leaves your system."))
		b.WriteString("\n")
		b.WriteString(dimStyle.Render(fmt.Sprintf("  Detected RAM: %s", onboarding.RAMDescription(m.state.RAMGB))))
		b.WriteString("\n\n")
		b.WriteString(normalStyle.Render("  [y] Yes, download & install AI    [n] Skip for now"))

	case onboarding.StepSelectModel:
		b.WriteString(promptStyle.Render("  Select a model to download:"))
		b.WriteString("\n\n")
		for i, model := range m.state.Models {
			if i == m.cursor {
				b.WriteString(selectedStyle.Render("  ❯ " + model.Name))
				b.WriteString(dimStyle.Render(fmt.Sprintf("  (%s RAM · %s)", model.RAM, formatBytes(model.SizeBytes))))
			} else {
				b.WriteString(normalStyle.Render("    " + model.Name))
				b.WriteString(dimStyle.Render(fmt.Sprintf("  (%s RAM · %s)", model.RAM, formatBytes(model.SizeBytes))))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
		b.WriteString(hintStyle.Render("  ↑/↓ to navigate • ENTER to download & install"))

	case onboarding.StepDownloading:
		b.WriteString(m.renderDownloadStep())

	case onboarding.StepConfirm:
		b.WriteString(promptStyle.Render("  All set!"))
		b.WriteString("\n\n")
		b.WriteString(normalStyle.Render(fmt.Sprintf("  Name:   %s", m.state.UserName)))
		b.WriteString("\n")
		if m.state.AIEnabled {
			b.WriteString(successStyle.Render("  AI:     enabled ✓"))
			b.WriteString("\n")
			b.WriteString(dimStyle.Render(fmt.Sprintf("  Model:  %s", m.state.SelectedModel.Name)))
			b.WriteString("\n")
			b.WriteString(dimStyle.Render(fmt.Sprintf("  Saved:  ~/.synapse/models/%s", m.state.SelectedModel.Filename)))
		} else {
			b.WriteString(normalStyle.Render("  AI:     disabled (you can enable it later)"))
		}
		b.WriteString("\n\n")
		b.WriteString(hintStyle.Render("  ENTER to launch Synapse • [b] go back"))
		if m.err != "" {
			b.WriteString("\n  " + errorStyle.Render(m.err))
		}
	}

	b.WriteString("\n")
	return b.String()
}

// renderDownloadStep renders the live download + pip install status screen.
func (m *OnboardingModel) renderDownloadStep() string {
	var b strings.Builder
	model := m.state.SelectedModel

	b.WriteString(promptStyle.Render("  Installing AI..."))
	b.WriteString("\n\n")
	b.WriteString(normalStyle.Render(fmt.Sprintf("  Model: %s", model.Name)))
	b.WriteString("\n\n")

	// ── GGUF download section ──────────────────────────────────────────────────
	if m.dlErr != nil {
		b.WriteString(errorStyle.Render("  ✗ Download failed: " + m.dlErr.Error()))
	} else if m.dlDone {
		b.WriteString(successStyle.Render("  ✓ Model downloaded"))
	} else {
		spin := spinnerStyle.Render(spinnerFrames[m.spinFrame])
		b.WriteString(fmt.Sprintf("  %s Downloading model...", spin))
		b.WriteString("\n\n")
		b.WriteString(m.renderProgressBar())
	}
	b.WriteString("\n\n")

	// ── pip install section ────────────────────────────────────────────────────
	if m.pipErr != nil {
		b.WriteString(errorStyle.Render("  ✗ pip install failed: " + m.pipErr.Error()))
		b.WriteString("\n")
		b.WriteString(hintStyle.Render("  Tip: ensure Python 3.10+ is installed and try again."))
	} else if m.pipDone {
		b.WriteString(successStyle.Render("  ✓ llama-cpp-python installed"))
	} else {
		spin := spinnerStyle.Render(spinnerFrames[(m.spinFrame+3)%len(spinnerFrames)])
		b.WriteString(fmt.Sprintf("  %s Installing llama-cpp-python...", spin))
		if len(m.pipLines) > 0 {
			b.WriteString("\n")
			for _, line := range m.pipLines {
				b.WriteString(pipLineStyle.Render("      " + truncateLine(line, 72)))
				b.WriteString("\n")
			}
		}
	}

	// ── Error recovery options ─────────────────────────────────────────────────
	if m.dlErr != nil || m.pipErr != nil {
		b.WriteString("\n\n")
		b.WriteString(hintStyle.Render("  [r] retry model selection   [s] skip AI and continue"))
	}

	return b.String()
}

// renderProgressBar builds the download progress bar string.
func (m *OnboardingModel) renderProgressBar() string {
	const barWidth = 40

	dl := m.dlProgress.Downloaded
	total := m.dlProgress.Total
	if total == 0 {
		total = m.state.SelectedModel.SizeBytes
	}

	// Percentage and speed.
	var pct float64
	if total > 0 {
		pct = math.Min(float64(dl)/float64(total)*100, 100)
	}

	filled := int(float64(barWidth) * pct / 100)
	if filled > barWidth {
		filled = barWidth
	}
	empty := barWidth - filled

	bar := barFillStyle.Render(strings.Repeat("█", filled)) +
		barEmptyStyle.Render(strings.Repeat("░", empty))

	dlStr := formatBytes(dl)
	totalStr := formatBytes(total)
	pctStr := fmt.Sprintf("%.1f%%", pct)

	return fmt.Sprintf("  [%s] %s  %s / %s", bar, pctStr, dlStr, totalStr)
}

// ─── Helpers ──────────────────────────────────────────────────────────────────

// appendCapped appends a line to a slice, keeping at most max entries.
func appendCapped(slice []string, item string, max int) []string {
	slice = append(slice, item)
	if len(slice) > max {
		slice = slice[len(slice)-max:]
	}
	return slice
}

// truncateLine truncates a string to maxLen characters with an ellipsis.
func truncateLine(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-1] + "…"
}

// formatBytes formats a byte count as a human-readable string.
func formatBytes(b int64) string {
	switch {
	case b == 0:
		return "?"
	case b >= 1_000_000_000:
		return fmt.Sprintf("%.2f GB", float64(b)/1_000_000_000)
	case b >= 1_000_000:
		return fmt.Sprintf("%.1f MB", float64(b)/1_000_000)
	case b >= 1_000:
		return fmt.Sprintf("%.0f KB", float64(b)/1_000)
	default:
		return fmt.Sprintf("%d B", b)
	}
}
