//go:build !windows

// Run on macOS 26 on Apple Silicon. Not yet run on Linux.

package main

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// detach makes a child process outlive this command by giving it its own session.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// procInfo returns a process's program name and resident memory.
// ok is false when no such process exists.
func procInfo(pid int) (name string, rssKB int, ok bool) {
	out, err := exec.Command("ps", "-o", "rss=,comm=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return "", 0, false
	}
	fields := strings.Fields(string(out))
	if len(fields) < 2 {
		return "", 0, false
	}
	rssKB, _ = strconv.Atoi(fields[0])
	return strings.Join(fields[1:], " "), rssKB, true
}
