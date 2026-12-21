package ai

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestHelperProcess(t *testing.T) {
	if os.Getenv("SYNAPSE_FAKE_ENGINE") != "1" {
		return
	}
	out := bufio.NewWriter(os.Stdout)
	send := func(raw string) {
		out.WriteString(raw + "\n")
		out.Flush()
	}
	send(`{"type":"loading"}`)
	send(`{"type":"ready","model":true,"data":"fake model"}`)
	if os.Getenv("SYNAPSE_FAKE_HANG") == "1" {
		time.Sleep(time.Hour)
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var msg Message
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "translate":
			reply, _ := json.Marshal(Message{Type: "command_preview", ID: msg.ID, Data: "echo " + msg.Data})
			send("\x00\x00 noise before " + string(reply))
			send("this line is not json")
		case "crash":
			fmt.Fprintln(os.Stderr, "boom: fake failure")
			os.Exit(3)
		case "quit":
			os.Exit(0)
		}
	}
	os.Exit(0)
}

func startFake(t *testing.T, extraEnv ...string) *Bridge {
	t.Helper()
	b, err := Start(Options{
		Command: []string{os.Args[0], "-test.run=TestHelperProcess", "--"},
		Env:     append([]string{"SYNAPSE_FAKE_ENGINE=1"}, extraEnv...),
		LogPath: filepath.Join(t.TempDir(), "logs", "engine.log"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func next(t *testing.T, b *Bridge) (Message, bool) {
	t.Helper()
	select {
	case msg, ok := <-b.Messages():
		return msg, ok
	case <-time.After(20 * time.Second):
		t.Fatal("no message from the engine")
	}
	return Message{}, false
}

func TestBridgeRequestsAndNoisyOutput(t *testing.T) {
	b := startFake(t)
	defer b.Stop()
	if msg, _ := next(t, b); msg.Type != "loading" {
		t.Fatalf("first message %+v", msg)
	}
	if msg, _ := next(t, b); msg.Type != "ready" || !msg.Model || msg.Data != "fake model" {
		t.Fatalf("ready message %+v", msg)
	}
	id, err := b.Request(Message{Type: "translate", Data: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	id2, _ := b.Request(Message{Type: "translate", Data: "again"})
	if id2 == id {
		t.Fatal("request ids repeat")
	}
	got := map[int]string{}
	for len(got) < 2 {
		msg, ok := next(t, b)
		if !ok {
			t.Fatal("engine closed")
		}
		if msg.Type == "command_preview" {
			got[msg.ID] = msg.Data
		}
	}
	if got[id] != "echo hi" || got[id2] != "echo again" {
		t.Fatalf("replies %+v", got)
	}
	if !strings.Contains(b.StderrTail(), "this line is not json") {
		t.Fatalf("unreadable output was not logged: %q", b.StderrTail())
	}
}

func TestBridgeReportsCrash(t *testing.T) {
	b := startFake(t)
	defer b.Stop()
	next(t, b)
	next(t, b)
	if err := b.Send(Message{Type: "crash"}); err != nil {
		t.Fatal(err)
	}
	msg, ok := next(t, b)
	if !ok || msg.Type != "exited" || !strings.Contains(msg.Data, "boom") {
		t.Fatalf("crash message %+v ok=%v", msg, ok)
	}
	if _, ok := next(t, b); ok {
		t.Fatal("messages channel not closed after exit")
	}
	if err := b.Send(Message{Type: "ping"}); err == nil {
		t.Fatal("send after exit should fail")
	}
}

func TestBridgeStop(t *testing.T) {
	b := startFake(t)
	next(t, b)
	start := time.Now()
	b.Stop()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("stop took %v", d)
	}
	select {
	case <-b.Done():
	default:
		t.Fatal("engine still running after stop")
	}
}

func TestBridgeStopKillsHungEngine(t *testing.T) {
	b := startFake(t, "SYNAPSE_FAKE_HANG=1")
	next(t, b)
	start := time.Now()
	b.Stop()
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("stop took %v", d)
	}
	select {
	case <-b.Done():
	default:
		t.Fatal("hung engine was not killed")
	}
}

func TestParseLine(t *testing.T) {
	cases := map[string]string{
		`{"type":"pong","id":3}`:                               "pong",
		"\x00\x00{\"type\":\"ready\",\"model\":true}":          "ready",
		`find . -n{"type":"command_preview","data":"ls"}`:      "command_preview",
		`{"type":"command_preview","data":"awk '{print $1}'"}`: "command_preview",
	}
	for line, want := range cases {
		msg, ok := ParseLine(line)
		if !ok || msg.Type != want {
			t.Errorf("ParseLine(%q) = %+v, %v", line, msg, ok)
		}
	}
	for _, bad := range []string{"", "plain text", "{not json", `{"data":"no type"}`} {
		if _, ok := ParseLine(bad); ok {
			t.Errorf("ParseLine(%q) accepted garbage", bad)
		}
	}
}

func TestExtractEngine(t *testing.T) {
	root := t.TempDir()
	files := fstest.MapFS{"main.py": {Data: []byte("print(1)\n")}, "engine.py": {Data: []byte("x = 1\n")}}
	dir1, err := extractEngine(root, files)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir1, "main.py")); string(data) != "print(1)\n" {
		t.Fatalf("main.py = %q", data)
	}
	again, err := extractEngine(root, files)
	if err != nil || again != dir1 {
		t.Fatalf("second extract = %q, %v", again, err)
	}
	os.WriteFile(filepath.Join(dir1, "engine.py"), []byte("damaged"), 0o600)
	repaired, err := extractEngine(root, files)
	if err != nil || repaired != dir1 {
		t.Fatalf("repair = %q, %v", repaired, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir1, "engine.py")); string(data) != "x = 1\n" {
		t.Fatalf("engine.py not repaired: %q", data)
	}
	files["main.py"] = &fstest.MapFile{Data: []byte("print(2)\n")}
	dir2, err := extractEngine(root, files)
	if err != nil || dir2 == dir1 {
		t.Fatalf("new version dir = %q, %v", dir2, err)
	}
	if _, err := os.Stat(dir1); !os.IsNotExist(err) {
		t.Fatal("old engine version was not cleaned up")
	}
}

func TestVersionOK(t *testing.T) {
	for v, want := range map[string]bool{"3.10": true, "3.12": true, "3.9": false, "2.7": false, "4.0": true, "x": false, "3": false} {
		if versionOK(v) != want {
			t.Errorf("versionOK(%q) != %v", v, want)
		}
	}
}

func TestRealEngineWithoutModel(t *testing.T) {
	python := ""
	for _, c := range SystemPythons() {
		if p, ok := CheckPython(c); ok {
			python = p
			break
		}
	}
	if python == "" {
		t.Skip("no Python 3.10+ on this machine")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir, err := PrepareEngine()
	if err != nil {
		t.Fatal(err)
	}
	b, err := Start(Options{Command: []string{python, filepath.Join(dir, "main.py")}, Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
	if msg, _ := next(t, b); msg.Type != "loading" {
		t.Fatalf("first message %+v (stderr %q)", msg, b.StderrTail())
	}
	if msg, _ := next(t, b); msg.Type != "ready" || msg.Model {
		t.Fatalf("ready %+v", msg)
	}
	shell, want := "/bin/sh", "find . -name '*.py'"
	if runtime.GOOS == "windows" {
		shell, want = "powershell", "Get-ChildItem -Path '.' -Recurse -Filter *.py"
	}
	id, _ := b.Request(Message{Type: "translate", Data: "find all python files here", Cwd: t.TempDir(), Shell: shell, OS: runtime.GOOS})
	msg, _ := next(t, b)
	if msg.Type != "command_preview" || msg.ID != id || msg.Data != want {
		t.Fatalf("translate reply %+v", msg)
	}
	id, _ = b.Request(Message{Type: "translate", Data: "tell me a joke", Shell: shell, OS: runtime.GOOS})
	msg, _ = next(t, b)
	if msg.Type != "error" || msg.ID != id || !strings.Contains(msg.Data, "No AI model") {
		t.Fatalf("unknown request reply %+v", msg)
	}
}
