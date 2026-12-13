//go:build windows

package main

import (
	"encoding/csv"
	"errors"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// detach makes a child process outlive this command: its own process group
// and no console window.
func detach(cmd *exec.Cmd) {
	const createNewProcessGroup, createNoWindow = 0x00000200, 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup | createNoWindow}
}

// procInfo returns a process's program name and resident memory.
// ok is false when no such process exists.
func procInfo(pid int) (name string, rssKB int, ok bool) {
	out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/FO", "CSV", "/NH").Output()
	if err != nil {
		return "", 0, false
	}
	rec, err := csv.NewReader(strings.NewReader(strings.TrimSpace(string(out)))).Read()
	if err != nil || len(rec) < 5 {
		return "", 0, false // tasklist prints a plain "no tasks" sentence when the PID is gone
	}
	// Memory looks like "1,234,567 K"; the separator depends on the system language.
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, rec[4])
	rssKB, _ = strconv.Atoi(digits)
	return rec[0], rssKB, true
}

// listPrograms names every program running on this PC, or nothing if
// tasklist cannot be run.
func listPrograms() []string {
	out, err := exec.Command("tasklist", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return nil
	}
	var names []string
	for _, name := range parseTasklist(out) {
		names = append(names, name)
	}
	return names
}

// requestClose sends every window of a program what a click on its X sends.
// Without /F, taskkill ends nothing itself: the program may ask about unsaved
// work, or stay. No shell reads the name.
func requestClose(name string) error {
	if err := closeRefused(name, false); err != nil {
		return err
	}
	return exec.Command("taskkill", "/IM", trimExe(name)+".exe").Run()
}

// keepAwake asks Windows not to sleep while this process runs. It changes no
// setting: the request belongs to the thread that makes it, so that thread is
// kept for the life of the process.
func keepAwake() error {
	const esContinuous, esSystemRequired = 0x80000000, 0x00000001
	set := syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")
	if err := set.Find(); err != nil {
		return err
	}
	done := make(chan uintptr)
	go func() {
		runtime.LockOSThread()
		prev, _, _ := set.Call(esContinuous | esSystemRequired)
		done <- prev
		select {}
	}()
	if <-done == 0 {
		return errors.New("Windows refused the request")
	}
	return nil
}
