package terminal

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

const (
	maxLineBytes    = 16 * 1024
	maxPartialBytes = 64 * 1024
	tabWidth        = 8
)

type Line struct {
	Text    string
	Err     bool
	Partial bool
}

func CleanLine(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	s = strings.TrimRight(s, "\r")
	if i := strings.LastIndexByte(s, '\r'); i >= 0 {
		s = s[i+1:]
	}
	s = stripControls(s)
	if len(s) > maxLineBytes {
		cut := maxLineBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return s
}

func stripControls(s string) string {
	clean := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == 0x7f || c >= 0x80 {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	col := 0
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == 0x1b:
			n, keep := escapeSequence(s[i:])
			if keep {
				b.WriteString(s[i : i+n])
			}
			i += n
		case c == '\t':
			spaces := tabWidth - col%tabWidth
			b.WriteString(strings.Repeat(" ", spaces))
			col += spaces
			i++
		case c < 0x20 || c == 0x7f:
			i++
		case c < 0x80:
			b.WriteByte(c)
			col++
			i++
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			if r >= 0x80 && r <= 0x9f {
				i += size
				continue
			}
			b.WriteString(s[i : i+size])
			col += runewidth.RuneWidth(r)
			i += size
		}
	}
	return b.String()
}

func escapeSequence(s string) (int, bool) {
	if len(s) < 2 {
		return len(s), false
	}
	switch s[1] {
	case '[':
		j := 2
		for j < len(s) && s[j] >= 0x30 && s[j] <= 0x3f {
			j++
		}
		for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
			j++
		}
		if j >= len(s) {
			return len(s), false
		}
		if s[j] >= 0x40 && s[j] <= 0x7e {
			return j + 1, s[j] == 'm'
		}
		return j, false
	case ']', 'P', '_', '^', 'X':
		for j := 2; j < len(s); j++ {
			if s[j] == 0x07 {
				return j + 1, false
			}
			if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2, false
			}
		}
		return len(s), false
	case '(', ')', '*', '+':
		if len(s) >= 3 {
			return 3, false
		}
		return len(s), false
	default:
		return 2, false
	}
}

type stream struct {
	err     bool
	mu      sync.Mutex
	partial []byte
	version int
}

func (st *stream) pump(r io.Reader, out chan<- Line) {
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			st.feed(buf[:n], out)
		}
		if err != nil {
			break
		}
	}
	st.mu.Lock()
	rest := st.partial
	st.partial = nil
	st.version++
	st.mu.Unlock()
	if len(bytes.TrimRight(rest, "\r")) > 0 {
		out <- Line{Text: CleanLine(string(rest)), Err: st.err}
	}
}

func (st *stream) feed(data []byte, out chan<- Line) {
	for {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		st.mu.Lock()
		var text string
		if len(st.partial) > 0 {
			text = string(st.partial) + string(data[:i])
			st.partial = nil
		} else {
			text = string(data[:i])
		}
		st.version++
		st.mu.Unlock()
		out <- Line{Text: CleanLine(text), Err: st.err}
		data = data[i+1:]
	}
	if len(data) == 0 {
		return
	}
	var forced string
	st.mu.Lock()
	st.partial = append(st.partial, data...)
	if len(st.partial) > maxPartialBytes {
		trimmed := bytes.TrimRight(st.partial, "\r")
		if k := bytes.LastIndexByte(trimmed, '\r'); k >= 0 {
			st.partial = append([]byte(nil), st.partial[k+1:]...)
		} else {
			forced = string(st.partial)
			st.partial = nil
		}
	}
	st.version++
	st.mu.Unlock()
	if forced != "" {
		out <- Line{Text: CleanLine(forced), Err: st.err}
	}
}

func (st *stream) snapshot() (string, int) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.partial) == 0 {
		return "", st.version
	}
	return CleanLine(string(st.partial)), st.version
}

type tailBuffer struct {
	limit int
	buf   []byte
}

func (t *tailBuffer) add(l Line) {
	t.buf = append(t.buf, ansiStrip(l.Text)...)
	t.buf = append(t.buf, '\n')
	if len(t.buf) > t.limit*2 {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.limit:]...)
	}
}

func (t *tailBuffer) String() string {
	if len(t.buf) > t.limit {
		return string(t.buf[len(t.buf)-t.limit:])
	}
	return string(t.buf)
}

func ansiStrip(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			n, _ := escapeSequence(s[i:])
			i += n
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
