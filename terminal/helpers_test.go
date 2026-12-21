package terminal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type collector struct {
	lines   []Line
	partial bool
	batches int
}

func (c *collector) apply(batch []Line) {
	c.batches++
	if c.partial && len(c.lines) > 0 {
		c.lines = c.lines[:len(c.lines)-1]
	}
	c.lines = append(c.lines, batch...)
	c.partial = len(batch) > 0 && batch[len(batch)-1].Partial
}

func (c *collector) texts() []string {
	out := make([]string, len(c.lines))
	for i, l := range c.lines {
		out[i] = l.Text
	}
	return out
}

func (c *collector) joined() string {
	return strings.Join(c.texts(), "\n")
}

func runLine(t *testing.T, e *Executor, line string) (*collector, *Result) {
	t.Helper()
	return runLineWithin(t, e, line, 60*time.Second)
}

func runLineWithin(t *testing.T, e *Executor, line string, limit time.Duration) (*collector, *Result) {
	t.Helper()
	p, err := e.Start(line)
	if err != nil {
		t.Fatalf("start %q: %v", line, err)
	}
	c := &collector{}
	deadline := time.After(limit)
	for {
		select {
		case batch, ok := <-p.Output():
			if !ok {
				return c, p.Result()
			}
			c.apply(batch)
		case <-deadline:
			p.Kill()
			t.Fatalf("command %q did not finish within %v; output so far: %q", line, limit, c.texts())
		}
	}
}

func sameDir(t *testing.T, got, want string) {
	t.Helper()
	g, err := filepath.EvalSymlinks(got)
	if err != nil {
		g = got
	}
	w, err := filepath.EvalSymlinks(want)
	if err != nil {
		w = want
	}
	if !strings.EqualFold(filepath.Clean(g), filepath.Clean(w)) {
		t.Fatalf("directory = %q, want %q", got, want)
	}
}

func newTestExecutor(t *testing.T, sh *Shell) (*Executor, string) {
	t.Helper()
	dir := t.TempDir()
	e := NewExecutor(sh)
	if err := e.SetWorkDir(dir); err != nil {
		t.Fatal(err)
	}
	return e, dir
}

func mkdirs(t *testing.T, base string, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := os.MkdirAll(filepath.Join(base, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}
