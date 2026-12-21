package terminal

import (
	"regexp"
	"strings"
)

type TerminalNeed int

const (
	NoTerminal TerminalNeed = iota
	FullScreen
	Interactive
)

func (n TerminalNeed) Pause() bool {
	return n == Interactive
}

var fullScreenPrograms = setOf(
	"vim", "vi", "nvim", "view", "vimdiff", "nvimdiff", "vimtutor", "ex",
	"nano", "pico", "emacs", "micro", "hx", "helix", "kak", "joe", "mcedit", "ne", "edit",
	"less", "more", "most", "man", "info",
	"top", "htop", "btop", "bpytop", "btm", "glances", "atop", "iotop", "nvtop", "nethogs", "iftop",
	"bmon", "gotop", "ctop", "zenith", "watch", "ncdu", "gdu",
	"nnn", "ranger", "lf", "vifm", "yazi", "broot", "xplr",
	"tig", "lazygit", "gitui", "lazydocker", "k9s",
	"tmux", "screen", "zellij", "byobu",
	"fzf", "sk", "dialog", "whiptail", "cmus", "mutt", "neomutt", "w3m", "lynx", "links", "elinks",
	"weechat", "irssi", "newsboat", "calcurse", "cfdisk", "alsamixer", "nmtui", "raspi-config",
)

var promptPrograms = setOf(
	"su", "passwd", "chsh", "chfn", "login", "newgrp",
	"ssh", "mosh", "telnet", "ftp", "sftp", "scp", "ssh-keygen", "ssh-copy-id", "ssh-add",
	"choice", "pause",
)

var elevatePrograms = setOf("sudo", "doas", "pkexec", "sudoedit")

var sessionPrograms = setOf("ipython", "bpython", "ptpython", "ptipython", "gdb", "lldb")

var replPrograms = setOf(
	"irb", "pry", "ghci", "lua", "luajit", "julia", "erl", "iex", "scala", "clojure", "clj",
	"sbcl", "racket", "guile", "ocaml", "utop", "swipl", "r", "bc", "dc", "jshell",
	"bash", "zsh", "sh", "dash", "ksh", "fish", "tcsh", "csh", "nu", "elvish", "xonsh",
	"pwsh", "powershell", "cmd", "wsl",
)

var dbClients = setOf("psql", "mysql", "mariadb", "mongo", "mongosh", "redis-cli", "sqlite3", "sqlcmd", "cqlsh", "clickhouse-client", "usql", "litecli", "pgcli", "mycli")

var wrapperWords = setOf("env", "command", "exec", "nohup", "time", "noglob", "builtin", "nice", "caffeinate", "stdbuf", "unbuffer", "!")

var shellKeywords = setOf("if", "then", "else", "elif", "fi", "do", "done", "while", "until", "for", "case", "esac", "in", "select", "function", "coproc")

var sudoValueFlags = setOf("-u", "-g", "-p", "-C", "-h", "-r", "-t", "-U", "-D", "-R", "-T", "--user", "--group", "--prompt", "--host", "--role", "--type", "--other-user", "--chdir", "--chroot", "--command-timeout")

var pythonName = regexp.MustCompile(`^(python|pypy)[0-9.]*$`)

var pipName = regexp.MustCompile(`^pip[0-9.]*$`)

func setOf(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}

type segment struct {
	words     []string
	stdinFrom bool
	stdoutTo  bool
}

func NeedsTerminal(line string, kind Kind) TerminalNeed {
	need := NoTerminal
	for _, seg := range splitSegments(line, kind) {
		words := commandWords(seg.words)
		if len(words) == 0 {
			continue
		}
		n := classify(programName(words[0]), words[1:], seg)
		if kind == KindPowerShell && n == NoTerminal {
			for _, w := range seg.words {
				lw := strings.ToLower(w)
				if lw == "read-host" || lw == "get-credential" {
					n = Interactive
				}
			}
		}
		if n > need {
			need = n
		}
	}
	return need
}

