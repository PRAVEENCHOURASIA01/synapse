// Package app is Synapse itself: it reads a line, decides whether it is a
// command or a request, and runs it or asks the AI.
package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/PRAVEENCHOURASIA01/synapse/ai"
	"github.com/PRAVEENCHOURASIA01/synapse/config"
	"github.com/PRAVEENCHOURASIA01/synapse/shell"
	tea "github.com/charmbracelet/bubbletea"
)

const (
	maxSteps    = 10    // commands the AI may ask for in one request
	maxOutput   = 6000  // characters of a command's output the AI is shown
	maxChat     = 16000 // characters of conversation the AI is shown
	recentLines = 3     // commands the AI is told about
)

type ran struct {
	command string
	result  shell.Result
}

// App is one running Synapse.
type App struct {
	shell   *shell.Session
	config  config.Config
	model   *ai.Model
	chat    []ai.Message
	note    string // something the AI should hear with the next request
	recent  []ran
	history []string
	replied bool
}

// New opens the user's shell and gets ready to talk to an AI.
func New(cfg config.Config) (*App, error) {
	dir, err := os.Getwd()
	if err != nil {
		dir, _ = os.UserHomeDir()
	}
	s, err := shell.Start(dir)
	if err != nil {
		return nil, err
	}
	return &App{shell: s, config: cfg, history: loadHistory()}, nil
}

// Close ends the shell.
func (a *App) Close() { a.shell.Close() }

// Run is the main loop.
func (a *App) Run() error {
	fmt.Printf("\n%s%s %s\n", indent, spark("✦"), bold("Synapse"))
	a.findModel(false)
	if a.model != nil {
		fmt.Println(indent + a.describeModel())
		fmt.Println(indent + dim("Type a command, or just say what you want. /help shows more."))
	} else {
		a.explainNoModel()
	}
	for {
		line, quit, err := a.read("")
		if err != nil {
			return err
		}
		if quit || a.handle(line) {
			return nil
		}
	}
}

func (a *App) read(text string) (string, bool, error) {
	p := newPrompt(text)
	p.dir = a.shell.Dir()
	p.left = shortPath(p.dir)
	if b := gitBranch(p.dir); b != "" {
		p.left += "  " + b
	}
	p.right = "no AI model"
	if a.model != nil {
		p.right = a.model.Name
	}
	p.english = func(line string) bool { return a.isRequest(line) }
	p.names = commandsStarting
	p.history = a.history
	p.at = len(p.history)
	fmt.Println()
	if _, err := tea.NewProgram(p).Run(); err != nil {
		return "", false, err
	}
	line := strings.TrimSpace(p.box.Value())
	if line != "" && (len(a.history) == 0 || a.history[len(a.history)-1] != line) {
		a.history = append(a.history, line)
		saveHistory(line)
	}
	return strings.ReplaceAll(line, newLine, "\n"), p.quit, nil
}

// isRequest reports whether a line goes to the AI.
func (a *App) isRequest(line string) bool {
	line = strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(line, "?"):
		return true
	case strings.HasPrefix(line, "!"), strings.HasPrefix(line, "/"):
		return false
	case line == "fix":
		return a.failed() && !a.shell.Knows("fix")
	}
	return isEnglish(line, a.shell.Knows)
}

// failed reports whether the last command ended with an error.
func (a *App) failed() bool {
	return len(a.recent) > 0 && a.recent[len(a.recent)-1].result.ExitCode != 0
}

// handle deals with one line and reports whether Synapse should close.
func (a *App) handle(line string) bool {
	if line == "" {
		return false
	}
	if strings.HasPrefix(line, "/") {
		name, rest, _ := strings.Cut(line[1:], " ")
		if known, quit := a.slash(name, strings.TrimSpace(rest)); known {
			return quit
		}
	}
	if a.isRequest(line) {
		if line == "fix" {
			last := a.recent[len(a.recent)-1]
			a.recent = nil
			line = fmt.Sprintf("This command just failed. Say why in one short sentence, then fix the cause. Read the file it is about first if you need to.\n\n$ %s\n%s\n(exit code %d)", last.command, shorten(last.result.Output, 3000), last.result.ExitCode)
		}
		a.ask(strings.TrimSpace(strings.TrimPrefix(line, "?")))
		return false
	}
	line = strings.TrimPrefix(line, "!")
	res, err := a.execute(line, false)
	if err != nil {
		fmt.Println(indent + red(err.Error()))
		return false
	}
	if res.Exited {
		return true
	}
	if res.ExitCode != 0 && res.ExitCode != 130 {
		text := fmt.Sprintf("exit code %d", res.ExitCode)
		if a.model != nil {
			text += " · type fix and the AI will look into it"
		}
		fmt.Println(dim(text))
	}
	return false
}

