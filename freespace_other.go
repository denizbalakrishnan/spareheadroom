//go:build !windows && !darwin && !linux

package main

// Other systems name statfs's fields differently, so the check is skipped there.
func freeSpace(string) (uint64, bool) { return 0, false }
