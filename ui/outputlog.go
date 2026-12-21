package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type logEntry struct {
	text    string
	wrapped []string
}

type outputLog struct {
	limit   int
	width   int
	entries []logEntry
	partial bool
}

func newOutputLog(limit int) *outputLog {
	return &outputLog{limit: limit}
}

func (l *outputLog) add(text string) {
	var partial *logEntry
	if l.partial && len(l.entries) > 0 {
		last := l.entries[len(l.entries)-1]
		partial = &last
		l.entries = l.entries[:len(l.entries)-1]
	}
	for _, line := range strings.Split(text, "\n") {
		l.entries = append(l.entries, logEntry{text: line, wrapped: wrapLine(line, l.width)})
	}
	if partial != nil {
		l.entries = append(l.entries, *partial)
	}
	l.trim()
}

func (l *outputLog) addLines(lines []string, partial bool) {
	l.dropPartial()
	if len(lines) > l.limit {
		lines = lines[len(lines)-l.limit:]
	}
	for _, line := range lines {
		l.entries = append(l.entries, logEntry{text: line, wrapped: wrapLine(line, l.width)})
	}
	l.partial = partial && len(lines) > 0
	l.trim()
}

func (l *outputLog) dropPartial() {
	if l.partial && len(l.entries) > 0 {
		l.entries = l.entries[:len(l.entries)-1]
	}
	l.partial = false
}

func (l *outputLog) trim() {
	if extra := len(l.entries) - l.limit; extra > 0 {
		kept := make([]logEntry, l.limit, l.limit+l.limit/4)
		copy(kept, l.entries[extra:])
		l.entries = kept
	}
}

func (l *outputLog) setWidth(width int) {
	if width == l.width {
		return
	}
	l.width = width
	for i := range l.entries {
		l.entries[i].wrapped = wrapLine(l.entries[i].text, width)
	}
}

func (l *outputLog) clear() {
	l.entries = nil
	l.partial = false
}

func (l *outputLog) len() int {
	return len(l.entries)
}

func (l *outputLog) content() string {
	size := 0
	for _, e := range l.entries {
		for _, w := range e.wrapped {
			size += len(w) + 1
		}
	}
	var b strings.Builder
	b.Grow(size)
	first := true
	for _, e := range l.entries {
		for _, w := range e.wrapped {
			if !first {
				b.WriteByte('\n')
			}
			first = false
			b.WriteString(w)
		}
	}
	return b.String()
}

func wrapLine(s string, width int) []string {
	if width <= 0 || len(s) <= width || ansi.StringWidth(s) <= width {
		return []string{s}
	}
	parts := strings.Split(ansi.Hardwrap(s, width, true), "\n")
	if !strings.Contains(s, "\x1b[") {
		return parts
	}
	carry := ""
	for i, p := range parts {
		active := carry + p
		carry = activeSGR(active)
		if i < len(parts)-1 && carry != "" {
			active += "\x1b[0m"
		}
		parts[i] = active
	}
	return parts
}

func activeSGR(s string) string {
	var active []string
	for i := 0; i < len(s); i++ {
		if s[i] != 0x1b || i+1 >= len(s) || s[i+1] != '[' {
			continue
		}
		j := i + 2
		for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ';' || s[j] == ':') {
			j++
		}
		if j >= len(s) {
			break
		}
		if s[j] == 'm' {
			params := s[i+2 : j]
			if params == "" || params == "0" {
				active = active[:0]
			} else {
				active = append(active, s[i:j+1])
			}
		}
		i = j
	}
	return strings.Join(active, "")
}