func classify(prog string, args []string, seg segment) TerminalNeed {
	if len(args) > 0 && (args[0] == "ssh" || len(args) > 1 && args[0] == "compute" && args[1] == "ssh") && prog != "git" && prog != "brew" && prog != "apt" && prog != "apt-get" {
		return Interactive
	}
	switch {
	case fullScreenPrograms[prog]:
		if seg.stdoutTo {
			return NoTerminal
		}
		if prog == "top" {
			for _, a := range args {
				if a == "-l" || strings.HasPrefix(a, "-l") || (len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsRune(a, 'b')) {
					return NoTerminal
				}
			}
		}
		return FullScreen
	case elevatePrograms[prog]:
		return classifyElevated(prog, args, seg)
	case promptPrograms[prog]:
		return Interactive
	case sessionPrograms[prog]:
		if seg.stdinFrom || hasAny(args, "-c", "-batch", "--batch", "--version", "-v") {
			return NoTerminal
		}
		return Interactive
	case pythonName.MatchString(prog):
		if seg.stdinFrom {
			return NoTerminal
		}
		if len(args) == 0 || hasAny(args, "-i") {
			return Interactive
		}
		if len(args) >= 2 && args[0] == "-m" && (args[1] == "pdb" || args[1] == "IPython" || args[1] == "asyncio") {
			return Interactive
		}
		return NoTerminal
	case prog == "node" || prog == "deno" || prog == "bun":
		if seg.stdinFrom {
			return NoTerminal
		}
		if prog == "node" && (len(args) == 0 || hasAny(args, "-i", "--interactive", "inspect")) {
			return Interactive
		}
		if prog == "deno" && len(args) == 0 {
			return Interactive
		}
		if len(args) > 0 && args[0] == "repl" {
			return Interactive
		}
		if prog == "bun" && len(args) > 0 && (args[0] == "create" || args[0] == "init") && !hasAny(args, "-y", "--yes") {
			return Interactive
		}
		return NoTerminal
	case replPrograms[prog]:
		if seg.stdinFrom {
			return NoTerminal
		}
		if onlyFlags(args, "-l", "-i", "--login", "--interactive", "-nologo", "-noprofile", "-q", "--quiet", "--no-rc", "--norc", "--noprofile") {
			return Interactive
		}
		return NoTerminal
	case dbClients[prog]:
		if seg.stdinFrom || hasAnyPrefix(args, "-c", "-e", "--command", "--execute", "--eval", "-f", "--file", "-Q", "--help", "--version", "-V") {
			return NoTerminal
		}
		if (prog == "sqlite3" || prog == "litecli") && countPositional(args) >= 2 {
			return NoTerminal
		}
		return Interactive
	case prog == "git":
		return classifyGit(args)
	case prog == "npm" || prog == "pnpm" || prog == "yarn":
		if len(args) > 0 && (args[0] == "init" || args[0] == "create" || args[0] == "exec" && len(args) > 1 && strings.HasPrefix(args[1], "create-")) {
			if hasAny(args, "-y", "--yes") {
				return NoTerminal
			}
			return Interactive
		}
		return NoTerminal
	case prog == "npx" || prog == "pnpx" || prog == "bunx":
		for _, a := range args {
			if strings.HasPrefix(a, "-") {
				continue
			}
			if strings.HasPrefix(a, "create-") || strings.Contains(a, "/create-") {
				return Interactive
			}
			break
		}
		return NoTerminal
	case pipName.MatchString(prog) || prog == "conda" || prog == "mamba" || prog == "micromamba":
		if len(args) > 0 && (args[0] == "uninstall" || (prog != "pip" && !pipName.MatchString(prog) && (args[0] == "install" || args[0] == "remove" || args[0] == "update" || args[0] == "create"))) && !hasAny(args, "-y", "--yes") {
			return Interactive
		}
		return NoTerminal
	case prog == "apt" || prog == "apt-get" || prog == "aptitude" || prog == "dnf" || prog == "yum" || prog == "zypper" || prog == "pacman":
		if hasAny(args, "-y", "--yes", "--assume-yes", "--noconfirm", "-n", "--non-interactive") {
			return NoTerminal
		}
		for _, a := range args {
			switch a {
			case "install", "reinstall", "remove", "purge", "upgrade", "dist-upgrade", "full-upgrade", "autoremove", "erase", "in", "rm", "up", "dup",
				"-S", "-Su", "-Syu", "-R", "-Rs", "-Rns", "-U":
				return Interactive
			case "update":
				if prog != "apt" && prog != "apt-get" && prog != "aptitude" {
					return Interactive
				}
			}
		}
		return NoTerminal
	case prog == "rm" || prog == "cp" || prog == "mv" || prog == "ln":
		for _, a := range args {
			if a == "--" {
				break
			}
			if a == "--interactive" || strings.HasPrefix(a, "--interactive=") {
				return Interactive
			}
			if len(a) > 1 && a[0] == '-' && a[1] != '-' && (strings.ContainsRune(a[1:], 'i') || prog == "rm" && strings.ContainsRune(a[1:], 'I')) {
				return Interactive
			}
		}
		return NoTerminal
	case prog == "docker" || prog == "podman" || prog == "nerdctl" || prog == "kubectl" || prog == "oc":
		return classifyContainer(prog, args, seg)
	}
	return NoTerminal
}

