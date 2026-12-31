package app

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/PRAVEENCHOURASIA01/synapse/config"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// newLine stands in for a line break inside the one-line input box.
const newLine = "⏎"

// prompt is the line people type into.
type prompt struct {
	box     textinput.Model
	dir     string
	left    string // folder and git branch
	right   string // the model in use
	english func(string) bool
	names   func(string) []string // commands that start with some letters

	history []string
	at      int    // place in history; len(history) means the new line
	draft   string // what was typed before looking through history
	choices []string
	width   int
	done    bool
	quit    bool
}

func newPrompt(text string) *prompt {
	box := textinput.New()
	box.Prompt = ""
	box.ShowSuggestions = true
	box.KeyMap.AcceptSuggestion.SetKeys("right", "ctrl+e", "end")
	box.KeyMap.NextSuggestion.SetEnabled(false)
	box.KeyMap.PrevSuggestion.SetEnabled(false)
	box.CompletionStyle = lipgloss.NewStyle().Faint(true)
	box.PlaceholderStyle = lipgloss.NewStyle().Faint(true)
	box.Placeholder = "Type a command, or just say what you want"
	box.SetValue(strings.ReplaceAll(text, "\n", newLine))
	box.CursorEnd()
	box.Focus()
	return &prompt{box: box, width: 80}
}

func (p *prompt) Init() tea.Cmd { return textinput.Blink }

func (p *prompt) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = msg.Width
		p.box.Width = max(10, msg.Width-4)
		return p, nil
	case tea.KeyMsg:
		if msg.Paste {
			text := strings.TrimRight(strings.ReplaceAll(string(msg.Runes), "\r\n", "\n"), "\r\n")
			msg.Runes = []rune(strings.NewReplacer("\n", newLine, "\r", newLine).Replace(text))
			p.edit(msg)
			return p, nil
		}
		switch msg.String() {
		case "enter":
			p.done = true
			return p, tea.Quit
		case "ctrl+d":
			if p.box.Value() == "" {
				p.done, p.quit = true, true
				return p, tea.Quit
			}
		case "ctrl+c":
			p.box.SetValue("")
			p.at, p.choices = len(p.history), nil
			return p, nil
		case "ctrl+l":
			return p, tea.ClearScreen
		case "up", "ctrl+p":
			p.browse(-1)
			return p, nil
		case "down", "ctrl+n":
			p.browse(1)
			return p, nil
		case "tab":
			p.complete()
			return p, nil
		}
		return p, p.edit(msg)
	}
	var cmd tea.Cmd
	p.box, cmd = p.box.Update(msg)
	return p, cmd
}

func (p *prompt) edit(msg tea.Msg) tea.Cmd {
	p.choices = nil
	// Suggest the most recent line that starts the same way.
	p.box.SetSuggestions(nil)
	if p.box.Position() == len([]rune(p.box.Value())) {
		p.suggest()
	}
	var cmd tea.Cmd
	p.box, cmd = p.box.Update(msg)
	p.suggest()
	return cmd
}

func (p *prompt) suggest() {
	value := p.box.Value()
	if value != "" {
		for i := len(p.history) - 1; i >= 0; i-- {
			if len(p.history[i]) > len(value) && strings.HasPrefix(p.history[i], value) {
				p.box.SetSuggestions([]string{p.history[i]})
				return
			}
		}
	}
	p.box.SetSuggestions(nil)
}

func (p *prompt) browse(step int) {
	next := p.at + step
	if next < 0 || next > len(p.history) {
		return
	}
	if p.at == len(p.history) {
		p.draft = p.box.Value()
	}
	p.at = next
	text := p.draft
	if next < len(p.history) {
		text = p.history[next]
	}
	p.choices = nil
	p.box.SetSuggestions(nil)
	p.box.SetValue(text)
	p.box.CursorEnd()
}

