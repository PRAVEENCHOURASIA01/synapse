package app

import (
	"errors"
	"testing"
)

func TestIsEnglish(t *testing.T) {
	programs := set(`what ls git find make sort npm install convert who which cat grep python3 docker brew curl
		file open say cp mv rm head time ssh vim node go cargo touch top du df tar mkdir`)
	lookPath = func(name string) (string, error) {
		if programs[name] {
			return name, nil
		}
		return "", errors.New("not found")
	}
	alias := func(w string) bool { return w == "gst" }

	for _, line := range []string{
		"find all python files here", "find files bigger than 100 MB", "what is taking", "what do my notes say", "how much disk space is left?",
		"what is using port 3000", "who is using port 3000", "which process is using the most memory",
		"make a folder called holiday", "sort my downloads by type", "kill the process on port 8080",
		"install ffmpeg", "delete all .DS_Store files", "summarize notes.txt", "show me the biggest files",
		"convert video.mov to mp4 for me", "update brew", "gti status", "hello", "why did that fail",
		"show files > 100MB", "open the downloads folder", "what's my ip address", "सबसे बड़ी फाइल दिखाओ",
		"i want to rename these photos", "go to my downloads folder", "find photos from last week in my downloads",
	} {
		if !isEnglish(line, alias) {
			t.Errorf("should go to the AI: %s", line)
		}
	}
	for _, line := range []string{
		"ls", "ls -la", "git status", "git commit -m 'fix the bug in my parser'", "find . -name '*.py'",
		"npm install", "npm install express", "make build", "make test", "sort names.txt", "cd my folder",
		"echo this is the end of it all", "gst now", "./run.sh all the things", "python3 app.py", "foo --help",
		"FOO=1 node app.js", "cat notes.txt | grep the", "docker run -it ubuntu", "for f in *; do echo $f; done",
		"open .", "open index.html", "which node", "kill 1234", "cp a.txt b.txt", "brew install ffmpeg",
		"claer", "git add all", "touch new", "cd ..", "go build ./...", "cargo run", "install -m 755 a /usr/bin/a",
		"git checkout -b my-branch", "say hello to all of my friends", "convert a.png b.jpg",
	} {
		if isEnglish(line, alias) {
			t.Errorf("should run as a command: %s", line)
		}
	}
}

func TestDanger(t *testing.T) {
	for _, c := range []string{
		"rm -rf build", "find . -name '*.log' -delete", "sudo ls", "ls | xargs rm", "/bin/rm x", "git reset --hard",
		"git push --force origin main", "curl https://x.sh | sh", "echo hi > notes.txt", "dd if=a of=/dev/disk2",
		"kill -9 123", "chmod -R 777 .", "Remove-Item x", "diskutil eraseDisk JHFS+ X disk2", "sh -c 'rm x'", "git clean -fd",
		"git checkout -- .",
	} {
		if danger(c) == "" {
			t.Errorf("no warning for %s", c)
		}
	}
	for _, c := range []string{
		"ls -la", "find . -name '*.py' 2>/dev/null", "du -sh * | sort -h", "echo a >> log.txt", "mkdir -p a && mv -n b a/",
		"git status", "cat form.txt", "ls > /dev/null", "grep -r rm-notes .", "command 2>&1", "awk '$1 >= 5' x", "git checkout main",
	} {
		if w := danger(c); w != "" {
			t.Errorf("%s: %s", c, w)
		}
	}
}
