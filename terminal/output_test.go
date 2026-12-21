package terminal

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"
)

var errNotFound = errors.New("not found")

func TestCleanLine(t *testing.T) {
	cases := map[string]string{
		"plain":                           "plain",
		"trailing cr\r":                   "trailing cr",
		"a\rb":                            "b",
		"tab\there":                       "tab     here",
		"\x1b[1;32mgreen\x1b[0m":          "\x1b[1;32mgreen\x1b[0m",
		"\x1b[2K\x1b[1Gclear":             "clear",
		"\x1b]8;;http://x\x1b\\link":      "link",
		"bell\x07":                        "bell",
		"bad\xffbyte":                     "bad\uFFFDbyte",
		"héllo ✓ 日本":                      "héllo ✓ 日本",
		"\x1b(Bcharset":                   "charset",
		"\x1b[?25lhidden cursor\x1b[?25h": "hidden cursor",
	}
	for in, want := range cases {
		if got := CleanLine(in); got != want {
			t.Errorf("CleanLine(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanLineCapsLength(t *testing.T) {
	long := strings.Repeat("é", maxLineBytes)
	got := CleanLine(long)
	if len(got) > maxLineBytes+len("…") {
		t.Fatalf("length %d", len(got))
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatal("missing ellipsis")
	}
	if strings.ContainsRune(got, '\uFFFD') {
		t.Fatal("cut in the middle of a character")
	}
}

func TestStreamSplitsLinesAcrossReads(t *testing.T) {
	out := make(chan Line, 100)
	st := &stream{}
	st.feed([]byte("hel"), out)
	if text, _ := st.snapshot(); text != "hel" {
		t.Fatalf("partial = %q", text)
	}
	st.feed([]byte("lo\nwor"), out)
	st.feed([]byte("ld\r\n"), out)
	st.pump(bytes.NewReader([]byte("tail")), out)
	close(out)
	var got []string
	for l := range out {
		got = append(got, l.Text)
	}
	if strings.Join(got, "|") != "hello|world|tail" {
		t.Fatalf("lines = %q", got)
	}
}

func TestStreamForcesHugeLinesOut(t *testing.T) {
	out := make(chan Line, 10)
	st := &stream{}
	st.feed(bytes.Repeat([]byte("x"), maxPartialBytes+10), out)
	select {
	case l := <-out:
		if len(l.Text) == 0 {
			t.Fatal("empty line")
		}
	default:
		t.Fatal("huge line without newline was not flushed")
	}
}

func TestStreamKeepsOnlyLatestProgressUpdate(t *testing.T) {
	out := make(chan Line, 10)
	st := &stream{}
	for i := 0; i < 20000; i++ {
		st.feed([]byte("\rprogress 50%"), out)
	}
	if len(out) != 0 {
		t.Fatalf("progress updates produced %d lines", len(out))
	}
	if text, _ := st.snapshot(); text != "progress 50%" {
		t.Fatalf("partial = %q", text)
	}
}

func TestTailBuffer(t *testing.T) {
	tb := &tailBuffer{limit: 10}
	for i := 0; i < 100; i++ {
		tb.add(Line{Text: "\x1b[31mabc\x1b[0m"})
	}
	got := tb.String()
	if len(got) != 10 || strings.Contains(got, "\x1b") {
		t.Fatalf("tail = %q", got)
	}
}

func TestEncodePowerShell(t *testing.T) {
	enc := encodePowerShell("Write-Output 'é'")
	if enc == "" {
		t.Fatal("empty")
	}
	units := utf16.Encode([]rune("Write-Output 'é'"))
	if len(units) != 16 {
		t.Fatalf("units %d", len(units))
	}
}

func TestPowerShellScriptReportsExitCode(t *testing.T) {
	s := powerShellScript("git status", true)
	for _, want := range []string{"$global:LASTEXITCODE = 0", "git status", "exit $__synapseCode", "SYNAPSE_CWD_FILE", "OutputEncoding"} {
		if !strings.Contains(s, want) {
			t.Errorf("script missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(powerShellScript("vim", false), "SYNAPSE_CWD_FILE") {
		t.Error("terminal script should not write the cwd file")
	}
}

func TestDetectWindows(t *testing.T) {
	look := func(found ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			for _, f := range found {
				if f == name {
					return `C:\bin\` + name, nil
				}
			}
			return "", errNotFound
		}
	}
	sh, err := detectWindows(look("pwsh.exe", "powershell.exe"), `C:\Windows`)
	if err != nil || sh.Name != "pwsh" || sh.Kind != KindPowerShell {
		t.Fatalf("got %+v, %v", sh, err)
	}
	sh, err = detectWindows(look("powershell.exe"), `C:\Windows`)
	if err != nil || sh.Name != "powershell" {
		t.Fatalf("got %+v, %v", sh, err)
	}
	if sh.DisplayName() != "PowerShell" {
		t.Fatalf("display name %q", sh.DisplayName())
	}
}
