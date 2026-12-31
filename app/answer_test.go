package app

import (
	"strings"
	"testing"

	"github.com/PRAVEENCHOURASIA01/synapse/ai"
)

func render(reply string, width, piece int) (string, bool) {
	var out strings.Builder
	hid := false
	a := &answer{out: &out, width: width, onCommand: func() { hid = true }}
	for r := []rune(reply); len(r) > 0; {
		n := min(piece, len(r))
		a.write(string(r[:n]))
		r = r[n:]
	}
	a.close()
	return out.String(), hid
}

func TestAnswer(t *testing.T) {
	for reply, want := range map[string]string{
		"The **big** file is `a.txt`.":         "  The big file is a.txt.\n",
		"One two three four":                   "  One two\n  three\n  four\n",
		"## Title\n\n- one\n- two\n":           "  Title\n\n  • one\n  • two\n",
		"Look.\n\n```run\nls -la\n```":         "  Look.\n",
		"Use:\n```sh\nls  -la\n```\nthen stop": "  Use:\n    ls  -la\n  then stop\n",
		"\n\nHi\n\n\n\nthere\n\n":              "  Hi\n\n  there\n",
	} {
		width := 80
		if strings.HasPrefix(reply, "One") {
			width = 11
		}
		// However the text is split up on arrival, it must look the same.
		for _, piece := range []int{1, 2, 5, 1000} {
			if got, _ := render(reply, width, piece); got != want {
				t.Errorf("%q in pieces of %d:\n%q\nwant\n%q", reply, piece, got, want)
			}
		}
	}
	if _, hid := render("a\n```run\nls\n```", 80, 3); !hid {
		t.Error("the command was not announced")
	}
}

func TestRecentChatStartsWithTheUser(t *testing.T) {
	long := strings.Repeat("x", maxChat/2)
	chat := []ai.Message{{Role: "user", Content: long}, {Role: "assistant", Content: long}, {Role: "user", Content: "b"}, {Role: "assistant", Content: "c"}, {Role: "user", Content: "d"}}
	got := recentChat(chat)
	if len(got) != 3 || got[0].Content != "b" {
		t.Errorf("kept %d messages", len(got))
	}
}
