package ui

import (
	"testing"

	"github.com/synapse-terminal/synapse/terminal"
)

func TestLooksLikeNaturalLanguagePOSIX(t *testing.T) {
	cases := map[string]bool{
		"shift all jpg from downloads to pictures": true,
		"find all python files in this directory":  true,
		"create a folder named projects":           true,
		"delete all log files from /tmp":           true,
		"what did I just do?":                      true,
		"show disk usage":                          true,
		"how much memory is free":                  true,
		"summarize the last 10 commands":           true,
		"please list files":                        true,
		"open the downloads folder":                true,
		"zzqx yyqx wwqx":                           true,
		"zzqx yyqx":                                false,
		"ls -la":                                   false,
		"cd my folder":                             false,
		"go build ./...":                           false,
		"echo hello world":                         false,
		"x":                                        false,
		"zzqx | yyqx wwqx":                         false,
		"FOO=1 zzqx yyqx":                          false,
		"./run.sh with three args":                 false,
		"~/bin/tool a b":                           false,
		"shift":                                    false,
	}
	for line, want := range cases {
		if got := looksLikeNaturalLanguage(line, terminal.KindPOSIX); got != want {
			t.Errorf("%q: got %v, want %v", line, got, want)
		}
	}
}

func TestLooksLikeNaturalLanguagePowerShell(t *testing.T) {
	cases := map[string]bool{
		"copy all jpg files from downloads to pictures": true,
		"find all python files here":                    true,
		"Get-ChildItem -Recurse -Filter *.py":           false,
		"move a.txt b.txt":                              false,
		"dir C:\\Users\\me":                             false,
		"Remove-Item foo -Force":                        false,
		"what is using port 8080":                       true,
	}
	for line, want := range cases {
		if got := looksLikeNaturalLanguage(line, terminal.KindPowerShell); got != want {
			t.Errorf("%q: got %v, want %v", line, got, want)
		}
	}
}
