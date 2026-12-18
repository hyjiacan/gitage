//go:build windows

package platform

import (
	"syscall"
	"time"
	"unsafe"
)

var (
	modKernel32              = syscall.NewLazyDLL("kernel32.dll")
	procGetProcessMemoryInfo = modKernel32.NewProc("K32GetProcessMemoryInfo")
	procGetDiskFreeSpaceEx   = modKernel32.NewProc("GetDiskFreeSpaceExW")
)

type processMemoryCounters struct {
	cb                      uint32
	PageFaultCount          uint32
	PeakWorkingSetSize      uintptr
	WorkingSetSize          uintptr
	QuotaPeakPagedPoolUsage uintptr
	QuotaPagedPoolUsage     uintptr
	QuotaPeakNonPagedPool   uintptr
	QuotaNonPagedPool       uintptr
	PagefileUsage           uintptr
	PeakPagefileUsage       uintptr
}

// readProcessRSS returns the current working set size in bytes.
func readProcessRSS() int64 {
	process, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0
	}
	var counters processMemoryCounters
	counters.cb = uint32(unsafe.Sizeof(counters))
	if err := procGetProcessMemoryInfo.Find(); err == nil {
		r1, _, _ := procGetProcessMemoryInfo.Call(
			uintptr(process),
			uintptr(unsafe.Pointer(&counters)),
			uintptr(counters.cb),
		)
		if r1 != 0 {
			return int64(counters.WorkingSetSize)
		}
	}
	// Fall back to psapi.dll on systems without K32GetProcessMemoryInfo.
	proc := syscall.NewLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
	if err := proc.Find(); err == nil {
		r1, _, _ := proc.Call(
			uintptr(process),
			uintptr(unsafe.Pointer(&counters)),
			uintptr(counters.cb),
		)
		if r1 != 0 {
			return int64(counters.WorkingSetSize)
		}
	}
	return 0
}

// readProcessCPUTime returns cumulative user + kernel CPU time of this process.
func readProcessCPUTime() time.Duration {
	process, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0
	}
	var creation, exit, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(process, &creation, &exit, &kernel, &user); err != nil {
		return 0
	}
	// Filetime values for durations are 100ns ticks since 1601; convert directly.
	kernelTicks := int64(kernel.HighDateTime)<<32 | int64(kernel.LowDateTime)
	userTicks := int64(user.HighDateTime)<<32 | int64(user.LowDateTime)
	ticks := kernelTicks + userTicks
	if ticks <= 0 {
		return 0
	}
	return time.Duration(ticks * 100)
}

func filesystemUsage(path string) FilesystemMetrics {
	resolved := resolveExistingPath(path)
	out := FilesystemMetrics{Path: resolved}
	if err := procGetDiskFreeSpaceEx.Find(); err != nil {
		return out
	}
	p, err := syscall.UTF16PtrFromString(resolved)
	if err != nil {
		return out
	}
	var freeAvailable, total, totalFree uint64
	r1, _, _ := procGetDiskFreeSpaceEx.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&freeAvailable)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if r1 == 0 {
		return out
	}
	free := freeAvailable
	if free > total {
		free = total
	}
	used := total - free
	out.TotalBytes = total
	out.FreeBytes = free
	out.UsedBytes = used
	if total > 0 {
		out.UsedPercent = round2(float64(used) / float64(total) * 100)
	}
	return out
}
