package terminal

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const defaultTimeout = 30 * time.Second

// commandsRequiringTTY is a list of command prefixes that need an interactive
// TTY and cannot run inside Synapse's non-interactive executor. They are
// blocked with a clear error message rather than hanging or looping.
var commandsRequiringTTY = []string{
	"sudo",
	"su ",
	"ssh ",
	"vim", "vi ", "nano", "emacs",
	"top", "htop", "btop",
	"less", "more",
	"man ",
	"ftp", "sftp",
}

// Result holds the outcome of a command execution.
type Result struct {
	Command  string
	Stdout   string
	Stderr   string
	ExitCode int
	Duration time.Duration
	Error    error
}

// IsSuccess returns true if the command exited with code 0.
func (r *Result) IsSuccess() bool {
	return r.ExitCode == 0 && r.Error == nil
}

// CombinedOutput returns stdout and stderr merged.
func (r *Result) CombinedOutput() string {
	parts := []string{}
	if r.Stdout != "" {
		parts = append(parts, r.Stdout)
	}
	if r.Stderr != "" {
		parts = append(parts, r.Stderr)
	}
	return strings.Join(parts, "\n")
}

// Executor runs shell commands using a detected shell.
type Executor struct {
	shell   *Shell
	workDir string
}

// NewExecutor creates an Executor bound to the given shell.
func NewExecutor(shell *Shell) *Executor {
	wd, err := os.Getwd()
	if err != nil {
		wd = os.Getenv("HOME")
	}
	return &Executor{
		shell:   shell,
		workDir: wd,
	}
}

// Run executes a command string through the user's shell and returns the result.
// It uses a 30-second default timeout; call RunContext for custom timeouts.
func (e *Executor) Run(command string) *Result {
	ctx, cancel := context.WithTimeout(context.Background(), defaultTimeout)
	defer cancel()
	return e.RunContext(ctx, command)
}

// RunContext executes a command string with a given context.
func (e *Executor) RunContext(ctx context.Context, command string) *Result {
	// Block commands that require an interactive TTY — they would hang or
	// loop inside Synapse's non-interactive executor.
	if blocked, reason := isBlockedCommand(command); blocked {
		return &Result{
			Command:  command,
			Stderr:   reason,
			ExitCode: 1,
		}
	}

	start := time.Now()

	args := append(e.shell.Args, "-c", command)
	cmd := exec.CommandContext(ctx, e.shell.Path, args...)
	cmd.Dir = e.workDir
	cmd.Env = Env()

	// Explicitly set Stdin to /dev/null so any command that tries to read
	// from stdin (sudo password prompts, interactive pagers, etc.) gets
	// an immediate EOF instead of blocking or looping forever.
	devNull, err := os.Open(os.DevNull)
	if err == nil {
		cmd.Stdin = devNull
		defer devNull.Close()
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	duration := time.Since(start)

	result := &Result{
		Command:  command,
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		Duration: duration,
	}

	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
		} else {
			result.Error = fmt.Errorf("execution error: %w", runErr)
		}
	}

	return result
}

// UpdateWorkDir updates the executor's working directory.
func (e *Executor) UpdateWorkDir(dir string) error {
	if strings.HasPrefix(dir, "~") {
		home := os.Getenv("HOME")
		dir = home + dir[1:]
	}
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("directory %q does not exist: %w", dir, err)
	}
	e.workDir = dir
	return nil
}

// WorkDir returns the current working directory.
func (e *Executor) WorkDir() string {
	return e.workDir
}

// IsBuiltin returns true if a command is a shell builtin that Synapse handles
// directly (e.g. cd) rather than passing to the subprocess executor.
func IsBuiltin(command string) (string, bool) {
	trimmed := strings.TrimSpace(command)
	if strings.HasPrefix(trimmed, "cd ") || trimmed == "cd" {
		arg := strings.TrimSpace(strings.TrimPrefix(trimmed, "cd"))
		if arg == "" {
			arg = os.Getenv("HOME")
		}
		return arg, true
	}
	return "", false
}

// isBlockedCommand returns true and an explanation if a command requires an
// interactive TTY and cannot safely run inside Synapse.
func isBlockedCommand(command string) (bool, string) {
	trimmed := strings.TrimSpace(strings.ToLower(command))
	for _, prefix := range commandsRequiringTTY {
		if trimmed == strings.TrimSpace(prefix) || strings.HasPrefix(trimmed, strings.TrimSpace(prefix)) {
			return true, fmt.Sprintf(
				"  '%s' requires an interactive terminal and cannot run inside Synapse.\n"+
					"  Open a separate terminal window to run this command.",
				strings.Fields(command)[0],
			)
		}
	}
	return false, ""
}