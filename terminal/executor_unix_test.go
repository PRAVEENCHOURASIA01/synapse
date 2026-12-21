//go:build !windows

package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func posixShell(t *testing.T) *Shell {
	t.Helper()
	return &Shell{Path: "/bin/sh", Name: "sh", Kind: KindPOSIX}
}

func installedShells(t *testing.T) []*Shell {
	t.Helper()
	shells := []*Shell{posixShell(t)}
	for _, name := range []string{"bash", "zsh", "dash", "fish"} {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		sh, err := detectUnix(path)
		if err != nil {
			t.Fatalf("detect %s: %v", path, err)
		}
		shells = append(shells, sh)
	}
	return shells
}

func TestExitCodes(t *testing.T) {
	e, _ := newTestExecutor(t, posixShell(t))
	for line, want := range map[string]int{"true": 0, "false": 1, "exit 3": 3, "sh -c 'exit 42'": 42, "no-such-program-xyz": 127} {
		_, res := runLine(t, e, line)
		if res.ExitCode != want {
			t.Errorf("%q exit code = %d, want %d", line, res.ExitCode, want)
		}
		if res.Err != nil {
			t.Errorf("%q unexpected error %v", line, res.Err)
		}
	}
}

func TestStdoutAndStderrAreSeparated(t *testing.T) {
	e, _ := newTestExecutor(t, posixShell(t))
	c, res := runLine(t, e, "echo out; echo err 1>&2")
	if res.ExitCode != 0 {
		t.Fatalf("exit code %d", res.ExitCode)
	}
	var gotOut, gotErr bool
	for _, l := range c.lines {
		if l.Text == "out" && !l.Err {
			gotOut = true
		}
		if l.Text == "err" && l.Err {
			gotErr = true
		}
	}
	if !gotOut || !gotErr {
		t.Fatalf("lines = %+v", c.lines)
	}
}

func TestOutputStreamsWhileRunning(t *testing.T) {
	e, _ := newTestExecutor(t, posixShell(t))
	start := time.Now()
	p, err := e.Start("echo first; sleep 2; echo second")
	if err != nil {
		t.Fatal(err)
	}
	c := &collector{}
	firstAt := time.Duration(0)
	for batch := range p.Output() {
		c.apply(batch)
		if firstAt == 0 && strings.Contains(c.joined(), "first") {
			firstAt = time.Since(start)
		}
	}
	total := time.Since(start)
	if firstAt == 0 || firstAt > 1500*time.Millisecond {
		t.Fatalf("first line arrived after %v (total %v)", firstAt, total)
	}
	if total < 2*time.Second {
		t.Fatalf("command finished too early: %v", total)
	}
	if got := c.joined(); got != "first\nsecond" {
		t.Fatalf("output = %q", got)
	}
}

func TestLongCommandIsNotKilled(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	e, _ := newTestExecutor(t, posixShell(t))
	c, res := runLine(t, e, "sleep 31; echo finished")
	if res.ExitCode != 0 || c.joined() != "finished" {
		t.Fatalf("exit %d output %q", res.ExitCode, c.joined())
	}
}

func TestCancelStopsCommand(t *testing.T) {
	e, _ := newTestExecutor(t, posixShell(t))
	p, err := e.Start("sleep 30; echo after")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	p.Cancel()
	c := &collector{}
	for batch := range p.Output() {
		c.apply(batch)
	}
	res := p.Result()
	if time.Since(start) > 3*time.Second {
		t.Fatalf("cancel took %v", time.Since(start))
	}
	if !res.Canceled {
		t.Fatal("result not marked canceled")
	}
	if strings.Contains(c.joined(), "after") {
		t.Fatalf("command kept running: %q", c.joined())
	}
}

