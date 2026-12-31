package app

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/PRAVEENCHOURASIA01/synapse/ai"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

const indent = "  "

func screenWidth() int {
	if w, _, err := term.GetSize(os.Stdout.Fd()); err == nil && w > 0 {
		return w
	}
	return 80
}

// answer prints a reply while it is still arriving: it wraps words, turns the
// little Markdown that models write into styles, and leaves out the command
// the model wants to run, which is shown separately.
type answer struct {
	out       io.Writer
	width     int
	onCommand func() // called when the hidden command starts

	word     strings.Builder
	col      int
	started  bool // something is on this line
	printed  bool // something was printed at all
	blanks   int  // empty lines waiting to be printed
	bold     bool
	code     bool
	heading  bool
	fence    bool
	hidden   bool
	fenceRow bool // the rest of this line is the opening or closing fence
}

func (a *answer) write(s string) {
	for _, r := range s {
		switch {
		case r == '\n':
			a.newline()
		case r == ' ' && !a.fence:
			a.flush()
			if a.started {
				a.col++
				a.word.WriteByte(' ')
			}
		default:
			a.word.WriteRune(r)
		}
	}
}

func (a *answer) newline() {
	w := a.word.String()
	if strings.HasPrefix(strings.TrimSpace(w), "```") && !a.started {
		a.word.Reset()
		if a.fence {
			a.fence, a.hidden = false, false
			return
		}
		a.fence = true
		a.hidden = ai.IsCommandFence(strings.TrimPrefix(strings.TrimSpace(w), "```"))
		if a.hidden && a.onCommand != nil {
			a.onCommand()
		}
		return
	}
	if a.fence {
		a.word.Reset()
		if !a.hidden {
			a.gap()
			fmt.Fprint(a.out, indent, indent, spark(w), "\n")
			a.printed = true
		}
		return
	}
	a.flush()
	a.word.Reset()
	if a.started {
		fmt.Fprint(a.out, "\n")
	} else {
		a.blanks++
	}
	a.started, a.bold, a.code, a.heading, a.col = false, false, false, false, 0
}

// gap prints one empty line between paragraphs, but none before the first.
func (a *answer) gap() {
	if a.blanks > 0 && a.printed {
		fmt.Fprint(a.out, "\n")
	}
	a.blanks = 0
}

func (a *answer) flush() {
	w := a.word.String()
	space := strings.HasPrefix(w, " ")
	w = strings.TrimSpace(w)
	if w == "" || !a.started && strings.HasPrefix(w, "```") {
		return
	}
	a.word.Reset()
	if !a.started {
		switch {
		case strings.Trim(w, "#") == "":
			a.heading = true
			return
		case w == "-" || w == "*":
			w = "•"
		}
		a.gap()
		fmt.Fprint(a.out, indent)
		a.col = len(indent)
	}
	plain := strings.NewReplacer("**", "", "`", "").Replace(w)
	size := ansi.StringWidth(plain)
	if a.started && a.col+size > a.width-1 {
		fmt.Fprint(a.out, "\n", indent)
		a.col = len(indent)
	} else if space {
		fmt.Fprint(a.out, " ")
	}
	a.started, a.printed = true, true
	a.col += size
	for w != "" {
		b, c := strings.Index(w, "**"), strings.IndexByte(w, '`')
		switch {
		case b == 0 && !a.code:
			a.bold = !a.bold
			w = w[2:]
		case c == 0:
			a.code = !a.code
			w = w[1:]
		default:
			end := len(w)
			if b > 0 && !a.code {
				end = b
			}
			if c > 0 && c < end {
				end = c
			}
			part := w[:end]
			w = w[end:]
			switch {
			case a.code:
				part = spark(part)
			case a.bold || a.heading:
				part = bold(part)
			}
			fmt.Fprint(a.out, part)
		}
	}
}

func (a *answer) close() {
	if a.word.Len() > 0 || a.started {
		a.newline()
	}
}

// spinner shows that something is happening until it is stopped.
type spinner struct {
	stop chan struct{}
	done sync.WaitGroup
}

func startSpinner(text func(time.Duration) string) *spinner {
	s := &spinner{stop: make(chan struct{})}
	if !colorful {
		return s
	}
	s.done.Add(1)
	go func() {
		defer s.done.Done()
		frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		start := time.Now()
		tick := time.NewTicker(80 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			line := ansi.Truncate(text(time.Since(start)), screenWidth()-5, "…")
			fmt.Printf("\r\x1b[K%s%s %s", indent, spark(string(frames[i%len(frames)])), dim(line))
			select {
			case <-s.stop:
				fmt.Print("\r\x1b[K")
				return
			case <-tick.C:
			}
		}
	}()
	return s
}

func (s *spinner) end() {
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
	s.done.Wait()
}
