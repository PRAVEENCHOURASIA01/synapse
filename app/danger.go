package app

import (
	"regexp"
	"strings"
)

type risk struct {
	pattern *regexp.Regexp
	warning string
}

// A command word counts only where a command can start.
const starts = `(?i)(?:^|[\s;|&(){}'"` + "`" + `/\\])`

var risks = []risk{
	{regexp.MustCompile(starts + `(?:mkfs\S*|wipefs|clear-disk|format-volume|fdisk|diskutil\s+(?:erase\w*|partitiondisk|zerodisk))(?:\s|$)|of=/dev/`), "This erases a disk."},
	{regexp.MustCompile(starts + `(?:rm|rmdir|unlink|shred|srm|truncate|remove-item|ri|del|erase|rd|clear-content)(?:\s|$)|\s--?delete\b|` + starts + `git\s+clean\b`), "This deletes files. They do not go to the Trash."},
	{regexp.MustCompile(`(?i)git\s+(?:reset\s+--hard|push\s+.*(?:--force|-f\b)|checkout\s+(?:--\s|\.)|restore\s)`), "This throws away work saved in git or in your files."},
	{regexp.MustCompile(starts + `(?:shutdown|reboot|halt|restart-computer|stop-computer)(?:\s|$)`), "This turns off or restarts your computer."},
	{regexp.MustCompile(`(?i)\b(?:curl|wget|iwr|irm)\b[^;&]*\|\s*(?:sudo\s+)?(?:sh|bash|zsh|python\S*|iex)\b`), "This runs a program straight from the internet."},
	{regexp.MustCompile(starts + `(?:sudo|doas)(?:\s|$)`), "This runs with full control of your computer."},
	{regexp.MustCompile(starts + `(?:kill|pkill|killall|stop-process|taskkill)(?:\s|$)`), "This closes running programs. Unsaved work in them is lost."},
	{regexp.MustCompile(starts + `(?:chmod|chown|chgrp)\s+(?:-\S*R|--recursive)`), "This changes who can open a whole folder of files."},
	{regexp.MustCompile(starts + `dd\s`), "This writes raw data and can overwrite files or disks."},
	{overwrite, "This replaces what is in a file."},
}

var overwrite = regexp.MustCompile(`(?:^|[^>0-9&=-])>\s*[^>&=\s]`)

// danger explains what could go wrong with a command, or returns "".
func danger(command string) string {
	command = strings.NewReplacer("2>/dev/null", "", "> /dev/null", "", ">/dev/null", "").Replace(command)
	for _, r := range risks {
		if r.pattern.MatchString(command) {
			return r.warning
		}
	}
	return ""
}
