package platform

import (
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// ProcessMetrics is a point-in-time snapshot of the current process resources.
type ProcessMetrics struct {
	CPUPercent     float64 `json:"cpuPercent"`
	RSSBytes       int64   `json:"rssBytes"`
	HeapAllocBytes uint64  `json:"heapAllocBytes"`
	HeapSysBytes   uint64  `json:"heapSysBytes"`
	SysBytes       uint64  `json:"sysBytes"`
	NumGC          uint32  `json:"numGC"`
	Goroutines     int     `json:"goroutines"`
	// When true the platform cannot supply the metric and the frontend renders
	// "—" instead of a misleading 0 value.
	CPUUnsupported bool `json:"cpuUnsupported,omitempty"`
	RSSUnsupported bool `json:"rssUnsupported,omitempty"`
}

// ProcessSampler computes CPU usage from the delta between two samples while
// reporting live runtime memory and goroutine counts. It is safe for concurrent use.
type ProcessSampler struct {
	mu          sync.Mutex
	lastCPUTime time.Duration
	lastSample  time.Time
	hasSample   bool
}

// NewProcessSampler returns a sampler whose first Sample reports CPUPercent 0.
func NewProcessSampler() *ProcessSampler {
	return &ProcessSampler{}
}

// Sample captures current process metrics. The first call records a baseline
// and reports 0% CPU; subsequent calls compute the CPU percentage since the
// previous call, clamped to [0, 100*NumCPU].
func (s *ProcessSampler) Sample() ProcessMetrics {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	cpu := readProcessCPUTime()
	cpuUnsupported := cpu < 0
	if cpuUnsupported {
		cpu = 0
	}
	rss := readProcessRSS()
	rssUnsupported := rss < 0
	if rssUnsupported {
		rss = 0
	}
	now := time.Now()
	m := ProcessMetrics{
		RSSBytes:       rss,
		HeapAllocBytes: ms.HeapAlloc,
		HeapSysBytes:   ms.HeapSys,
		SysBytes:       ms.Sys,
		NumGC:          ms.NumGC,
		Goroutines:     runtime.NumGoroutine(),
		CPUUnsupported: cpuUnsupported,
		RSSUnsupported: rssUnsupported,
	}
	if s == nil {
		return m
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !cpuUnsupported && s.hasSample {
		elapsed := now.Sub(s.lastSample)
		delta := cpu - s.lastCPUTime
		if elapsed > 0 && delta > 0 {
			pct := delta.Seconds() / elapsed.Seconds() * 100
			maxPct := float64(runtime.NumCPU()) * 100
			if pct > maxPct {
				pct = maxPct
			}
			if pct < 0 {
				pct = 0
			}
			m.CPUPercent = round2(pct)
		}
	}
	if !cpuUnsupported {
		s.lastCPUTime = cpu
		s.lastSample = now
		s.hasSample = true
	}
	return m
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

// DiskDirMetrics describes the on-disk size of one Gitage-managed directory.
type DiskDirMetrics struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
}

// FilesystemMetrics describes usage of the filesystem hosting the data directory.
type FilesystemMetrics struct {
	Path        string  `json:"path"`
	TotalBytes  uint64  `json:"totalBytes"`
	UsedBytes   uint64  `json:"usedBytes"`
	FreeBytes   uint64  `json:"freeBytes"`
	UsedPercent float64 `json:"usedPercent"`
	// UsageUnsupported is true on platforms/builds where capacity cannot be read.
	UsageUnsupported bool `json:"usageUnsupported,omitempty"`
}

// DiskMetrics combines per-directory sizes with filesystem capacity.
type DiskMetrics struct {
	Directories []DiskDirMetrics  `json:"directories"`
	Filesystem  FilesystemMetrics `json:"filesystem"`
}

// DiskDirSpec pairs a logical directory name with its path.
type DiskDirSpec struct {
	Name string
	Path string
}

// DirSize walks path and sums the size of regular files. Missing directories
// and unreadable entries contribute 0; symlinks are not followed.
func DirSize(path string) int64 {
	if path == "" {
		return 0
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	if !info.IsDir() {
		if info.Mode().IsRegular() {
			return info.Size()
		}
		return 0
	}
	var total int64
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err == nil && fi.Mode().IsRegular() {
			total += fi.Size()
		}
		return nil
	})
	return total
}

// CollectDiskMetrics measures the supplied directories and the filesystem that
// hosts fsPath (falling back to the first directory when fsPath is empty).
func CollectDiskMetrics(dirs []DiskDirSpec, fsPath string) DiskMetrics {
	out := DiskMetrics{Directories: make([]DiskDirMetrics, 0, len(dirs))}
	for _, d := range dirs {
		out.Directories = append(out.Directories, DiskDirMetrics{
			Name:      d.Name,
			Path:      d.Path,
			SizeBytes: DirSize(d.Path),
		})
	}
	if fsPath == "" && len(dirs) > 0 {
		fsPath = dirs[0].Path
	}
	out.Filesystem = FilesystemUsage(fsPath)
	return out
}

// FilesystemUsage reports capacity for the filesystem containing path.
func FilesystemUsage(path string) FilesystemMetrics {
	return filesystemUsage(path)
}

// resolveExistingPath returns path if it exists, otherwise the nearest existing
// ancestor so platform filesystem APIs accept it.
func resolveExistingPath(path string) string {
	if path == "" {
		path = "."
	}
	clean := filepath.Clean(path)
	for {
		if _, err := os.Stat(clean); err == nil {
			return clean
		}
		parent := filepath.Dir(clean)
		if parent == clean {
			return filepath.Clean(path)
		}
		clean = parent
	}
}
