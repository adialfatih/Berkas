//go:build windows

package web

import (
	"syscall"
	"unsafe"
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	getDiskFreeSpace = kernel32.NewProc("GetDiskFreeSpaceExW")
	globalMemory     = kernel32.NewProc("GlobalMemoryStatusEx")
)

func diskUsage(path string) (used, total, free int64) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, 0
	}
	var available, size, totalFree uint64
	if r, _, _ := getDiskFreeSpace.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&available)),
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&totalFree))); r == 0 {
		return 0, 0, 0
	}
	return int64(size - totalFree), int64(size), int64(available)
}

type memoryStatus struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys, AvailPhys uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func memInfo() (used, total int64) {
	m := memoryStatus{Length: uint32(unsafe.Sizeof(memoryStatus{}))}
	if r, _, _ := globalMemory.Call(uintptr(unsafe.Pointer(&m))); r == 0 {
		return 0, 0
	}
	return int64(m.TotalPhys - m.AvailPhys), int64(m.TotalPhys)
}

// Windows has no load average.
func loadAverage() float64 { return -1 }
