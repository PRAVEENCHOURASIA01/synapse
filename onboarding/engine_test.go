package onboarding

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/synapse-terminal/synapse/ai"
	"github.com/synapse-terminal/synapse/config"
)

func TestWheelIndex(t *testing.T) {
	if !strings.HasSuffix(WheelIndex("darwin", "arm64"), "/metal") {
		t.Fatal("Apple Silicon should use the Metal build")
	}
	for _, p := range [][2]string{{"linux", "amd64"}, {"windows", "amd64"}, {"darwin", "amd64"}, {"linux", "arm64"}} {
		if !strings.HasSuffix(WheelIndex(p[0], p[1]), "/cpu") {
			t.Errorf("%v should use the CPU build", p)
		}
	}
	if HasPrebuiltEngine("darwin", "amd64") || !HasPrebuiltEngine("windows", "amd64") {
		t.Fatal("prebuilt engine table is wrong")
	}
}

func TestPipErrorMessages(t *testing.T) {
	fail := errors.New("exit status 1")
	cases := map[string]string{
		"WARNING: Retrying ... Failed to establish a new connection: [Errno 8] nodename nor servname provided": "internet",
		"ERROR: Could not install packages due to an OSError: [Errno 28] No space left on device":              "disk space",
		"  CMake Error at CMakeLists.txt:3\n  ERROR: Failed building wheel for llama-cpp-python":               "ready-made",
		"ERROR: Could not find a version that satisfies the requirement llama-cpp-python==0.3.38":              "No AI engine package",
		"something else entirely": "exit status 1",
		"zipfile.BadZipFile: Bad CRC-32 for file 'lib/cmake/ggml/ggml-config.cmake'": "arrived damaged",
		"ERROR: THESE PACKAGES DO NOT MATCH THE HASHES FROM THE REQUIREMENTS FILE.":  "arrived damaged",
	}
	for out, want := range cases {
		if got := pipError(out, fail).Error(); !strings.Contains(got, want) {
			t.Errorf("%q -> %q, want %q", out, got, want)
		}
	}
}

func TestLineWriterKeepsLastProgressUpdate(t *testing.T) {
	var got []string
	w := &lineWriter{emit: func(s string) { got = append(got, s) }}
	w.Write([]byte("Collecting numpy\nDownloading 10%\rDownloading 50%\rDownloading 100%\r\n\npartial"))
	w.flush()
	want := []string{"Collecting numpy", "Downloading 100%", "partial"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q", got)
	}
}

func TestInstallEngineWithoutPython(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	old := findBasePython
	findBasePython = func(string) (string, error) { return "", ai.ErrNoPython }
	defer func() { findBasePython = old }()
	var lines []string
	err := InstallEngine(context.Background(), func(s string) { lines = append(lines, s) })
	if err == nil || !strings.Contains(err.Error(), "Python 3.10") || !strings.Contains(err.Error(), "python.org") && runtime.GOOS != "linux" {
		t.Fatalf("err = %v", err)
	}
}

