package app

import (
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"unicode"
)

func set(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

var (
	// First words that are also programs, but are followed by one of these in a
	// request: "find the", "make a", "kill all".
	verbs = set(`find make sort kill open set move copy cut split test install convert compress
		time head watch look start stop run search get put join print write read help type clear
		play pause go change convert compare merge download zip unzip file nice host history fix which who what when say`)
	afterVerb = set(`the a an all my every each this that these those me some any everything anything
		what which how is are was were do does did can should process processes files folders app apps program out up
		biggest largest smallest newest oldest big large small old new duplicate empty unused`)

	// First words that start a request and are not programs people type.
	starters = set(`please what what's whats why how how's can could would should is are does do did am
		show list tell give summarize summarise explain delete remove create count check i i'd i'm i've
		let's lets when who's hello hi hey thanks thank where's describe translate rename organize organise`)

	// Single words that are a greeting, not a mistyped program.
	greetings = set("hello hi hey thanks yo hola namaste")

	// Small words that sentences have and commands do not.
	glue = set(`the to in my all is of from with for than and this that these into what which by a an are it on
		using me how why when please every more bigger smaller older newer there`)

	// Programs whose arguments are themselves ordinary text.
	textPrograms = set("echo printf say wall banner figlet toilet cowsay logger notify-send write lolcat osascript print git gh for")

	builtins = set(`. : [ [[ alias bg bind break builtin case cd command compgen continue declare dirs disown do done
		echo elif else enable esac eval exec exit export false fc fg fi for function getopts hash help history if jobs
		kill let local logout popd printf pushd pwd read readonly return select set shift shopt source suspend test
		then time times trap true type typeset ulimit umask unalias unset until wait while { } ! noglob rehash setopt
		unsetopt autoload bindkey print whence where which functions abbr string math begin end and or not`)

	powershell = set(`ls dir cd cat gc gci sl cls clear echo write copy cp move mv del erase rm rmdir md mkdir ni pwd
		popd pushd kill ps sort select where foreach iwr irm curl wget start sleep history man help type set sv gv ft
		fl measure tee diff compare ii ren exit gi gp sls if for while switch function param try return throw`)

	word       = regexp.MustCompile(`^[a-z]+('[a-z]+)?[,.!?:;]*$`)
	shellSigns = regexp.MustCompile("[|;<>$`={}\\\\]|&&")
)

// isEnglish decides whether a line is a request for the AI or a command.
// knows reports whether a word is an alias or function in the user's shell.
func isEnglish(line string, knows func(string) bool) bool {
	words := strings.Fields(strings.ToLower(line))
	if len(words) == 0 {
		return false
	}
	first := strings.TrimRight(words[0], ",.!?:")
	if len(words) == 1 {
		return greetings[first] && !runnable(first, knows)
	}
	if !isASCII(first) {
		return !runnable(first, knows) // a language other than English
	}
	if !word.MatchString(words[0]) {
		return false // ./script, ls-files, FOO=bar, 7z
	}
	if verbs[first] && afterVerb[words[1]] {
		return true
	}
	if shellSigns.MatchString(line) && !starters[first] {
		return false
	}
	known := runnable(first, knows)
	if !known {
		// Not a program. A flag means it was meant as one, though.
		for _, w := range words[1:] {
			if len(w) > 1 && w[0] == '-' && !unicode.IsDigit(rune(w[1])) {
				return false
			}
		}
		return true
	}
	if textPrograms[first] {
		return false
	}
	// A real program's name. It is a request only if the rest reads like one.
	if first == "install" && len(words) < 4 && !strings.ContainsAny(line, "-/.") {
		return true
	}
	small := 0
	for _, w := range words[1:] {
		if strings.HasPrefix(w, "-") || strings.ContainsAny(w, `/*"`) {
			return false
		}
		if glue[strings.TrimRight(w, ",.!?")] {
			small++
		}
	}
	return small >= 2 || small == 1 && len(words) >= 4
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

var lookPath = exec.LookPath

func runnable(name string, knows func(string) bool) bool {
	if knows != nil && knows(name) {
		return true
	}
	if runtime.GOOS == "windows" {
		if powershell[name] {
			return true
		}
	} else if builtins[name] {
		return true
	}
	_, err := lookPath(name)
	return err == nil
}
