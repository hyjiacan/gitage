//go:build freebsd || dragonfly

package platform

import (
	"runtime"
	"time"

	"golang.org/x/sys/unix"
)

func readProcessCPUTime() time.Duration {
	var ru unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	return time.Duration(ru.Utime.Sec+ru.Stime.Sec)*time.Second +
		time.Duration(ru.Utime.Usec+ru.Stime.Usec)*time.Microsecond
}

func readProcessRSS() int64 {
	var ru unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &ru); err == nil && ru.Maxrss > 0 {
		// FreeBSD/DragonFly report ru_maxrss in kilobytes.
		return int64(ru.Maxrss) * 1024
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return int64(ms.Sys)
}

func filesystemUsage(path string) FilesystemMetrics {
	resolved := resolveExistingPath(path)
	out := FilesystemMetrics{Path: resolved}
	var st unix.Statfs_t
	if err := unix.Statfs(resolved, &st); err != nil {
		return out
	}
	bsize := uint64(0)
	if st.Bsize > 0 {
		bsize = uint64(st.Bsize)
	}
	total := uint64(0)
	if st.Blocks > 0 {
		total = uint64(st.Blocks) * bsize
	}
	free := uint64(0)
	if st.Bavail > 0 {
		free = uint64(st.Bavail) * bsize
	}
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
