package terminal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	flushEvery    = 33 * time.Millisecond
	outputGrace   = 500 * time.Millisecond
	drainLimit    = 5 * time.Second
	killGrace     = 2 * time.Second
	maxKeepLines  = 10000
	tailBytes     = 2000
	linesChanSize = 512
)

type Result struct {
	Command    string
	ExitCode   int
	Duration   time.Duration
	Err        error
	Canceled   bool
	Dir        string
	DirChanged bool
	Tail       string
}

type Executor struct {
	shell *Shell
	mu    sync.Mutex
	dir   string
	prev  string
	home  string
}

func NewExecutor(shell *Shell) *Executor {
	home, _ := os.UserHomeDir()
	dir, err := os.Getwd()
	if err != nil || dir == "" {
		dir = home
	}
	return &Executor{shell: shell, dir: dir, prev: dir, home: home}
}

func (e *Executor) Shell() *Shell {
	return e.shell
}

func (e *Executor) WorkDir() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.dir
}

func (e *Executor) SetWorkDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.prev = e.dir
	e.dir = dir
	return nil
}

func (e *Executor) currentDirs() (string, string, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	notice := ""
	if info, err := os.Stat(e.dir); err != nil || !info.IsDir() {
		old := e.dir
		fallback := e.home
		if info, err := os.Stat(fallback); fallback == "" || err != nil || !info.IsDir() {
			fallback = os.TempDir()
		}
		e.prev = fallback
		e.dir = fallback
		notice = fmt.Sprintf("The folder %s no longer exists, so Synapse switched to %s.", old, fallback)
	}
	return e.dir, e.prev, notice
}

func (e *Executor) moveTo(dir string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if dir == e.dir {
		return
	}
	e.prev = e.dir
	e.dir = dir
}

type Process struct {
	Command    string
	Notice     string
	output     chan []Line
	done       chan struct{}
	exited     chan struct{}
	result     *Result
	cmd        *exec.Cmd
	canceled   atomic.Bool
	cancelOnce sync.Once
}

func (p *Process) Output() <-chan []Line {
	return p.output
}

func (p *Process) Done() <-chan struct{} {
	return p.done
}

func (p *Process) Result() *Result {
	<-p.done
	return p.result
}

func (p *Process) Cancel() {
	p.cancelOnce.Do(func() {
		p.canceled.Store(true)
		interruptProcess(p.cmd)
		go func() {
			select {
			case <-p.exited:
			case <-time.After(killGrace):
				killProcess(p.cmd)
			}
		}()
	})
}

func (p *Process) Kill() {
	p.canceled.Store(true)
	killProcess(p.cmd)
}

func (e *Executor) Start(line string) (*Process, error) {
	if e.shell == nil {
		return nil, errors.New("no shell is available to run commands")
	}
	dir, prev, notice := e.currentDirs()

	cwdFile, err := os.CreateTemp("", "synapse-cwd-*")
	if err != nil {
		return nil, fmt.Errorf("could not create a temporary file: %w", err)
	}
	cwdPath := cwdFile.Name()
	cwdFile.Close()

	devNull, err := os.Open(os.DevNull)
	if err != nil {
		os.Remove(cwdPath)
		return nil, fmt.Errorf("could not open %s: %w", os.DevNull, err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		devNull.Close()
		os.Remove(cwdPath)
		return nil, fmt.Errorf("could not create an output pipe: %w", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		devNull.Close()
		outR.Close()
		outW.Close()
		os.Remove(cwdPath)
		return nil, fmt.Errorf("could not create an output pipe: %w", err)
	}

	cmd := exec.Command(e.shell.Path, e.shell.captureArgs(line)...)
	cmd.Dir = dir
	cmd.Env = Env("PWD="+dir, "OLDPWD="+prev, "SYNAPSE_OLDPWD="+prev, "SYNAPSE_CWD_FILE="+cwdPath, "PYTHONUNBUFFERED=1")
	cmd.Stdin = devNull
	cmd.Stdout = outW
	cmd.Stderr = errW
	Detach(cmd)

	start := time.Now()
	if err := cmd.Start(); err != nil {
		devNull.Close()
		outR.Close()
		outW.Close()
		errR.Close()
		errW.Close()
		os.Remove(cwdPath)
		return nil, fmt.Errorf("could not start %s: %w", e.shell.DisplayName(), err)
	}
	devNull.Close()
	outW.Close()
	errW.Close()

	p := &Process{
		Command: line,
		Notice:  notice,
		output:  make(chan []Line, 1),
		done:    make(chan struct{}),
		exited:  make(chan struct{}),
		cmd:     cmd,
	}
	go p.supervise(e, outR, errR, cwdPath, dir, start)
	return p, nil
}

func (p *Process) supervise(e *Executor, outR, errR *os.File, cwdPath, startDir string, start time.Time) {
	lines := make(chan Line, linesChanSize)
	outStream := &stream{}
	errStream := &stream{err: true}
	readersDone := make(chan struct{})
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		outStream.pump(outR, lines)
	}()
	go func() {
		defer readers.Done()
		errStream.pump(errR, lines)
	}()
	go func() {
		readers.Wait()
		close(readersDone)
		close(lines)
	}()

	var waitErr error
	go func() {
		waitErr = p.cmd.Wait()
		close(p.exited)
		grace := time.NewTimer(outputGrace)
		limit := time.NewTimer(drainLimit)
		defer grace.Stop()
		defer limit.Stop()
		for {
			select {
			case <-readersDone:
				return
			case <-grace.C:
				if groupAlive(p.cmd) {
					outR.Close()
					errR.Close()
					return
				}
			case <-limit.C:
				outR.Close()
				errR.Close()
				return
			}
		}
	}()

	tail := &tailBuffer{limit: tailBytes}
	ticker := time.NewTicker(flushEvery)
	defer ticker.Stop()

	var batch []Line
	partialSent := false
	var lastPartial partialKey

	trySend := func() {
		text, key := currentPartial(outStream, errStream)
		hasPartial := text != ""
		if len(batch) == 0 && (!hasPartial || (partialSent && key == lastPartial)) {
			return
		}
		pending := batch
		if hasPartial {
			pending = append(pending[:len(pending):len(pending)], Line{Text: text, Err: key.err, Partial: true})
		}
		select {
		case p.output <- pending:
			batch = nil
			partialSent = hasPartial
			lastPartial = key
		default:
		}
	}

	for open := true; open; {
		select {
		case l, ok := <-lines:
			if !ok {
				open = false
				break
			}
			tail.add(l)
			batch = append(batch, l)
			if len(batch) > maxKeepLines*2 {
				batch = append([]Line(nil), batch[len(batch)-maxKeepLines:]...)
			}
		case <-ticker.C:
			trySend()
		}
	}
	if len(batch) > maxKeepLines {
		batch = append([]Line(nil), batch[len(batch)-maxKeepLines:]...)
	}
	if len(batch) > 0 || partialSent {
		p.output <- batch
	}
	<-p.exited

	result := &Result{
		Command:  p.Command,
		Duration: time.Since(start),
		Canceled: p.canceled.Load(),
		Dir:      startDir,
		Tail:     tail.String(),
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
		} else {
			result.Err = waitErr
			result.ExitCode = -1
		}
	}
	if data, err := os.ReadFile(cwdPath); err == nil {
		newDir := strings.TrimRight(string(data), "\r\n")
		if newDir != "" && newDir != startDir {
			if info, err := os.Stat(newDir); err == nil && info.IsDir() {
				e.moveTo(newDir)
				result.Dir = newDir
				result.DirChanged = true
			}
		}
	}
	os.Remove(cwdPath)
	p.result = result
	close(p.output)
	close(p.done)
}

