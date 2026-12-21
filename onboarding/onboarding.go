package onboarding

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/synapse-terminal/synapse/config"
)

// Step represents a stage in the onboarding flow.
type Step int

const (
	StepWelcome Step = iota
	StepAskName
	StepAskAI
	StepSelectModel
	StepDownloading // new: active download + pip install
	StepConfirm
	StepDone
)

// State holds all mutable onboarding state.
type State struct {
	Step          Step
	UserName      string
	AIEnabled     bool
	SelectedModel config.ModelOption
	Models        []config.ModelOption
	RAMGB         uint64
	Error         string
}

// NewState creates the initial onboarding state.
func NewState() *State {
	ram := config.DetectRAMGB()
	models := config.SuggestedModels(ram)
	return &State{
		Step:   StepWelcome,
		RAMGB:  ram,
		Models: models,
	}
}

// BuildConfig constructs a Config from a completed onboarding State.
func BuildConfig(s *State) (*config.Config, error) {
	if s.UserName == "" {
		return nil, fmt.Errorf("user name cannot be empty")
	}

	cfg := &config.Config{
		UserName:           s.UserName,
		AIEnabled:          s.AIEnabled,
		OnboardingComplete: true,
		CreatedAt:          time.Now().UTC(),
	}

	if s.AIEnabled && s.SelectedModel.Filename != "" {
		cfg.AIModel = s.SelectedModel.Filename
		modelsDir, err := config.ModelsDir()
		if err != nil {
			return nil, fmt.Errorf("could not determine models directory: %w", err)
		}
		cfg.ModelPath = filepath.Join(modelsDir, s.SelectedModel.Filename)
	}

	return cfg, nil
}

// RAMDescription returns a human-readable RAM description.
func RAMDescription(ramGB uint64) string {
	if ramGB == 0 {
		return "unknown"
	}
	return fmt.Sprintf("%dGB", ramGB)
}

// ─── Download progress messages (sent to the Bubble Tea update loop) ──────────

// DownloadProgressMsg is sent periodically while the GGUF file is downloading.
type DownloadProgressMsg struct {
	Downloaded int64 // bytes received so far
	Total      int64 // total bytes (0 if unknown)
}

// PipStatusMsg carries a single line of pip output.
type PipStatusMsg struct {
	Line string
}

// PipDoneMsg signals that pip install completed (Err == nil means success).
type PipDoneMsg struct {
	Err error
}

// DownloadDoneMsg signals that the GGUF download completed.
type DownloadDoneMsg struct {
	Err      error
	SavePath string
}

// ─── Commands ─────────────────────────────────────────────────────────────────

// StartModelDownload begins downloading the GGUF file and returns a Bubble Tea
// command. Progress is streamed back as DownloadProgressMsg values.
// The file is written to a .part path first and renamed on completion.
func StartModelDownload(model config.ModelOption) tea.Cmd {
	return func() tea.Msg {
		modelsDir, err := config.ModelsDir()
		if err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("could not resolve models dir: %w", err)}
		}
		if err := os.MkdirAll(modelsDir, 0700); err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("could not create models dir: %w", err)}
		}

		destPath := filepath.Join(modelsDir, model.Filename)
		partPath := destPath + ".part"

		// Resume partial download if the .part file exists.
		var startByte int64
		if fi, err := os.Stat(partPath); err == nil {
			startByte = fi.Size()
		}

		req, err := http.NewRequest(http.MethodGet, model.DownloadURL, nil)
		if err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("invalid download URL: %w", err)}
		}
		if startByte > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", startByte))
		}

		client := &http.Client{Timeout: 0} // no global timeout for large files
		resp, err := client.Do(req)
		if err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("download request failed: %w", err)}
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			return DownloadDoneMsg{Err: fmt.Errorf("server returned HTTP %d", resp.StatusCode)}
		}

		// Determine total size.
		total := model.SizeBytes
		if resp.ContentLength > 0 {
			total = resp.ContentLength + startByte
		}

		// Open the .part file, appending if resuming.
		flag := os.O_CREATE | os.O_WRONLY
		if startByte > 0 {
			flag |= os.O_APPEND
		} else {
			flag |= os.O_TRUNC
		}
		f, err := os.OpenFile(partPath, flag, 0600)
		if err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("could not open part file: %w", err)}
		}

		buf := make([]byte, 256*1024) // 256 KB chunks
		downloaded := startByte

		for {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				if _, writeErr := f.Write(buf[:n]); writeErr != nil {
					f.Close()
					return DownloadDoneMsg{Err: fmt.Errorf("write error: %w", writeErr)}
				}
				downloaded += int64(n)
				// Emit progress — the UI polls this as a single shot cmd
				// so we deliberately do NOT return here; we'll batch the final message.
				// NOTE: because Bubble Tea commands are single-shot, the download
				// drives progress via a tickDownload sub-command pattern below.
				_ = total // used for ratio in UI
			}
			if readErr != nil {
				if readErr == io.EOF {
					break
				}
				f.Close()
				return DownloadDoneMsg{Err: fmt.Errorf("read error: %w", readErr)}
			}
		}

		f.Close()

		// Rename .part → final path.
		if err := os.Rename(partPath, destPath); err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("could not finalise file: %w", err)}
		}

		return DownloadDoneMsg{SavePath: destPath}
	}
}

