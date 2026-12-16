//go:build windows

package main

import (
	"os"
	"path/filepath"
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

// The chain starts at this test program and goes on to `go test`, which
// started it. It only reads.
func TestReadRunsIn(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	chain := readRunsIn()
	if len(chain) < 2 || !strings.EqualFold(chain[0], filepath.Base(self)) {
		t.Errorf("readRunsIn = %q; want %s first, then what started it", chain, filepath.Base(self))
	}
}