func (a *App) execute(command string, capture bool) (shell.Result, error) {
	res, err := a.shell.Run(command, capture)
	if res.Ended {
		fmt.Println()
	}
	if err != nil {
		return res, err
	}
	a.recent = append(a.recent, ran{command, res})
	if len(a.recent) > recentLines {
		a.recent = a.recent[1:]
	}
	return res, nil
}

// ask sends a request to the AI and works through the commands it needs.
func (a *App) ask(text string) {
	if a.model == nil {
		a.findModel(true)
	}
	if a.model == nil {
		a.explainNoModel()
		return
	}
	if text == "" {
		return
	}
	if a.note != "" {
		text = a.note + "\n\n" + text
		a.note = ""
	}
	system := ai.Message{Role: "system", Content: ai.SystemPrompt(osName(), a.shell.Name())}
	a.chat = append(a.chat, ai.Message{Role: "user", Content: ai.Request(text, a.situation())})
	a.recent = nil
	all := false
	for step := 0; step < maxSteps; step++ {
		reply, err := a.think(system)
		if err != nil {
			if reply == "" && len(a.chat) > 0 {
				a.chat = a.chat[:len(a.chat)-1]
			}
			if errors.Is(err, context.Canceled) {
				fmt.Println(indent + dim("Stopped."))
			} else {
				fmt.Println(indent + red(err.Error()))
			}
			return
		}
		a.chat = append(a.chat, ai.Message{Role: "assistant", Content: reply})
		command := ai.Command(reply)
		if command == "" {
			return
		}
		suggested := command
		command, ok := a.confirm(command, &all)
		if !ok {
			a.note = "(I chose not to run your last command.)"
			return
		}
		res, err := a.execute(command, true)
		a.recent = nil // the conversation already has it
		if err != nil {
			fmt.Println(indent + red(err.Error()))
			return
		}
		if res.Exited {
			return
		}
		a.chat = append(a.chat, ai.Message{Role: "user", Content: report(command, res, command != suggested)})
		if res.ExitCode == 130 {
			a.note = "(I stopped that command.)"
			fmt.Println(indent + dim("Stopped."))
			return
		}
	}
	fmt.Println(indent + dim("Paused after many steps. Say \"continue\" to go on."))
}

func report(command string, res shell.Result, edited bool) string {
	out := shorten(res.Output, maxOutput)
	if out == "" {
		out = "(it printed nothing)"
	}
	how := "I ran:"
	if edited {
		how = "I changed your command on purpose. This version is what I want, so do not run yours. I ran:"
	}
	return fmt.Sprintf("%s\n%s\n\nExit code: %d\nOutput:\n%s", how, command, res.ExitCode, out)
}

// shorten keeps the start and the end of a long text.
func shorten(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	head := limit / 3
	return string(r[:head]) + "\n[... part left out ...]\n" + string(r[len(r)-(limit-head):])
}

// recentChat is as much of the end of the conversation as fits.
func recentChat(chat []ai.Message) []ai.Message {
	size, from := 0, len(chat)-1
	for i := len(chat) - 1; i >= 0; i-- {
		size += len(chat[i].Content)
		if size > maxChat {
			break
		}
		if chat[i].Role == "user" {
			from = i
		}
	}
	return chat[max(from, 0):]
}

func (a *App) think(system ai.Message) (string, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	name := a.model.Name
	thinking := func(d time.Duration) string {
		if !a.replied && d > 4*time.Second {
			return "Loading " + name + " into memory. Only the first answer waits for this."
		}
		return "Thinking"
	}
	fmt.Println()
	wait := startSpinner(thinking)
	defer func() { wait.end() }()
	out := &answer{out: os.Stdout, width: screenWidth(), onCommand: func() {
		wait = startSpinner(func(time.Duration) string { return "Writing the command" })
	}}
	messages := append([]ai.Message{system}, recentChat(a.chat)...)
	reply, err := a.model.Chat(ctx, messages, func(s string) {
		if !out.hidden {
			wait.end()
		}
		out.write(s)
	})
	wait.end()
	out.close()
	if err == nil {
		a.replied = true
	}
	return reply, err
}

