//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// freeSpace is the room on dir's disk that this user may fill, as Windows'
// GetDiskFreeSpaceExW reports it, quotas included.
func freeSpace(dir string) (uint64, bool) {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, false
	}
	get := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")
	if get.Find() != nil {
		return 0, false
	}
	var avail uint64
	ok, _, _ := get.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&avail)), 0, 0)
	return avail, ok != 0
}
