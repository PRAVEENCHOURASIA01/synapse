package ui

import (
	"context"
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

type onboardingDoneMsg struct {
	cfg *config.Config
}

type setupJob struct {
	cancel   context.CancelFunc
	progress chan onboarding.Progress
	dlDone   chan error
	lines    chan string
	pipDone  chan error
}

type dlProgressMsg struct {
	job *setupJob
	p   onboarding.Progress
}

type dlDoneMsg struct {
	job *setupJob
	err error
}

type pipLineMsg struct {
	job  *setupJob
	line string
}

type pipDoneMsg struct {
	job *setupJob
	err error
}

type setupTickMsg struct{ job *setupJob }

type speedSample struct {
	at   time.Time
	done int64
}

type OnboardingModel struct {
	state  *onboarding.State
	input  textinput.Model
	cfg    *config.Config
	cursor int
	err    string
	notice string
	width  int
	height int

	job        *setupJob
	dlProgress onboarding.Progress
	samples    []speedSample
	pipLines   []string
	dlDone     bool
	pipDone    bool
	dlErr      error
	pipErr     error
	spinFrame  int
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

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

func NewOnboardingModel(cfg *config.Config) *OnboardingModel {
	ti := textinput.New()
	ti.Placeholder = "your name"
	ti.Focus()
	ti.CharLimit = 64
	if cfg != nil && cfg.UserName != "" {
		ti.SetValue(cfg.UserName)
	}
	return &OnboardingModel{
		state: onboarding.NewState(),
		input: ti,
		cfg:   cfg,
	}
}

func (m *OnboardingModel) SetNotice(text string) {
	m.notice = text
}

func (m OnboardingModel) Init() tea.Cmd {
	return textinput.Blink
}

func (m OnboardingModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case dlProgressMsg:
		if msg.job != m.job || m.dlDone {
			return m, nil
		}
		m.dlProgress = msg.p
		m.addSample(msg.p.Done)
		return m, msg.job.waitDownload()

	case dlDoneMsg:
		if msg.job != m.job {
			return m, nil
		}
		m.dlDone = true
		m.dlErr = msg.err
		m.checkBothDone()
		return m, nil

	case pipLineMsg:
		if msg.job != m.job || m.pipDone {
			return m, nil
		}
		m.pipLines = appendCapped(m.pipLines, msg.line, 5)
		return m, msg.job.waitInstall()

	case pipDoneMsg:
		if msg.job != m.job {
			return m, nil
		}
		m.pipDone = true
		m.pipErr = msg.err
		m.checkBothDone()
		return m, nil

	case setupTickMsg:
		if msg.job != m.job || m.state.Step != onboarding.StepDownloading || (m.dlDone && m.pipDone) {
			return m, nil
		}
		m.spinFrame = (m.spinFrame + 1) % len(spinnerFrames)
		return m, msg.job.tick()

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
			if m.job != nil {
				m.job.cancel()
			}
			return m, tea.Quit
		}

		switch m.state.Step {

		case onboarding.StepWelcome:
			if msg.String() == "enter" || msg.String() == " " {
				m.state.Step = onboarding.StepAskName
				m.input.Placeholder = "your name"
				m.input.Focus()
				m.input.CursorEnd()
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
				m.state.SelectedModel = m.state.Models[m.cursor]
				m.state.Step = onboarding.StepDownloading
				return m, m.startSetup()
			case "esc", "b":
				m.state.Step = onboarding.StepAskAI
				return m, nil
			}

		case onboarding.StepDownloading:
			if !m.dlDone || !m.pipDone || (m.dlErr == nil && m.pipErr == nil) {
				return m, nil
			}
			switch msg.String() {
			case "r", "R":
				m.state.Step = onboarding.StepSelectModel
				return m, nil
			case "s", "S":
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

	case onboardingDoneMsg:
		app := NewAppModel(msg.cfg)
		size := tea.WindowSizeMsg{Width: m.width, Height: m.height}
		return app, tea.Batch(app.Init(), func() tea.Msg { return size })

	case errMsg:
		m.err = msg.err.Error()
		return m, nil
	}

	if m.state.Step == onboarding.StepAskName {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}

	return m, nil
}

func (m *OnboardingModel) startSetup() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	job := &setupJob{
		cancel:   cancel,
		progress: make(chan onboarding.Progress, 1),
		dlDone:   make(chan error, 1),
		lines:    make(chan string, 64),
		pipDone:  make(chan error, 1),
	}
	m.job = job
	m.dlDone, m.pipDone = false, false
	m.dlErr, m.pipErr = nil, nil
	m.pipLines = nil
	m.samples = nil
	m.dlProgress = onboarding.Progress{Total: m.state.SelectedModel.SizeBytes}

	spec, specErr := onboarding.ModelSpec(m.state.SelectedModel)
	go func() {
		if specErr != nil {
			job.dlDone <- specErr
			return
		}
		job.dlDone <- onboarding.Download(ctx, spec, job.sendProgress)
	}()
	go func() {
		job.pipDone <- onboarding.InstallEngine(ctx, func(line string) {
			select {
			case job.lines <- line:
			default:
			}
		})
	}()
	return tea.Batch(job.waitDownload(), job.waitInstall(), job.tick())
}

func (j *setupJob) sendProgress(p onboarding.Progress) {
	select {
	case j.progress <- p:
		return
	default:
	}
	select {
	case <-j.progress:
	default:
	}
	select {
	case j.progress <- p:
	default:
	}
}

func (j *setupJob) waitDownload() tea.Cmd {
	return func() tea.Msg {
		select {
		case err := <-j.dlDone:
			return dlDoneMsg{job: j, err: err}
		case p := <-j.progress:
			return dlProgressMsg{job: j, p: p}
		}
	}
}

func (j *setupJob) waitInstall() tea.Cmd {
	return func() tea.Msg {
		select {
		case err := <-j.pipDone:
			return pipDoneMsg{job: j, err: err}
		case line := <-j.lines:
			return pipLineMsg{job: j, line: line}
		}
	}
}

func (j *setupJob) tick() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg {
		return setupTickMsg{job: j}
	})
}

