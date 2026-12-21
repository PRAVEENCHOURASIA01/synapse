package onboarding

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/synapse-terminal/synapse/ai"
	"github.com/synapse-terminal/synapse/config"
	"github.com/synapse-terminal/synapse/terminal"
)

const LlamaCppVersion = "0.3.38"

var findBasePython = ai.FindBasePython

func WheelIndex(goos, goarch string) string {
	if goos == "darwin" && goarch == "arm64" {
		return "https://abetlen.github.io/llama-cpp-python/whl/metal"
	}
	return "https://abetlen.github.io/llama-cpp-python/whl/cpu"
}

func HasPrebuiltEngine(goos, goarch string) bool {
	switch goos + "/" + goarch {
	case "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64":
		return true
	}
	return false
}

func SetupLogPath() string {
	base, err := config.Dir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "logs", "setup.log")
}

type setupLog struct {
	mu     sync.Mutex
	file   *os.File
	report func(string)
}

func newSetupLog(report func(string)) *setupLog {
	l := &setupLog{report: report}
	if path := SetupLogPath(); path != "" && os.MkdirAll(filepath.Dir(path), 0o700) == nil {
		if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
			os.Rename(path, path+".old")
		}
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			fmt.Fprintf(f, "\n--- Synapse setup %s ---\n", time.Now().Format(time.RFC3339))
			l.file = f
		}
	}
	return l
}

func (l *setupLog) say(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		l.file.WriteString(line + "\n")
	}
	if l.report != nil {
		l.report(line)
	}
}

func (l *setupLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
}

func InstallEngine(ctx context.Context, report func(string)) error {
	log := newSetupLog(report)
	defer log.close()
	venv, err := ai.VenvDir()
	if err != nil {
		return &SetupError{Message: "Could not find your home folder: " + err.Error(), Err: err}
	}
	py, err := ensureVenv(ctx, venv, log)
	if err != nil {
		return err
	}
	if engineImports(ctx, py) {
		log.say("The AI engine is already installed.")
		return nil
	}
	if !HasPrebuiltEngine(runtime.GOOS, runtime.GOARCH) {
		log.say("There is no ready-made AI engine for this computer, so it will be built from source. This can take 10 minutes or more.")
	}
	log.say("Installing the AI engine (llama-cpp-python " + LlamaCppVersion + ")…")
	out, err := runLogged(ctx, py, log, "-m", "pip", "install", "--disable-pip-version-check", "--no-input",
		"--progress-bar", "off", "--prefer-binary", "--extra-index-url", WheelIndex(runtime.GOOS, runtime.GOARCH),
		"llama-cpp-python=="+LlamaCppVersion)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return pipError(out, err)
	}
	if !engineImports(ctx, py) {
		return &SetupError{Message: "The AI engine was installed but does not start." + detailsHint()}
	}
	log.say("The AI engine is installed.")
	return nil
}

func ensureVenv(ctx context.Context, venv string, log *setupLog) (string, error) {
	py := ai.VenvPython(venv)
	if _, ok := ai.CheckPython(py); ok && quiet(ctx, 2*time.Minute, py, "-m", "pip", "--version") == nil {
		return py, nil
	}
	base, err := findBasePython(venv)
	if err != nil {
		return "", &SetupError{Message: "The AI needs Python 3.10 or newer, which was not found. " + ai.PythonHelp(), Err: err}
	}
	log.say("Creating a private Python environment for Synapse…")
	args := []string{"-m", "venv"}
	if _, err := os.Stat(venv); err == nil {
		args = append(args, "--clear")
	}
	out, err := runLogged(ctx, base, log, append(args, venv)...)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if strings.Contains(out, "ensurepip") {
			return "", &SetupError{Message: "Python cannot create environments on this computer. Install the python3-venv package (for example: sudo apt install python3-venv), then try again."}
		}
		return "", &SetupError{Message: "Could not create Synapse's Python environment." + detailsHint(), Err: err}
	}
	if quiet(ctx, 2*time.Minute, py, "-m", "pip", "--version") != nil {
		return "", &SetupError{Message: "Synapse's Python environment has no pip. Install the python3-venv and python3-pip packages, then try again."}
	}
	return py, nil
}

