package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/synapse-terminal/synapse/config"
	"github.com/synapse-terminal/synapse/onboarding"
)

func onboardingAt(t *testing.T, step onboarding.Step) (OnboardingModel, *setupJob, context.Context) {
	t.Helper()
	m := *NewOnboardingModel(&config.Config{})
	model, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = model.(OnboardingModel)
	m.state.UserName = "Ana"
	m.state.AIEnabled = true
	m.state.SelectedModel = m.state.Models[0]
	m.state.Step = step
	ctx, cancel := context.WithCancel(context.Background())
	job := &setupJob{
		cancel:   cancel,
		progress: make(chan onboarding.Progress, 1),
		dlDone:   make(chan error, 1),
		lines:    make(chan string, 64),
		pipDone:  make(chan error, 1),
	}
	m.job = job
	return m, job, ctx
}

func step(t *testing.T, m OnboardingModel, msg tea.Msg) (OnboardingModel, tea.Cmd) {
	t.Helper()
	model, cmd := m.Update(msg)
	om, ok := model.(OnboardingModel)
	if !ok {
		t.Fatalf("left onboarding unexpectedly: %T", model)
	}
	return om, cmd
}

func runCmd(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command to wait on")
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case msg := <-ch:
		return msg
	case <-time.After(5 * time.Second):
		t.Fatal("command did not return")
	}
	return nil
}

func TestDownloadProgressKeepsUpdating(t *testing.T) {
	m, job, _ := onboardingAt(t, onboarding.StepDownloading)
	total := m.state.SelectedModel.SizeBytes
	wait := job.waitDownload()
	for i := 1; i <= 5; i++ {
		job.sendProgress(onboarding.Progress{Done: total * int64(i) / 10, Total: total})
		msg := runCmd(t, wait)
		if _, ok := msg.(dlProgressMsg); !ok {
			t.Fatalf("got %T", msg)
		}
		m, wait = step(t, m, msg)
		m.samples[len(m.samples)-1].at = time.Now().Add(time.Duration(i) * 2 * time.Second)
		if wait == nil {
			t.Fatalf("update %d stopped listening for progress", i)
		}
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "50.0%") {
		t.Fatalf("progress not shown:\n%s", view)
	}
	if !strings.Contains(view, "/s") || !strings.Contains(view, "left") {
		t.Fatalf("speed or time left missing:\n%s", view)
	}
	job.dlDone <- nil
	msg := runCmd(t, wait)
	m, _ = step(t, m, msg)
	if !m.dlDone {
		t.Fatal("download not marked done")
	}
	m, _ = step(t, m, pipDoneMsg{job: job})
	if m.state.Step != onboarding.StepConfirm {
		t.Fatalf("step = %v after both finished", m.state.Step)
	}
}

func TestSetupErrorOffersRetryAndSkip(t *testing.T) {
	m, job, _ := onboardingAt(t, onboarding.StepDownloading)
	m, _ = step(t, m, dlDoneMsg{job: job, err: &onboarding.SetupError{Message: "Could not reach huggingface.co. Check that you are connected to the internet, then try again."}})
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "Could not reach huggingface.co") || strings.Contains(view, "[r] try again") {
		t.Fatalf("view while the engine install still runs:\n%s", view)
	}
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if m.state.Step != onboarding.StepDownloading {
		t.Fatal("retry allowed while a step is still running")
	}
	m, _ = step(t, m, pipDoneMsg{job: job, err: errors.New("pip failed")})
	view = ansi.Strip(m.View())
	if !strings.Contains(view, "[r] try again") || !strings.Contains(view, "[s] skip") {
		t.Fatalf("no recovery options:\n%s", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(line) > 100 {
			t.Fatalf("line wider than the window: %q", line)
		}
	}
	retry, _ := step(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if retry.state.Step != onboarding.StepSelectModel {
		t.Fatalf("r went to %v", retry.state.Step)
	}
}

func TestSetupErrorSkip(t *testing.T) {
	m, job, _ := onboardingAt(t, onboarding.StepDownloading)
	m, _ = step(t, m, dlDoneMsg{job: job, err: errors.New("download failed")})
	m, _ = step(t, m, pipDoneMsg{job: job})
	skip, _ := step(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	if skip.state.Step != onboarding.StepConfirm || skip.state.AIEnabled {
		t.Fatal("s did not skip the AI")
	}
	if !strings.Contains(ansi.Strip(skip.View()), "synapse --setup") {
		t.Fatal("confirm screen does not say how to set up the AI later")
	}
}

func TestStaleJobMessagesAreIgnored(t *testing.T) {
	m, _, _ := onboardingAt(t, onboarding.StepDownloading)
	old := &setupJob{}
	m, cmd := step(t, m, dlDoneMsg{job: old, err: errors.New("old failure")})
	if m.dlDone || m.dlErr != nil || cmd != nil {
		t.Fatal("a message from an earlier attempt changed the screen")
	}
}

func TestQuitDuringSetupCancelsWork(t *testing.T) {
	m, _, ctx := onboardingAt(t, onboarding.StepDownloading)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if ctx.Err() == nil {
		t.Fatal("work not cancelled")
	}
	if _, ok := runCmd(t, cmd).(tea.QuitMsg); !ok {
		t.Fatal("did not quit")
	}
}

func TestDamagedSettingsNoticeAndPrefilledName(t *testing.T) {
	m := *NewOnboardingModel(&config.Config{UserName: "Ana"})
	m.SetNotice("Your settings file could not be read.")
	if !strings.Contains(ansi.Strip(m.View()), "could not be read") {
		t.Fatal("notice not shown")
	}
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.input.Value() != "Ana" {
		t.Fatalf("name = %q", m.input.Value())
	}
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.state.UserName != "Ana" || m.state.Step != onboarding.StepAskAI {
		t.Fatalf("state = %+v", m.state)
	}
}
