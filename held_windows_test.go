//go:build windows

package main

import (
	"os"
	"strings"
	"testing"
)

// TestRealHeld reads this PC's own counters, and only reads: it runs with
// LLMPOOL_REAL=1 and logs what it found, for a person to judge.
func TestRealHeld(t *testing.T) {
	if os.Getenv("LLMPOOL_REAL") != "1" {
		t.Skip("set LLMPOOL_REAL=1 to read this PC's graphics memory")
	}
	procs, ok := readCounters(`\GPU Process Memory(*)\Dedicated Usage`)
	t.Logf("process counters: ok=%v, %d instances", ok, len(procs))
	adapters, ok := readCounters(`\GPU Adapter Memory(*)\Dedicated Usage`)
	t.Logf("adapter counters: ok=%v, %d instances", ok, len(adapters))
	for _, c := range adapters {
		t.Logf("  adapter %s: %d MiB dedicated in use", c.instance, c.value>>20)
	}
	held, adapter, ok := gpuHeld()
	inUse, inOK := gpuInUse(adapter)
	t.Logf("chosen adapter %q (ok=%v): %d MiB in use (ok=%v), %d programs on it", adapter, ok, inUse, inOK, len(held))
	shown, ok := localHeld()
	t.Logf("worker start report (ok=%v):\n%s", ok, strings.Join(workerHeld(shown, false, true), "\n"))
}
