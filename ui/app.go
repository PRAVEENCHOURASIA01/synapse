package ui

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/synapse-terminal/synapse/ai"
	"github.com/synapse-terminal/synapse/config"
	"github.com/synapse-terminal/synapse/terminal"
)

// ── Message types ─────────────────────────────────────────────────────────────

type errMsg struct{ err error }

type procOutputMsg struct {
	proc  *terminal.Process
	lines []terminal.Line
}

type procDoneMsg struct {
	proc   *terminal.Process
	result *terminal.Result
}

type terminalDoneMsg struct {
	run *terminal.TerminalRun
	err error
}

const (
	outputLimit = 5000
	aiLimit     = 500
)

type aiMsg struct {
	bridge *ai.Bridge
	msg    ai.Message
	closed bool
}

const previewHint = "  Type y and press Enter to run it, e to change it first, or n to cancel."

const setupHint = "To set it up, quit Synapse with Ctrl+Q and run: synapse --setup"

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
	aiReady   bool
	aiModel   bool
	aiPending int
	aiAsking  bool

	out   *outputLog
	aiLog *outputLog

	running       *terminal.Process
	stopping      bool
	quitHintShown bool

	pendingPreview string

	width  int
	height int
	ready  bool
}

// NewAppModel creates the main application model.
func NewAppModel(cfg *config.Config) *AppModel {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "enter command or ask AI..."
	ti.Focus()
	ti.CharLimit = 8192
	ti.Cursor.Blink = false

	shell, err := terminal.Detect()

	m := &AppModel{
		cfg:      cfg,
		input:    ti,
		termVP:   newScrollView(),
		aiVP:     newScrollView(),
		executor: terminal.NewExecutor(shell),
		out:      newOutputLog(outputLimit),
		aiLog:    newOutputLog(aiLimit),
	}
	m.addOutput(RenderSessionHeader(cfg.UserName))
	if err != nil {
		m.addOutput(errorStyle.Render("Synapse could not find a shell to run commands: " + err.Error()))
	}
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

		switch msg.String() {
		case "ctrl+q":
			return m, m.quit()
		case "ctrl+c":
			return m, m.interrupt()
		case "ctrl+o":
			m.termVP.LineUp(5)
			return m, nil
		case "ctrl+p":
			m.termVP.LineDown(5)
			return m, nil
		case "pgup":
			m.termVP.ViewUp()
			return m, nil
		case "pgdown":
			m.termVP.ViewDown()
			return m, nil
		case "up":
			m.termVP.LineUp(1)
			return m, nil
		case "down":
			m.termVP.LineDown(1)
			return m, nil
		case "esc":
			if m.pendingPreview != "" {
				m.cancelPreview()
				return m, nil
			}
		}

		if msg.String() == "enter" {
			return m, m.submit()
		}

	case procOutputMsg:
		if msg.proc != m.running {
			return m, nil
		}
		m.appendProcLines(msg.lines)
		return m, waitProc(msg.proc)

	case procDoneMsg:
		if msg.proc != m.running {
			return m, nil
		}
		m.finishCommand(msg.result)
		return m, nil

	case terminalDoneMsg:
		m.finishTerminal(msg.run, msg.err)
		return m, tea.EnableMouseCellMotion

	case aiMsg:
		if msg.bridge == nil || msg.bridge != m.aiBridge {
			return m, nil
		}
		if msg.closed {
			m.aiStopped("it closed without saying why")
			return m, nil
		}
		m.handleAI(msg.msg)
		if m.aiBridge == msg.bridge {
			return m, listenAI(msg.bridge)
		}
		return m, nil

	case errMsg:
		m.addOutput(errorStyle.Render("error: " + msg.err.Error()))
		return m, nil

	case tea.MouseMsg:
		var cmd tea.Cmd
		if m.aiEnabled && msg.X >= m.termPanelWidth() {
			m.aiVP, cmd = m.aiVP.Update(msg)
		} else {
			m.termVP, cmd = m.termVP.Update(msg)
		}
		return m, cmd
	}

	var inputCmd tea.Cmd
	m.input, inputCmd = m.input.Update(msg)
	cmds = append(cmds, inputCmd)
	return m, tea.Batch(cmds...)
}

