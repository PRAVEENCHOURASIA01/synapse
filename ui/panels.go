package ui

// panels.go — panel types are kept for future PTY-based split panel support.
// The active implementation uses viewport-based layout in app.go directly.
// This file is intentionally minimal for the MVP.

// PanelKind identifies what a panel contains.
type PanelKind int

const (
	PanelTerminal PanelKind = iota
	PanelAI
)
