package config

import "testing"

func TestRoundUpGB(t *testing.T) {
	cases := map[uint64]uint64{
		0:                      0,
		16 << 30:               16,
		16_400_000_000:         16,
		15_600_000_000:         15,
		(15 << 30) + (1 << 29): 16,
		7_900_000_000:          8,
	}
	for in, want := range cases {
		if got := roundUpGB(in); got != want {
			t.Errorf("roundUpGB(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestDetectRAMGB(t *testing.T) {
	if got := DetectRAMGB(); got == 0 || got > 4096 {
		t.Fatalf("DetectRAMGB() = %d", got)
	}
}
