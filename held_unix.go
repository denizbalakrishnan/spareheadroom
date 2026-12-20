//go:build !windows

package main

import (
	"os"
	"os/exec"
)

// A Mac's graphics memory is its RAM, which machineHeld reads with ps. On
// Linux spareheadroom does not yet say what holds a graphics card's memory.

func readGPUHeld() ([]Held, string, bool) { return nil, "", false }

func readGPUInUse(adapter string) (int, bool) { return 0, false }

// readRunsIn reads every process once with ps. A process whose parent ends is
// given to another, so a parent's id here is never one given again.
func readRunsIn() []string {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,comm=").Output()
	if err != nil {
		return nil
	}
	return chainFrom(os.Getpid(), parsePS(string(out)), nil)
}
