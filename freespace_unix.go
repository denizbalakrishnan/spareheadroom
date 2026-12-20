//go:build darwin || linux

package main

import "syscall"

// freeSpace is the room on dir's disk that a user without special rights may
// fill: statfs's available blocks, not its free ones, which include a reserve.
func freeSpace(dir string) (uint64, bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return 0, false
	}
	return uint64(st.Bavail) * uint64(st.Bsize), true
}
