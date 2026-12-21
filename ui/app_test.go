package ui

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/synapse-terminal/synapse/config"
)

func newTestApp(t *testing.T, w, h int) AppModel {
	t.Helper()
	m := *NewAppModel(&config.Config{UserName: "Tester"})
	model, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return model.(AppModel)
}

func update(t *testing.T, m AppModel, msg tea.Msg) (AppModel, tea.Cmd) {
	t.Helper()
	model, cmd := m.Update(msg)
	return model.(AppModel), cmd
}

func typeText(t *testing.T, m AppModel, text string) AppModel {
	t.Helper()
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
	return m
}

func checkFits(t *testing.T, view string, w, h int) {
	t.Helper()
	lines := strings.Split(view, "\n")
	if len(lines) != h {
		t.Fatalf("%dx%d: view has %d lines, want %d", w, h, len(lines), h)
	}
	for i, line := range lines {
		if got := ansi.StringWidth(line); got > w {
			t.Fatalf("%dx%d: line %d is %d wide: %q", w, h, i, got, ansi.Strip(line))
		}
	}
	if !strings.HasPrefix(ansi.Strip(lines[0]), "╭") {
		t.Fatalf("%dx%d: top border missing, first line %q", w, h, ansi.Strip(lines[0]))
	}
}

func TestViewFitsWindow(t *testing.T) {
	sizes := [][2]int{{80, 24}, {120, 40}, {100, 30}, {30, 8}, {200, 60}, {81, 25}}
	for _, size := range sizes {
		for _, ai := range []bool{false, true} {
			w, h := size[0], size[1]
			m := newTestApp(t, w, h)
			m.aiEnabled = ai
			m.recalcViewports()
			for i := 0; i < 300; i++ {
				m.addOutput(fmt.Sprintf("line %d %s", i, strings.Repeat("long ", i%40)))
			}
			m.addAIOutput("AI says something fairly long that needs to wrap inside the side panel to fit")
			m.executor.SetWorkDir(t.TempDir())
			checkFits(t, m.View(), w, h)
			m.running = nil
			m.pendingPreview = "ls -la"
			checkFits(t, m.View(), w, h)
		}
	}
}

func TestTinyWindowDoesNotOverflow(t *testing.T) {
	m := newTestApp(t, 20, 5)
	view := m.View()
	if lipgloss.Height(view) > 5 {
		t.Fatalf("height %d", lipgloss.Height(view))
	}
	for _, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(line) > 20 {
			t.Fatalf("too wide: %q", line)
		}
	}
}

func TestTypingDoesNotScrollOutput(t *testing.T) {
	m := newTestApp(t, 80, 24)
	for i := 0; i < 200; i++ {
		m.addOutput(fmt.Sprintf("line %d", i))
	}
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
	offset := m.termVP.YOffset
	if offset == 0 || m.termVP.AtBottom() {
		t.Fatal("page up did not scroll")
	}
	for _, r := range "bfjkud q" {
		m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if m.termVP.YOffset != offset {
		t.Fatalf("typing scrolled the output from %d to %d", offset, m.termVP.YOffset)
	}
	if m.input.Value() != "bfjkud q" {
		t.Fatalf("input = %q", m.input.Value())
	}
}

func TestBurstOfWordsIsTypedLiterally(t *testing.T) {
	m := newTestApp(t, 80, 24)
	for _, word := range []string{"delete", " ", "home", " ", "end", " ", "up", " ", "enter", " ", "ctrl+c", " ", "left"} {
		m = typeText(t, m, word)
	}
	if got := m.input.Value(); got != "delete home end up enter ctrl+c left" {
		t.Fatalf("input = %q", got)
	}
}

func TestPasteIsInserted(t *testing.T) {
	m := newTestApp(t, 80, 24)
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("echo enter delete"), Paste: true})
	if got := m.input.Value(); got != "echo enter delete" {
		t.Fatalf("input = %q", got)
	}
}

func runToCompletion(t *testing.T, m AppModel, cmd tea.Cmd) AppModel {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for cmd != nil {
		if time.Now().After(deadline) {
			t.Fatal("command did not finish")
		}
		msg := cmd()
		switch msg.(type) {
		case procOutputMsg, procDoneMsg:
		default:
			t.Fatalf("unexpected message %T", msg)
		}
		m, cmd = update(t, m, msg)
	}
	return m
}

func submit(t *testing.T, m AppModel, line string) (AppModel, tea.Cmd) {
	t.Helper()
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(line), Paste: true})
	return update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
}