// complete finishes the file or command name before the cursor.
func (p *prompt) complete() {
	runes := []rune(p.box.Value())
	before, after := string(runes[:p.box.Position()]), string(runes[p.box.Position():])
	start := 0
	for i := 0; i < len(before); i++ {
		if before[i] == '\\' {
			i++
		} else if before[i] == ' ' {
			start = i + 1
		}
	}
	typed := strings.ReplaceAll(before[start:], `\`, "")
	var found []string
	if strings.TrimSpace(before[:start]) == "" && !strings.Contains(typed, "/") && typed != "" {
		found = p.names(typed)
	} else {
		found = matchFiles(p.dir, typed)
	}
	if len(found) == 0 {
		return
	}
	same := found[0]
	for _, f := range found[1:] {
		for !strings.HasPrefix(f, same) {
			r := []rune(same)
			same = string(r[:len(r)-1])
		}
	}
	p.choices = nil
	if len(found) > 1 {
		p.choices = found
	}
	if len(same) < len(typed) {
		return
	}
	word := escapePath(same)
	if len(found) == 1 && !strings.HasSuffix(same, "/") && after == "" {
		word += " "
	}
	p.box.SetSuggestions(nil)
	p.box.SetValue(before[:start] + word + after)
	p.box.SetCursor(len([]rune(before[:start] + word)))
}

func matchFiles(dir, typed string) []string {
	parent, start := filepath.Split(typed)
	look := parent
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(look, "~/") {
		look = home + look[1:]
	}
	if !filepath.IsAbs(look) {
		look = filepath.Join(dir, look)
	}
	entries, _ := os.ReadDir(look)
	var found []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(strings.ToLower(name), strings.ToLower(start)) || name[0] == '.' && !strings.HasPrefix(start, ".") {
			continue
		}
		if info, err := os.Stat(filepath.Join(look, name)); err == nil && info.IsDir() {
			name += "/"
		}
		found = append(found, parent+name)
	}
	return found
}

func escapePath(s string) string {
	if os.PathSeparator == '\\' {
		return s
	}
	var b strings.Builder
	for i, r := range s {
		if strings.ContainsRune(" '\"()&;|<>$`*?[]!#", r) && !(i == 0 && r == '~') {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// commandsStarting lists programs on this computer that start with some letters.
func commandsStarting(letters string) []string {
	seen := map[string]bool{}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), letters) && !e.IsDir() {
				seen[strings.TrimSuffix(e.Name(), ".exe")] = true
			}
		}
	}
	var found []string
	for n := range seen {
		found = append(found, n)
	}
	sort.Strings(found)
	return found
}

func (p *prompt) View() string {
	value := p.box.Value()
	mark := bold("❯ ")
	if value != "" && p.english != nil && p.english(value) {
		mark = spark("✦ ")
	}
	if p.done {
		if strings.TrimSpace(value) == "" {
			return ""
		}
		text := strings.ReplaceAll(value, newLine, "\n")
		text = ansi.Hardwrap(text, max(10, p.width-3), true)
		return dim(p.left) + "\n" + mark + bold(strings.ReplaceAll(text, "\n", "\n  ")) + "\n"
	}
	head := dim(ansi.Truncate(p.left, max(0, p.width-1), "…"))
	if gap := p.width - ansi.StringWidth(p.left) - ansi.StringWidth(p.right) - 1; gap > 1 {
		head += strings.Repeat(" ", gap) + dim(p.right)
	}
	view := head + "\n" + mark + p.box.View()
	if len(p.choices) > 0 {
		shown := make([]string, 0, len(p.choices))
		for _, c := range p.choices {
			shown = append(shown, filepath.Base(c)+strings.Repeat("/", strings.Count(c, "/")-strings.Count(strings.TrimSuffix(c, "/"), "/")))
		}
		view += "\n" + dim(ansi.Truncate("  "+strings.Join(shown, "  "), max(10, p.width-1), "…"))
	}
	return view
}

const keepHistory = 2000

func historyFile() string { return filepath.Join(config.Dir(), "history") }

func loadHistory() []string {
	f, err := os.Open(historyFile())
	if err != nil {
		return nil
	}
	defer f.Close()
	var lines []string
	in := bufio.NewScanner(f)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		lines = append(lines, in.Text())
	}
	if len(lines) > keepHistory {
		lines = lines[len(lines)-keepHistory:]
		os.WriteFile(historyFile(), []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	}
	return lines
}

func saveHistory(line string) {
	if os.MkdirAll(config.Dir(), 0o700) != nil {
		return
	}
	f, err := os.OpenFile(historyFile(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(line + "\n")
}

// choice is a small question answered with one key.
type choice struct {
	view   func(at int) string
	keys   map[string]string // key to answer
	count  int               // rows to move through, for lists
	at     int
	answer string
}

func (c *choice) Init() tea.Cmd { return nil }

func (c *choice) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return c, nil
	}
	switch k := key.String(); {
	case k == "up" && c.at > 0:
		c.at--
	case k == "down" && c.at < c.count-1:
		c.at++
	case k == "ctrl+c" || k == "esc":
		c.answer = "cancel"
		return c, tea.Quit
	default:
		if a, ok := c.keys[strings.ToLower(k)]; ok {
			c.answer = a
			return c, tea.Quit
		}
	}
	return c, nil
}

func (c *choice) View() string {
	if c.answer != "" {
		return ""
	}
	return c.view(c.at)
}
