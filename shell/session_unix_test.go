//go:build !windows

package shell

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// eachShell runs a test in every supported shell this computer has.
func eachShell(t *testing.T, test func(t *testing.T, s *Session)) {
	for _, name := range []string{"zsh", "bash", "fish"} {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("ZDOTDIR", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			t.Setenv("SHELL", path)
			alias := []byte("echo noise from settings\nalias hi='echo hello from alias'\n")
			os.WriteFile(filepath.Join(home, ".zshrc"), alias, 0o600)
			os.WriteFile(filepath.Join(home, ".bashrc"), alias, 0o600)
			os.MkdirAll(filepath.Join(home, ".config", "fish"), 0o700)
			os.WriteFile(filepath.Join(home, ".config", "fish", "config.fish"), alias, 0o600)
			s, err := Start(home)
			if err != nil {
				t.Fatal(err)
			}
			if s.Name() != name {
				t.Fatalf("started %s", s.Name())
			}
			defer s.Close()
			silence(t)
			test(t, s)
		})
	}
}

func silence(t *testing.T) {
	old := os.Stdout
	null, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	os.Stdout = null
	t.Cleanup(func() { os.Stdout = old; null.Close() })
}

func run(t *testing.T, s *Session, command string) Result {
	t.Helper()
	res, err := s.Run(command, true)
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	return res
}

func TestStateCarriesOver(t *testing.T) {
	eachShell(t, func(t *testing.T, s *Session) {
		run(t, s, "mkdir -p 'a folder' && cd 'a folder'")
		if filepath.Base(s.Dir()) != "a folder" {
			t.Errorf("folder is %q", s.Dir())
		}
		run(t, s, "export SYN_TEST=kept")
		if got := run(t, s, "echo $SYN_TEST").Output; got != "kept" {
			t.Errorf("variable: %q", got)
		}
		if got := run(t, s, "hi").Output; got != "hello from alias" {
			t.Errorf("alias from settings: %q", got)
		}
		if !s.Knows("hi") {
			t.Error("alias is not known")
		}
		run(t, s, "alias yo='echo new alias'")
		if got := run(t, s, "yo").Output; got != "new alias" || !s.Knows("yo") {
			t.Errorf("new alias: %q", got)
		}
	})
}

func TestExitCodesAndOutput(t *testing.T) {
	eachShell(t, func(t *testing.T, s *Session) {
		if got := run(t, s, "false").ExitCode; got != 1 {
			t.Errorf("false gave %d", got)
		}
		if got := run(t, s, "sh -c 'exit 42'").ExitCode; got != 42 {
			t.Errorf("exit 42 gave %d", got)
		}
		if got := run(t, s, "echo 'unfinished").ExitCode; got == 0 {
			t.Error("a syntax error gave 0")
		}
		if got := run(t, s, "echo one\necho two").Output; got != "one\ntwo" {
			t.Errorf("two lines: %q", got)
		}
		if !run(t, s, "printf abc").Ended {
			t.Error("did not notice the missing new line")
		}
		if got := run(t, s, "tty >/dev/null && echo yes").Output; got != "yes" {
			t.Errorf("not on a terminal: %q", got)
		}
	})
}

func TestInterruptKeepsTheShell(t *testing.T) {
	eachShell(t, func(t *testing.T, s *Session) {
		run(t, s, "export SYN_TEST=kept")
		go func() {
			time.Sleep(700 * time.Millisecond)
			io.WriteString(s.tty, "\x03")
		}()
		res := run(t, s, "sleep 20")
		if res.Duration > 5*time.Second || res.ExitCode == 0 || res.Exited {
			t.Fatalf("after Ctrl+C: %+v", res)
		}
		if got := run(t, s, "echo $SYN_TEST").Output; got != "kept" {
			t.Errorf("shell state after Ctrl+C: %q", got)
		}
	})
}

func TestExit(t *testing.T) {
	eachShell(t, func(t *testing.T, s *Session) {
		if !run(t, s, "exit").Exited {
			t.Error("exit did not close the shell")
		}
	})
}

func TestQuestionsAreAnswered(t *testing.T) {
	eachShell(t, func(t *testing.T, s *Session) {
		go func() {
			time.Sleep(500 * time.Millisecond)
			io.WriteString(s.tty, "Asha\n")
		}()
		if got := run(t, s, `sh -c 'printf "Name? "; read n; echo "Hello $n"'`).Output; !strings.Contains(got, "Hello Asha") {
			t.Errorf("got %q", got)
		}
	})
}