func TestInstallEngineForReal(t *testing.T) {
	if os.Getenv("SYNAPSE_TEST_INSTALL") != "1" {
		t.Skip("set SYNAPSE_TEST_INSTALL=1 to install the real AI engine (downloads about 50 MB)")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	var lines []string
	if err := InstallEngine(context.Background(), func(s string) { lines = append(lines, s) }); err != nil {
		t.Fatalf("install failed: %v\n%s", err, strings.Join(lines, "\n"))
	}
	venv, _ := ai.VenvDir()
	py := ai.VenvPython(venv)
	out, err := exec.Command(py, "-c", "import llama_cpp; print(llama_cpp.__version__)").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != EngineVersion(runtime.GOOS) {
		t.Fatalf("llama_cpp in the venv: %s %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".synapse", "logs", "setup.log")); err != nil {
		t.Fatalf("no setup log: %v", err)
	}
	lines = nil
	if err := InstallEngine(context.Background(), func(s string) { lines = append(lines, s) }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "already installed") {
		t.Fatalf("second run did not notice the engine: %q", lines)
	}
	found, err := ai.FindPython()
	if err != nil || !sameDir(filepath.Dir(found), filepath.Dir(py)) {
		t.Fatalf("FindPython = %q, %v; want the venv %q", found, err, py)
	}
	if os.Getenv("SYNAPSE_KEEP_VENV") != "" {
		t.Logf("venv python: %s", py)
	}
	runTinyModel(t, home)
}

func runTinyModel(t *testing.T, home string) {
	model := filepath.Join(home, ".synapse", "models", "stories260K.gguf")
	spec := DownloadSpec{
		URL:    "https://huggingface.co/ggml-org/models/resolve/main/tinyllamas/stories260K.gguf",
		Dest:   model,
		Size:   1185376,
		SHA256: "270cba1bd5109f42d03350f60406024560464db173c0e387d91f0426d3bd256d",
	}
	if err := Download(context.Background(), spec, nil); err != nil {
		t.Fatalf("downloading the test model: %v", err)
	}
	bridge, err := ai.NewBridge(&config.Config{AIEnabled: true, ModelPath: model})
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Stop()
	next := func() ai.Message {
		select {
		case msg, ok := <-bridge.Messages():
			if !ok {
				t.Fatalf("the engine closed; stderr:\n%s", bridge.StderrTail())
			}
			return msg
		case <-time.After(3 * time.Minute):
			t.Fatalf("no answer from the engine; stderr:\n%s", bridge.StderrTail())
		}
		return ai.Message{}
	}
	if msg := next(); msg.Type != "loading" {
		t.Fatalf("first message %+v", msg)
	}
	if msg := next(); msg.Type != "ready" || !msg.Model {
		t.Fatalf("the model did not load: %+v; stderr:\n%s", msg, bridge.StderrTail())
	}
	shell := "/bin/sh"
	if runtime.GOOS == "windows" {
		shell = "powershell"
	}
	id, err := bridge.Request(ai.Message{Type: "translate", Data: "find all python files here", Cwd: home, Shell: shell, OS: runtime.GOOS})
	if err != nil {
		t.Fatal(err)
	}
	if msg := next(); msg.ID != id || (msg.Type != "command_preview" && msg.Type != "error") || msg.Data == "" {
		t.Fatalf("translate reply %+v", msg)
	}
	id, err = bridge.Request(ai.Message{Type: "query", Data: "What is a terminal?"})
	if err != nil {
		t.Fatal(err)
	}
	if msg := next(); msg.ID != id || msg.Type != "response" {
		t.Fatalf("query reply %+v", msg)
	}
}

func sameDir(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && strings.EqualFold(ra, rb)
}

func TestRequirementsMatchInstaller(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "python-ai", "requirements.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`llama-cpp-python==` + EngineVersion("darwin") + `; sys_platform != "win32"`,
		`llama-cpp-python==` + EngineVersion("windows") + `; sys_platform == "win32"`,
	} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("python-ai/requirements.txt should contain %q:\n%s", want, data)
		}
	}
}

func TestIllegalInstructionIsRecognised(t *testing.T) {
	crash := exec.Command("sh", "-c", "kill -ILL $$")
	other := exec.Command("sh", "-c", "exit 3")
	if runtime.GOOS == "windows" {
		crash = exec.Command("cmd", "/c", "exit -1073741795")
		other = exec.Command("cmd", "/c", "exit 3")
	}
	if err := crash.Run(); !illegalInstruction(err) {
		t.Fatalf("a crash with an illegal instruction was not recognised: %v", err)
	}
	if err := other.Run(); err == nil || illegalInstruction(err) {
		t.Fatalf("an ordinary failure was taken for an illegal instruction: %v", err)
	}
	if illegalInstruction(errors.New("illegal instruction")) {
		t.Fatal("only a process exit counts")
	}
}

func TestUnsupportedProcessorMessage(t *testing.T) {
	intel := unsupportedProcessorMessage("amd64")
	arm := unsupportedProcessorMessage("arm64")
	if !strings.Contains(intel, "AVX2") || strings.Contains(arm, "AVX2") {
		t.Fatalf("AVX2 belongs only in the Intel/AMD message:\n%s\n%s", intel, arm)
	}
	for _, msg := range []string{intel, arm} {
		if !strings.Contains(msg, "skip the AI") {
			t.Fatalf("the message should say how to carry on: %s", msg)
		}
	}
}