func splitKeyBurst(msg tea.KeyMsg) []tea.Msg {
	if msg.Type != tea.KeyRunes || msg.Paste || len(msg.Runes) < 2 {
		return nil
	}
	parts := make([]tea.Msg, len(msg.Runes))
	for i, r := range msg.Runes {
		parts[i] = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}, Alt: msg.Alt}
	}
	return parts
}

func newScrollView() viewport.Model {
	vp := viewport.New(0, 0)
	vp.KeyMap = viewport.KeyMap{}
	vp.MouseWheelEnabled = true
	vp.MouseWheelDelta = 3
	return vp
}

// ── View ──────────────────────────────────────────────────────────────────────

func (m AppModel) View() string {
	if !m.ready {
		return "\n  Loading Synapse...\n"
	}
	inputLine := ansi.Truncate(inputPromptStyle.Render("❯ ")+m.input.View(), m.width, "")
	if m.width < minWidth || m.height < minHeight {
		note := ansi.Truncate(hintStyle.Render("Make the window bigger to see Synapse's output."), m.width, "")
		return note + "\n" + inputLine
	}

	innerH := m.height - 4
	var panels string
	if m.aiEnabled {
		leftW := m.termPanelWidth()
		rightW := m.width - leftW
		left := termPanelStyle.Width(leftW - 2).Height(innerH).Render(m.termVP.View())
		right := aiPanelStyle.Width(rightW - 2).Height(innerH).Render(m.aiVP.View())
		panels = lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	} else {
		panels = termPanelStyle.Width(m.width - 2).Height(innerH).Render(m.termVP.View())
	}
	return panels + "\n" + m.statusBar() + "\n" + inputLine
}

const (
	minWidth  = 30
	minHeight = 8
)

func (m AppModel) termPanelWidth() int {
	if m.aiEnabled {
		return m.width / 2
	}
	return m.width
}

func (m AppModel) statusBar() string {
	base := statusBarStyle
	aiText := "AI off"
	aiStyle := base
	switch {
	case m.aiBridge != nil && !m.aiReady:
		aiText = "AI loading…"
		aiStyle = base.Foreground(lipgloss.Color("#FFD700"))
	case m.aiBridge != nil && m.aiModel:
		aiText = "AI on"
		aiStyle = base.Foreground(lipgloss.Color("#00FF88"))
	case m.aiBridge != nil:
		aiText = "AI: no model"
		aiStyle = base.Foreground(lipgloss.Color("#FFD700"))
	case m.aiEnabled:
		aiText = "AI stopped"
		aiStyle = base.Foreground(lipgloss.Color("#FF5555"))
	}
	right := "PgUp/PgDn scroll · Ctrl+Q quit"
	rightStyle := base.Foreground(lipgloss.Color("#888888"))
	switch {
	case m.running != nil:
		right = "running… Ctrl+C stops it"
		rightStyle = base.Foreground(lipgloss.Color("#FFD700"))
	case m.pendingPreview != "":
		right = "y+Enter runs · e edits · Esc cancels"
		rightStyle = base.Foreground(lipgloss.Color("#FFD700"))
	case m.aiPending != 0:
		right = "AI is thinking… Ctrl+C cancels"
		rightStyle = base.Foreground(lipgloss.Color("#FFD700"))
	}
	dir := displayPath(m.executor.WorkDir())
	room := m.width - 2 - ansi.StringWidth(aiText) - 2 - ansi.StringWidth(right) - 2
	if room < 8 {
		right = ""
		room = m.width - 2 - ansi.StringWidth(aiText) - 2
	}
	dir = truncateLeft(dir, room)
	gap := m.width - 1 - ansi.StringWidth(aiText) - 2 - ansi.StringWidth(dir) - ansi.StringWidth(right) - 1
	if gap < 0 {
		gap = 0
	}
	bar := base.Render(" ") + aiStyle.Render(aiText) + base.Render("  "+dir+strings.Repeat(" ", gap)) + rightStyle.Render(right) + base.Render(" ")
	return ansi.Truncate(bar, m.width, "")
}

