package config

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func useHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func TestSaveAndLoad(t *testing.T) {
	home := useHome(t)
	cfg := &Config{UserName: "Ana", AIEnabled: true, ModelPath: "/m.gguf", OnboardingComplete: true}
	if err := Save(cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if *got != *cfg {
		t.Fatalf("loaded %+v, saved %+v", got, cfg)
	}
	entries, _ := os.ReadDir(filepath.Join(home, ".synapse"))
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
}

func TestLoadMissingIsBlank(t *testing.T) {
	useHome(t)
	cfg, err := Load()
	if err != nil || cfg.OnboardingComplete {
		t.Fatalf("Load = %+v, %v", cfg, err)
	}
}

func TestDamagedConfigIsBackedUp(t *testing.T) {
	home := useHome(t)
	dir := filepath.Join(home, ".synapse")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"user_name": "Ana", "onboard`), 0o600)
	cfg, err := Load()
	var damaged *DamagedError
	if !errors.As(err, &damaged) {
		t.Fatalf("err = %v", err)
	}
	if cfg == nil || cfg.OnboardingComplete {
		t.Fatalf("cfg = %+v", cfg)
	}
	data, rerr := os.ReadFile(damaged.Backup)
	if rerr != nil || !strings.Contains(string(data), "Ana") {
		t.Fatalf("backup %q: %v", damaged.Backup, rerr)
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); !os.IsNotExist(err) {
		t.Fatal("damaged file still in place")
	}
	if err := Save(&Config{UserName: "Ana", OnboardingComplete: true}); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(); err != nil || cfg.UserName != "Ana" {
		t.Fatalf("after re-save: %+v, %v", cfg, err)
	}
}

func TestEmptyConfigIsDamaged(t *testing.T) {
	home := useHome(t)
	dir := filepath.Join(home, ".synapse")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "config.json"), nil, 0o600)
	var damaged *DamagedError
	if _, err := Load(); !errors.As(err, &damaged) {
		t.Fatalf("err = %v", err)
	}
}

func TestSuggestedModels(t *testing.T) {
	sha := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, ram := range []uint64{0, 4, 8, 15, 16, 64} {
		models := SuggestedModels(ram)
		if len(models) == 0 || !strings.Contains(models[0].Name, "Recommended") {
			t.Fatalf("%d GB: %+v", ram, models)
		}
		for _, m := range models {
			if !strings.HasPrefix(m.DownloadURL, "https://huggingface.co/") || path.Base(m.DownloadURL) != m.Filename {
				t.Errorf("%s: bad URL %s", m.Name, m.DownloadURL)
			}
			if m.SizeBytes < 500_000_000 || !sha.MatchString(m.SHA256) {
				t.Errorf("%s: size %d sha %q", m.Name, m.SizeBytes, m.SHA256)
			}
			if strings.Contains(m.DownloadURL, "bartowski/gemma") {
				t.Errorf("%s: this repository needs a login", m.Name)
			}
		}
	}
}
