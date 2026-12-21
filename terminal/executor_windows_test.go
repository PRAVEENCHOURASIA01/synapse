package terminal

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func windowsShells(t *testing.T) []*Shell {
	t.Helper()
	var shells []*Shell
	for _, name := range []string{"pwsh.exe", "powershell.exe"} {
		if path, err := exec.LookPath(name); err == nil {
			shells = append(shells, &Shell{Path: path, Name: strings.TrimSuffix(name, ".exe"), Kind: KindPowerShell})
		}
	}
	if len(shells) == 0 {
		t.Skip("PowerShell not found")
	}
	return shells
}

func TestDetectFindsPowerShell(t *testing.T) {
	sh, err := Detect()
	if err != nil {
		t.Fatal(err)
	}
	if sh.Kind != KindPowerShell {
		t.Fatalf("kind %v", sh.Kind)
	}
}

func TestPowerShellExitCodes(t *testing.T) {
	for _, sh := range windowsShells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			e, _ := newTestExecutor(t, sh)
			for line, want := range map[string]int{
				"Write-Output ok":          0,
				"exit 3":                   3,
				"cmd /c exit 5":            5,
				"Get-Item C:\\no\\such\\x": 1,
				"no-such-program-xyz":      1,
			} {
				_, res := runLine(t, e, line)
				if res.ExitCode != want {
					t.Errorf("%q exit code = %d, want %d", line, res.ExitCode, want)
				}
			}
		})
	}
}

func TestPowerShellOutputAndErrors(t *testing.T) {
	for _, sh := range windowsShells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			e, _ := newTestExecutor(t, sh)
			c, _ := runLine(t, e, "Write-Output 'héllo ✓'; [Console]::Error.WriteLine('bad thing')")
			var gotOut, gotErr bool
			for _, l := range c.lines {
				if l.Text == "héllo ✓" && !l.Err {
					gotOut = true
				}
				if strings.Contains(l.Text, "bad thing") && l.Err {
					gotErr = true
				}
			}
			if !gotOut || !gotErr {
				t.Fatalf("lines = %+v", c.lines)
			}
		})
	}
}

func TestPowerShellChangeDirectory(t *testing.T) {
	for _, sh := range windowsShells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			e, dir := newTestExecutor(t, sh)
			mkdirs(t, dir, "a", "a b", "dossier é")
			runLine(t, e, "cd a")
			sameDir(t, e.WorkDir(), filepath.Join(dir, "a"))
			runLine(t, e, "cd ..")
			sameDir(t, e.WorkDir(), dir)
			runLine(t, e, `cd "a b"`)
			sameDir(t, e.WorkDir(), filepath.Join(dir, "a b"))
			runLine(t, e, "Set-Location ..; Set-Location 'dossier é'")
			sameDir(t, e.WorkDir(), filepath.Join(dir, "dossier é"))
			before := e.WorkDir()
			_, res := runLine(t, e, "cd does-not-exist")
			if res.ExitCode == 0 {
				t.Fatal("cd into a missing folder succeeded")
			}
			if e.WorkDir() != before {
				t.Fatalf("directory changed to %q", e.WorkDir())
			}
		})
	}
}

func TestPowerShellStreamsAndCancels(t *testing.T) {
	sh := windowsShells(t)[0]
	e, _ := newTestExecutor(t, sh)
	start := time.Now()
	p, err := e.Start("Write-Output first; Start-Sleep -Seconds 30; Write-Output after")
	if err != nil {
		t.Fatal(err)
	}
	c := &collector{}
	canceledAt := time.Time{}
	for batch := range p.Output() {
		c.apply(batch)
		if canceledAt.IsZero() && strings.Contains(c.joined(), "first") {
			if time.Since(start) > 10*time.Second {
				t.Fatalf("first line took %v", time.Since(start))
			}
			canceledAt = time.Now()
			p.Cancel()
		}
	}
	if canceledAt.IsZero() {
		t.Fatal("first line never arrived")
	}
	if d := time.Since(canceledAt); d > 10*time.Second {
		t.Fatalf("cancel took %v", d)
	}
	if !p.Result().Canceled || strings.Contains(c.joined(), "after") {
		t.Fatalf("not canceled: %q", c.joined())
	}
}

func TestPowerShellManyLines(t *testing.T) {
	sh := windowsShells(t)[0]
	e, _ := newTestExecutor(t, sh)
	start := time.Now()
	c, res := runLineWithin(t, e, "1..100000", 120*time.Second)
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	if last := c.lines[len(c.lines)-1].Text; last != "100000" {
		t.Fatalf("last line %q", last)
	}
	t.Logf("100k lines in %v", time.Since(start))
}