func displayPath(dir string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if dir == home {
			return "~"
		}
		if strings.HasPrefix(dir, home+string(os.PathSeparator)) {
			return "~" + dir[len(home):]
		}
	}
	return dir
}

func truncateLeft(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= width {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && ansi.StringWidth(string(runes))+1 > width {
		runes = runes[1:]
	}
	return "…" + string(runes)
}

func (m *AppModel) recalcViewports() {
	innerH := m.height - 4
	if innerH < 1 {
		innerH = 1
	}
	leftW := m.termPanelWidth()
	m.termVP.Width = max(1, leftW-2)
	m.termVP.Height = innerH
	if m.aiEnabled {
		m.aiVP.Width = max(1, m.width-leftW-2)
		m.aiVP.Height = innerH
	}
	m.input.Width = max(1, m.width-3)
	m.out.setWidth(m.termVP.Width)
	m.termVP.SetContent(m.out.content())
	m.termVP.GotoBottom()
	m.syncAIViewport()
}

func (m *AppModel) syncViewport() {
	m.out.setWidth(m.termVP.Width)
	follow := m.termVP.AtBottom()
	m.termVP.SetContent(m.out.content())
	if follow {
		m.termVP.GotoBottom()
	}
}

func (m *AppModel) syncAIViewport() {
	m.aiLog.setWidth(m.aiVP.Width)
	m.aiVP.SetContent(m.aiLog.content())
	m.aiVP.GotoBottom()
}

func (m *AppModel) addOutput(line string) {
	m.out.add(line)
	m.syncViewport()
}

func (m *AppModel) addAIOutput(line string) {
	m.aiLog.add(line)
	m.syncAIViewport()
}

var (
	errStyleOnce sync.Once
	errPrefix    string
	errSuffix    string
)

func stderrText(s string) string {
	errStyleOnce.Do(func() {
		r := errorStyle.Render("\x00")
		if i := strings.IndexByte(r, 0); i >= 0 {
			errPrefix, errSuffix = r[:i], r[i+1:]
		}
	})
	return errPrefix + s + errSuffix
}

func (m *AppModel) appendProcLines(lines []terminal.Line) {
	texts := make([]string, len(lines))
	for i, l := range lines {
		if l.Err {
			texts[i] = stderrText(l.Text)
		} else {
			texts[i] = l.Text
		}
	}
	partial := len(lines) > 0 && lines[len(lines)-1].Partial
	m.out.addLines(texts, partial)
	m.syncViewport()
}

func waitProc(p *terminal.Process) tea.Cmd {
	return func() tea.Msg {
		lines, ok := <-p.Output()
		if !ok {
			return procDoneMsg{proc: p, result: p.Result()}
		}
		return procOutputMsg{proc: p, lines: lines}
	}
}

func (m *AppModel) quit() tea.Cmd {
	if m.running != nil {
		m.running.Kill()
		m.running = nil
	}
	if m.aiBridge != nil {
		m.aiBridge.StopWithin(time.Second)
		m.aiBridge = nil
	}
	return tea.Quit
}

func (m *AppModel) interrupt() tea.Cmd {
	if m.running != nil {
		if !m.stopping {
			m.stopping = true
			m.running.Cancel()
			m.addOutput(dimStyle.Render("  stopping…"))
		}
		return nil
	}
	if m.input.Value() != "" {
		m.input.SetValue("")
		return nil
	}
	if m.pendingPreview != "" {
		m.cancelPreview()
		return nil
	}
	if m.aiPending != 0 {
		m.aiPending = 0
		m.addOutput(dimStyle.Render("  stopped waiting for the AI"))
		return nil
	}
	if !m.quitHintShown {
		m.quitHintShown = true
		m.addOutput(hintStyle.Render("  Nothing is running. Press Ctrl+Q to quit Synapse."))
	}
	return nil
}

func (m *AppModel) submit() tea.Cmd {
	raw := strings.TrimSpace(m.input.Value())
	if raw == "" {
		if m.pendingPreview != "" {
			m.addOutput(hintStyle.Render(previewHint))
		}
		return nil
	}
	if m.running != nil {
		m.addOutput(hintStyle.Render("  A command is still running. Wait for it to finish or press Ctrl+C to stop it."))
		return nil
	}
	m.input.SetValue("")
	m.quitHintShown = false

	if m.pendingPreview != "" {
		preview := m.pendingPreview
		m.pendingPreview = ""
		switch strings.ToLower(raw) {
		case "y", "yes":
			return m.runCommand(preview)
		case "e", "edit":
			m.input.SetValue(preview)
			m.input.CursorEnd()
			return nil
		case "n", "no":
			m.addOutput(dimStyle.Render("  cancelled"))
			return nil
		}
	}

	if m.aiPending != 0 {
		switch strings.ToLower(raw) {
		case "y", "yes", "e", "edit":
			if m.aiAsking {
				m.addOutput(hintStyle.Render("  The AI is still answering your question. Wait for its answer."))
			} else {
				m.addOutput(hintStyle.Render("  The AI is still working out the command. Wait for its suggestion, then type y."))
			}
			return nil
		case "n", "no":
			m.aiPending = 0
			m.addOutput(dimStyle.Render("  stopped waiting for the AI"))
			return nil
		}
	}

	switch strings.ToLower(raw) {
	case "open my ai":
		return m.openAI()
	case "close my ai":
		return m.closeAI()
	case "clear", "cls":
		m.out.clear()
		m.syncViewport()
		return nil
	case "exit", "quit", "logout":
		m.addOutput(cmdEchoStyle.Render("$ " + raw))
		m.addOutput(hintStyle.Render("  To close Synapse, press Ctrl+Q."))
		return nil
	}

	if m.aiEnabled && m.aiSession != nil {
		m.aiSession.RecordCommand(raw)
	}

	if m.aiEnabled && looksLikeNaturalLanguage(raw, m.shellKind()) {
		return m.askAI(raw, strings.HasSuffix(raw, "?"))
	}

	return m.runCommand(raw)
}

func (m *AppModel) runCommand(command string) tea.Cmd {
	m.addOutput(cmdEchoStyle.Render("$ " + command))
	if sh := m.executor.Shell(); sh != nil {
		if need := terminal.NeedsTerminal(command, sh.Kind); need != terminal.NoTerminal {
			return m.runInTerminal(command, need)
		}
	}
	p, err := m.executor.Start(command)
	if err != nil {
		m.addOutput(errorStyle.Render("  Could not run the command: " + err.Error()))
		return nil
	}
	if p.Notice != "" {
		m.addOutput(hintStyle.Render("  " + p.Notice))
	}
	m.running = p
	m.stopping = false
	return waitProc(p)
}

func (m *AppModel) runInTerminal(command string, need terminal.TerminalNeed) tea.Cmd {
	run, err := m.executor.Terminal(command, need.Pause())
	if err != nil {
		m.addOutput(errorStyle.Render("  Could not run the command: " + err.Error()))
		return nil
	}
	m.addOutput(dimStyle.Render("  opened in the full terminal; Synapse comes back when it closes"))
	return tea.Exec(run, func(err error) tea.Msg {
		return terminalDoneMsg{run: run, err: err}
	})
}

func (m *AppModel) finishTerminal(run *terminal.TerminalRun, err error) {
	switch {
	case err != nil:
		m.addOutput(errorStyle.Render("  Synapse could not get the screen back cleanly: " + err.Error()))
	case run.Err != nil:
		m.addOutput(errorStyle.Render("  Could not run the command: " + run.Err.Error()))
	case run.ExitCode != 0:
		m.addOutput(dimStyle.Render(fmt.Sprintf("  exit %d", run.ExitCode)))
	default:
		m.addOutput(dimStyle.Render("  done"))
	}
}

func (m *AppModel) finishCommand(res *terminal.Result) {
	m.running = nil
	m.stopping = false
	switch {
	case res.Err != nil:
		m.addOutput(errorStyle.Render("  error: " + res.Err.Error()))
	case res.Canceled:
		m.addOutput(dimStyle.Render("  stopped"))
	case res.ExitCode != 0:
		m.addOutput(dimStyle.Render(fmt.Sprintf("  exit %d", res.ExitCode)))
		if wantedKeyboard(res.Tail) {
			m.addOutput(hintStyle.Render("  This command wanted to ask you something, but Synapse cannot pass your typing to it. Run it in your usual terminal app instead."))
		}
	}
	if m.aiBridge != nil {
		m.aiBridge.Send(ai.Message{Type: "command", Data: res.Command + "\n" + res.Tail})
	} else if res.ExitCode != 0 && !res.Canceled && looksLikeNaturalLanguage(res.Command, m.shellKind()) {
		m.addOutput(hintStyle.Render("  To have Synapse turn plain English into a command, type `open my ai` first."))
	}
}

var keyboardHints = []string{
	"a terminal is required", "not a terminal", "not a tty", "no tty present", "inappropriate ioctl for device",
	"device not configured", "no such device or address", "input device is not a tty", "could not read username",
	"could not read password", "noninteractive mode", "read and prompt functionality is not available",
	"eoferror", "can't open terminal", "cannot open terminal", "unable to open /dev/tty",
}

func wantedKeyboard(tail string) bool {
	lower := strings.ToLower(tail)
	for _, h := range keyboardHints {
		if strings.Contains(lower, h) {
			return true
		}
	}
	return false
}

func (m *AppModel) shellKind() terminal.Kind {
	if sh := m.executor.Shell(); sh != nil {
		return sh.Kind
	}
	return terminal.KindPOSIX
}

func listenAI(b *ai.Bridge) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-b.Messages()
		return aiMsg{bridge: b, msg: msg, closed: !ok}
	}
}