func classifyElevated(prog string, args []string, seg segment) TerminalNeed {
	readsStdin := false
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || isAssignment(a) {
			break
		}
		if a == "-S" || a == "--stdin" {
			readsStdin = true
		}
		if a == "-i" || a == "-s" || a == "--login" || a == "--shell" {
			return Interactive
		}
		if sudoValueFlags[a] {
			i++
		}
		i++
	}
	inner := commandWords(args[i:])
	if len(inner) == 0 {
		if readsStdin {
			return NoTerminal
		}
		return Interactive
	}
	n := classify(programName(inner[0]), inner[1:], seg)
	if n == FullScreen {
		return FullScreen
	}
	if readsStdin {
		return n
	}
	return Interactive
}

func classifyContainer(prog string, args []string, seg segment) TerminalNeed {
	var subs []string
	tty := false
	noTTY := false
	for _, a := range args {
		if a == "--" {
			break
		}
		switch {
		case a == "--tty" || a == "-it" || a == "-ti":
			tty = true
		case a == "-T" || a == "--no-TTY" || a == "--no-tty":
			noTTY = true
		case strings.HasPrefix(a, "--"):
		case strings.HasPrefix(a, "-") && len(a) <= 4:
			if strings.ContainsRune(a, 't') && (strings.ContainsRune(a, 'i') || a == "-t") {
				tty = true
			}
		case !strings.HasPrefix(a, "-") && len(subs) < 2:
			subs = append(subs, a)
		}
	}
	if seg.stdinFrom || noTTY || len(subs) == 0 {
		return NoTerminal
	}
	sub := subs[0]
	if (sub == "container" || sub == "compose") && len(subs) > 1 {
		if sub == "compose" && (subs[1] == "run" || subs[1] == "exec") {
			return Interactive
		}
		sub = subs[1]
	}
	switch sub {
	case "attach":
		return Interactive
	case "run", "exec", "create", "start", "debug":
		if tty {
			return Interactive
		}
	}
	return NoTerminal
}

func classifyGit(args []string) TerminalNeed {
	sub := ""
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-C" || a == "-c" || a == "--git-dir" || a == "--work-tree" || a == "--namespace" {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		sub = a
		rest = args[i+1:]
		break
	}
	switch sub {
	case "commit":
		if hasAnyPrefix(rest, "-m", "--message", "-F", "--file", "-C", "--reuse-message", "--no-edit", "--fixup", "--dry-run") || hasCombinedFlag(rest, 'm') {
			return NoTerminal
		}
		return Interactive
	case "rebase":
		if hasAny(rest, "-i", "--interactive", "--edit-todo") {
			return Interactive
		}
	case "add", "checkout", "reset", "restore", "stash", "clean":
		if hasAny(rest, "-p", "--patch", "-i", "--interactive") {
			return Interactive
		}
	case "difftool", "mergetool":
		return Interactive
	case "tag":
		if hasAny(rest, "-a", "--annotate", "-s", "--sign") && !hasAnyPrefix(rest, "-m", "--message", "-F", "--file") {
			return Interactive
		}
	case "merge":
		if hasAny(rest, "--edit", "-e") {
			return Interactive
		}
	}
	return NoTerminal
}

func hasAny(args []string, flags ...string) bool {
	for _, a := range args {
		for _, f := range flags {
			if a == f {
				return true
			}
		}
	}
	return false
}

func hasAnyPrefix(args []string, flags ...string) bool {
	for _, a := range args {
		for _, f := range flags {
			if a == f || strings.HasPrefix(a, f+"=") {
				return true
			}
			if len(f) == 2 && f[0] == '-' && strings.HasPrefix(a, f) && !strings.HasPrefix(a, "--") {
				return true
			}
		}
	}
	return false
}

func hasCombinedFlag(args []string, flag rune) bool {
	for _, a := range args {
		if len(a) > 2 && a[0] == '-' && a[1] != '-' && strings.ContainsRune(a[1:], flag) {
			return true
		}
	}
	return false
}

