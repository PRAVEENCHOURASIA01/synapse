package shell

import "testing"

func TestTailText(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[31mred\x1b[0m\r\n":            "red",
		"10%\r50%\r100%\r\ndone\r\n":        "100%\ndone",
		"\x1b[?1049hscreen\x1b[?1049l":      "",
		"  first\r\n\x1b]0;title\asecond  ": "first\nsecond",
	} {
		k := tail{buf: []byte(in)}
		if got := k.text(); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
