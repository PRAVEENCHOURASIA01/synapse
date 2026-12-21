package terminal

import (
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"
)

type Kind int

const (
	KindPOSIX Kind = iota
	KindFish
	KindPowerShell
)

type Shell struct {
	Path string
	Name string
	Kind Kind
}

var posixShells = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "mksh": true,
	"oksh": true, "pdksh": true, "yash": true, "ash": true, "busybox": true,
}

func Detect() (*Shell, error) {
	if runtime.GOOS == "windows" {
		return detectWindows(exec.LookPath, os.Getenv("SystemRoot"))
	}
	return detectUnix(os.Getenv("SHELL"))
}

func detectUnix(preferred string) (*Shell, error) {
	if preferred != "" {
		if path, err := resolveShell(preferred); err == nil {
			name := shellName(path)
			switch {
			case name == "fish":
				return &Shell{Path: path, Name: name, Kind: KindFish}, nil
			case name == "pwsh" || name == "powershell":
				return &Shell{Path: path, Name: name, Kind: KindPowerShell}, nil
			case posixShells[name]:
				return &Shell{Path: path, Name: name, Kind: KindPOSIX}, nil
			}
		}
	}
	for _, candidate := range []string{"/bin/bash", "/bin/sh"} {
		if path, err := resolveShell(candidate); err == nil {
			return &Shell{Path: path, Name: shellName(path), Kind: KindPOSIX}, nil
		}
	}
	return nil, errors.New("no usable shell was found; install bash or set the SHELL environment variable")
}

func detectWindows(lookPath func(string) (string, error), systemRoot string) (*Shell, error) {
	for _, name := range []string{"pwsh.exe", "powershell.exe"} {
		if path, err := lookPath(name); err == nil {
			return &Shell{Path: path, Name: strings.TrimSuffix(name, ".exe"), Kind: KindPowerShell}, nil
		}
	}
	if systemRoot == "" {
		systemRoot = `C:\Windows`
	}
	fallback := filepath.Join(systemRoot, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err := os.Stat(fallback); err == nil {
		return &Shell{Path: fallback, Name: "powershell", Kind: KindPowerShell}, nil
	}
	return nil, errors.New("PowerShell was not found on this computer")
}

func resolveShell(p string) (string, error) {
	if filepath.IsAbs(p) {
		info, err := os.Stat(p)
		if err != nil {
			return "", err
		}
		if info.IsDir() {
			return "", errors.New(p + " is a folder, not a program")
		}
		return p, nil
	}
	return exec.LookPath(p)
}

func shellName(path string) string {
	name := strings.ToLower(filepath.Base(path))
	name = strings.TrimSuffix(name, ".exe")
	if name == "" || name == "." || name == string(filepath.Separator) {
		return "sh"
	}
	return name
}

func (s *Shell) DisplayName() string {
	switch s.Kind {
	case KindPowerShell:
		return "PowerShell"
	case KindFish:
		return "fish"
	default:
		return s.Name
	}
}

func (s *Shell) captureArgs(line string) []string {
	switch s.Kind {
	case KindPowerShell:
		return powerShellArgs(powerShellScript(line, true), true)
	case KindFish:
		return []string{"-c", fishScript(line)}
	default:
		return []string{"-c", posixScript(line, s.Name)}
	}
}

func (s *Shell) terminalArgs(line string) []string {
	switch s.Kind {
	case KindPowerShell:
		return powerShellArgs(powerShellScript(line, false), false)
	default:
		return []string{"-c", line}
	}
}

func posixScript(line, name string) string {
	restore := "OLDPWD=\"$SYNAPSE_OLDPWD\"\n"
	if name == "zsh" {
		restore = "builtin cd -q -- \"$SYNAPSE_OLDPWD\" 2>/dev/null && { builtin cd -q -- \"$OLDPWD\" 2>/dev/null || { echo \"Synapse: could not open $OLDPWD\" >&2; exit 125; }; }\n"
	}
	return restore + "trap 'pwd > \"$SYNAPSE_CWD_FILE\" 2>/dev/null' EXIT\n" + line + "\n"
}

func fishScript(line string) string {
	return "set -g dirprev $SYNAPSE_OLDPWD\nfunction __synapse_save_cwd --on-event fish_exit\n    pwd > $SYNAPSE_CWD_FILE 2>/dev/null\nend\n" + line + "\n"
}

func powerShellScript(line string, captured bool) string {
	var b strings.Builder
	if captured {
		b.WriteString("$ProgressPreference = 'SilentlyContinue'\n")
		b.WriteString("try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}\n")
		b.WriteString("$OutputEncoding = [System.Text.Encoding]::UTF8\n")
	}
	b.WriteString("$global:LASTEXITCODE = 0\n")
	b.WriteString(line)
	b.WriteString("\n$__synapseOk = $?\n")
	b.WriteString("$__synapseCode = 0\n")
	b.WriteString("if ($global:LASTEXITCODE) { $__synapseCode = $global:LASTEXITCODE } elseif (-not $__synapseOk) { $__synapseCode = 1 }\n")
	if captured {
		b.WriteString("if ($env:SYNAPSE_CWD_FILE) { try { [System.IO.File]::WriteAllText($env:SYNAPSE_CWD_FILE, (Get-Location).ProviderPath) } catch {} }\n")
	}
	b.WriteString("exit $__synapseCode\n")
	return b.String()
}

func powerShellArgs(script string, nonInteractive bool) []string {
	args := []string{"-NoLogo", "-NoProfile"}
	if nonInteractive {
		args = append(args, "-NonInteractive")
	}
	return append(args, "-ExecutionPolicy", "Bypass", "-EncodedCommand", encodePowerShell(script))
}

func encodePowerShell(script string) string {
	units := utf16.Encode([]rune(script))
	buf := make([]byte, len(units)*2)
	for i, u := range units {
		buf[i*2] = byte(u)
		buf[i*2+1] = byte(u >> 8)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func Env(extra ...string) []string {
	base := os.Environ()
	base = append(base, "SYNAPSE_MANAGED=1")
	return append(base, extra...)
}
