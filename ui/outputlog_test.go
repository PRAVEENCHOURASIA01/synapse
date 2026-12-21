package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestOutputLogPartialLines(t *testing.T) {
	l := newOutputLog(100)
	l.addLines([]string{"one", "progress 10%"}, true)
	l.addLines([]string{"progress 50%"}, true)
	l.add("note")
	l.addLines([]string{"progress done", "two"}, false)
	if got := l.content(); got != "one\nnote\nprogress done\ntwo" {
		t.Fatalf("content = %q", got)
	}
}

func TestOutputLogLimit(t *testing.T) {
	l := newOutputLog(10)
	for i := 0; i < 25; i++ {
		l.add("line")
	}
	if l.len() != 10 {
		t.Fatalf("len = %d", l.len())
	}
	big := make([]string, 50)
	for i := range big {
		big[i] = strings.Repeat("x", i)
	}
	l.addLines(big, false)
	if l.len() != 10 || !strings.HasSuffix(l.content(), strings.Repeat("x", 49)) {
		t.Fatalf("len = %d", l.len())
	}
}

func TestOutputLogWrapsToWidth(t *testing.T) {
	l := newOutputLog(10)
	l.setWidth(10)
	l.add(strings.Repeat("a", 25))
	lines := strings.Split(l.content(), "\n")
	if len(lines) != 3 {
		t.Fatalf("lines = %q", lines)
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > 10 {
			t.Fatalf("line too wide: %q", line)
		}
	}
	l.setWidth(30)
	if strings.Count(l.content(), "\n") != 0 {
		t.Fatalf("not re-wrapped: %q", l.content())
	}
}

func TestWrapLineKeepsColorAcrossLines(t *testing.T) {
	parts := wrapLine("\x1b[31m"+strings.Repeat("r", 15)+"\x1b[0m", 10)
	if len(parts) != 2 {
		t.Fatalf("parts = %q", parts)
	}
	if !strings.HasPrefix(parts[1], "\x1b[31m") {
		t.Fatalf("second line lost its color: %q", parts[1])
	}
	if !strings.HasSuffix(parts[0], "\x1b[0m") {
		t.Fatalf("first line not reset: %q", parts[0])
	}
	for _, p := range parts {
		if ansi.StringWidth(p) > 10 {
			t.Fatalf("too wide: %q", p)
		}
	}
}

func TestWrapLineWideCharacters(t *testing.T) {
	for _, p := range wrapLine(strings.Repeat("日本", 10), 7) {
		if ansi.StringWidth(p) > 7 {
			t.Fatalf("too wide: %q", p)
		}
	}
}
