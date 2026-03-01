package terminal

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Shell represents the user's detected login shell.
type Shell struct {
	Path string
	Name string
	Args []string
}

// Detect finds the user's preferred shell.
// It respects $SHELL, falling back to /bin/bash.
func Detect() (*Shell, error) {
	shellPath := os.Getenv("SHELL")
	if shellPath == "" {
		switch runtime.GOOS {
		case "darwin", "linux":
			shellPath = "/bin/bash"
		default:
			return nil, fmt.Errorf("unsupported platform: %s", runtime.GOOS)
		}
	}

	// Verify the shell binary exists.
	if _, err := os.Stat(shellPath); err != nil {
		// Try to find it via PATH.
		found, err := exec.LookPath(shellPath)
		if err != nil {
			return nil, fmt.Errorf("could not locate shell %q: %w", shellPath, err)
		}
		shellPath = found
	}

	name := shellName(shellPath)
	args := defaultArgs(name)

	return &Shell{
		Path: shellPath,
		Name: name,
		Args: args,
	}, nil
}

// shellName extracts the shell binary name from its full path.
func shellName(path string) string {
	parts := strings.Split(path, "/")
	if len(parts) == 0 {
		return "sh"
	}
	return parts[len(parts)-1]
}

// defaultArgs returns sensible default arguments for a given shell.
func defaultArgs(name string) []string {
	switch name {
	case "bash":
		return []string{"--login", "-i"}
	case "zsh":
		return []string{"-i"}
	case "fish":
		return []string{"-i"}
	default:
		return []string{"-i"}
	}
}

// Env returns a clean environment for spawning the shell subprocess,
// preserving variables the shell needs while injecting Synapse markers.
func Env() []string {
	base := os.Environ()
	// Mark this shell session as managed by Synapse.
	base = append(base, "SYNAPSE_MANAGED=1")
	return base
}