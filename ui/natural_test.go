package ui

import (
	"os/exec"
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
		"what did I download?":                     true,
		"what images did I work with?":             true,
		"what did I delete?":                       true,
		"what did I commit?":                       true,
		"what did I install?":                      true,
		"why did I get permission denied?":         true,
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
		"find files bigger than 100 MB":            true,
		"find files named report":                  true,
		"rm all temp files":                        true,
		"cp all jpg files to pictures":             true,
		"sort the files by size":                   true,
		"du the biggest folders here":              true,
		"find . -name '*.go'":                      false,
		"find files":                               false,
		"git add all":                              false,
		"grep error logs":                          false,
		"echo all done here":                       false,
		"ls -la all files":                         false,
		"rm all.txt temp.txt files":                false,
		"cp the/report.txt backup":                 false,
		"kill -9 the":                              false,
	}
	for line, want := range cases {
		if got := looksLikeNaturalLanguage(line, terminal.KindPOSIX); got != want {
			t.Errorf("%q: got %v, want %v", line, got, want)
		}
	}
	if _, err := exec.LookPath("say"); err == nil && looksLikeNaturalLanguage("say the build is done", terminal.KindPOSIX) {
		t.Error("say followed by a sentence should stay a command where say is installed")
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

func TestDeletesFiles(t *testing.T) {
	cases := map[string]bool{
		"rm -rf */*":                           true,
		"rm *.log":                             true,
		"find . -name '*.tmp' -delete":         true,
		"find . -name '*.tmp' -exec rm {} \\;": true,
		"sudo /bin/rm old.txt":                 true,
		"Remove-Item -Recurse -Force .\\build": true,
		"Get-ChildItem *.log | Remove-Item":    true,
		"del /s *.tmp":                         true,
		"git clean -fdx":                       true,
		"git reset --hard HEAD~1":              true,
		"mkfs.ext4 /dev/sdb1":                  true,
		"zsh -c 'rm -r build'":                 true,
		"find . -type f -name \"*.py\"":        false,
		"ls -lhS":                              false,
		"git reset HEAD file.txt":              false,
		"grep -r rmdir .":                      true,
		"echo firm":                            false,
		"mv ~/Downloads/*.jpg ~/Pictures/":     false,
		"Get-ChildItem | Sort-Object Length":   false,
	}
	for command, want := range cases {
		if got := deletesFiles(command); got != want {
			t.Errorf("%q: got %v, want %v", command, got, want)
		}
	}
}
