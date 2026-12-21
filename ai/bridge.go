package ai

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/synapse-terminal/synapse/config"
)

// Message is a JSON line exchanged between Go and Python.
type Message struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
}

// Bridge manages the Python AI subprocess.
type Bridge struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader
	mu     sync.Mutex
	cfg    *config.Config
}

// NewBridge spawns the Python AI engine and returns a connected Bridge.
func NewBridge(cfg *config.Config) (*Bridge, error) {
	pythonPath, err := resolvePython()
	if err != nil {
		return nil, fmt.Errorf("could not find Python 3: %w", err)
	}

	scriptPath, err := resolveScript()
	if err != nil {
		return nil, fmt.Errorf("could not locate python-ai/main.py: %w", err)
	}

	cmd := exec.Command(pythonPath, scriptPath)
	cmd.Env = append(os.Environ(),
		fmt.Sprintf("SYNAPSE_MODEL_PATH=%s", cfg.ModelPath),
		fmt.Sprintf("SYNAPSE_AI_ENABLED=%v", cfg.AIEnabled),
	)
	cmd.Stderr = os.Stderr // surface Python errors in the terminal

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to open stdin pipe: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, fmt.Errorf("failed to open stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		stdin.Close()
		return nil, fmt.Errorf("failed to start AI engine: %w", err)
	}

	b := &Bridge{
		cmd:    cmd,
		stdin:  stdin,
		reader: bufio.NewReader(stdout),
		cfg:    cfg,
	}

	// Verify the process is alive with a ping.
	if err := b.Send(Message{Type: "ping"}); err != nil {
		b.Stop()
		return nil, fmt.Errorf("AI engine did not respond to ping: %w", err)
	}

	return b, nil
}

// Send writes a JSON message to the Python process stdin.
func (b *Bridge) Send(msg Message) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("failed to marshal message: %w", err)
	}
	_, err = fmt.Fprintf(b.stdin, "%s\n", data)
	return err
}

// Receive reads the next JSON message from the Python process stdout.
func (b *Bridge) Receive() (Message, error) {
	line, err := b.reader.ReadString('\n')
	if err != nil {
		return Message{}, fmt.Errorf("failed to read from AI engine: %w", err)
	}

	line = strings.TrimSpace(line)
	var msg Message
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		return Message{}, fmt.Errorf("failed to parse AI response %q: %w", line, err)
	}
	return msg, nil
}

// Translate sends a translate request and waits for a command_preview response.
func (b *Bridge) Translate(text string) (Message, error) {
	if err := b.Send(Message{Type: "translate", Data: text}); err != nil {
		return Message{}, err
	}
	return b.Receive()
}

// Query sends a query and waits for a response.
func (b *Bridge) Query(text string) (Message, error) {
	if err := b.Send(Message{Type: "query", Data: text}); err != nil {
		return Message{}, err
	}
	return b.Receive()
}

// Stop terminates the Python subprocess gracefully.
func (b *Bridge) Stop() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.stdin != nil {
		// Best-effort: signal the child to exit.
		_ = json.NewEncoder(b.stdin).Encode(Message{Type: "quit"})
		b.stdin.Close()
	}
	if b.cmd != nil && b.cmd.Process != nil {
		_ = b.cmd.Process.Kill()
		_ = b.cmd.Wait()
	}
}

// resolvePython finds a Python 3 binary.
// Priority order:
//  1. SYNAPSE_PYTHON_PATH environment variable
//  2. ~/.synapse/env file written by install.sh (points to venv)
//  3. PATH fallback
func resolvePython() (string, error) {
	// 1. Explicit env var override.
	if p := os.Getenv("SYNAPSE_PYTHON_PATH"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}

	// 2. ~/.synapse/env file (written by install.sh with venv path).
	if p := pythonFromEnvFile(); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}

	// 3. PATH fallback.
	for _, name := range []string{"python3", "python3.12", "python3.11", "python3.10", "python"} {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("python3 not found — run bash scripts/install.sh to set up the environment")
}

// pythonFromEnvFile reads SYNAPSE_PYTHON_PATH from ~/.synapse/env.
func pythonFromEnvFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(home, ".synapse", "env"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "SYNAPSE_PYTHON_PATH=") {
			return strings.TrimPrefix(line, "SYNAPSE_PYTHON_PATH=")
		}
	}
	return ""
}

// resolveScript finds the python-ai/main.py script relative to the binary.
func resolveScript() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	// Try relative to the binary location.
	dir := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(dir, "python-ai", "main.py"),
		filepath.Join(dir, "..", "python-ai", "main.py"),
		// During development, relative to working directory.
		"python-ai/main.py",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("could not find python-ai/main.py — ensure you are running from the synapse project root")
}
