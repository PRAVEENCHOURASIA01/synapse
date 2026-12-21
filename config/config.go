package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const configDir = ".synapse"
const configFile = "config.json"

// Config holds all persistent Synapse settings.
type Config struct {
	UserName           string    `json:"user_name"`
	AIEnabled          bool      `json:"ai_enabled"`
	AIModel            string    `json:"ai_model"`
	ModelPath          string    `json:"model_path"`
	OnboardingComplete bool      `json:"onboarding_complete"`
	CreatedAt          time.Time `json:"created_at"`
}

// Dir returns the absolute path to ~/.synapse/
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("could not determine home directory: %w", err)
	}
	return filepath.Join(home, configDir), nil
}

// ModelsDir returns the path to ~/.synapse/models/
func ModelsDir() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "models"), nil
}

// Path returns the absolute path to the config file.
func Path() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, configFile), nil
}

type DamagedError struct {
	Backup string
	Err    error
}

func (e *DamagedError) Error() string {
	if e.Backup == "" {
		return "the settings file is damaged: " + e.Err.Error()
	}
	return "the settings file was damaged and has been saved as " + e.Backup
}

func (e *DamagedError) Unwrap() error { return e.Err }

func Load() (*Config, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Config{}, nil
		}
		return nil, fmt.Errorf("could not read config file: %w", err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		backup := path + ".broken-" + time.Now().Format("20060102-150405")
		if rerr := os.Rename(path, backup); rerr != nil {
			backup = ""
		}
		return &Config{}, &DamagedError{Backup: backup, Err: err}
	}
	return &cfg, nil
}

func Save(cfg *Config) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("could not create config directory: %w", err)
	}

	modelsDir := filepath.Join(dir, "models")
	if err := os.MkdirAll(modelsDir, 0700); err != nil {
		return fmt.Errorf("could not create models directory: %w", err)
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("could not serialize config: %w", err)
	}

	if err := writeFileAtomic(filepath.Join(dir, configFile), append(data, '\n'), 0600); err != nil {
		return fmt.Errorf("could not write config file: %w", err)
	}
	return nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, perm); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// DetectRAMGB returns the system RAM in gigabytes.
// Falls back to 0 on error (callers should handle gracefully).
func DetectRAMGB() uint64 {
	switch runtime.GOOS {
	case "darwin":
		return detectRAMDarwin()
	case "linux":
		return detectRAMLinux()
	default:
		return 0
	}
}

func detectRAMLinux() uint64 {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	var total uint64
	_, err = fmt.Sscanf(string(data), "MemTotal: %d kB", &total)
	if err != nil {
		return 0
	}
	return total / (1024 * 1024)
}

func detectRAMDarwin() uint64 {
	out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return 0
	}
	var bytes uint64
	_, err = fmt.Sscanf(strings.TrimSpace(string(out)), "%d", &bytes)
	if err != nil {
		return 0
	}
	return bytes / (1024 * 1024 * 1024)
}

type ModelOption struct {
	Name        string
	Filename    string
	RAM         string
	DownloadURL string
	SizeBytes   int64
	SHA256      string
}

var (
	llama31_8B = ModelOption{
		Name:        "Llama 3.1 8B · Q4_K_M",
		Filename:    "Meta-Llama-3.1-8B-Instruct-Q4_K_M.gguf",
		RAM:         "16GB+",
		DownloadURL: "https://huggingface.co/bartowski/Meta-Llama-3.1-8B-Instruct-GGUF/resolve/main/Meta-Llama-3.1-8B-Instruct-Q4_K_M.gguf",
		SizeBytes:   4920739232,
		SHA256:      "7b064f5842bf9532c91456deda288a1b672397a54fa729aa665952863033557c",
	}
	qwen25_14B = ModelOption{
		Name:        "Qwen 2.5 14B · Q4_K_M",
		Filename:    "Qwen2.5-14B-Instruct-Q4_K_M.gguf",
		RAM:         "16GB+",
		DownloadURL: "https://huggingface.co/bartowski/Qwen2.5-14B-Instruct-GGUF/resolve/main/Qwen2.5-14B-Instruct-Q4_K_M.gguf",
		SizeBytes:   8988110976,
		SHA256:      "e47ad95dad6ff848b431053b375adb5d39321290ea2c638682577dafca87c008",
	}
	llama32_3B = ModelOption{
		Name:        "Llama 3.2 3B · Q4_K_M",
		Filename:    "Llama-3.2-3B-Instruct-Q4_K_M.gguf",
		RAM:         "8GB",
		DownloadURL: "https://huggingface.co/bartowski/Llama-3.2-3B-Instruct-GGUF/resolve/main/Llama-3.2-3B-Instruct-Q4_K_M.gguf",
		SizeBytes:   2019377696,
		SHA256:      "6c1a2b41161032677be168d354123594c0e6e67d2b9227c84f296ad037c728ff",
	}
	gemma3_4B = ModelOption{
		Name:        "Gemma 3 4B · Q4_K_M",
		Filename:    "gemma-3-4b-it-Q4_K_M.gguf",
		RAM:         "8GB",
		DownloadURL: "https://huggingface.co/ggml-org/gemma-3-4b-it-GGUF/resolve/main/gemma-3-4b-it-Q4_K_M.gguf",
		SizeBytes:   2489757856,
		SHA256:      "882e8d2db44dc554fb0ea5077cb7e4bc49e7342a1f0da57901c0802ea21a0863",
	}
	phi35Mini = ModelOption{
		Name:        "Phi-3.5 Mini · Q4_K_M",
		Filename:    "Phi-3.5-mini-instruct-Q4_K_M.gguf",
		RAM:         "8GB",
		DownloadURL: "https://huggingface.co/bartowski/Phi-3.5-mini-instruct-GGUF/resolve/main/Phi-3.5-mini-instruct-Q4_K_M.gguf",
		SizeBytes:   2393232672,
		SHA256:      "e4165e3a71af97f1b4820da61079826d8752a2088e313af0c7d346796c38eff5",
	}
)

func named(m ModelOption, suffix string) ModelOption {
	m.Name += " " + suffix
	return m
}

func SuggestedModels(ramGB uint64) []ModelOption {
	if ramGB >= 16 {
		return []ModelOption{named(llama31_8B, "(Recommended)"), qwen25_14B, named(llama32_3B, "(Lightweight)")}
	}
	return []ModelOption{named(llama32_3B, "(Recommended)"), gemma3_4B, phi35Mini}
}
