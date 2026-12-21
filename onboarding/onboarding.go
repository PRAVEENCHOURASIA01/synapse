package onboarding

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/synapse-terminal/synapse/config"
)

type Step int

const (
	StepWelcome Step = iota
	StepAskName
	StepAskAI
	StepSelectModel
	StepDownloading
	StepConfirm
	StepDone
)

type State struct {
	Step          Step
	UserName      string
	AIEnabled     bool
	SelectedModel config.ModelOption
	Models        []config.ModelOption
	RAMGB         uint64
	Error         string
}

func NewState() *State {
	ram := config.DetectRAMGB()
	return &State{
		Step:   StepWelcome,
		RAMGB:  ram,
		Models: config.SuggestedModels(ram),
	}
}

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
		path, err := ModelPath(s.SelectedModel)
		if err != nil {
			return nil, err
		}
		cfg.ModelPath = path
	}
	return cfg, nil
}

func ModelPath(model config.ModelOption) (string, error) {
	dir, err := config.ModelsDir()
	if err != nil {
		return "", fmt.Errorf("could not determine models directory: %w", err)
	}
	return filepath.Join(dir, model.Filename), nil
}

func ModelSpec(model config.ModelOption) (DownloadSpec, error) {
	path, err := ModelPath(model)
	if err != nil {
		return DownloadSpec{}, err
	}
	return DownloadSpec{URL: model.DownloadURL, Dest: path, Size: model.SizeBytes, SHA256: model.SHA256}, nil
}

func RAMDescription(ramGB uint64) string {
	if ramGB == 0 {
		return "unknown"
	}
	return fmt.Sprintf("%dGB", ramGB)
}
