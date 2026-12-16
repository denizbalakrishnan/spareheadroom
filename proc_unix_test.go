//go:build !windows

package main

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

// A child that has ended stays listed until its parent waits for it, as a
// llama-server that fails while start loads the model does. It is not running.
func TestAliveEndedChild(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	p := Proc{Name: thisProgram(), PID: cmd.Process.Pid}
	for deadline := time.Now().Add(20 * time.Second); alive(p); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a child that has ended still counts as running")
		}
	}
}