func (m *OnboardingModel) addSample(done int64) {
	now := time.Now()
	m.samples = append(m.samples, speedSample{at: now, done: done})
	for len(m.samples) > 2 && now.Sub(m.samples[0].at) > 8*time.Second {
		m.samples = m.samples[1:]
	}
}

func (m *OnboardingModel) speed() float64 {
	if len(m.samples) < 2 {
		return 0
	}
	first, last := m.samples[0], m.samples[len(m.samples)-1]
	dt := last.at.Sub(first.at).Seconds()
	if dt < 1 || last.done <= first.done {
		return 0
	}
	return float64(last.done-first.done) / dt
}

func (m *OnboardingModel) checkBothDone() {
	if m.dlDone && m.pipDone && m.dlErr == nil && m.pipErr == nil {
		m.state.Step = onboarding.StepConfirm
	}
}

func (m OnboardingModel) saveConfig() tea.Cmd {
	previous := m.cfg
	state := m.state
	return func() tea.Msg {
		cfg, err := onboarding.BuildConfig(state)
		if err != nil {
			return errMsg{err}
		}
		if previous != nil && !previous.CreatedAt.IsZero() {
			cfg.CreatedAt = previous.CreatedAt
		}
		if err := config.Save(cfg); err != nil {
			return errMsg{fmt.Errorf("Could not save your settings: %w", err)}
		}
		return onboardingDoneMsg{cfg}
	}
}

func (m OnboardingModel) textWidth() int {
	w := m.width
	if w <= 0 {
		w = 80
	}
	return max(20, w-4)
}

func (m OnboardingModel) paragraph(style lipgloss.Style, text string) string {
	return style.Width(m.textWidth()).PaddingLeft(2).Render(text)
}

func (m OnboardingModel) View() string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(RenderWelcomeBanner())
	b.WriteString("\n\n")

	switch m.state.Step {

	case onboarding.StepWelcome:
		b.WriteString(promptStyle.Render("  → Welcome to Synapse!"))
		b.WriteString("\n\n")
		if m.notice != "" {
			b.WriteString(m.paragraph(errorStyle, m.notice))
			b.WriteString("\n\n")
		}
		b.WriteString(m.paragraph(normalStyle, "This is a one-time setup. It takes a minute, plus the time to download an AI model if you want one."))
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
		b.WriteString(m.paragraph(normalStyle, "Synapse runs AI entirely on your machine — no data leaves your system."))
		b.WriteString("\n")
		b.WriteString(m.paragraph(dimStyle, "It needs Python 3.10 or newer and 3 to 10 GB of free disk space for the model."))
		b.WriteString("\n")
		b.WriteString(dimStyle.Render(fmt.Sprintf("  Detected RAM: %s", onboarding.RAMDescription(m.state.RAMGB))))
		b.WriteString("\n\n")
		b.WriteString(normalStyle.Render("  [y] Yes, download & install AI    [n] Skip for now"))

	case onboarding.StepSelectModel:
		b.WriteString(promptStyle.Render("  Select a model to download:"))
		b.WriteString("\n\n")
		for i, model := range m.state.Models {
			detail := dimStyle.Render(fmt.Sprintf("  (%s RAM · %s)", model.RAM, onboarding.FormatBytes(model.SizeBytes)))
			if i == m.cursor {
				b.WriteString(selectedStyle.Render("  ❯ "+model.Name) + detail)
			} else {
				b.WriteString(normalStyle.Render("    "+model.Name) + detail)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
		b.WriteString(hintStyle.Render("  ↑/↓ to navigate • ENTER to download & install • [b] back"))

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
			if path, err := onboarding.ModelPath(m.state.SelectedModel); err == nil {
				b.WriteString(dimStyle.Render("  Saved:  " + displayPath(path)))
			}
		} else {
			b.WriteString(normalStyle.Render("  AI:     off (to set it up later, run: synapse --setup)"))
		}
		b.WriteString("\n\n")
		b.WriteString(hintStyle.Render("  ENTER to launch Synapse • [b] go back"))
		if m.err != "" {
			b.WriteString("\n")
			b.WriteString(m.paragraph(errorStyle, m.err))
		}
	}

	b.WriteString("\n")
	return b.String()
}

