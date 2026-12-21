//go:build !darwin && !linux && !windows

package config

func totalRAMBytes() uint64 {
	return 0
}