func TestRunCommandShowsOutput(t *testing.T) {
	m := newTestApp(t, 100, 30)
	line := "echo hello-from-test"
	m, cmd := submit(t, m, line)
	if m.running == nil {
		t.Fatal("command not running")
	}
	m = runToCompletion(t, m, cmd)
	if m.running != nil {
		t.Fatal("still running")
	}
	if !strings.Contains(ansi.Strip(m.out.content()), "hello-from-test") {
		t.Fatalf("output missing: %q", m.out.content())
	}
}

func TestCtrlCStopsCommandInsteadOfQuitting(t *testing.T) {
	m := newTestApp(t, 100, 30)
	line := "sleep 30"
	if runtime.GOOS == "windows" {
		line = "Start-Sleep -Seconds 30"
	}
	m, cmd := submit(t, m, line)
	if m.running == nil {
		t.Fatal("command not running")
	}
	time.Sleep(300 * time.Millisecond)
	m, quit := update(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	if quit != nil {
		if _, ok := quit().(tea.QuitMsg); ok {
			t.Fatal("Ctrl+C quit Synapse")
		}
	}
	start := time.Now()
	m = runToCompletion(t, m, cmd)
	if time.Since(start) > 10*time.Second {
		t.Fatalf("stopping took %v", time.Since(start))
	}
	if !strings.Contains(ansi.Strip(m.out.content()), "stopped") {
		t.Fatalf("no stopped message: %q", ansi.Strip(m.out.content()))
	}
	m, quit = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	if quit != nil {
		t.Fatal("Ctrl+C with nothing running should only show a hint")
	}
	if !strings.Contains(ansi.Strip(m.out.content()), "Ctrl+Q") {
		t.Fatal("no quit hint")
	}
	_, quit = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlQ})
	if quit == nil {
		t.Fatal("Ctrl+Q did not quit")
	}
	if _, ok := quit().(tea.QuitMsg); !ok {
		t.Fatal("Ctrl+Q did not quit")
	}
}

func TestEnterWhileRunningKeepsInput(t *testing.T) {
	m := newTestApp(t, 100, 30)
	line := "sleep 5"
	if runtime.GOOS == "windows" {
		line = "Start-Sleep -Seconds 5"
	}
	m, cmd := submit(t, m, line)
	m = typeText(t, m, "ls")
	m, extra := update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if extra != nil {
		t.Fatal("second command started while the first was running")
	}
	if m.input.Value() != "ls" {
		t.Fatalf("input lost: %q", m.input.Value())
	}
	m.running.Kill()
	runToCompletion(t, m, cmd)
}

func TestClearAndExitWords(t *testing.T) {
	m := newTestApp(t, 100, 30)
	m.addOutput("something")
	m, cmd := submit(t, m, "clear")
	if cmd != nil || strings.Contains(m.out.content(), "something") {
		t.Fatal("clear did not clear the output")
	}
	m, cmd = submit(t, m, "exit")
	if cmd != nil || !strings.Contains(ansi.Strip(m.out.content()), "Ctrl+Q") {
		t.Fatal("exit should explain how to quit")
	}
}

func TestOnboardingHandoffKeepsWindowSize(t *testing.T) {
	o := *NewOnboardingModel(&config.Config{})
	model, _ := o.Update(tea.WindowSizeMsg{Width: 90, Height: 28})
	model, cmd := model.Update(onboardingDoneMsg{cfg: &config.Config{UserName: "Sam", OnboardingComplete: true}})
	app, ok := model.(*AppModel)
	if !ok {
		t.Fatalf("model is %T", model)
	}
	var next tea.Model = app
	for _, msg := range collect(cmd) {
		if size, ok := msg.(tea.WindowSizeMsg); ok {
			next, _ = next.Update(size)
		}
	}
	view := next.View()
	if strings.Contains(view, "Loading Synapse") {
		t.Fatal("app is stuck on the loading screen after onboarding")
	}
	checkFits(t, view, 90, 28)
}

func collect(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if batch, ok := msg.(tea.BatchMsg); ok {
			var out []tea.Msg
			for _, c := range batch {
				out = append(out, collect(c)...)
			}
			return out
		}
		return []tea.Msg{msg}
	case <-time.After(2 * time.Second):
		return nil
	}
}

func TestStatusBarShortensLongFolders(t *testing.T) {
	m := newTestApp(t, 60, 20)
	deep := t.TempDir()
	m.executor.SetWorkDir(deep)
	bar := m.statusBar()
	if ansi.StringWidth(bar) > 60 {
		t.Fatalf("status bar too wide: %d", ansi.StringWidth(bar))
	}
	if got := truncateLeft("/very/long/path/to/project", 12); ansi.StringWidth(got) > 12 || !strings.HasPrefix(got, "…") {
		t.Fatalf("truncateLeft = %q", got)
	}
}
