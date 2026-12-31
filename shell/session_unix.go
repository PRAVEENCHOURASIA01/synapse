//go:build !windows

package shell

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
	"github.com/muesli/cancelreader"
)

// Session is one shell that stays open, so folders, variables, aliases and
// background jobs carry over from one command to the next.
//
// The shell runs a small loop: it reads a command from a pipe, runs it, then
// prints a hidden marker with the exit code and folder. Commands run on a real
// terminal, so sudo, vim, ssh and anything else that asks questions just work.
type Session struct {
	path   string
	name   string
	dir    string
	marker []byte
	names  map[string]bool

	cmd  *exec.Cmd
	tty  *os.File
	send *os.File
	out  chan []byte
	rest []byte
}

// Start opens the user's shell in a folder.
func Start(dir string) (*Session, error) {
	path := findShell(os.Getenv("SHELL"))
	if path == "" {
		return nil, errors.New("no shell was found. Install zsh, bash or fish")
	}
	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	s := &Session{
		path:   path,
		name:   baseName(path),
		dir:    dir,
		marker: []byte("\x1b]6973;" + hex.EncodeToString(nonce) + ";"),
		names:  map[string]bool{},
	}
	return s, s.open()
}

func findShell(preferred string) string {
	for _, p := range []string{preferred, "/bin/zsh", "/bin/bash", "/usr/bin/bash", "bash", "zsh"} {
		switch baseName(p) {
		case "zsh", "bash", "fish":
			if full, err := exec.LookPath(p); err == nil {
				return full
			}
		}
	}
	return ""
}

// Name is the shell's name, such as zsh.
func (s *Session) Name() string { return s.name }

// Dir is the folder the shell is in.
func (s *Session) Dir() string { return s.dir }

// Knows reports whether a word is an alias or function in this shell.
func (s *Session) Knows(word string) bool { return s.names[word] }

// open starts the shell with the user's own settings. If those settings stop
// it from starting, it starts without them.
func (s *Session) open() error {
	if !isDir(s.dir) {
		s.dir, _ = os.UserHomeDir()
	}
	err := s.launch(true, 15*time.Second)
	if err != nil {
		err = s.launch(false, 5*time.Second)
	}
	if err != nil {
		return fmt.Errorf("could not start %s: %w", s.path, err)
	}
	return nil
}

func (s *Session) launch(withSettings bool, wait time.Duration) error {
	read, write, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd := exec.Command(s.path, s.args(withSettings)...)
	cmd.Dir = s.dir
	cmd.Env = append(os.Environ(), "SYNAPSE=1", "PWD="+s.dir, "DISABLE_AUTO_UPDATE=true", "DISABLE_UPDATE_PROMPT=true",
		"skip_global_compinit=1") // on Ubuntu, setting up completion can stop to ask a question
	cmd.ExtraFiles = []*os.File{read} // the shell sees this as file 3
	tty, err := pty.StartWithSize(cmd, windowSize())
	read.Close()
	if err != nil {
		write.Close()
		return err
	}
	s.cmd, s.tty, s.send, s.rest = cmd, tty, write, nil
	s.out = make(chan []byte, 64)
	go func(out chan<- []byte) {
		defer close(out)
		for {
			buf := make([]byte, 16<<10)
			n, err := tty.Read(buf)
			if n > 0 {
				out <- buf[:n]
			}
			if err != nil {
				return
			}
		}
	}(s.out)

	// Whatever the user's settings print while starting is dropped.
	ready := time.NewTimer(wait)
	defer ready.Stop()
	if _, err := s.follow(io.Discard, ready.C); err != nil {
		s.Close()
		return err
	}
	return s.loadNames()
}

func (s *Session) args(withSettings bool) []string {
	marker := strings.TrimPrefix(string(s.marker), "\x1b")
	if s.name == "fish" {
		// fish does not let read use file 3 directly, but it can open it by name.
		script := `function __synapse_mark; printf '\e%s%s;%s\a' '` + marker + `' $argv[1] "$PWD"; end
function __synapse_int --on-signal INT; end
__synapse_mark 0
while read -z -l __synapse_cmd </dev/fd/3
  eval $__synapse_cmd 3<&-
  __synapse_mark $status
end`
		if withSettings {
			return []string{"-i", "-c", script}
		}
		return []string{"--no-config", "-i", "-c", script}
	}
	run := `__synapse_last; eval "$__synapse_cmd" 3<&-; __synapse_code=$?`
	// With job control on, Ctrl+C would also end bash's loop below.
	setup := "shopt -s expand_aliases checkwinsize\nset +m\n"
	if s.name == "zsh" {
		// Ctrl+C must end the command without ending this loop.
		run = `{ __synapse_last; eval "$__synapse_cmd" 3<&-; __synapse_code=$? } always { (( TRY_BLOCK_INTERRUPT )) && __synapse_code=130; TRY_BLOCK_ERROR=0; TRY_BLOCK_INTERRUPT=0 }`
		setup = "setopt aliases interactivecomments\n"
	}
	script := setup + `__synapse_code=0
__synapse_mark() { printf '\033%s%s;%s\007' '` + marker + `' "$1" "$PWD"; }
__synapse_last() { return $__synapse_code; }
trap : INT
__synapse_mark 0
while IFS= read -r -d '' -u 3 __synapse_cmd; do
` + run + `
__synapse_mark $__synapse_code
done`
	args := []string{"-i", "-c", script}
	if !withSettings {
		if s.name == "zsh" {
			return append([]string{"-f"}, args...)
		}
		return append([]string{"--norc"}, args...)
	}
	return args
}