type partialKey struct {
	err     bool
	version int
}

func currentPartial(out, errS *stream) (string, partialKey) {
	if text, version := out.snapshot(); text != "" {
		return text, partialKey{err: false, version: version}
	}
	text, version := errS.snapshot()
	return text, partialKey{err: true, version: version}
}

type TerminalRun struct {
	Command  string
	ExitCode int
	Err      error
	Duration time.Duration
	pause    bool
	cmd      *exec.Cmd
	stdin    io.Reader
	stdout   io.Writer
	stderr   io.Writer
}

func (e *Executor) Terminal(line string, pause bool) (*TerminalRun, error) {
	if e.shell == nil {
		return nil, errors.New("no shell is available to run commands")
	}
	dir, prev, _ := e.currentDirs()
	cmd := exec.Command(e.shell.Path, e.shell.terminalArgs(line)...)
	cmd.Dir = dir
	cmd.Env = Env("PWD="+dir, "OLDPWD="+prev)
	return &TerminalRun{Command: line, pause: pause, cmd: cmd}, nil
}

func (t *TerminalRun) SetStdin(r io.Reader) {
	t.stdin = r
}

func (t *TerminalRun) SetStdout(w io.Writer) {
	t.stdout = w
}

func (t *TerminalRun) SetStderr(w io.Writer) {
	t.stderr = w
}

func (t *TerminalRun) Run() error {
	t.cmd.Stdin = t.stdin
	t.cmd.Stdout = t.stdout
	t.cmd.Stderr = t.stderr
	if t.pause && t.stdout != nil {
		fmt.Fprintf(t.stdout, "\r\n[Synapse] %s\r\n", t.Command)
	}
	start := time.Now()
	err := t.cmd.Run()
	t.Duration = time.Since(start)
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			t.ExitCode = exitErr.ExitCode()
		} else {
			t.Err = err
			t.ExitCode = -1
		}
	}
	if t.pause && t.stdout != nil && t.stdin != nil {
		if t.Err != nil {
			fmt.Fprintf(t.stdout, "\r\n[Synapse] Could not run it: %v. Press Enter to go back to Synapse...", t.Err)
		} else if t.ExitCode != 0 {
			fmt.Fprintf(t.stdout, "\r\n[Synapse] Finished with exit code %d. Press Enter to go back to Synapse...", t.ExitCode)
		} else {
			fmt.Fprint(t.stdout, "\r\n[Synapse] Done. Press Enter to go back to Synapse...")
		}
		readUntilNewline(t.stdin)
	}
	return nil
}

func readUntilNewline(r io.Reader) {
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n > 0 && (buf[0] == '\n' || buf[0] == '\r') {
			return
		}
		if err != nil {
			return
		}
	}
}