// progressReader wraps an io.Reader and sends DownloadProgressMsg via a channel.
type progressReader struct {
	r          io.Reader
	downloaded *int64
	total      int64
	ch         chan<- DownloadProgressMsg
}

func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.r.Read(p)
	if n > 0 {
		*pr.downloaded += int64(n)
		select {
		case pr.ch <- DownloadProgressMsg{Downloaded: *pr.downloaded, Total: pr.total}:
		default: // don't block if UI is busy
		}
	}
	return n, err
}

// StreamModelDownload is the production-grade version that feeds progress back
// through a channel. The caller must drain the channel on a goroutine and
// convert each value into a tea.Cmd using tea.Batch(tea.Msg{...}).
//
// Usage: call this once; read progress from the returned channel until it's
// closed, then check the final DownloadDoneMsg from the tea.Cmd return.
func StreamModelDownload(model config.ModelOption, progress chan<- DownloadProgressMsg) tea.Cmd {
	return func() tea.Msg {
		modelsDir, err := config.ModelsDir()
		if err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("could not resolve models dir: %w", err)}
		}
		if err := os.MkdirAll(modelsDir, 0700); err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("could not create models dir: %w", err)}
		}

		destPath := filepath.Join(modelsDir, model.Filename)
		partPath := destPath + ".part"

		// Resume support.
		var startByte int64
		if fi, err := os.Stat(partPath); err == nil {
			startByte = fi.Size()
		}

		req, err := http.NewRequest(http.MethodGet, model.DownloadURL, nil)
		if err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("invalid URL: %w", err)}
		}
		if startByte > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", startByte))
		}

		client := &http.Client{Timeout: 0}
		resp, err := client.Do(req)
		if err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("request failed: %w", err)}
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			return DownloadDoneMsg{Err: fmt.Errorf("HTTP %d from server", resp.StatusCode)}
		}

		total := model.SizeBytes
		if resp.ContentLength > 0 {
			total = resp.ContentLength + startByte
		}

		flag := os.O_CREATE | os.O_WRONLY
		if startByte > 0 {
			flag |= os.O_APPEND
		} else {
			flag |= os.O_TRUNC
		}
		f, err := os.OpenFile(partPath, flag, 0600)
		if err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("could not open part file: %w", err)}
		}
		defer f.Close()

		downloaded := startByte
		pr := &progressReader{
			r:          resp.Body,
			downloaded: &downloaded,
			total:      total,
			ch:         progress,
		}

		if _, err := io.Copy(f, pr); err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("download failed mid-stream: %w", err)}
		}

		f.Close()
		if err := os.Rename(partPath, destPath); err != nil {
			return DownloadDoneMsg{Err: fmt.Errorf("could not finalise file: %w", err)}
		}

		return DownloadDoneMsg{SavePath: destPath}
	}
}

// InstallLlamaCpp runs `pip install llama-cpp-python` inside the Synapse venv
// and streams output lines back through the supplied channel.
// The final error (or nil) is sent on doneCh.
func InstallLlamaCpp(lineCh chan<- string, doneCh chan<- error) {
	pip, err := findPip()
	if err != nil {
		doneCh <- fmt.Errorf("pip not found: %w", err)
		return
	}

	cmd := exec.Command(pip, "install", "--upgrade", "llama-cpp-python")
	cmd.Env = append(os.Environ(), "PIP_DISABLE_PIP_VERSION_CHECK=1")

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		doneCh <- fmt.Errorf("pip stdout pipe: %w", err)
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		doneCh <- fmt.Errorf("pip stderr pipe: %w", err)
		return
	}

	if err := cmd.Start(); err != nil {
		doneCh <- fmt.Errorf("could not start pip: %w", err)
		return
	}

	// Stream stdout lines.
	go streamLines(stdout, lineCh)
	go streamLines(stderr, lineCh)

	doneCh <- cmd.Wait()
}

// streamLines reads lines from r and sends them to ch.
func streamLines(r io.Reader, ch chan<- string) {
	buf := make([]byte, 4096)
	var partial string
	for {
		n, err := r.Read(buf)
		if n > 0 {
			partial += string(buf[:n])
			for {
				idx := strings.IndexByte(partial, '\n')
				if idx < 0 {
					break
				}
				line := strings.TrimRight(partial[:idx], "\r")
				if line != "" {
					select {
					case ch <- line:
					default:
					}
				}
				partial = partial[idx+1:]
			}
		}
		if err != nil {
			break
		}
	}
	if partial != "" {
		select {
		case ch <- partial:
		default:
		}
	}
}

// findPip locates the pip binary, preferring the Synapse venv.
func findPip() (string, error) {
	// 1. Venv pip written by install.sh.
	home, err := os.UserHomeDir()
	if err == nil {
		venvPip := filepath.Join(home, ".synapse", "venv", "bin", "pip")
		if _, err := os.Stat(venvPip); err == nil {
			return venvPip, nil
		}
	}

	// 2. pip3 / pip on PATH.
	for _, name := range []string{"pip3", "pip"} {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("pip not found — run bash scripts/install.sh first")
}

func findPython() (string, error) {
	// Prefer venv python if available.
	home, err := os.UserHomeDir()
	if err == nil {
		venvPy := filepath.Join(home, ".synapse", "venv", "bin", "python3")
		if _, err := os.Stat(venvPy); err == nil {
			return venvPy, nil
		}
	}
	for _, name := range []string{"python3", "python3.12", "python3.11", "python3.10", "python"} {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("no python3 interpreter found in PATH")
}