func (m *OnboardingModel) renderDownloadStep() string {
	var b strings.Builder
	model := m.state.SelectedModel

	b.WriteString(promptStyle.Render("  Installing AI..."))
	b.WriteString("\n\n")
	b.WriteString(normalStyle.Render(fmt.Sprintf("  Model: %s", model.Name)))
	b.WriteString("\n\n")

	switch {
	case m.dlErr != nil:
		b.WriteString(m.paragraph(errorStyle, "✗ Model download: "+m.dlErr.Error()))
	case m.dlDone:
		b.WriteString(successStyle.Render("  ✓ Model ready"))
	case m.dlProgress.Checking:
		b.WriteString(fmt.Sprintf("  %s Checking the model file...", spinnerStyle.Render(spinnerFrames[m.spinFrame])))
	default:
		b.WriteString(fmt.Sprintf("  %s Downloading the model...", spinnerStyle.Render(spinnerFrames[m.spinFrame])))
		b.WriteString("\n\n")
		b.WriteString(m.renderProgressBar())
	}
	b.WriteString("\n\n")

	switch {
	case m.pipErr != nil:
		b.WriteString(m.paragraph(errorStyle, "✗ AI engine: "+m.pipErr.Error()))
	case m.pipDone:
		b.WriteString(successStyle.Render("  ✓ AI engine installed"))
	default:
		spin := spinnerStyle.Render(spinnerFrames[(m.spinFrame+3)%len(spinnerFrames)])
		b.WriteString(fmt.Sprintf("  %s Installing the AI engine (llama-cpp-python)...", spin))
		for _, line := range m.pipLines {
			b.WriteString("\n")
			b.WriteString(pipLineStyle.Render("      " + truncateLine(line, max(10, m.textWidth()-6))))
		}
	}

	if m.dlErr != nil || m.pipErr != nil {
		b.WriteString("\n\n")
		if m.dlDone && m.pipDone {
			b.WriteString(hintStyle.Render("  [r] try again   [s] skip AI and continue"))
		} else {
			b.WriteString(dimStyle.Render("  Waiting for the other step to finish..."))
		}
	}
	return b.String()
}

func (m *OnboardingModel) renderProgressBar() string {
	const barWidth = 40
	done := m.dlProgress.Done
	total := m.dlProgress.Total
	if total == 0 {
		total = m.state.SelectedModel.SizeBytes
	}
	var pct float64
	if total > 0 {
		pct = math.Min(float64(done)/float64(total)*100, 100)
	}
	filled := min(barWidth, int(float64(barWidth)*pct/100))
	bar := barFillStyle.Render(strings.Repeat("█", filled)) + barEmptyStyle.Render(strings.Repeat("░", barWidth-filled))
	line := fmt.Sprintf("  [%s] %.1f%%  %s / %s", bar, pct, onboarding.FormatBytes(done), onboarding.FormatBytes(total))
	if speed := m.speed(); speed > 0 {
		line += fmt.Sprintf("  %s/s", onboarding.FormatBytes(int64(speed)))
		if total > done {
			line += "  " + timeLeft(time.Duration(float64(total-done)/speed*float64(time.Second)))
		}
	}
	return line
}

func timeLeft(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "less than a minute left"
	case d < 90*time.Minute:
		return fmt.Sprintf("about %d min left", int(d.Minutes()+0.5))
	default:
		return fmt.Sprintf("about %.1f hours left", d.Hours())
	}
}

func appendCapped(slice []string, item string, limit int) []string {
	slice = append(slice, item)
	if len(slice) > limit {
		slice = slice[len(slice)-limit:]
	}
	return slice
}

func truncateLine(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-1]) + "…"
}