func TestCancelKillsProcessesIgnoringInterrupt(t *testing.T) {
	e, dir := newTestExecutor(t, posixShell(t))
	pidFile := filepath.Join(dir, "pid")
	p, err := e.Start("trap '' INT; echo $$ > pid; sleep 30; sleep 30")
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	for i := 0; i < 100 && pid == 0; i++ {
		data, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("command did not start")
	}
	start := time.Now()
	p.Cancel()
	for range p.Output() {
	}
	if d := time.Since(start); d > 6*time.Second {
		t.Fatalf("cancel took %v", d)
	}
	time.Sleep(100 * time.Millisecond)
	if err := syscall.Kill(-pid, 0); err != syscall.ESRCH {
		t.Fatalf("process group %d still alive after cancel: %v", pid, err)
	}
}

func TestChangeDirectory(t *testing.T) {
	for _, sh := range installedShells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			e, dir := newTestExecutor(t, sh)
			mkdirs(t, dir, "a", "a b", "a/inner")

			_, res := runLine(t, e, "cd a")
			if res.ExitCode != 0 {
				t.Fatalf("cd a exit %d", res.ExitCode)
			}
			sameDir(t, e.WorkDir(), filepath.Join(dir, "a"))
			if !res.DirChanged {
				t.Fatal("DirChanged not set")
			}

			runLine(t, e, "cd inner")
			sameDir(t, e.WorkDir(), filepath.Join(dir, "a", "inner"))

			runLine(t, e, "cd ../..")
			sameDir(t, e.WorkDir(), dir)

			if sh.Kind != KindFish {
				runLine(t, e, "cd -")
				sameDir(t, e.WorkDir(), filepath.Join(dir, "a", "inner"))
				runLine(t, e, "cd ..")
				runLine(t, e, "cd ..")
			}

			runLine(t, e, `cd "a b"`)
			sameDir(t, e.WorkDir(), filepath.Join(dir, "a b"))

			runLine(t, e, "cd ..")
			c, _ := runLine(t, e, "cd a && pwd")
			sameDir(t, strings.TrimSpace(c.joined()), filepath.Join(dir, "a"))
			sameDir(t, e.WorkDir(), filepath.Join(dir, "a"))

			before := e.WorkDir()
			c, res = runLine(t, e, "cd does-not-exist")
			if res.ExitCode == 0 {
				t.Fatal("cd into a missing folder succeeded")
			}
			if len(c.lines) == 0 || !c.lines[0].Err {
				t.Fatalf("expected an error message, got %+v", c.lines)
			}
			if e.WorkDir() != before {
				t.Fatalf("directory changed to %q after failed cd", e.WorkDir())
			}

			runLine(t, e, "cd")
			home, _ := os.UserHomeDir()
			sameDir(t, e.WorkDir(), home)
		})
	}
}

func TestDeletedWorkingDirectoryFallsBack(t *testing.T) {
	e, dir := newTestExecutor(t, posixShell(t))
	gone := filepath.Join(dir, "gone")
	mkdirs(t, dir, "gone")
	if err := e.SetWorkDir(gone); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	p, err := e.Start("pwd")
	if err != nil {
		t.Fatal(err)
	}
	if p.Notice == "" {
		t.Fatal("expected a notice about the missing folder")
	}
	for range p.Output() {
	}
	if p.Result().ExitCode != 0 {
		t.Fatalf("exit %d", p.Result().ExitCode)
	}
}

func TestCommandsHaveNoControllingTerminal(t *testing.T) {
	e, _ := newTestExecutor(t, posixShell(t))
	c, _ := runLine(t, e, "if (: </dev/tty) 2>/dev/null; then echo HAS_TTY; else echo NO_TTY; fi; cat; echo stdin-done")
	if got := c.joined(); got != "NO_TTY\nstdin-done" {
		t.Fatalf("output = %q", got)
	}
}

func TestManyLinesAreFast(t *testing.T) {
	e, _ := newTestExecutor(t, posixShell(t))
	start := time.Now()
	c, res := runLineWithin(t, e, "awk 'BEGIN{for(i=1;i<=500000;i++)print i}'", 60*time.Second)
	d := time.Since(start)
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	if last := c.lines[len(c.lines)-1].Text; last != "500000" {
		t.Fatalf("last line %q", last)
	}
	if d > 20*time.Second {
		t.Fatalf("500k lines took %v", d)
	}
	t.Logf("500k lines in %v, %d batches", d, c.batches)
}

