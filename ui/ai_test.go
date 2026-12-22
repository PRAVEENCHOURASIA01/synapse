package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/synapse-terminal/synapse/ai"
	"github.com/synapse-terminal/synapse/config"
)

func testPython(t *testing.T) string {
	t.Helper()
	for _, c := range ai.SystemPythons() {
		if p, ok := ai.CheckPython(c); ok {
			return p
		}
	}
	t.Skip("no Python 3.10+ on this machine")
	return ""
}

func newAIApp(t *testing.T) (AppModel, string) {
	t.Helper()
	python := testPython(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SYNAPSE_PYTHON_PATH", python)
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "hello.py"), []byte("print(1)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := *NewAppModel(&config.Config{UserName: "Tester", AIEnabled: true})
	if err := m.executor.SetWorkDir(work); err != nil {
		t.Fatal(err)
	}
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	var mu sync.Mutex
	var bridges []*ai.Bridge
	newBridge = func(cfg *config.Config) (*ai.Bridge, error) {
		b, err := ai.NewBridge(cfg)
		if b != nil {
			mu.Lock()
			bridges = append(bridges, b)
			mu.Unlock()
		}
		return b, err
	}
	t.Cleanup(func() {
		newBridge = ai.NewBridge
		mu.Lock()
		defer mu.Unlock()
		for _, b := range bridges {
			b.StopWithin(5 * time.Second)
			<-b.Done()
		}
	})
	return m, work
}

func pumpAI(t *testing.T, m AppModel, cmd tea.Cmd, done func(AppModel) bool) (AppModel, tea.Cmd) {
	t.Helper()
	deadline := time.After(60 * time.Second)
	for !done(m) {
		if cmd == nil {
			t.Fatalf("not listening to the AI; output:\n%s", ansi.Strip(m.out.content()))
		}
		ch := make(chan tea.Msg, 1)
		go func(c tea.Cmd) { ch <- c() }(cmd)
		select {
		case msg := <-ch:
			if _, ok := msg.(aiMsg); !ok {
				t.Fatalf("unexpected message %T", msg)
			}
			m, cmd = update(t, m, msg)
		case <-deadline:
			t.Fatalf("timed out; output:\n%s\nAI panel:\n%s", ansi.Strip(m.out.content()), ansi.Strip(m.aiLog.content()))
		}
	}
	return m, cmd
}

func expectedFind() string {
	if runtime.GOOS == "windows" {
		return "Get-ChildItem -Path '.' -Recurse -Filter *.py"
	}
	return "find . -name '*.py'"
}

func TestAIPreviewNeedsTypedConfirmation(t *testing.T) {
	m, _ := newAIApp(t)
	m, listen := submit(t, m, "open my ai")
	if m.aiBridge == nil {
		t.Fatalf("AI did not start:\n%s", ansi.Strip(m.out.content()))
	}
	if !strings.Contains(m.statusBar(), "AI loading") {
		t.Fatalf("status bar while loading: %q", ansi.Strip(m.statusBar()))
	}
	m, listen = pumpAI(t, m, listen, func(m AppModel) bool { return m.aiReady })
	if m.aiModel {
		t.Fatal("no model was configured but the engine says it has one")
	}
	if !strings.Contains(ansi.Strip(m.aiLog.content()), "No AI model has been set up yet") {
		t.Fatalf("AI panel does not explain the missing model:\n%s", ansi.Strip(m.aiLog.content()))
	}

	m, _ = submit(t, m, "find all python files here")
	if m.aiPending == 0 {
		t.Fatalf("request not sent:\n%s", ansi.Strip(m.out.content()))
	}
	m, listen = pumpAI(t, m, listen, func(m AppModel) bool { return m.pendingPreview != "" })
	if m.pendingPreview != expectedFind() {
		t.Fatalf("preview = %q", m.pendingPreview)
	}
	if !strings.Contains(ansi.Strip(m.statusBar()), "y+Enter runs") {
		t.Fatalf("status bar: %q", ansi.Strip(m.statusBar()))
	}

	m = typeText(t, m, "y")
	if m.running != nil || m.pendingPreview == "" {
		t.Fatal("a single key press ran the suggestion")
	}
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.running != nil || m.pendingPreview == "" {
		t.Fatal("Enter on an empty line ran the suggestion")
	}

	m, _ = submit(t, m, "n")
	if m.pendingPreview != "" || m.running != nil {
		t.Fatal("n did not cancel")
	}

	m, _ = submit(t, m, "find all python files here")
	m, listen = pumpAI(t, m, listen, func(m AppModel) bool { return m.pendingPreview != "" })
	m, _ = submit(t, m, "e")
	if m.input.Value() != expectedFind() || m.pendingPreview != "" {
		t.Fatalf("edit put %q in the input", m.input.Value())
	}
	m.input.SetValue("")

	m, _ = submit(t, m, "find all python files here")
	m, listen = pumpAI(t, m, listen, func(m AppModel) bool { return m.pendingPreview != "" })
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.pendingPreview != "" {
		t.Fatal("Esc did not cancel")
	}

	m, _ = submit(t, m, "find all python files here")
	m, listen = pumpAI(t, m, listen, func(m AppModel) bool { return m.pendingPreview != "" })
	m, run := submit(t, m, "y")
	if m.running == nil {
		t.Fatalf("y did not run the suggestion:\n%s", ansi.Strip(m.out.content()))
	}
	m = runToCompletion(t, m, run)
	out := ansi.Strip(m.out.content())
	if !strings.Contains(out, "hello.py") {
		t.Fatalf("command output missing:\n%s", out)
	}
	if strings.Count(out, "$ "+expectedFind()) != 1 {
		t.Fatalf("command should be echoed once:\n%s", out)
	}

	m, _ = submit(t, m, "tell me a joke about cats")
	m, _ = pumpAI(t, m, listen, func(m AppModel) bool { return m.aiPending == 0 })
	if m.pendingPreview != "" || !strings.Contains(ansi.Strip(m.out.content()), "No AI model is loaded") {
		t.Fatalf("unknown request without a model should explain itself:\n%s", ansi.Strip(m.out.content()))
	}
}

func TestAIEngineCrashIsReportedAndCanRestart(t *testing.T) {
	m, _ := newAIApp(t)
	m, listen := submit(t, m, "open my ai")
	m, listen = pumpAI(t, m, listen, func(m AppModel) bool { return m.aiReady })
	if err := m.aiBridge.Send(ai.Message{Type: "quit"}); err != nil {
		t.Fatal(err)
	}
	m, _ = pumpAI(t, m, listen, func(m AppModel) bool { return m.aiBridge == nil })
	out := ansi.Strip(m.out.content())
	if !strings.Contains(out, "The AI stopped") || !strings.Contains(out, "open my ai") {
		t.Fatalf("crash not explained:\n%s", out)
	}
	if !strings.Contains(ansi.Strip(m.statusBar()), "AI stopped") {
		t.Fatalf("status bar: %q", ansi.Strip(m.statusBar()))
	}
	m, _ = submit(t, m, "find all python files here")
	if !strings.Contains(ansi.Strip(m.out.content()), "The AI is not running") {
		t.Fatalf("request after crash:\n%s", ansi.Strip(m.out.content()))
	}
	m, listen = submit(t, m, "open my ai")
	m, _ = pumpAI(t, m, listen, func(m AppModel) bool { return m.aiReady })
	if m.aiBridge == nil {
		t.Fatal("AI did not restart")
	}
}

func TestCtrlCCancelsWaitingForAI(t *testing.T) {
	m, _ := newAIApp(t)
	m, listen := submit(t, m, "open my ai")
	m, listen = pumpAI(t, m, listen, func(m AppModel) bool { return m.aiReady })
	m, _ = submit(t, m, "find all python files here")
	if m.aiPending == 0 {
		t.Fatal("request not sent")
	}
	m, _ = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	if m.aiPending != 0 {
		t.Fatal("Ctrl+C did not stop waiting")
	}
	m, _ = submit(t, m, "list all files in this folder")
	m, _ = pumpAI(t, m, listen, func(m AppModel) bool { return m.pendingPreview != "" })
	want := "ls -la ."
	if runtime.GOOS == "windows" {
		want = "Get-ChildItem -Force '.'"
	}
	if m.pendingPreview != want {
		t.Fatalf("the cancelled request's answer was used: %q", m.pendingPreview)
	}
}

func TestAIOffHintsAfterEnglishFails(t *testing.T) {
	m := newTestApp(t, 100, 30)
	m, cmd := submit(t, m, "zzqx please list my files")
	m = runToCompletion(t, m, cmd)
	if !strings.Contains(ansi.Strip(m.out.content()), "open my ai") {
		t.Fatalf("no hint:\n%s", ansi.Strip(m.out.content()))
	}
}

func TestOpenAIWhenTurnedOff(t *testing.T) {
	m := newTestApp(t, 100, 30)
	m, cmd := submit(t, m, "open my ai")
	if cmd != nil || m.aiBridge != nil || m.aiEnabled {
		t.Fatal("AI opened although it is turned off")
	}
	if !strings.Contains(ansi.Strip(m.out.content()), "synapse --setup") {
		t.Fatalf("no explanation:\n%s", ansi.Strip(m.out.content()))
	}
}

func TestDeletingSuggestionShowsWarning(t *testing.T) {
	m := *NewAppModel(&config.Config{UserName: "Tester"})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	m.aiPending = 7
	m.handleAI(ai.Message{Type: "command_preview", ID: 7, Data: "rm -rf */*"})
	out := ansi.Strip(m.out.content())
	if !strings.Contains(out, "AI suggests: rm -rf */*") || !strings.Contains(out, "Careful: this command deletes") {
		t.Fatalf("no warning for a deleting command:\n%s", out)
	}
	m.aiPending = 8
	m.handleAI(ai.Message{Type: "command_preview", ID: 8, Data: "ls -lhS"})
	out = ansi.Strip(m.out.content())
	if strings.Count(out, "Careful: this command deletes") != 1 {
		t.Fatalf("a safe command was given a warning:\n%s", out)
	}
	if m.pendingPreview != "ls -lhS" {
		t.Fatalf("preview = %q", m.pendingPreview)
	}
}

func TestAnswerTypedBeforeSuggestionArrivesIsNotRun(t *testing.T) {
	for _, answer := range []string{"y", "yes", "e"} {
		m := *NewAppModel(&config.Config{UserName: "Tester"})
		m, _ = update(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
		m.aiPending = 3
		m, _ = submit(t, m, answer)
		if m.running != nil {
			t.Fatalf("%q was run as a command while the AI was still thinking", answer)
		}
		if m.aiPending != 3 || !strings.Contains(ansi.Strip(m.out.content()), "Wait for its suggestion") {
			t.Fatalf("%q: no waiting hint:\n%s", answer, ansi.Strip(m.out.content()))
		}
		m.handleAI(ai.Message{Type: "command_preview", ID: 3, Data: "ls -t"})
		if m.pendingPreview != "ls -t" {
			t.Fatalf("%q: the suggestion that arrived afterwards was lost", answer)
		}
	}
	m := *NewAppModel(&config.Config{UserName: "Tester"})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	m.aiPending = 4
	m, _ = submit(t, m, "n")
	if m.running != nil || m.aiPending != 0 || !strings.Contains(ansi.Strip(m.out.content()), "stopped waiting") {
		t.Fatalf("n should stop waiting for the AI:\n%s", ansi.Strip(m.out.content()))
	}
}

func TestQuestionIsAnsweredNotTurnedIntoACommand(t *testing.T) {
	m, _ := newAIApp(t)
	m, listen := submit(t, m, "open my ai")
	m, listen = pumpAI(t, m, listen, func(m AppModel) bool { return m.aiReady })
	m, _ = submit(t, m, "what did I just do?")
	if m.aiPending == 0 || !m.aiAsking {
		t.Fatalf("question not sent:\n%s", ansi.Strip(m.out.content()))
	}
	m, _ = pumpAI(t, m, listen, func(m AppModel) bool { return m.aiPending == 0 })
	out := ansi.Strip(m.out.content())
	if m.pendingPreview != "" {
		t.Fatalf("a question was turned into a command: %q", m.pendingPreview)
	}
	if !strings.Contains(out, "No AI model is loaded, so Synapse cannot answer questions yet") {
		t.Fatalf("the answer was not shown:\n%s", out)
	}
}

func TestQuestionAnswerHandling(t *testing.T) {
	m := *NewAppModel(&config.Config{UserName: "Tester"})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	m.aiPending = 5
	m.aiAsking = true
	m, _ = submit(t, m, "y")
	if m.running != nil || !strings.Contains(ansi.Strip(m.out.content()), "still answering your question") {
		t.Fatalf("y while waiting for an answer:\n%s", ansi.Strip(m.out.content()))
	}
	m.handleAI(ai.Message{Type: "response", ID: 4, Data: "an old answer"})
	if strings.Contains(ansi.Strip(m.out.content()), "an old answer") || m.aiPending != 5 {
		t.Fatal("an answer to a cancelled question was shown")
	}
	m.handleAI(ai.Message{Type: "response", ID: 5, Data: "You listed the files.\nThen you deleted notes.txt."})
	out := ansi.Strip(m.out.content())
	if m.aiPending != 0 || !strings.Contains(out, "  You listed the files.") || !strings.Contains(out, "  Then you deleted notes.txt.") {
		t.Fatalf("answer not shown:\n%s", out)
	}
	m.aiPending = 6
	m.handleAI(ai.Message{Type: "response", ID: 6, Data: "  "})
	if !strings.Contains(ansi.Strip(m.out.content()), "The AI had no answer") {
		t.Fatal("an empty answer was not explained")
	}
}
