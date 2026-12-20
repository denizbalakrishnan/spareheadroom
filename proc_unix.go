//go:build !windows

// Run on macOS 26 on Apple Silicon. Not yet run on Linux.

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// detach makes a child process outlive this command by giving it its own session.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// procInfo returns a process's program name and resident memory.
// ok is false when no such process runs. One that has ended is still listed,
// in state Z, until its parent waits for it, which start does not do and
// nothing does in some containers.
func procInfo(pid int) (name string, rssKB int, ok bool) {
	out, err := exec.Command("ps", "-o", "rss=,stat=,comm=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return "", 0, false
	}
	fields := strings.Fields(string(out))
	if len(fields) < 3 || strings.HasPrefix(fields[1], "Z") {
		return "", 0, false
	}
	rssKB, _ = strconv.Atoi(fields[0])
	return strings.Join(fields[2:], " "), rssKB, true
}

// listPrograms names every program running on this machine, as machineHeld
// names them, or nothing if ps cannot be run.
func listPrograms() []string {
	out, err := exec.Command("ps", "-axo", "comm=").Output()
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		if name := macProgram(strings.TrimSpace(line)); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// requestClose asks an application to quit, as its own Quit menu item does.
// The application may ask about unsaved work, or stay.
func requestClose(name string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("spareheadroom cannot ask a program to close on %s", runtime.GOOS)
	}
	if err := closeRefused(name, true); err != nil {
		return err
	}
	// macOS may first ask whether spareheadroom may control the application, in a
	// window nobody may be there to answer.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	argv := closeCommand(name)
	return exec.CommandContext(ctx, argv[0], argv[1:]...).Run()
}

// keepAwake asks the system not to sleep until this process ends. It changes
// no setting: the helper it starts holds the request and ends with this process.
func keepAwake() error {
	pid := strconv.Itoa(os.Getpid())
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		// -i: no idle sleep; -s: no system sleep, which macOS honours only on mains power.
		cmd = exec.Command("caffeinate", "-i", "-s", "-w", pid)
	case "linux":
		if _, err := exec.LookPath("systemd-inhibit"); err != nil {
			return errors.New("systemd-inhibit was not found")
		}
		cmd = exec.Command("systemd-inhibit", "--what=sleep:idle", "--who=spareheadroom", "--why=lending this machine",
			"tail", "--pid="+pid, "-f", "/dev/null")
	default:
		return fmt.Errorf("spareheadroom cannot ask %s to stay awake", runtime.GOOS)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	// The helper runs as long as this process does, so one that ends at once
	// was refused, as systemd-inhibit is in a session without the right.
	select {
	case err := <-ended:
		why := strings.TrimSpace(out.String())
		if why == "" && err != nil {
			why = err.Error()
		}
		return fmt.Errorf("%s ended at once: %s", cmd.Args[0], why)
	case <-time.After(time.Second):
		return nil
	}
}
