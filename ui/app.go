package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/synapse-terminal/synapse/ai"
	"github.com/synapse-terminal/synapse/config"
	"github.com/synapse-terminal/synapse/terminal"
)

// ── Message types ─────────────────────────────────────────────────────────────

type errMsg struct{ err error }

type commandResultMsg struct{ result *terminal.Result }

type aiResponseMsg struct{ msg ai.Message }

// ── Styles ────────────────────────────────────────────────────────────────────

var (
	inputPromptStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#00D9FF")).Bold(true)
	outputStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("#CCCCCC"))
	aiOutputStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#00FF88"))
	previewStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD700")).Bold(true)
	cmdEchoStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#777777"))
	statusBarStyle   = lipgloss.NewStyle().
				Background(lipgloss.Color("#111111")).
				Foreground(lipgloss.Color("#555555"))
	aiPanelStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#00FF88"))
	termPanelStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#00D9FF"))
)

// ── AppModel ──────────────────────────────────────────────────────────────────

// AppModel is the main Bubble Tea model for the Synapse workspace.
type AppModel struct {
	cfg      *config.Config
	input    textinput.Model
	termVP   viewport.Model // scrollable terminal output
	aiVP     viewport.Model // scrollable AI panel
	executor *terminal.Executor

	aiBridge  *ai.Bridge
	aiSession *ai.Session
	aiEnabled bool

	output    []string // terminal output lines
	aiHistory []string // AI panel lines

	pendingPreview string // NL command awaiting y/n confirmation

	width  int
	height int
	ready  bool
}

// NewAppModel creates the main application model.
func NewAppModel(cfg *config.Config) *AppModel {
	ti := textinput.New()
	ti.Placeholder = "enter command or ask AI..."
	ti.Focus()
	ti.CharLimit = 512
	// Disable the cursor blink so Ctrl combinations aren't swallowed.
	ti.Cursor.Blink = false

	shell, err := terminal.Detect()
	if err != nil {
		shell = &terminal.Shell{Path: "/bin/bash", Name: "bash", Args: []string{"-c"}}
	}

	m := &AppModel{
		cfg:      cfg,
		input:    ti,
		executor: terminal.NewExecutor(shell),
		output:   []string{},
		aiHistory: []string{},
	}
	m.addOutput(RenderSessionHeader(cfg.UserName))
	return m
}

func (m AppModel) Init() tea.Cmd {
	return textinput.Blink
}

// ── Update ────────────────────────────────────────────────────────────────────