func TestCarriageReturnKeepsLastUpdate(t *testing.T) {
	e, _ := newTestExecutor(t, posixShell(t))
	c, _ := runLine(t, e, `printf 'progress 10%%\rprogress 100%%\n'; printf 'crlf line\r\n'`)
	if got := c.joined(); got != "progress 100%\ncrlf line" {
		t.Fatalf("output = %q", got)
	}
}

func TestInvalidUTF8AndControlCharacters(t *testing.T) {
	e, _ := newTestExecutor(t, posixShell(t))
	c, _ := runLine(t, e, `printf 'ok\377end\n'; printf 'a\tb\n'; printf '\033[31mred\033[0m \033[2Jcleared\033]0;title\007\n'`)
	lines := c.texts()
	if len(lines) != 3 {
		t.Fatalf("lines = %q", lines)
	}
	if lines[0] != "ok\uFFFDend" {
		t.Errorf("invalid utf8 line = %q", lines[0])
	}
	if lines[1] != "a       b" {
		t.Errorf("tab line = %q", lines[1])
	}
	if lines[2] != "\x1b[31mred\x1b[0m cleared" {
		t.Errorf("escape line = %q", lines[2])
	}
}

func TestPartialLineIsShownThenCompleted(t *testing.T) {
	e, _ := newTestExecutor(t, posixShell(t))
	p, err := e.Start("printf 'waiting...'; sleep 1; echo done; printf 'no newline'")
	if err != nil {
		t.Fatal(err)
	}
	c := &collector{}
	sawPartial := false
	for batch := range p.Output() {
		c.apply(batch)
		if c.partial && c.lines[len(c.lines)-1].Text == "waiting..." {
			sawPartial = true
		}
	}
	if !sawPartial {
		t.Fatal("partial line was never shown")
	}
	if c.partial {
		t.Fatal("final output still ends with a partial line")
	}
	if got := c.joined(); got != "waiting...done\nno newline" {
		t.Fatalf("output = %q", got)
	}
}

func TestBackgroundJobDoesNotBlockCompletion(t *testing.T) {
	e, _ := newTestExecutor(t, posixShell(t))
	start := time.Now()
	c, _ := runLine(t, e, "sleep 5 & echo started")
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %v", d)
	}
	if c.joined() != "started" {
		t.Fatalf("output %q", c.joined())
	}
}

func TestEnvironment(t *testing.T) {
	e, dir := newTestExecutor(t, posixShell(t))
	c, _ := runLine(t, e, `echo "$SYNAPSE_MANAGED|$PWD"`)
	got := strings.SplitN(c.joined(), "|", 2)
	if len(got) != 2 || got[0] != "1" {
		t.Fatalf("output %q", c.joined())
	}
	sameDir(t, got[1], dir)
}

func TestEveryInstalledShellRuns(t *testing.T) {
	for _, sh := range installedShells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			e, _ := newTestExecutor(t, sh)
			c, res := runLine(t, e, "cd /; pwd; echo héllo ✓; exit 4")
			if res.ExitCode != 4 {
				t.Fatalf("exit %d", res.ExitCode)
			}
			if got := c.joined(); got != "/\nhéllo ✓" {
				t.Fatalf("output %q", got)
			}
			sameDir(t, e.WorkDir(), "/")
		})
	}
}

func TestDetectUnix(t *testing.T) {
	sh, err := detectUnix("/bin/sh")
	if err != nil || sh.Kind != KindPOSIX {
		t.Fatalf("detect /bin/sh = %+v, %v", sh, err)
	}
	sh, err = detectUnix("/no/such/shell")
	if err != nil || sh.Kind != KindPOSIX {
		t.Fatalf("missing shell fallback = %+v, %v", sh, err)
	}
	sh, err = detectUnix("")
	if err != nil || sh.Kind != KindPOSIX {
		t.Fatalf("empty SHELL fallback = %+v, %v", sh, err)
	}
	sh, err = detectUnix("/usr/bin/true")
	if err != nil || sh.Name == "true" {
		t.Fatalf("unknown shell should fall back, got %+v, %v", sh, err)
	}
}
