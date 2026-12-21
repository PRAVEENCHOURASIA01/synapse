//go:build !windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestMain(m *testing.M) {
	if os.Getenv("SYNAPSE_E2E_APP") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

var escapeSequence = regexp.MustCompile(`\x1b\[[0-9;?<=>]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[()][0-9A-Za-z]|\x1b[=>78DEHMc]`)

type session struct {
	t       *testing.T
	ptmx    *os.File
	cmd     *exec.Cmd
	mu      sync.Mutex
	raw     bytes.Buffer
	seen    int
	done    chan struct{}
	waitErr error
}

func startApp(t *testing.T, shell, home, dir string) *session {
	cmd := exec.Command(os.Args[0])
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "SYNAPSE_E2E_APP=1", "HOME="+home, "SHELL="+shell, "TERM=xterm-256color", "SYNAPSE_AI_ENABLED=", "LANG=en_US.UTF-8")
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 32, Cols: 110})
	if err != nil {
		t.Fatal(err)
	}
	s := &session{t: t, ptmx: ptmx, cmd: cmd, done: make(chan struct{})}
	go s.read()
	go func() {
		s.waitErr = cmd.Wait()
		close(s.done)
	}()
	t.Cleanup(func() {
		select {
		case <-s.done:
		default:
			_ = cmd.Process.Signal(syscall.SIGKILL)
			<-s.done
		}
		ptmx.Close()
	})
	return s
}

func (s *session) read() {
	buf := make([]byte, 4096)
	for {
		n, err := s.ptmx.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if bytes.Contains(chunk, []byte("\x1b[6n")) {
				_, _ = s.ptmx.Write([]byte("\x1b[1;1R"))
			}
			s.mu.Lock()
			s.raw.Write(chunk)
			s.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (s *session) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return escapeSequence.ReplaceAllString(s.raw.String(), "\n")
}

func (s *session) waitFor(want string) {
	s.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		text := s.text()
		if i := strings.Index(text[min(s.seen, len(text)):], want); i >= 0 {
			s.seen += i + len(want)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	text := s.text()
	s.t.Fatalf("waited 30s for %q; the screen ended with:\n%s", want, lastChars(text, 3000))
}

func (s *session) send(keys string) {
	s.t.Helper()
	time.Sleep(150 * time.Millisecond)
	if _, err := s.ptmx.Write([]byte(keys)); err != nil {
		s.t.Fatal(err)
	}
}

func (s *session) run(command string) {
	s.send(command)
	s.send("\r")
}

func lastChars(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func TestEndToEndInRealTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the real app in a terminal")
	}
	shells := []string{"/bin/bash", "/bin/zsh", "/bin/sh"}
	if fish, err := exec.LookPath("fish"); err == nil {
		shells = append(shells, fish)
	}
	for _, shell := range shells {
		if _, err := os.Stat(shell); err != nil {
			continue
		}
		t.Run(filepath.Base(shell), func(t *testing.T) {
			endToEnd(t, shell)
		})
	}
}

func endToEnd(t *testing.T, shell string) {
	home := t.TempDir()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("first line of the notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := startApp(t, shell, home, dir)

	s.waitFor("Welcome to Synapse")
	s.send("\r")
	s.waitFor("What should Synapse call you?")
	s.send("Ada")
	s.send("\r")
	s.waitFor("Skip for now")
	s.send("n")
	s.waitFor("synapse --setup")
	s.send("\r")
	s.waitFor("Ctrl+Q quit")

	s.run(`printf 'e2e-%s\n' ok`)
	s.waitFor("e2e-ok")

	s.run(`mkdir made-by-test && cd made-by-test && printf 'cd-%s\n' done`)
	s.waitFor("cd-done")
	s.run(`basename "$PWD" | tr a-z A-Z`)
	s.waitFor("MADE-BY-TEST")

	s.run("cd .. && ls")
	s.waitFor("notes.txt")

	s.run("false")
	s.waitFor("exit 1")

	s.run("sleep 30")
	s.waitFor("running")
	s.send("\x03")
	s.waitFor("stopped")

	s.run("less notes.txt")
	s.waitFor("first line of the notes")
	s.send("q")
	s.run(`printf 'back-%s\n' again`)
	s.waitFor("back-again")

	if _, err := os.Stat(filepath.Join(home, ".synapse", "config.json")); err != nil {
		t.Fatalf("settings were not saved: %v", err)
	}

	s.send("\x11")
	select {
	case <-s.done:
		if s.waitErr != nil {
			t.Fatalf("Synapse exited with %v; the screen ended with:\n%s", s.waitErr, lastChars(s.text(), 2000))
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("Synapse did not quit after Ctrl+Q; the screen ended with:\n%s", lastChars(s.text(), 2000))
	}

	s2 := startApp(t, shell, home, dir)
	s2.waitFor("Ada")
	s2.waitFor("Ctrl+Q quit")
	s2.send("\x11")
	select {
	case <-s2.done:
		if s2.waitErr != nil {
			t.Fatalf("second start exited with %v", s2.waitErr)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("second start did not quit")
	}
}
