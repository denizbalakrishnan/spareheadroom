package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestParseMemory(t *testing.T) {
	// The last lines of `memory_pressure`, and `sysctl -n hw.memsize vm.swapusage`, on a 16 GB Mac.
	pressure := "Pages free: 555748\nSystem-wide memory free percentage: 74%\n"
	swap := "total = 2048.00M  used = 1024.50M  free = 1023.50M  (encrypted)\n"
	got, ok := parseMemory(pressure, "17179869184\n", swap)
	if want := (Memory{AvailMiB: 12124, SwapMiB: 1024}); !ok || got != want {
		t.Errorf("parseMemory = %+v, %v; want %+v", got, ok, want)
	}
	if _, ok := parseMemory("no percentage here", "17179869184", swap); ok {
		t.Error("output without a free percentage should not be read as memory")
	}
}

func TestMetalMargin(t *testing.T) {
	// Metal reported 12123 MiB free in every case; what differs is the Mac's real free memory.
	for avail, want := range map[int]int{
		14400: 1024,  // freshly started: everything above the floor can be lent
		12124: 2815,  // ordinary use: close to the fixed 3 GB that suited it
		8192:  6747,  // busy: most of Metal's figure is not really there
		2000:  12939, // nearly full: more kept back than Metal offers, so nothing is lent
	} {
		if got := metalMargin(12123, avail); got != want {
			t.Errorf("metalMargin(12123, %d) = %d; want %d", avail, got, want)
		}
	}
}

func TestMemoryProbe(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	go answerProbes(conn, "{}", nil, func() (Memory, bool) { return Memory{AvailMiB: 9000, SwapMiB: 12}, true }, noHeld)

	got, ok := askMemory(conn.LocalAddr().String(), time.Second)
	if want := (Memory{AvailMiB: 9000, SwapMiB: 12}); !ok || got != want {
		t.Errorf("askMemory = %+v, %v; want %+v", got, ok, want)
	}
}

func TestUseMemory(t *testing.T) {
	memPoll = time.Millisecond
	defer func() { memPoll = time.Second }()

	devs := []Device{
		{ID: "CUDA0", Label: "CUDA0", FreeMiB: 3296},
		{ID: "RPC0", Label: "mac/MTL0", FreeMiB: 12123},
		{ID: "RPC1", Label: "old/MTL0", FreeMiB: 12123},
	}
	workers := []Worker{{Name: "mac", Addr: "10.0.0.5:50052"}, {Name: "old", Addr: "10.0.0.6:50052"}}

	// The Mac is still handing back memory from a pool that was just stopped:
	// the reading rises, then holds. The second worker does not answer.
	readings := []int{4000, 9000, 12124, 12124}
	read := func(addr string) (Memory, bool) {
		if addr != "10.0.0.5:50052" {
			return Memory{}, false
		}
		avail := readings[0]
		if len(readings) > 1 {
			readings = readings[1:]
		}
		return Memory{AvailMiB: avail, SwapMiB: 6000}, true
	}

	cfg := &Config{Workers: workers}
	notes := cfg.useMemory(context.Background(), devs, read)
	if got := cfg.margin("mac/MTL0"); got != 2815 {
		t.Errorf("margin for the Mac = %d; want 2815, from the settled reading", got)
	}
	if got := cfg.margin("old/MTL0"); got != metalMarginMiB {
		t.Errorf("margin for a worker that does not answer = %d; want the fixed %d", got, metalMarginMiB)
	}
	if got := cfg.margin("CUDA0"); got != defaultMarginMiB {
		t.Errorf("margin for a graphics card = %d; want %d", got, defaultMarginMiB)
	}
	if len(notes) != 2 || !strings.Contains(notes[1], "swap") {
		t.Errorf("notes = %q; want the memory line and the swap warning", notes)
	}

	// A margin the config sets is kept, and the machine is still watched.
	set := &Config{Workers: workers, MarginMiB: map[string]int{"mac/MTL0": 2048}}
	readings = []int{12124}
	set.useMemory(context.Background(), devs, read)
	if got := set.margin("mac/MTL0"); got != 2048 || len(set.guards) != 1 {
		t.Errorf("configured margin = %d with %d guards; want 2048 and 1", got, len(set.guards))
	}
}

func TestWaitForMemory(t *testing.T) {
	memPoll = time.Millisecond
	defer func() { memPoll = time.Second }()

	// The fitter's test allocation is released over the next two readings.
	readings := []int{3000, 8000, 11800}
	asked := 0
	g := &memGuard{name: "mac", base: 12124, read: func() (Memory, bool) {
		asked++
		return Memory{AvailMiB: readings[min(asked, len(readings))-1]}, true
	}}
	cfg := &Config{guards: []*memGuard{g}}
	if err := cfg.waitForMemory(context.Background()); err != nil || asked != 3 {
		t.Errorf("waitForMemory = %v after %d readings; want nil after 3", err, asked)
	}

	stuck := &Config{guards: []*memGuard{{name: "mac", base: 12124, read: func() (Memory, bool) { return Memory{AvailMiB: 3000}, true }}}}
	if err := stuck.waitForMemory(context.Background()); err == nil || !strings.Contains(err.Error(), "Nothing was loaded") {
		t.Errorf("waitForMemory with memory never released = %v; want a refusal", err)
	}

	// Ctrl+C ends the wait at once, and the settling before it.
	memPoll = time.Hour
	rising := 1000
	g = &memGuard{name: "mac", read: func() (Memory, bool) { rising += 1000; return Memory{AvailMiB: rising}, true }}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, ok := g.settle(ctx); ok {
		t.Error("settle after Ctrl+C reports a reading; want it to give up")
	}
	ctx, cancel = context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	if err := stuck.waitForMemory(ctx); err != context.Canceled {
		t.Errorf("waitForMemory after Ctrl+C = %v; want %v", err, context.Canceled)
	}
}
