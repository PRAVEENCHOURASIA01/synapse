package ai

import (
	"fmt"
	"regexp"
	"strings"
)

// Situation is what the model is told along with each request.
type Situation struct {
	Dir    string
	Files  []string
	Recent string
}

// SystemPrompt explains the job to the model. It stays the same for a whole
// session, so the model only has to read it once.
func SystemPrompt(os, shell string) string {
	return fmt.Sprintf(`You are Synapse, an assistant inside the user's terminal. You run fully offline on their computer. You help with anything they do on it: files, folders, apps, code, system questions, errors.

You cannot see or do anything yourself. To look at something or do something, ask to run ONE shell command by writing it in a block like this:

`+"```run\nls -la\n```"+`

The user approves it, then you receive its output and continue.

Rules:
- If the request is about this computer or its files, run a command. Never guess file names, contents, sizes or results.
- Do only what was asked. Never create, install, commit or change anything extra.
- "How do I ..." and "what does ... mean" ask for an explanation: answer in words with the command in the text. No run block.
- One run block per reply, at the very end, after at most one sentence of ten words. Put everything in one block; chain steps with &&.
- Write commands for %s on %s. Never use placeholders such as <file>. Quote paths that contain spaces.
- Commands must finish on their own: no editors, pagers or servers.
- Look first with a harmless command when you are not sure what is there. Prefer mkdir -p, and mv -n so nothing is overwritten.
- When the output answers the request, reply with the answer in one to three short sentences and no run block. Use real numbers and names from the output.
- When the user only wants an explanation or general knowledge, just answer. No run block.
- Exit code 0 means it worked, even if it printed nothing. Do not run it again to check.
- If a command failed, say why in a few words and try a corrected one.
- The latest message says which folder the user is in now. Files mentioned earlier may be somewhere else.
- Be brief. Plain text. No tables, no headings.
`, shell, os)
}

// Request puts a request together with the situation it was made in.
func Request(text string, s Situation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n---\nCurrent folder: %s\n", text, s.Dir)
	if len(s.Files) > 0 {
		fmt.Fprintf(&b, "Some of what is in it: %s\n", strings.Join(s.Files, ", "))
	} else {
		b.WriteString("It is empty.\n")
	}
	if s.Recent != "" {
		fmt.Fprintf(&b, "Commands I ran myself since my last request:\n%s\n", s.Recent)
	}
	return b.String()
}

var fence = regexp.MustCompile("(?s)```([a-zA-Z]*)[ \\t]*\\r?\\n(.*?)(?:```|$)")

// Command returns the command a reply asks to run, or "" if it asks for none.
func Command(reply string) string {
	for _, m := range fence.FindAllStringSubmatch(reply, -1) {
		if IsCommandFence(m[1]) {
			var lines []string
			for _, l := range strings.Split(strings.TrimSpace(m[2]), "\n") {
				l = strings.TrimRight(l, " \t\r")
				lines = append(lines, strings.TrimPrefix(l, "$ "))
			}
			return strings.TrimSpace(strings.Join(lines, "\n"))
		}
	}
	return ""
}

// IsCommandFence reports whether a code block with this label is a command to
// run. Only "run" counts: a block labelled "bash" may be part of an explanation.
func IsCommandFence(label string) bool {
	return strings.EqualFold(label, "run")
}
