package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Memory is what a Mac can really spare. A graphics card reports its own free
// memory truthfully. A Mac's graphics memory is its RAM, and Metal reports
// about three quarters of that RAM as free whatever else is running, so
// spareheadroom asks the machine itself.
type Memory struct {
	AvailMiB int `json:"avail_mib"` // RAM macOS counts as free or quickly freed
	SwapMiB  int `json:"swap_mib"`  // swap in use
}

const (
	memProbe = "sphr mem?"
	// Left for macOS and the owner's programs once the pool is loaded. With
	// about 2 GB free the test MacBook stayed responsive; with 1 GB it slowed the
	// whole pool, and after hours near zero it froze and restarted itself.
	metalReserveMiB = 2048
	// What a loaded pool takes beyond the fitter's count: drafting's saved state
	// and the worker itself. Measured on llama.cpp b12774; b12503 took 1.2 GB.
	metalUncountedMiB = 768
	// Kept back from Metal's own figure however much RAM is free.
	metalFloorMiB = 1024
	// A Mac using this much swap before the pool loads is already short of memory.
	swapWarnMiB = 4096
)

var (
	freePercent = regexp.MustCompile(`free percentage: (\d+)%`)
	swapUsed    = regexp.MustCompile(`used = ([\d.]+)M`)
	// memPoll is how often a watched Mac is asked again; tests shorten it.
	memPoll = time.Second
)

// memCacheFor is how long a Mac worker keeps its memory reading for the next
// question: each reading starts three programs, and the host asks about once
// a second, so its answer is never much older than that.
const memCacheFor = time.Second

// readMemory reads this machine's memory, or asks the worker at workerAddr.
func readMemory(workerAddr string) (Memory, bool) {
	if workerAddr == "" {
		return localMemory()
	}
	host, _, err := net.SplitHostPort(workerAddr)
	if err != nil {
		return Memory{}, false
	}
	return askMemory(net.JoinHostPort(host, strconv.Itoa(discoveryPort)), 1500*time.Millisecond)
}

// localMemory reads this machine's memory. ok is false anywhere but on a Mac.
func localMemory() (Memory, bool) {
	if runtime.GOOS != "darwin" {
		return Memory{}, false
	}
	pressure, err1 := exec.Command("memory_pressure").Output()
	size, err2 := exec.Command("sysctl", "-n", "hw.memsize").Output()
	swap, _ := exec.Command("sysctl", "-n", "vm.swapusage").Output()
	if err1 != nil || err2 != nil {
		return Memory{}, false
	}
	return parseMemory(string(pressure), string(size), string(swap))
}

func parseMemory(pressure, memsize, swap string) (Memory, bool) {
	m := freePercent.FindStringSubmatch(pressure)
	total, err := strconv.ParseInt(strings.TrimSpace(memsize), 10, 64)
	if m == nil || err != nil {
		return Memory{}, false
	}
	pct, _ := strconv.Atoi(m[1])
	mem := Memory{AvailMiB: int(total>>20) * pct / 100}
	if s := swapUsed.FindStringSubmatch(swap); s != nil {
		used, _ := strconv.ParseFloat(s[1], 64)
		mem.SwapMiB = int(used)
	}
	return mem, true
}

// askMemory asks the spareheadroom worker answering at addr for its memory. ok is
// false if nothing answers: an older worker, a firewall, or a machine that is
// not a Mac.
func askMemory(addr string, wait time.Duration) (Memory, bool) {
	conn, err := net.Dial("udp4", addr)
	if err != nil {
		return Memory{}, false
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(wait))
	if _, err := conn.Write([]byte(memProbe)); err != nil {
		return Memory{}, false
	}
	buf := make([]byte, 256)
	n, err := conn.Read(buf)
	var mem Memory
	if err != nil || json.Unmarshal(buf[:n], &mem) != nil || mem.AvailMiB <= 0 {
		return Memory{}, false
	}
	return mem, true
}

// metalMargin is how much of Metal's reported free memory to keep back so
// that the machine itself is left with metalReserveMiB.
func metalMargin(metalFreeMiB, availMiB int) int {
	return max(metalFloorMiB, metalFreeMiB-(availMiB-metalReserveMiB-metalUncountedMiB))
}

// memGuard watches one Mac while the pool is planned and loaded.
type memGuard struct {
	name string
	read func() (Memory, bool)
	base int // free memory before spareheadroom took any
}

// settle waits until the machine's free memory stops rising. A pool that was
// just stopped is still handing memory back, and a reading taken then is too low.
// It gives up at once, with ok false, when ctx ends.
func (g *memGuard) settle(ctx context.Context) (Memory, bool) {
	mem, ok := g.read()
	for i := 0; ok && i < 15; i++ {
		select {
		case <-ctx.Done():
			return mem, false
		case <-time.After(2 * memPoll):
		}
		next, again := g.read()
		if !again || next.AvailMiB <= mem.AvailMiB+256 {
			break
		}
		mem = next
	}
	g.base = mem.AvailMiB
	return mem, ok
}

// useMemory replaces the fixed margin on each Mac's graphics device with one
// worked out from the memory that machine really has free. It returns lines
// for the plan. A device whose margin the config sets is left as configured,
// and so is one whose machine does not answer. read is readMemory, or a
// stand-in for it in tests.
func (c *Config) useMemory(ctx context.Context, devs []Device, read func(workerAddr string) (Memory, bool)) []string {
	var notes []string
	for _, d := range devs {
		if ctx.Err() != nil {
			return notes
		}
		name, id, lent := strings.Cut(d.Label, "/")
		addr := ""
		if lent {
			for _, w := range c.Workers {
				if w.Name == name {
					addr = w.Addr
				}
			}
		} else {
			name, id = "this machine", name
		}
		if !strings.HasPrefix(id, "MTL") {
			continue
		}
		g := &memGuard{name: name, read: func() (Memory, bool) { return read(addr) }}
		mem, ok := g.settle(ctx)
		if !ok {
			continue
		}
		c.guards = append(c.guards, g)
		if _, set := c.MarginMiB[d.Label]; !set {
			if c.MarginMiB == nil {
				c.MarginMiB = map[string]int{}
			}
			c.MarginMiB[d.Label] = metalMargin(d.FreeMiB, mem.AvailMiB)
			notes = append(notes, fmt.Sprintf("%s has %.1f GB of memory really free; about %.0f GB of it is left for that machine.",
				name, float64(mem.AvailMiB)/1024, float64(metalReserveMiB)/1024))
		}
		if mem.SwapMiB > swapWarnMiB {
			notes = append(notes, fmt.Sprintf("WARNING: %s is already using %.0f GB of swap, so it is short of memory before the pool loads. Restarting it, or closing programs on it, clears that.",
				name, float64(mem.SwapMiB)/1024))
		}
	}
	return notes
}

// waitForMemory holds the next step until every watched Mac has taken back
// the memory the previous step used. The fitter makes real test allocations
// and Metal releases them a moment after the process ends; loading on top of
// memory not yet released is how a Mac runs out. It returns ctx's error as
// soon as ctx ends.
func (c *Config) waitForMemory(ctx context.Context) error {
	for _, g := range c.guards {
		for tries := 0; ; tries++ {
			mem, ok := g.read()
			if !ok || mem.AvailMiB >= g.base-512 {
				break
			}
			if tries == 60 {
				return fmt.Errorf("%s has %d MiB of memory free and had %d MiB before spareheadroom started: something is still holding the rest. Nothing was loaded; try again in a minute", g.name, mem.AvailMiB, g.base)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(memPoll):
			}
		}
	}
	return nil
}
