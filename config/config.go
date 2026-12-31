// Package config loads and saves the few settings Synapse keeps in ~/.synapse.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Config is the whole settings file.
type Config struct {
	URL   string `json:"url,omitempty"`   // address of the AI server
	Kind  string `json:"kind,omitempty"`  // "ollama" or "openai"
	Model string `json:"model,omitempty"` // model name on that server
}

// Dir is the folder Synapse keeps its files in.
func Dir() string {
	if d := os.Getenv("SYNAPSE_HOME"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "synapse")
	}
	return filepath.Join(home, ".synapse")
}

func file() string { return filepath.Join(Dir(), "config.json") }

// Load returns the saved settings, or empty settings if there are none.
func Load() (Config, error) {
	var c Config
	data, err := os.ReadFile(file())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Save writes the settings.
func Save(c Config) error {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := file() + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file())
}