var newBridge = ai.NewBridge

func (m *AppModel) openAI() tea.Cmd {
	if m.aiBridge != nil {
		m.addOutput(dimStyle.Render("  The AI is already open."))
		return nil
	}
	if !m.cfg.AIEnabled {
		m.addOutput(errorStyle.Render("  The AI is not set up yet."))
		m.addOutput(hintStyle.Render("  " + setupHint))
		return nil
	}
	bridge, err := newBridge(m.cfg)
	if err != nil {
		m.addOutput(errorStyle.Render("  Could not start the AI: " + err.Error()))
		if errors.Is(err, ai.ErrNoPython) {
			m.addOutput(hintStyle.Render("  " + ai.PythonHelp()))
		}
		return nil
	}
	m.aiBridge = bridge
	m.aiReady = false
	m.aiModel = false
	m.aiPending = 0
	if m.aiSession == nil {
		m.aiSession = ai.NewSession()
	}
	if !m.aiEnabled {
		m.aiEnabled = true
		m.recalcViewports()
	}
	m.addAIOutput(aiOutputStyle.Render("  Starting the AI…"))
	m.addOutput(aiOutputStyle.Render("  AI assistant opened →"))
	return listenAI(bridge)
}

func (m *AppModel) closeAI() tea.Cmd {
	if !m.aiEnabled {
		m.addOutput(dimStyle.Render("  The AI is not open."))
		return nil
	}
	if bridge := m.aiBridge; bridge != nil {
		go bridge.Stop()
	}
	m.aiBridge = nil
	m.aiSession = nil
	m.aiEnabled = false
	m.aiReady = false
	m.aiModel = false
	m.aiPending = 0
	m.pendingPreview = ""
	m.aiLog.clear()
	m.addOutput(dimStyle.Render("  AI assistant closed."))
	m.recalcViewports()
	return nil
}