type ending struct {
	code   int
	exited bool
}

// follow copies the shell's output to w until the hidden marker says the
// command is finished.
func (s *Session) follow(w io.Writer, timeout <-chan time.Time) (ending, error) {
	data := s.rest
	s.rest = nil
	for {
		if i := bytes.Index(data, s.marker); i >= 0 {
			if j := bytes.IndexByte(data[i:], '\a'); j >= 0 {
				w.Write(data[:i])
				code, dir, _ := strings.Cut(string(data[i+len(s.marker):i+j]), ";")
				s.rest = append([]byte(nil), data[i+j+1:]...)
				if dir != "" {
					s.dir = dir
				}
				n, _ := strconv.Atoi(code)
				return ending{code: n}, nil
			}
			w.Write(data[:i])
			data = data[i:]
		} else {
			keep := partialSuffix(data, s.marker)
			w.Write(data[:len(data)-keep])
			data = data[len(data)-keep:]
		}
		select {
		case more, ok := <-s.out:
			if !ok {
				w.Write(data)
				return ending{exited: true}, nil
			}
			data = append(append([]byte(nil), data...), more...)
		case <-timeout:
			return ending{}, errors.New("it took too long to start")
		}
	}
}

// partialSuffix is how much of the end of data could be the start of marker.
func partialSuffix(data, marker []byte) int {
	for n := min(len(data), len(marker)-1); n > 0; n-- {
		if bytes.HasSuffix(data, marker[:n]) {
			return n
		}
	}
	return 0
}

// quiet runs a command without showing it.
func (s *Session) quiet(command string) (string, error) {
	if _, err := s.send.Write(append([]byte(command), 0)); err != nil {
		return "", err
	}
	var out bytes.Buffer
	end, err := s.follow(&out, time.After(5*time.Second))
	if err == nil && end.exited {
		err = errors.New("the shell closed")
	}
	return out.String(), err
}

func (s *Session) loadNames() error {
	list := map[string]string{
		"zsh":  `print -l -- ${(k)aliases} ${(k)functions}`,
		"bash": `compgen -a -A function`,
		"fish": `functions -n | string split ,; abbr --list`,
	}[s.name]
	out, err := s.quiet(list)
	if err != nil {
		return err
	}
	s.names = map[string]bool{}
	for _, n := range strings.Fields(out) {
		s.names[n] = true
	}
	return nil
}

// Run runs a command on the real terminal and waits for it to finish.
func (s *Session) Run(command string, _ bool) (Result, error) {
	if strings.ContainsRune(command, 0) {
		return Result{}, errors.New("the command contains a character that cannot be run")
	}
	in, out := os.Stdin, os.Stdout
	if term.IsTerminal(in.Fd()) {
		if old, err := term.MakeRaw(in.Fd()); err == nil {
			defer term.Restore(in.Fd(), old)
		}
		if typed, err := cancelreader.NewReader(in); err == nil {
			done := make(chan struct{})
			tty := s.tty
			go func() {
				defer close(done)
				io.Copy(tty, typed)
			}()
			defer func() {
				if typed.Cancel() {
					<-done
				}
				typed.Close()
			}()
		}
	}
	pty.Setsize(s.tty, windowSize())
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	stop := make(chan struct{})
	defer close(stop)
	defer signal.Stop(resized)
	go func(tty *os.File) {
		for {
			select {
			case <-resized:
				pty.Setsize(tty, windowSize())
			case <-stop:
				return
			}
		}
	}(s.tty)

	start := time.Now()
	if _, err := s.send.Write(append([]byte(command), 0)); err != nil {
		return Result{}, fmt.Errorf("the shell is not running: %w", err)
	}
	var kept tail
	end, err := s.follow(io.MultiWriter(out, &kept), nil)
	if err != nil {
		return Result{}, err
	}
	res := Result{ExitCode: end.code, Output: kept.text(), Duration: time.Since(start), Ended: kept.openLine()}
	if end.exited {
		state := s.wait()
		if status, ok := state.(syscall.WaitStatus); ok && status.Signaled() {
			// Something killed the shell itself. Carry on in a new one.
			res.ExitCode = 128 + int(status.Signal())
			return res, s.open()
		}
		res.Exited = true
		return res, nil
	}
	if changesNames(command) {
		s.loadNames()
	}
	return res, nil
}

func (s *Session) wait() any {
	s.cmd.Wait()
	s.tty.Close()
	s.send.Close()
	return s.cmd.ProcessState.Sys()
}

func changesNames(command string) bool {
	return strings.Contains(command, "alias") || strings.Contains(command, "()") ||
		strings.Contains(command, "function") || strings.Contains(command, "source ") || strings.HasPrefix(command, ". ")
}

// Close ends the shell.
func (s *Session) Close() {
	if s.cmd == nil || s.cmd.ProcessState != nil {
		return
	}
	s.send.Close()
	s.cmd.Process.Signal(syscall.SIGHUP)
	go func(out <-chan []byte) {
		for range out {
		}
	}(s.out)
	done := make(chan struct{})
	go func() { s.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		s.cmd.Process.Kill()
		<-done
	}
	s.tty.Close()
}

func windowSize() *pty.Winsize {
	if size, err := pty.GetsizeFull(os.Stdout); err == nil && size.Cols > 0 {
		return size
	}
	return &pty.Winsize{Rows: 24, Cols: 80}
}
