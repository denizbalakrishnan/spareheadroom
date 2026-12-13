//go:build !windows

package main

// A Mac's graphics memory is its RAM, which machineHeld reads with ps. On
// Linux llmpool does not yet say what holds a graphics card's memory.

func readGPUHeld() ([]Held, string, bool) { return nil, "", false }

func readGPUInUse(adapter string) (int, bool) { return 0, false }