func (m AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.recalcViewports()
		m.ready = true
		return m, nil

	case tea.KeyMsg:
		// ── Global shortcuts (checked before anything else) ────────────────────
		switch msg.String() {
		case "ctrl+q", "ctrl+c":
			if m.aiBridge != nil {
				m.aiBridge.Stop()
			}
			return m, tea.Quit

		case "ctrl+o":
			// Scroll terminal output up.
			m.termVP.LineUp(5)
			return m, nil

		case "ctrl+p":
			// Scroll terminal output down.
			m.termVP.LineDown(5)
			return m, nil
		}

		// ── Pending NL command confirmation ───────────────────────────────────
		if m.pendingPreview != "" {
			switch msg.String() {
			case "y", "Y":
				cmd := m.pendingPreview
				m.pendingPreview = ""
				m.addOutput(cmdEchoStyle.Render("$ " + cmd))
				return m, m.runCommand(cmd)
			case "n", "N":
				m.addOutput(dimStyle.Render("  cancelled."))
				m.pendingPreview = ""
				return m, nil
			case "enter":
				// Put preview into input for editing.
				m.input.SetValue(m.pendingPreview)
				m.pendingPreview = ""
				return m, nil
			}
			return m, nil
		}

		// ── Enter — submit command ─────────────────────────────────────────────
		if msg.String() == "enter" {
			raw := strings.TrimSpace(m.input.Value())
			if raw == "" {
				return m, nil
			}
			m.input.SetValue("")

			switch strings.ToLower(raw) {
			case "open my ai":
				return m, m.openAI()
			case "close my ai":
				return m, m.closeAI()
			}

			if m.aiEnabled && m.aiSession != nil {
				m.aiSession.RecordCommand(raw)
			}

			// Natural language → shell translation.
			if m.aiEnabled && m.aiBridge != nil && looksLikeNaturalLanguage(raw) {
				m.addOutput(dimStyle.Render("  AI: translating..."))
				return m, m.aiTranslate(raw)
			}

			// cd builtin.
			if dir, ok := terminal.IsBuiltin(raw); ok {
				if err := m.executor.UpdateWorkDir(dir); err != nil {
					m.addOutput(errorStyle.Render("cd: " + err.Error()))
				} else {
					m.addOutput(cmdEchoStyle.Render("→ " + m.executor.WorkDir()))
				}
				return m, nil
			}

			// Regular command.
			m.addOutput(cmdEchoStyle.Render("$ " + raw))
			return m, m.runCommand(raw)
		}

	// ── Command result ─────────────────────────────────────────────────────────
	case commandResultMsg:
		r := msg.result
		if r.Error != nil {
			m.addOutput(errorStyle.Render("error: " + r.Error.Error()))
		} else {
			if strings.TrimSpace(r.Stdout) != "" {
				for _, line := range strings.Split(strings.TrimRight(r.Stdout, "\n"), "\n") {
					m.addOutput(outputStyle.Render(line))
				}
			}
			if strings.TrimSpace(r.Stderr) != "" {
				for _, line := range strings.Split(strings.TrimRight(r.Stderr, "\n"), "\n") {
					m.addOutput(errorStyle.Render(line))
				}
			}
			if r.ExitCode != 0 {
				m.addOutput(dimStyle.Render(fmt.Sprintf("  exit %d", r.ExitCode)))
			}
		}
		// Tell AI about the command.
		if m.aiEnabled && m.aiSession != nil && m.aiBridge != nil {
			go m.aiBridge.Send(ai.Message{ //nolint
				Type: "command",
				Data: r.Command + "\n" + r.CombinedOutput(),
			})
		}
		m.syncViewport()
		return m, nil

	// ── AI messages ────────────────────────────────────────────────────────────
	case aiResponseMsg:
		switch msg.msg.Type {
		case "command_preview":
			m.pendingPreview = msg.msg.Data
			m.addAIOutput(previewStyle.Render("  ❯ " + msg.msg.Data))
			m.addAIOutput(hintStyle.Render("  [y] run  [n] cancel  [enter] edit"))
			m.addOutput(previewStyle.Render("AI suggests: " + msg.msg.Data))
			m.addOutput(hintStyle.Render("  [y] run  [n] cancel  [enter] edit"))
		case "response":
			m.addAIOutput(aiOutputStyle.Render("  " + msg.msg.Data))
			if m.aiEnabled {
				return m, m.listenAI()
			}
		case "suggestion":
			m.addAIOutput(previewStyle.Render("  💡 " + msg.msg.Data))
			if m.aiEnabled {
				return m, m.listenAI()
			}
		case "pong":
			if m.aiEnabled {
				return m, m.listenAI()
			}
		}
		m.syncAIViewport()
		return m, nil

	case errMsg:
		m.addOutput(errorStyle.Render("error: " + msg.err.Error()))
		m.syncViewport()
		return m, nil
	}

	// Delegate to text input.
	var inputCmd tea.Cmd
	m.input, inputCmd = m.input.Update(msg)
	cmds = append(cmds, inputCmd)

	// Delegate to viewports for mouse scroll support.
	var tvCmd, avCmd tea.Cmd
	m.termVP, tvCmd = m.termVP.Update(msg)
	m.aiVP, avCmd = m.aiVP.Update(msg)
	cmds = append(cmds, tvCmd, avCmd)

	return m, tea.Batch(cmds...)
}

// ── View ──────────────────────────────────────────────────────────────────────

func (m AppModel) View() string {
	if !m.ready {
		return "\n  Loading Synapse...\n"
	}

	// ── Status bar ─────────────────────────────────────────────────────────────
	aiStatus := dimStyle.Render("AI off")
	if m.aiEnabled {
		aiStatus = aiOutputStyle.Render("AI on")
	}
	var pendingHint string
	if m.pendingPreview != "" {
		pendingHint = previewStyle.Render("  [y] run  [n] cancel  [enter] edit")
	}
	statusContent := fmt.Sprintf("  %s  %s  │  Ctrl+O/P scroll  Ctrl+Q quit%s",
		aiStatus, dimStyle.Render(m.executor.WorkDir()), pendingHint)
	statusBar := statusBarStyle.Width(m.width).Render(statusContent)

	// ── Input line ─────────────────────────────────────────────────────────────
	prompt := inputPromptStyle.Render("❯ ")
	inputLine := prompt + m.input.View()

	// ── Panels ─────────────────────────────────────────────────────────────────
	if m.aiEnabled {
		// Side-by-side: terminal left, AI right.
		half := m.width / 2
		aiW := m.width - half - 2

		termInner := termPanelStyle.Width(half - 2).Height(m.termVP.Height + 2).Render(m.termVP.View())
		aiInner := aiPanelStyle.Width(aiW - 2).Height(m.aiVP.Height + 2).Render(m.aiVP.View())

		panels := lipgloss.JoinHorizontal(lipgloss.Top, termInner, aiInner)
		return lipgloss.JoinVertical(lipgloss.Left, panels, statusBar, inputLine)
	}

	// Single terminal panel.
	termInner := termPanelStyle.Width(m.width - 2).Height(m.termVP.Height + 2).Render(m.termVP.View())
	return lipgloss.JoinVertical(lipgloss.Left, termInner, statusBar, inputLine)
}

