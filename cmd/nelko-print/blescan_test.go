package main

import (
	"testing"
	"time"
)

// The ring must keep moving (no stall) and never reach full before the
// scan ends, however long the scan takes.
func TestScanProgressSmooth(t *testing.T) {
	prev := -1.0
	for ms := 0; ms <= 20000; ms += 16 {
		v := scanProgressAt(time.Duration(ms) * time.Millisecond)
		if v <= prev {
			t.Fatalf("progress stalled at %dms: %f <= %f", ms, v, prev)
		}
		if v >= 1 {
			t.Fatalf("progress reached full at %dms", ms)
		}
		prev = v
	}
	// At the expected end the ring should already be mostly full.
	if v := scanProgressAt(bleScanExpected); v < 0.85 {
		t.Errorf("progress at expected end = %f, want >= 0.85", v)
	}
}
