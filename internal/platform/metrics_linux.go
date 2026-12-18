//go:build linux

package platform

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func readProcessCPUTime() time.Duration {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	return time.Duration(ru.Utime.Sec+ru.Stime.Sec)*time.Second +
		time.Duration(ru.Utime.Usec+ru.Stime.Usec)*time.Microsecond
}

func readProcessRSS() int64 {
	data, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return 0
	}
	pages, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || pages <= 0 {
		return 0
	}
	return pages * int64(os.Getpagesize())
}

func filesystemUsage(path string) FilesystemMetrics {
	resolved := resolveExistingPath(path)
	out := FilesystemMetrics{Path: resolved}
	var st syscall.Statfs_t
	if err := syscall.Statfs(resolved, &st); err != nil {
		return out
	}
	bsize := uint64(4096)
	if st.Bsize > 0 {
		bsize = uint64(st.Bsize)
	}
	total := st.Blocks * bsize
	free := st.Bavail * bsize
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
