package ai

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/synapse-terminal/synapse/terminal"
)

type Message struct {
	Type  string `json:"type"`
	Data  string `json:"data,omitempty"`
	ID    int    `json:"id,omitempty"`
	Model bool   `json:"model,omitempty"`
	Cwd   string `json:"cwd,omitempty"`
	Shell string `json:"shell,omitempty"`
	OS    string `json:"os,omitempty"`
}

type Options struct {
	Command   []string
	Env       []string
	ModelPath string
	Enabled   bool
	LogPath   string
}

type Bridge struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	msgs     chan Message
	outbox   chan []byte
	stopping chan struct{}
	exited   chan struct{}
	stopOnce sync.Once
	mu       sync.Mutex
	nextID   int
	stderr   *tailWriter
}

const (
	outboxSize   = 64
	stopWait     = 3 * time.Second
	stderrKeep   = 4096
	maxLineBytes = 1 << 20
)

func Start(opts Options) (*Bridge, error) {
	if len(opts.Command) == 0 {
		return nil, errors.New("no AI engine command was given")
	}
	cmd := exec.Command(opts.Command[0], opts.Command[1:]...)
	cmd.Env = append(os.Environ(),
		"SYNAPSE_MODEL_PATH="+opts.ModelPath,
		fmt.Sprintf("SYNAPSE_AI_ENABLED=%v", opts.Enabled),
		"PYTHONUNBUFFERED=1",
		"PYTHONIOENCODING=utf-8",
		"PYTHONUTF8=1",
		"PYTHONDONTWRITEBYTECODE=1",
	)
	cmd.Env = append(cmd.Env, opts.Env...)
	terminal.Detach(cmd)

	stderr := &tailWriter{limit: stderrKeep}
	if opts.LogPath != "" {
		if f := openLog(opts.LogPath); f != nil {
			stderr.file = f
		}
	}
	cmd.Stderr = stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		stderr.Close()
		return nil, fmt.Errorf("could not connect to the AI engine: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stderr.Close()
		return nil, fmt.Errorf("could not connect to the AI engine: %w", err)
	}
	if err := cmd.Start(); err != nil {
		stderr.Close()
		return nil, fmt.Errorf("could not start the AI engine: %w", err)
	}

	b := &Bridge{
		cmd:      cmd,
		stdin:    stdin,
		msgs:     make(chan Message, 64),
		outbox:   make(chan []byte, outboxSize),
		stopping: make(chan struct{}),
		exited:   make(chan struct{}),
		stderr:   stderr,
	}
	go b.writeLoop()
	go b.readLoop(stdout)
	return b, nil
}

func (b *Bridge) Messages() <-chan Message {
	return b.msgs
}

func (b *Bridge) Send(msg Message) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	select {
	case <-b.exited:
		return errors.New("the AI engine is not running")
	case <-b.stopping:
		return errors.New("the AI engine is stopping")
	default:
	}
	select {
	case b.outbox <- data:
		return nil
	default:
		return errors.New("the AI engine is busy; try again in a moment")
	}
}

func (b *Bridge) Request(msg Message) (int, error) {
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.mu.Unlock()
	msg.ID = id
	return id, b.Send(msg)
}

func (b *Bridge) StderrTail() string {
	return b.stderr.String()
}

func (b *Bridge) Done() <-chan struct{} {
	return b.exited
}

func (b *Bridge) Stop() {
	b.StopWithin(stopWait)
}

func (b *Bridge) StopWithin(grace time.Duration) {
	b.stopOnce.Do(func() {
		data, _ := json.Marshal(Message{Type: "quit"})
		select {
		case b.outbox <- append(data, '\n'):
		default:
		}
		close(b.stopping)
		select {
		case <-b.exited:
		case <-time.After(grace):
			terminal.KillTree(b.cmd)
			<-b.exited
		}
	})
}

func (b *Bridge) writeLoop() {
	defer b.stdin.Close()
	for {
		select {
		case data := <-b.outbox:
			if _, err := b.stdin.Write(data); err != nil {
				return
			}
		case <-b.stopping:
			for {
				select {
				case data := <-b.outbox:
					if _, err := b.stdin.Write(data); err != nil {
						return
					}
				default:
					return
				}
			}
		case <-b.exited:
			return
		}
	}
}

func (b *Bridge) readLoop(stdout io.Reader) {
	reader := bufio.NewReaderSize(stdout, 64*1024)
	for {
		line, err := readLine(reader)
		if line != "" {
			if msg, ok := ParseLine(line); ok {
				b.deliver(msg)
			} else {
				b.stderr.Write([]byte("unreadable engine output: " + line + "\n"))
			}
		}
		if err != nil {
			break
		}
	}
	waitErr := b.cmd.Wait()
	b.stderr.Close()
	close(b.exited)
	select {
	case <-b.stopping:
	default:
		b.deliver(Message{Type: "exited", Data: exitReason(waitErr, b.stderr.String())})
	}
	close(b.msgs)
}

func (b *Bridge) deliver(msg Message) {
	select {
	case b.msgs <- msg:
	case <-b.stopping:
	}
}

func readLine(r *bufio.Reader) (string, error) {
	var buf []byte
	for {
		chunk, isPrefix, err := r.ReadLine()
		if len(buf) < maxLineBytes {
			buf = append(buf, chunk...)
		}
		if err != nil {
			return strings.TrimSpace(string(buf)), err
		}
		if !isPrefix {
			return strings.TrimSpace(string(buf)), nil
		}
	}
}

func ParseLine(line string) (Message, bool) {
	start := strings.IndexByte(line, '{')
	for start >= 0 {
		var msg Message
		if err := json.Unmarshal([]byte(line[start:]), &msg); err == nil && msg.Type != "" {
			return msg, true
		}
		next := strings.IndexByte(line[start+1:], '{')
		if next < 0 {
			break
		}
		start += next + 1
	}
	return Message{}, false
}

func exitReason(err error, stderr string) string {
	last := lastLines(stderr, 3)
	switch {
	case err == nil && last == "":
		return "it closed without saying why"
	case last == "":
		return err.Error()
	default:
		return last
	}
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	var kept []string
	for i := len(lines) - 1; i >= 0 && len(kept) < n; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			kept = append([]string{l}, kept...)
		}
	}
	return strings.Join(kept, " | ")
}

type tailWriter struct {
	mu    sync.Mutex
	limit int
	buf   []byte
	file  *os.File
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.limit*2 {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.limit:]...)
	}
	if t.file != nil {
		t.file.Write(p)
	}
	return len(p), nil
}

func (t *tailWriter) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.buf) > t.limit {
		return string(t.buf[len(t.buf)-t.limit:])
	}
	return string(t.buf)
}

func (t *tailWriter) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.file != nil {
		t.file.Close()
		t.file = nil
	}
}

func openLog(path string) *os.File {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil
	}
	if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
		os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil
	}
	fmt.Fprintf(f, "\n--- AI engine started %s ---\n", time.Now().Format(time.RFC3339))
	return f
}
