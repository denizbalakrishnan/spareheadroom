//go:build windows

package main

import (
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"
)

// Windows keeps graphics memory per process and per adapter as performance
// counters, the figures Task Manager shows. They are read through pdh.dll,
// loaded by its full path in Windows' own folder, never from the folder
// llmpool runs in.
var (
	pdhOnce                                                             sync.Once
	pdhReady                                                            bool
	pdhOpenQuery, pdhAddCounter, pdhCollect, pdhGetArray, pdhCloseQuery *syscall.LazyProc
)

const (
	pdhFmtLarge = 0x00000400 // values as 64-bit integers
	pdhMoreData = 0x800007D2
)

// systemDir asks Windows where its own programs are, as C:\Windows\System32.
// kernel32 is always loaded from there whatever the current folder.
func systemDir() (string, bool) {
	get := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW")
	if get.Find() != nil {
		return "", false
	}
	buf := make([]uint16, syscall.MAX_PATH+1)
	n, _, _ := get.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) >= len(buf) {
		return "", false
	}
	dir := syscall.UTF16ToString(buf[:n])
	return dir, filepath.IsAbs(dir)
}

func loadPDH() bool {
	pdhOnce.Do(func() {
		dir, ok := systemDir()
		if !ok {
			return
		}
		pdh := syscall.NewLazyDLL(filepath.Join(dir, "pdh.dll"))
		pdhOpenQuery = pdh.NewProc("PdhOpenQueryW")
		pdhAddCounter = pdh.NewProc("PdhAddEnglishCounterW") // the English name works whatever language Windows is in
		pdhCollect = pdh.NewProc("PdhCollectQueryData")
		pdhGetArray = pdh.NewProc("PdhGetFormattedCounterArrayW")
		pdhCloseQuery = pdh.NewProc("PdhCloseQuery")
		for _, p := range []*syscall.LazyProc{pdhOpenQuery, pdhAddCounter, pdhCollect, pdhGetArray, pdhCloseQuery} {
			if p.Find() != nil {
				return
			}
		}
		pdhReady = true
	})
	return pdhReady
}

// readCounters takes one reading of every instance of a performance counter.
// ok is false when this Windows has no such counter or nothing to report.
func readCounters(counterPath string) ([]counter, bool) {
	if unsafe.Sizeof(uintptr(0)) != 8 || !loadPDH() {
		return nil, false
	}
	name, err := syscall.UTF16PtrFromString(counterPath)
	if err != nil {
		return nil, false
	}
	var query, handle uintptr
	if r, _, _ := pdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&query))); r != 0 {
		return nil, false
	}
	defer pdhCloseQuery.Call(query)
	if r, _, _ := pdhAddCounter.Call(query, uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&handle))); r != 0 {
		return nil, false
	}
	if r, _, _ := pdhCollect.Call(query); r != 0 {
		return nil, false
	}
	// Processes come and go between asking how much room the answer needs and
	// reading it.
	for tries := 0; tries < 3; tries++ {
		var size, count uint32
		r, _, _ := pdhGetArray.Call(handle, pdhFmtLarge, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
		if uint32(r) != pdhMoreData || size == 0 {
			return nil, false
		}
		buf := make([]byte, size)
		r, _, _ = pdhGetArray.Call(handle, pdhFmtLarge, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0])))
		if uint32(r) == pdhMoreData {
			continue
		}
		if r != 0 {
			return nil, false
		}
		return pdhItems(buf, uint64(uintptr(unsafe.Pointer(&buf[0]))), int(count)), true
	}
	return nil, false
}

// readGPUHeld is the graphics memory each program on this PC holds on its
// busiest adapter, and that adapter.
func readGPUHeld() ([]Held, string, bool) {
	counters, ok := readCounters(`\GPU Process Memory(*)\Dedicated Usage`)
	if !ok {
		return nil, "", false
	}
	out, err := exec.Command("tasklist", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return nil, "", false
	}
	held, adapter := heldByProgram(counters, parseTasklist(out))
	return held, adapter, true
}

// readGPUInUse is the graphics memory in use on one adapter, in MiB. Unlike
// the per-program amounts, it counts nothing twice.
func readGPUInUse(adapter string) (int, bool) {
	counters, ok := readCounters(`\GPU Adapter Memory(*)\Dedicated Usage`)
	if !ok {
		return 0, false
	}
	return adapterInUse(counters, adapter)
}