// ── Layout helpers ────────────────────────────────────────────────────────────

// recalcViewports sizes the viewports to fit the current terminal dimensions.
// Reserved rows: 1 status bar + 1 input + 2 border top/bottom = 4 rows.
func (m *AppModel) recalcViewports() {
	const reservedRows = 5 // border top + border bottom + status + input + padding
	const reservedCols = 4 // border left + right + padding

	vpHeight := m.height - reservedRows
	if vpHeight < 1 {
		vpHeight = 1
	}

	if m.aiEnabled {
		half := m.width/2 - reservedCols
		if half < 1 {
			half = 1
		}
		m.termVP.Width = half
		m.termVP.Height = vpHeight
		m.aiVP.Width = m.width - m.width/2 - reservedCols
		m.aiVP.Height = vpHeight
	} else {
		m.termVP.Width = m.width - reservedCols
		m.termVP.Height = vpHeight
	}
	m.syncViewport()
	m.syncAIViewport()
}

func (m *AppModel) syncViewport() {
	m.termVP.SetContent(strings.Join(m.output, "\n"))
	m.termVP.GotoBottom()
}

func (m *AppModel) syncAIViewport() {
	if len(m.aiHistory) > 0 {
		m.aiVP.SetContent(strings.Join(m.aiHistory, "\n"))
		m.aiVP.GotoBottom()
	}
}

// ── Output helpers ────────────────────────────────────────────────────────────

func (m *AppModel) addOutput(line string) {
	m.output = append(m.output, line)
	if len(m.output) > 2000 {
		m.output = m.output[len(m.output)-2000:]
	}
	m.syncViewport()
}

func (m *AppModel) addAIOutput(line string) {
	m.aiHistory = append(m.aiHistory, line)
	if len(m.aiHistory) > 500 {
		m.aiHistory = m.aiHistory[len(m.aiHistory)-500:]
	}
	m.syncAIViewport()
}

// ── AI control ────────────────────────────────────────────────────────────────

func (m *AppModel) openAI() tea.Cmd {
	if !m.cfg.AIEnabled {
		m.addOutput(errorStyle.Render("AI is disabled. Edit ~/.synapse/config.json to enable."))
		return nil
	}
	if m.aiEnabled {
		m.addOutput(dimStyle.Render("AI is already open."))
		return nil
	}
	bridge, err := ai.NewBridge(m.cfg)
	if err != nil {
		m.addOutput(errorStyle.Render("Failed to start AI: " + err.Error()))
		return nil
	}
	m.aiBridge = bridge
	m.aiSession = ai.NewSession()
	m.aiEnabled = true
	m.addAIOutput(aiOutputStyle.Render("  Synapse AI ready."))
	m.addAIOutput(dimStyle.Render("  Type natural language or ask questions."))
	m.addOutput(aiOutputStyle.Render("AI assistant opened. →"))
	m.recalcViewports()
	return m.listenAI()
}

func (m *AppModel) closeAI() tea.Cmd {
	if !m.aiEnabled {
		m.addOutput(dimStyle.Render("AI is not open."))
		return nil
	}
	if m.aiBridge != nil {
		m.aiBridge.Stop()
		m.aiBridge = nil
	}
	m.aiSession = nil
	m.aiEnabled = false
	m.aiHistory = []string{}
	m.addOutput(dimStyle.Render("AI assistant closed."))
	m.recalcViewports()
	return nil
}

// ── Commands ──────────────────────────────────────────────────────────────────

func (m *AppModel) runCommand(command string) tea.Cmd {
	exec := m.executor
	return func() tea.Msg {
		return commandResultMsg{exec.Run(command)}
	}
}

func (m *AppModel) aiTranslate(text string) tea.Cmd {
	bridge := m.aiBridge
	return func() tea.Msg {
		msg, err := bridge.Translate(text)
		if err != nil {
			return errMsg{err}
		}
		return aiResponseMsg{msg}
	}
}

func (m *AppModel) listenAI() tea.Cmd {
	bridge := m.aiBridge
	return func() tea.Msg {
		msg, err := bridge.Receive()
		if err != nil {
			return errMsg{err}
		}
		return aiResponseMsg{msg}
	}
}

// ── Utilities ─────────────────────────────────────────────────────────────────

func looksLikeNaturalLanguage(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	for _, prefix := range []string{
		"show me", "find all", "move all", "copy all", "delete all",
		"list all", "create a", "rename all", "compress all",
		"what", "how many", "how do", "can you", "please",
		"shift all", "sort all",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}