// Package shell runs commands in the user's own shell.
package shell

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// Result is what happened when a command ran.
type Result struct {
	ExitCode int
	Output   string // the end of what it printed, as plain text
	Duration time.Duration
	Exited   bool // the command closed the shell, as `exit` does
	Ended    bool // the output did not finish with a new line
}

const keepOutput = 32 << 10

// tail keeps the last part of a command's output.
type tail struct{ buf []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > 2*keepOutput {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-keepOutput:]...)
	}
	return len(p), nil
}

// text returns the output as a person would have read it.
func (t *tail) text() string {
	raw := string(t.buf)
	if strings.Contains(raw, "\x1b[?1049h") {
		return "" // a full-screen program; what it drew is not useful as text
	}
	lines := strings.Split(ansi.Strip(strings.ReplaceAll(raw, "\r\n", "\n")), "\n")
	for i, l := range lines {
		// A carriage return starts the line again, as progress bars do.
		l = strings.TrimRight(l, "\r")
		if j := strings.LastIndexByte(l, '\r'); j >= 0 {
			l = l[j+1:]
		}
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// openLine reports whether output left the cursor in the middle of a line.
func (t *tail) openLine() bool {
	raw := string(t.buf)
	if i := strings.LastIndex(raw, "\x1b[?1049l"); i >= 0 {
		raw = raw[i+8:]
	}
	raw = ansi.Strip(raw)
	return raw != "" && !strings.HasSuffix(raw, "\n") && !strings.HasSuffix(raw, "\n\r")
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func baseName(path string) string {
	return strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe")
}
