package ai

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// CommandEntry records a single command observed by the AI session.
type CommandEntry struct {
	Command   string
	Output    string
	Timestamp time.Time
}

// Session tracks commands and context for the current AI session.
// It is NOT persisted between Synapse launches.
type Session struct {
	mu        sync.RWMutex
	commands  []CommandEntry
	startedAt time.Time
}

// NewSession creates a fresh session starting now.
func NewSession() *Session {
	return &Session{
		startedAt: time.Now(),
	}
}

// RecordCommand adds a command to the session history.
func (s *Session) RecordCommand(cmd string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.commands = append(s.commands, CommandEntry{
		Command:   cmd,
		Timestamp: time.Now(),
	})
}

// RecordCommandWithOutput adds a command and its output to the session.
func (s *Session) RecordCommandWithOutput(cmd, output string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.commands = append(s.commands, CommandEntry{
		Command:   cmd,
		Output:    output,
		Timestamp: time.Now(),
	})
}

// Summary returns a human-readable summary of the session's command history.
func (s *Session) Summary() string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if len(s.commands) == 0 {
		return "No commands have been run during this AI session."
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Session started at %s. Commands run:\n",
		s.startedAt.Format("15:04:05")))
	for i, entry := range s.commands {
		b.WriteString(fmt.Sprintf("  %d. [%s] %s\n",
			i+1,
			entry.Timestamp.Format("15:04:05"),
			entry.Command,
		))
	}
	return b.String()
}

// RecentContext returns the last N commands as a context string for the AI.
func (s *Session) RecentContext(n int) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cmds := s.commands
	if len(cmds) > n {
		cmds = cmds[len(cmds)-n:]
	}

	parts := make([]string, len(cmds))
	for i, entry := range cmds {
		parts[i] = fmt.Sprintf("[%s] $ %s", entry.Timestamp.Format("15:04:05"), entry.Command)
		if entry.Output != "" {
			parts[i] += fmt.Sprintf("\n  → %s", truncate(entry.Output, 200))
		}
	}
	return strings.Join(parts, "\n")
}

// CommandCount returns the total number of commands recorded.
func (s *Session) CommandCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.commands)
}

// truncate trims a string to maxLen characters.
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "…"
}
