//go:build windows

package server

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

type pcHostMetrics struct {
	DiskDrive    string `json:"disk_drive,omitempty"`
	DiskFreeGB   int64  `json:"disk_free_gb,omitempty"`
	DiskTotalGB  int64  `json:"disk_total_gb,omitempty"`
	MemTotalMB   int64  `json:"mem_total_mb,omitempty"`
	MemAvailMB   int64  `json:"mem_avail_mb,omitempty"`
	MemUsedPct   uint32 `json:"mem_used_pct,omitempty"`
}

func collectPCHostMetrics(dataDir string) pcHostMetrics {
	var m pcHostMetrics
	drive := filepath.VolumeName(dataDir)
	if drive == "" {
		drive = os.Getenv("SystemDrive")
	}
	if drive == "" {
		drive = "C:"
	}
	root := drive + `\`
	m.DiskDrive = drive
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	if p, err := syscall.UTF16PtrFromString(root); err == nil {
		var freeBytes, totalBytes, totalFree uint64
		r, _, _ := kernel32.NewProc("GetDiskFreeSpaceExW").Call(
			uintptr(unsafe.Pointer(p)),
			uintptr(unsafe.Pointer(&freeBytes)),
			uintptr(unsafe.Pointer(&totalBytes)),
			uintptr(unsafe.Pointer(&totalFree)),
		)
		if r != 0 && totalBytes > 0 {
			m.DiskFreeGB = int64(freeBytes / (1 << 30))
			m.DiskTotalGB = int64(totalBytes / (1 << 30))
		}
	}
	var mem struct {
		Length               uint32
		MemoryLoad           uint32
		TotalPhys            uint64
		AvailPhys            uint64
		TotalPageFile        uint64
		AvailPageFile        uint64
		TotalVirtual         uint64
		AvailVirtual         uint64
		AvailExtendedVirtual uint64
	}
	mem.Length = uint32(unsafe.Sizeof(mem))
	r, _, _ := kernel32.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&mem)))
	if r != 0 && mem.TotalPhys > 0 {
		m.MemTotalMB = int64(mem.TotalPhys / (1 << 20))
		m.MemAvailMB = int64(mem.AvailPhys / (1 << 20))
		m.MemUsedPct = mem.MemoryLoad
	}
	return m
}
