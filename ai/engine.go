package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/synapse-terminal/synapse/config"
	pythonai "github.com/synapse-terminal/synapse/python-ai"
	"github.com/synapse-terminal/synapse/terminal"
)

const (
	MinPythonMajor = 3
	MinPythonMinor = 10
)

var ErrNoPython = errors.New("Python 3.10 or newer was not found")

func NewBridge(cfg *config.Config) (*Bridge, error) {
	python, err := FindPython()
	if err != nil {
		return nil, err
	}
	dir, err := PrepareEngine()
	if err != nil {
		return nil, fmt.Errorf("could not set up the AI engine files: %w", err)
	}
	return Start(Options{
		Command:   []string{python, filepath.Join(dir, "main.py")},
		ModelPath: cfg.ModelPath,
		Enabled:   cfg.AIEnabled,
		LogPath:   LogPath(),
	})
}

func LogPath() string {
	base, err := config.Dir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "logs", "engine.log")
}

func PrepareEngine() (string, error) {
	base, err := config.Dir()
	if err != nil {
		return "", err
	}
	return extractEngine(filepath.Join(base, "engine"), pythonai.Files)
}

func extractEngine(root string, files fs.FS) (string, error) {
	names, err := fs.Glob(files, "*.py")
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", errors.New("no engine files are built into this copy of Synapse")
	}
	sort.Strings(names)
	contents := make(map[string][]byte, len(names))
	h := sha256.New()
	for _, name := range names {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return "", err
		}
		contents[name] = data
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(data)
	}
	version := hex.EncodeToString(h.Sum(nil))[:16]
	dir := filepath.Join(root, version)
	if engineIntact(dir, contents) {
		return dir, nil
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(root, "tmp-")
	if err != nil {
		return "", err
	}
	for name, data := range contents {
		if err := os.WriteFile(filepath.Join(tmp, name), data, 0o600); err != nil {
			os.RemoveAll(tmp)
			return "", err
		}
	}
	os.RemoveAll(dir)
	if err := os.Rename(tmp, dir); err != nil {
		os.RemoveAll(tmp)
		if engineIntact(dir, contents) {
			return dir, nil
		}
		return "", err
	}
	if entries, err := os.ReadDir(root); err == nil {
		for _, e := range entries {
			if e.IsDir() && e.Name() != version {
				os.RemoveAll(filepath.Join(root, e.Name()))
			}
		}
	}
	return dir, nil
}

func engineIntact(dir string, contents map[string][]byte) bool {
	for name, data := range contents {
		existing, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(existing, data) {
			return false
		}
	}
	return true
}

func VenvDir() (string, error) {
	base, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "venv"), nil
}

func VenvPython(venv string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venv, "Scripts", "python.exe")
	}
	return filepath.Join(venv, "bin", "python3")
}

func FindPython() (string, error) {
	for _, candidate := range pythonCandidates() {
		if candidate == "" {
			continue
		}
		if path, ok := CheckPython(candidate); ok {
			return path, nil
		}
	}
	return "", ErrNoPython
}

func FindBasePython(exclude string) (string, error) {
	candidates := append([]string{os.Getenv("SYNAPSE_PYTHON_PATH"), pythonFromEnvFile()}, SystemPythons()...)
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		path, ok := CheckPython(candidate)
		if !ok || exclude != "" && insideDir(path, exclude) {
			continue
		}
		return path, nil
	}
	return "", ErrNoPython
}

func insideDir(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func PythonHelp() string {
	switch runtime.GOOS {
	case "darwin":
		return "Install Python 3.12 from https://www.python.org/downloads/ , then try again."
	case "windows":
		return "Install Python 3.12 from https://www.python.org/downloads/ (tick \"Add python.exe to PATH\"), then try again."
	default:
		return "Install Python 3.10 or newer with your package manager (for example: sudo apt install python3 python3-venv), then try again."
	}
}

func pythonCandidates() []string {
	var out []string
	out = append(out, os.Getenv("SYNAPSE_PYTHON_PATH"))
	if venv, err := VenvDir(); err == nil {
		out = append(out, VenvPython(venv))
	}
	out = append(out, pythonFromEnvFile())
	return append(out, SystemPythons()...)
}

func SystemPythons() []string {
	var out []string
	names := []string{"python3", "python3.13", "python3.12", "python3.11", "python3.10", "python"}
	if runtime.GOOS == "windows" {
		names = []string{"python", "python3"}
	}
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			if runtime.GOOS == "darwin" && path == "/usr/bin/python3" && !appleToolsInstalled() {
				continue
			}
			out = append(out, path)
		}
	}
	if runtime.GOOS == "darwin" {
		matches, _ := filepath.Glob("/Library/Frameworks/Python.framework/Versions/3.*/bin/python3")
		sort.Sort(sort.Reverse(sort.StringSlice(matches)))
		out = append(out, matches...)
		out = append(out, "/opt/homebrew/bin/python3", "/usr/local/bin/python3")
	}
	if runtime.GOOS == "windows" {
		if path, err := exec.LookPath("py"); err == nil {
			out = append(out, path+"|-3")
		}
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			matches, _ := filepath.Glob(filepath.Join(local, "Programs", "Python", "Python3*", "python.exe"))
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			out = append(out, matches...)
		}
	}
	return out
}

func appleToolsInstalled() bool {
	return exec.Command("xcode-select", "-p").Run() == nil
}

func CheckPython(candidate string) (string, bool) {
	exe, args := splitCandidate(candidate)
	if filepath.IsAbs(exe) {
		if info, err := os.Stat(exe); err != nil || info.IsDir() {
			return "", false
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, append(args, "-c", "import sys; print(sys.executable); print('%d.%d' % sys.version_info[:2])")...)
	terminal.Detach(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(out), "\r", "")), "\n")
	if len(lines) < 2 {
		return "", false
	}
	if !versionOK(strings.TrimSpace(lines[len(lines)-1])) {
		return "", false
	}
	path := strings.TrimSpace(lines[0])
	if path == "" {
		path = exe
	}
	return path, true
}

func splitCandidate(candidate string) (string, []string) {
	if i := strings.Index(candidate, "|"); i >= 0 {
		return candidate[:i], strings.Fields(candidate[i+1:])
	}
	return candidate, nil
}

func versionOK(v string) bool {
	parts := strings.SplitN(v, ".", 2)
	if len(parts) != 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return major > MinPythonMajor || major == MinPythonMajor && minor >= MinPythonMinor
}

func pythonFromEnvFile() string {
	base, err := config.Dir()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(base, "env"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "SYNAPSE_PYTHON_PATH=") {
			return strings.Trim(strings.TrimPrefix(line, "SYNAPSE_PYTHON_PATH="), `"'`)
		}
	}
	return ""
}
