//go:build !windows && !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package platform

import "time"

// readProcessCPUTime returns -1 to mark CPU metrics as unsupported on this build.
func readProcessCPUTime() time.Duration { return -1 }

// readProcessRSS returns -1 to mark RSS metrics as unsupported on this build.
func readProcessRSS() int64 { return -1 }

func filesystemUsage(path string) FilesystemMetrics {
	return FilesystemMetrics{Path: resolveExistingPath(path), UsageUnsupported: true}
}
