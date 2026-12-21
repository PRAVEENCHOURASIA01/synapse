package ui

import (
	"os/exec"
	"strings"

	"github.com/synapse-terminal/synapse/terminal"
)

var englishPhrases = toSet(
	"show me", "find all", "find the", "find my", "find every", "find out",
	"move all", "move the", "move my", "copy all", "copy the", "copy my",
	"delete all", "delete the", "delete my", "remove all", "list all", "list the", "list my",
	"create a", "create an", "rename all", "rename the", "compress all", "compress the",
	"shift all", "sort all", "sort the", "make a", "make an", "make me", "open the", "open my",
	"how many", "how much", "how do", "can you", "could you", "where is", "where are",
	"help me", "tell me", "give me", "i want", "i need", "what is", "what are",
)

var englishStarts = toSet(
	"please", "what", "what's", "whats", "why", "how", "how's", "can", "could", "would", "should",
	"is", "are", "does", "show", "list", "tell", "give", "summarize", "summarise", "explain",
	"delete", "remove", "create", "count", "check", "transfer", "i", "i'd", "i'm", "i've", "let's", "lets",
)

var englishObjects = toSet(
	"the", "a", "an", "all", "every", "each", "my", "this", "that", "these", "those", "any", "some",
	"everything", "anything", "files", "file", "folders", "folder", "directories", "directory",
	"processes", "process", "lines", "images", "photos", "pictures", "videos", "documents", "downloads",
	"big", "large", "small", "old", "new", "biggest", "largest", "smallest", "oldest", "newest",
	"recent", "hidden", "empty", "duplicate", "duplicates",
)

var textCommands = toSet(
	"say", "wall", "banner", "figlet", "toilet", "cowsay", "cowthink", "notify-send", "logger",
	"espeak", "spd-say", "write", "osascript", "lolcat",
)

var shellBuiltins = toSet(
	".", ":", "[", "[[", "alias", "bg", "bind", "break", "builtin", "caller", "cd", "command", "compgen",
	"complete", "continue", "declare", "dirs", "disown", "echo", "enable", "eval", "exec", "exit", "export",
	"false", "fc", "fg", "getopts", "hash", "help", "history", "jobs", "kill", "let", "local", "logout",
	"mapfile", "popd", "printf", "pushd", "pwd", "read", "readarray", "readonly", "return", "set", "shift",
	"shopt", "source", "suspend", "test", "times", "trap", "true", "type", "typeset", "ulimit", "umask",
	"unalias", "unset", "wait", "if", "then", "else", "elif", "fi", "for", "while", "until", "do", "done",
	"case", "esac", "select", "function", "time", "{", "}", "(", "!", "noglob", "nocorrect", "rehash",
	"setopt", "unsetopt", "autoload", "bindkey", "print", "whence", "where", "which", "functions",
	"emulate", "zmodload", "abbr", "string", "math", "contains", "status", "begin", "end", "and", "or",
	"not", "funced", "funcsave", "nextd", "prevd", "dirh", "cdh",
)

var powerShellAliases = toSet(
	"ls", "dir", "cd", "chdir", "cat", "gc", "gci", "sl", "cls", "clear", "echo", "write", "copy", "cp",
	"cpi", "move", "mv", "mi", "del", "erase", "rm", "ri", "rmdir", "rd", "md", "mkdir", "ni", "pwd", "gl",
	"popd", "pushd", "kill", "ps", "gps", "sort", "select", "where", "foreach", "iex", "iwr", "irm", "curl",
	"wget", "start", "saps", "sleep", "h", "history", "r", "man", "help", "type", "set", "sv", "gv", "ft",
	"fl", "gm", "measure", "tee", "diff", "compare", "sc", "ac", "ii", "gal", "ren", "rni", "spps", "exit",
	"gcm", "gi", "gp", "sp", "sls", "ogv", "if", "for", "while", "switch", "function", "param", "try",
	"return", "break", "continue", "throw", "%", "?", ".", "&",
)

func toSet(words ...string) map[string]bool {
	set := make(map[string]bool, len(words))
	for _, w := range words {
		set[w] = true
	}
	return set
}

func looksLikeNaturalLanguage(line string, kind terminal.Kind) bool {
	words := strings.Fields(strings.ToLower(line))
	if len(words) < 2 {
		return false
	}
	if englishPhrases[words[0]+" "+words[1]] {
		return true
	}
	if strings.ContainsAny(line, "|;&<>$`=") {
		return false
	}
	first := strings.TrimRight(words[0], ",.!?:")
	if isShellWord(first, kind) {
		return false
	}
	if englishStarts[first] {
		return true
	}
	if len(words) < 3 {
		return false
	}
	if englishObjects[words[1]] && !textCommands[first] && !hasArgumentLikeWord(words[1:]) {
		return true
	}
	_, err := exec.LookPath(first)
	return err != nil
}

func hasArgumentLikeWord(words []string) bool {
	for _, w := range words {
		if strings.HasPrefix(w, "-") || strings.ContainsAny(w, "/\\.*?~=:'\"@#%+,[]{}()") {
			return true
		}
	}
	return false
}

func isShellWord(word string, kind terminal.Kind) bool {
	if word == "" || strings.ContainsAny(word, "/\\~$") || strings.HasPrefix(word, ".") || strings.HasPrefix(word, "-") {
		return true
	}
	if kind == terminal.KindPowerShell {
		return powerShellAliases[word] || strings.Contains(word, "-")
	}
	return shellBuiltins[word]
}

const deleteWarning = "  Careful: this command deletes or overwrites files, and that cannot be undone. Check exactly what it will remove before you type y."

var deletingPrograms = toSet(
	"rm", "rmdir", "unlink", "shred", "srm", "dd", "truncate", "wipefs", "remove-item", "ri", "del", "erase",
	"rd", "clear-content", "clc", "clear-disk", "format-volume",
)

func deletesFiles(command string) bool {
	fields := strings.FieldsFunc(strings.ToLower(command), func(r rune) bool {
		return r == ' ' || r == '\t' || r == '|' || r == ';' || r == '&' || r == '(' || r == ')' || r == '{' || r == '}' || r == '\'' || r == '"' || r == '`'
	})
	for i, f := range fields {
		name := f
		if j := strings.LastIndexAny(name, "/\\"); j >= 0 {
			name = name[j+1:]
		}
		name = strings.TrimSuffix(name, ".exe")
		switch {
		case deletingPrograms[name], strings.HasPrefix(name, "mkfs"):
			return true
		case name == "-delete" || name == "--delete":
			return true
		case name == "git" && i+1 < len(fields) && (fields[i+1] == "clean" || fields[i+1] == "reset" && strings.Contains(command, "--hard")):
			return true
		}
	}
	return false
}
