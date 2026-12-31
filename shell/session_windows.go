package shell

import (
	"encoding/base64"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
)

// Session runs commands with PowerShell. Each command is its own PowerShell;
// the folder carries over from one to the next.
type Session struct {
	path string
	dir  string
}

// Start finds PowerShell.
func Start(dir string) (*Session, error) {
	for _, name := range []string{"pwsh.exe", "powershell.exe", filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")} {
		if path, err := exec.LookPath(name); err == nil {
			return &Session{path: path, dir: dir}, nil
		}
	}
	return nil, errors.New("PowerShell was not found on this computer")
}

// Name is the shell's name.
func (s *Session) Name() string { return "PowerShell" }

// Dir is the folder commands run in.
func (s *Session) Dir() string { return s.dir }

// Knows reports whether a word is an alias or function in this shell.
func (s *Session) Knows(string) bool { return false }

// Close does nothing: no shell stays open.
func (s *Session) Close() {}

// Run runs a command and waits for it. Programs keep the real console unless
// capture is set, which the AI needs to read what a command printed.
func (s *Session) Run(command string, capture bool) (Result, error) {
	first := strings.ToLower(strings.TrimSpace(command))
	if first == "exit" || strings.HasPrefix(first, "exit ") {
		return Result{Exited: true}, nil
	}
	if !isDir(s.dir) {
		s.dir, _ = os.UserHomeDir()
	}
	saved, err := os.CreateTemp("", "synapse-dir-*")
	if err != nil {
		return Result{}, err
	}
	saved.Close()
	defer os.Remove(saved.Name())

	var kept tail
	cmd := exec.Command(s.path, "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encode(script(command)))
	cmd.Dir = s.dir
	cmd.Env = append(os.Environ(), "SYNAPSE=1", "SYNAPSE_DIR_FILE="+saved.Name())
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	if capture {
		cmd.Stdout = io.MultiWriter(os.Stdout, &kept)
	}
	cmd.Stderr = io.MultiWriter(os.Stderr, &kept)

	// Ctrl+C goes to the command; Synapse itself must survive it.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)

	start := time.Now()
	err = cmd.Run()
	res := Result{Duration: time.Since(start), Output: kept.text(), Ended: kept.openLine()}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		res.ExitCode = exit.ExitCode()
	} else if err != nil {
		return res, err
	}
	if data, err := os.ReadFile(saved.Name()); err == nil {
		if dir := strings.TrimSpace(string(data)); dir != "" && isDir(dir) {
			s.dir = dir
		}
	}
	return res, nil
}

func script(command string) string {
	return "$ProgressPreference = 'SilentlyContinue'\n" +
		"try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}\n" +
		"$OutputEncoding = [System.Text.Encoding]::UTF8\n" +
		"$global:LASTEXITCODE = 0\n" +
		command + "\n" +
		"$__ok = $?; $__code = 0\n" +
		"if ($global:LASTEXITCODE) { $__code = $global:LASTEXITCODE } elseif (-not $__ok) { $__code = 1 }\n" +
		"try { [System.IO.File]::WriteAllText($env:SYNAPSE_DIR_FILE, (Get-Location).ProviderPath) } catch {}\n" +
		"exit $__code\n"
}

func encode(script string) string {
	units := utf16.Encode([]rune(script))
	buf := make([]byte, 0, len(units)*2)
	for _, u := range units {
		buf = append(buf, byte(u), byte(u>>8))
	}
	return base64.StdEncoding.EncodeToString(buf)
}