func (m *AppModel) askAI(text string, question bool) tea.Cmd {
	m.addOutput(cmdEchoStyle.Render("» " + text))
	if m.aiBridge == nil {
		m.addOutput(hintStyle.Render("  The AI is not running. Type `open my ai` to start it again."))
		return nil
	}
	shell := ""
	if sh := m.executor.Shell(); sh != nil {
		shell = sh.Path
	}
	kind := "translate"
	if question {
		kind = "query"
	}
	id, err := m.aiBridge.Request(ai.Message{Type: kind, Data: text, Cwd: m.executor.WorkDir(), Shell: shell, OS: runtime.GOOS})
	if err != nil {
		m.addOutput(errorStyle.Render("  AI: " + err.Error()))
		return nil
	}
	m.aiPending = id
	m.aiAsking = question
	m.addAIOutput(cmdEchoStyle.Render("  » " + text))
	if m.aiReady && question {
		m.addOutput(dimStyle.Render("  AI: thinking about your question…"))
	} else if m.aiReady {
		m.addOutput(dimStyle.Render("  AI: working out the command…"))
	} else {
		m.addOutput(dimStyle.Render("  AI: still loading; it will answer as soon as it is ready…"))
	}
	return nil
}

func (m *AppModel) handleAI(msg ai.Message) {
	switch msg.Type {
	case "loading":
		if m.cfg.ModelPath != "" {
			m.addAIOutput(dimStyle.Render("  Loading the AI model. This can take a minute…"))
		}
	case "ready":
		m.aiReady = true
		m.aiModel = msg.Model
		if msg.Model {
			m.addAIOutput(aiOutputStyle.Render("  AI ready (" + msg.Data + ")."))
		} else {
			m.addAIOutput(errorStyle.Render("  " + msg.Data))
			m.addAIOutput(hintStyle.Render("  " + setupHint))
			m.addAIOutput(dimStyle.Render("  Until then Synapse only understands a few fixed phrases."))
		}
		m.addAIOutput(dimStyle.Render("  Type what you want in plain English, for example: find all python files here"))
	case "command_preview":
		if msg.ID == 0 || msg.ID != m.aiPending {
			return
		}
		m.aiPending = 0
		m.pendingPreview = msg.Data
		m.addAIOutput(previewStyle.Render("  ❯ " + msg.Data))
		m.addOutput(previewStyle.Render("  AI suggests: " + msg.Data))
		if deletesFiles(msg.Data) {
			m.addOutput(errorStyle.Render(deleteWarning))
		}
		m.addOutput(hintStyle.Render(previewHint))
	case "error":
		if msg.ID != 0 {
			if msg.ID != m.aiPending {
				return
			}
			m.aiPending = 0
			m.addOutput(errorStyle.Render("  AI: " + msg.Data))
		}
		m.addAIOutput(errorStyle.Render("  " + msg.Data))
	case "response":
		if msg.ID != 0 && msg.ID != m.aiPending {
			return
		}
		m.aiPending = 0
		answer := strings.TrimSpace(msg.Data)
		if answer == "" {
			answer = "The AI had no answer to that. Try asking it another way."
		}
		for _, line := range strings.Split(answer, "\n") {
			m.addAIOutput(aiOutputStyle.Render("  " + line))
			m.addOutput(aiOutputStyle.Render("  " + line))
		}
	case "suggestion":
		m.addAIOutput(previewStyle.Render("  💡 " + msg.Data))
	case "exited":
		m.aiStopped(msg.Data)
	}
}

func (m *AppModel) aiStopped(reason string) {
	m.aiBridge = nil
	m.aiReady = false
	m.aiModel = false
	m.aiPending = 0
	text := "The AI stopped: " + reason
	m.addAIOutput(errorStyle.Render("  " + text))
	if logPath := ai.LogPath(); logPath != "" {
		m.addAIOutput(dimStyle.Render("  Details are saved in " + displayPath(logPath)))
	}
	m.addOutput(errorStyle.Render("  " + text))
	m.addOutput(hintStyle.Render("  Type `open my ai` to start it again."))
}

func (m *AppModel) cancelPreview() {
	m.pendingPreview = ""
	m.addOutput(dimStyle.Render("  cancelled"))
}
