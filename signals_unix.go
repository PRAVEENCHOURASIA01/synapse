//go:build !windows

package main

import (
	"os/signal"
	"syscall"
)

func ignoreStopSignal() {
	signal.Ignore(syscall.SIGTSTP)
}
