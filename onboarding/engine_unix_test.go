//go:build !windows

package onboarding

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCheckEngineStates(t *testing.T) {
	dir := t.TempDir()
	fake := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	cases := map[string]engineState{
		fake("ready", "echo "+EngineVersion(runtime.GOOS)):              engineReady,
		fake("older", "echo 0.2.0"):                                     engineOtherVersion,
		fake("missing", "echo 'No module named llama_cpp' >&2; exit 1"): engineMissing,
		fake("crash", "kill -ILL $$"):                                   engineUnsupportedCPU,
	}
	for py, want := range cases {
		if got := checkEngine(context.Background(), py); got != want {
			t.Errorf("%s: got %v, want %v", filepath.Base(py), got, want)
		}
	}
}