// confirm shows a command and asks before running it. It returns the command
// to run, which the person may have changed.
func (a *App) confirm(command string, all *bool) (string, bool) {
	for {
		warning := danger(command)
		fmt.Println()
		for _, l := range strings.Split(command, "\n") {
			fmt.Println(indent + spark("▌ ") + bold(l))
		}
		if warning != "" {
			fmt.Println(indent + red("▌ "+warning))
		} else if *all {
			fmt.Println()
			return command, true
		}
		q := &choice{keys: map[string]string{"y": "run", "enter": "run", "e": "edit", "n": "cancel", "a": "all"}}
		help := bold("enter") + dim(" run   ") + bold("e") + dim(" edit   ") + bold("a") + dim(" run all steps   ") + bold("esc") + dim(" cancel")
		if warning != "" {
			q.keys = map[string]string{"y": "run", "e": "edit", "n": "cancel", "enter": "cancel"}
			help = bold("y") + dim(" run anyway   ") + bold("e") + dim(" edit   ") + bold("enter") + dim(" cancel")
		}
		q.view = func(int) string { return indent + help }
		if _, err := tea.NewProgram(q).Run(); err != nil {
			fmt.Println(indent + red(err.Error()))
			return "", false
		}
		switch q.answer {
		case "all":
			*all = true
			return command, true
		case "run":
			return command, true
		case "edit":
			edited, quit, err := a.read(command)
			if err != nil || quit || edited == "" {
				fmt.Println(indent + dim("Not run."))
				return "", false
			}
			return edited, true
		default:
			fmt.Println(indent + dim("Not run."))
			return "", false
		}
	}
}

func (a *App) situation() ai.Situation {
	s := ai.Situation{Dir: a.shell.Dir()}
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if len(s.Files) == 40 {
			s.Files = append(s.Files, "and more")
			break
		}
		name := e.Name()
		if e.IsDir() {
			name += "/"
		}
		s.Files = append(s.Files, name)
	}
	var recent []string
	for _, r := range a.recent {
		recent = append(recent, fmt.Sprintf("$ %s\n%s\n(exit code %d)", r.command, shorten(r.result.Output, 1500), r.result.ExitCode))
	}
	s.Recent = strings.Join(recent, "\n")
	return s
}

func osName() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS (BSD tools, not GNU)"
	case "windows":
		return "Windows"
	}
	return "Linux"
}

// findModel picks the model to use: the saved one if it is still there, the
// only one if there is one, or the one the person chooses.
func (a *App) findModel(quiet bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if a.config.Model != "" {
		s := ai.Server{Name: serverName(a.config), URL: a.config.URL, Kind: a.config.Kind}
		if models, err := s.Models(ctx); err == nil {
			for _, m := range models {
				if m.Name == a.config.Model {
					m := m
					a.model = &m
					return
				}
			}
		}
	}
	models := ai.Discover(ctx)
	switch {
	case len(models) == 0:
	case len(models) == 1 || quiet:
		a.use(models[0])
	default:
		a.pick(models)
	}
}

func serverName(c config.Config) string {
	if c.Kind == ai.Ollama {
		return "Ollama"
	}
	return strings.TrimPrefix(strings.TrimPrefix(c.URL, "http://"), "https://")
}

func (a *App) use(m ai.Model) {
	a.model = &m
	a.replied = false
	a.config = config.Config{URL: m.Server.URL, Kind: m.Server.Kind, Model: m.Name}
	if err := config.Save(a.config); err != nil {
		fmt.Println(indent + red("Could not save your choice: "+err.Error()))
	}
}

func (a *App) describeModel() string {
	where := "running on this computer with " + a.model.Server.Name
	if !ai.IsLocal(a.model.Server.URL) {
		where = red("not on this computer: what you ask is sent to " + a.model.Server.URL)
	}
	return bold(a.model.Name) + ", " + where
}

func (a *App) pick(models []ai.Model) {
	sort.SliceStable(models, func(i, j int) bool { return models[i].Server.Name < models[j].Server.Name })
	c := &choice{count: len(models), keys: map[string]string{"enter": "ok"}}
	for i, m := range models {
		if a.model != nil && m.Name == a.model.Name && m.Server.URL == a.model.Server.URL {
			c.at = i
		}
	}
	c.view = func(at int) string {
		var b strings.Builder
		b.WriteString(indent + "Which model should Synapse use?\n\n")
		first := max(0, min(at-5, len(models)-10))
		for i := first; i < min(first+10, len(models)); i++ {
			m := models[i]
			size := ""
			if m.Size > 0 {
				size = fmt.Sprintf("  %.1f GB", float64(m.Size)/1e9)
			}
			if i == at {
				b.WriteString(indent + spark("✦ ") + bold(m.Name) + dim("  "+m.Server.Name+size) + "\n")
			} else {
				b.WriteString(indent + "  " + m.Name + dim("  "+m.Server.Name+size) + "\n")
			}
		}
		b.WriteString("\n" + indent + bold("↑↓") + dim(" move   ") + bold("enter") + dim(" choose"))
		return b.String()
	}
	fmt.Println()
	if _, err := tea.NewProgram(c).Run(); err != nil || c.answer != "ok" {
		if a.model == nil {
			a.use(models[0])
		}
		return
	}
	a.use(models[c.at])
}