func onlyFlags(args []string, allowed ...string) bool {
	for _, a := range args {
		ok := false
		for _, f := range allowed {
			if strings.EqualFold(a, f) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func countPositional(args []string) int {
	n := 0
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			n++
		}
	}
	return n
}

func commandWords(words []string) []string {
	for len(words) > 0 {
		w := words[0]
		switch {
		case isAssignment(w), shellKeywords[w]:
			words = words[1:]
		case wrapperWords[w]:
			words = words[1:]
			for len(words) > 0 && (strings.HasPrefix(words[0], "-") || isAssignment(words[0])) {
				words = words[1:]
			}
		case w == "timeout":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				words = words[1:]
			}
			if len(words) > 0 {
				words = words[1:]
			}
		default:
			return words
		}
	}
	return nil
}

func isAssignment(w string) bool {
	i := strings.IndexByte(w, '=')
	if i <= 0 {
		return false
	}
	for j := 0; j < i; j++ {
		c := w[j]
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || j > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func programName(word string) string {
	if i := strings.LastIndexAny(word, `/\`); i >= 0 {
		word = word[i+1:]
	}
	return strings.TrimSuffix(strings.ToLower(word), ".exe")
}

func splitSegments(line string, kind Kind) []segment {
	var segments []segment
	var cur segment
	var word strings.Builder
	inWord := false
	skipNext := false
	escape := byte('\\')
	if kind == KindPowerShell {
		escape = '`'
	}
	flushWord := func() {
		if !inWord {
			return
		}
		if skipNext {
			skipNext = false
		} else {
			cur.words = append(cur.words, word.String())
		}
		word.Reset()
		inWord = false
	}
	flushSegment := func(nextStdin bool) {
		flushWord()
		skipNext = false
		if len(cur.words) > 0 {
			segments = append(segments, cur)
		}
		cur = segment{stdinFrom: nextStdin}
	}
	isDigits := func(s string) bool {
		if s == "" {
			return false
		}
		for i := 0; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == escape && i+1 < len(line):
			i++
			word.WriteByte(line[i])
			inWord = true
		case c == '\'':
			inWord = true
			j := strings.IndexByte(line[i+1:], '\'')
			if j < 0 {
				word.WriteString(line[i+1:])
				i = len(line)
			} else {
				word.WriteString(line[i+1 : i+1+j])
				i += j + 1
			}
		case c == '"':
			inWord = true
			for i++; i < len(line) && line[i] != '"'; i++ {
				if line[i] == escape && i+1 < len(line) {
					i++
				}
				word.WriteByte(line[i])
			}
		case c == ' ' || c == '\t':
			flushWord()
		case c == '|':
			if i+1 < len(line) && line[i+1] == '|' {
				i++
				flushSegment(false)
				continue
			}
			if i+1 < len(line) && line[i+1] == '&' {
				i++
			}
			cur.stdoutTo = true
			flushSegment(true)
		case c == '&' && i+1 < len(line) && line[i+1] == '>':
			flushWord()
			cur.stdoutTo = true
			i++
			for i+1 < len(line) && line[i+1] == '>' {
				i++
			}
			skipNext = true
		case c == '&':
			if i+1 < len(line) && line[i+1] == '&' {
				i++
			}
			flushSegment(false)
		case c == '<' || c == '>':
			fd := -1
			if inWord && isDigits(word.String()) {
				fd = int(word.String()[0] - '0')
				if word.Len() > 1 {
					fd = 9
				}
				word.Reset()
				inWord = false
			} else {
				flushWord()
			}
			if c == '<' && i+1 < len(line) && line[i+1] == '(' {
				flushSegment(false)
				i++
				continue
			}
			op := string(c)
			for i+1 < len(line) && (line[i+1] == '<' || line[i+1] == '>') {
				i++
				op += string(line[i])
			}
			dup := false
			if i+1 < len(line) && line[i+1] == '&' {
				i++
				dup = true
				for i+1 < len(line) && (line[i+1] >= '0' && line[i+1] <= '9' || line[i+1] == '-') {
					i++
				}
			} else if i+1 < len(line) && line[i+1] == '|' && op == ">" {
				i++
			}
			if op[0] == '<' {
				if fd == -1 || fd == 0 {
					cur.stdinFrom = true
				}
			} else if !dup && (fd == -1 || fd == 1) {
				cur.stdoutTo = true
			}
			if !dup {
				skipNext = true
			}
		case c == ';' || c == '\n' || c == '\r' || c == '(' || c == ')' || c == '{' || c == '}':
			flushSegment(false)
		case c == '`' && kind != KindPowerShell:
			flushSegment(false)
		case c == '$' && i+1 < len(line) && line[i+1] == '(':
			flushSegment(false)
			i++
		default:
			word.WriteByte(c)
			inWord = true
		}
	}
	flushSegment(false)
	return segments
}