func engineImports(ctx context.Context, py string) bool {
	return quiet(ctx, 3*time.Minute, py, "-c", "import llama_cpp") == nil
}

func quiet(ctx context.Context, limit time.Duration, exe string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := command(ctx, exe, args...)
	return cmd.Run()
}

func command(ctx context.Context, exe string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, args...)
	terminal.Detach(cmd)
	cmd.Cancel = func() error {
		terminal.KillTree(cmd)
		return nil
	}
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(os.Environ(), "PIP_DISABLE_PIP_VERSION_CHECK=1", "PIP_NO_INPUT=1", "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	return cmd
}

type lineWriter struct {
	partial []byte
	tail    []string
	emit    func(string)
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.partial = append(w.partial, p...)
	for {
		i := bytes.IndexByte(w.partial, '\n')
		if i < 0 {
			break
		}
		w.line(string(w.partial[:i]))
		w.partial = w.partial[i+1:]
	}
	return len(p), nil
}

func (w *lineWriter) line(s string) {
	if j := strings.LastIndexByte(strings.TrimRight(s, "\r"), '\r'); j >= 0 {
		s = s[j+1:]
	}
	s = strings.TrimRight(s, "\r ")
	if s == "" {
		return
	}
	w.tail = append(w.tail, s)
	if len(w.tail) > 400 {
		w.tail = w.tail[len(w.tail)-400:]
	}
	w.emit(s)
}

func (w *lineWriter) flush() {
	if len(w.partial) > 0 {
		w.line(string(w.partial))
		w.partial = nil
	}
}

func runLogged(ctx context.Context, exe string, log *setupLog, args ...string) (string, error) {
	cmd := command(ctx, exe, args...)
	w := &lineWriter{emit: log.say}
	cmd.Stdout = w
	cmd.Stderr = w
	err := cmd.Run()
	w.flush()
	return strings.Join(w.tail, "\n"), err
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

func pipError(out string, err error) error {
	low := strings.ToLower(out)
	switch {
	case containsAny(low, "failed to establish a new connection", "temporary failure in name resolution",
		"nodename nor servname", "getaddrinfo failed", "name or service not known", "network is unreachable",
		"read timed out", "connection timed out", "no route to host", "connectionreseterror", "proxyerror"):
		return &SetupError{Message: "Could not download the AI engine. Check that you are connected to the internet, then try again.", Err: err}
	case containsAny(low, "no space left on device", "not enough space on the disk"):
		return &SetupError{Message: "There is not enough free disk space to install the AI engine. Free up some space, then try again.", Err: err}
	case containsAny(low, "cmake", "compiler", "failed building wheel", "failed to build"):
		return &SetupError{Message: buildToolsMessage() + detailsHint(), Err: err}
	case containsAny(low, "could not find a version that satisfies", "no matching distribution"):
		return &SetupError{Message: "No AI engine package was found for this computer and Python version." + detailsHint(), Err: err}
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return &SetupError{Message: fmt.Sprintf("Installing the AI engine failed (exit code %d).", exitErr.ExitCode()) + detailsHint(), Err: err}
	}
	return &SetupError{Message: "Installing the AI engine failed: " + err.Error() + "." + detailsHint(), Err: err}
}

func buildToolsMessage() string {
	switch runtime.GOOS {
	case "darwin":
		return "There is no ready-made AI engine for this Mac, and building one needs Apple's free developer tools. Run: xcode-select --install , then try again."
	case "windows":
		return "There is no ready-made AI engine for this PC, and building one needs the free Visual Studio Build Tools with the C++ workload. Install them, then try again."
	default:
		return "There is no ready-made AI engine for this computer, and building one needs a C++ compiler and cmake (for example: sudo apt install build-essential cmake). Install them, then try again."
	}
}

func detailsHint() string {
	if path := SetupLogPath(); path != "" {
		return " Details are saved in " + path + "."
	}
	return ""
}
