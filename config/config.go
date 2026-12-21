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

// Load reads the config from disk. If none exists, returns a blank config.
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
		return nil, fmt.Errorf("could not parse config file: %w", err)
	}
	return &cfg, nil
}

// Save writes the config to disk, creating directories as needed.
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

	path := filepath.Join(dir, configFile)
	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("could not write config file: %w", err)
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

// ModelOption describes a GGUF model available for download.
type ModelOption struct {
	// Name is the display name shown in the onboarding UI.
	Name string
	// Filename is the local filename saved under ~/.synapse/models/.
	Filename string
	// RAM is the minimum RAM label shown to the user.
	RAM string
	// DownloadURL is the direct HTTPS URL to the GGUF file on Hugging Face.
	DownloadURL string
	// SizeBytes is the approximate compressed file size used to initialise
	// the progress bar before the Content-Length header arrives.
	// 0 means "unknown until headers arrive".
	SizeBytes int64
}

// SuggestedModels returns download-ready model recommendations based on RAM.
// All URLs point to official quantised GGUF releases on Hugging Face.
func SuggestedModels(ramGB uint64) []ModelOption {
	if ramGB >= 16 {
		return []ModelOption{
			{
				Name:        "Llama 3.1 8B · Q4_K_M (Recommended)",
				Filename:    "Meta-Llama-3.1-8B-Instruct-Q4_K_M.gguf",
				RAM:         "16GB+",
				DownloadURL: "https://huggingface.co/bartowski/Meta-Llama-3.1-8B-Instruct-GGUF/resolve/main/Meta-Llama-3.1-8B-Instruct-Q4_K_M.gguf",
				SizeBytes:   4_920_000_000,
			},
			{
				Name:        "Qwen 2.5 14B · Q4_K_M",
				Filename:    "Qwen2.5-14B-Instruct-Q4_K_M.gguf",
				RAM:         "16GB+",
				DownloadURL: "https://huggingface.co/bartowski/Qwen2.5-14B-Instruct-GGUF/resolve/main/Qwen2.5-14B-Instruct-Q4_K_M.gguf",
				SizeBytes:   8_990_000_000,
			},
			{
				Name:        "Llama 3.2 3B · Q4_K_M (Lightweight)",
				Filename:    "Llama-3.2-3B-Instruct-Q4_K_M.gguf",
				RAM:         "8GB",
				DownloadURL: "https://huggingface.co/bartowski/Llama-3.2-3B-Instruct-GGUF/resolve/main/Llama-3.2-3B-Instruct-Q4_K_M.gguf",
				SizeBytes:   2_020_000_000,
			},
		}
	}
	return []ModelOption{
		{
			Name:        "Llama 3.2 3B · Q4_K_M (Recommended)",
			Filename:    "Llama-3.2-3B-Instruct-Q4_K_M.gguf",
			RAM:         "8GB",
			DownloadURL: "https://huggingface.co/bartowski/Llama-3.2-3B-Instruct-GGUF/resolve/main/Llama-3.2-3B-Instruct-Q4_K_M.gguf",
			SizeBytes:   2_020_000_000,
		},
		{
			Name:        "Gemma 3 4B · Q4_K_M",
			Filename:    "gemma-3-4b-it-Q4_K_M.gguf",
			RAM:         "8GB",
			DownloadURL: "https://huggingface.co/bartowski/gemma-3-4b-it-GGUF/resolve/main/gemma-3-4b-it-Q4_K_M.gguf",
			SizeBytes:   2_660_000_000,
		},
		{
			Name:        "Phi-3.5 Mini · Q4_K_M",
			Filename:    "Phi-3.5-mini-instruct-Q4_K_M.gguf",
			RAM:         "8GB",
			DownloadURL: "https://huggingface.co/bartowski/Phi-3.5-mini-instruct-GGUF/resolve/main/Phi-3.5-mini-instruct-Q4_K_M.gguf",
			SizeBytes:   2_180_000_000,
		},
	}
}