func (a *App) explainNoModel() {
	fmt.Println(indent + "No AI model is running on this computer yet. Commands work as usual.")
	fmt.Println()
	if _, err := exec.LookPath("ollama"); err == nil {
		fmt.Println(indent + "You have Ollama. Make sure it is open, then get a model with:")
		fmt.Println(indent + indent + bold("ollama pull llama3.2:3b"))
	} else {
		fmt.Println(indent + "Install Ollama from " + bold("https://ollama.com/download") + ", then run:")
		fmt.Println(indent + indent + bold("ollama pull llama3.2:3b"))
		fmt.Println(indent + dim("LM Studio, Jan and llama.cpp work too: start their local server."))
	}
	fmt.Println()
	fmt.Println(indent + dim("Synapse finds it by itself the next time you ask for something."))
}

func (a *App) slash(name, rest string) (known, quit bool) {
	switch name {
	case "help":
		fmt.Print(helpText())
	case "model", "models":
		models := ai.Discover(context.Background())
		if a.config.URL != "" {
			known := false
			for _, m := range models {
				known = known || m.Server.URL == a.config.URL
			}
			if !known {
				if more, err := ai.Connect(context.Background(), a.config.URL); err == nil {
					models = append(models, more...)
				}
			}
		}
		if len(models) == 0 {
			a.explainNoModel()
			return true, false
		}
		a.pick(models)
		fmt.Println("\n" + indent + a.describeModel())
	case "connect":
		if rest == "" {
			fmt.Println(indent + "Give the address of your AI server, for example: " + bold("/connect localhost:1234"))
			return true, false
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		models, err := ai.Connect(ctx, rest)
		if err != nil {
			fmt.Println(indent + red("Could not connect: "+err.Error()))
			return true, false
		}
		if len(models) == 1 {
			a.use(models[0])
		} else {
			a.pick(models)
		}
		fmt.Println("\n" + indent + a.describeModel())
	case "new", "clear":
		a.chat, a.note, a.recent = nil, "", nil
		fmt.Println(indent + dim("The AI has forgotten this conversation."))
	case "exit", "quit":
		return true, true
	default:
		return false, false
	}
	return true, false
}

func helpText() string {
	row := func(what, means string) string {
		return indent + bold(what) + strings.Repeat(" ", max(1, 20-len([]rune(what)))) + means + "\n"
	}
	return "\n" + row("ls -la", "a command runs as in any terminal") +
		row("find my big videos", "anything else goes to your AI") +
		row("? ...", "always ask the AI") +
		row("! ...", "always run as a command") +
		row("fix", "ask the AI about the command that just failed") + "\n" +
		row("/model", "choose the AI model") +
		row("/connect address", "use an AI server at another address") +
		row("/new", "start a new conversation") +
		row("/exit", "close Synapse (or Ctrl+D)") + "\n" +
		row("↑ ↓", "earlier lines") +
		row("→", "accept the gray suggestion") +
		row("Tab", "finish a file or command name") +
		row("Ctrl+C", "stop a command or an answer")
}

// Once answers a single request and returns, for `synapse "do something"`.
func (a *App) Once(request, piped string) error {
	a.findModel(true)
	if a.model == nil {
		a.explainNoModel()
		return errors.New("no AI model is running")
	}
	if piped == "" {
		a.ask(request)
		return nil
	}
	system := ai.Message{Role: "system", Content: "Answer the user's request about the text they give you. Be brief. Plain text."}
	a.chat = []ai.Message{{Role: "user", Content: request + "\n\nThe text:\n" + shorten(piped, maxChat)}}
	_, err := a.think(system)
	return err
}

func shortPath(dir string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if dir == home {
			return "~"
		}
		if strings.HasPrefix(dir, home+string(os.PathSeparator)) {
			return "~" + dir[len(home):]
		}
	}
	return dir
}

func gitBranch(dir string) string {
	for {
		if data, err := os.ReadFile(filepath.Join(dir, ".git", "HEAD")); err == nil {
			head := strings.TrimSpace(string(data))
			if b := strings.TrimPrefix(head, "ref: refs/heads/"); b != head {
				return b
			}
			return head[:min(7, len(head))]
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
