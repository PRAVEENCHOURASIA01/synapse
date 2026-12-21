package config

import (
	"bufio"
	"strings"
	"testing"
)

func TestParseMemInfo(t *testing.T) {
	text := "MemFree:         1234 kB\nMemTotal:       16303152 kB\nSwapTotal: 0 kB\n"
	if got := parseMemInfo(bufio.NewScanner(strings.NewReader(text))); got != 16303152*1024 {
		t.Fatalf("got %d", got)
	}
	if got := roundUpGB(16303152 * 1024); got != 16 {
		t.Fatalf("a 16 GB machine rounds to %d", got)
	}
}
