package platform

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProcessSampler(t *testing.T) {
	sampler := NewProcessSampler()
	first := sampler.Sample()
	if first.CPUPercent != 0 {
		t.Errorf("first sample CPUPercent = %v, want 0", first.CPUPercent)
	}
	if first.Goroutines <= 0 {
		t.Errorf("goroutines = %d, want > 0", first.Goroutines)
	}
	if first.HeapAllocBytes == 0 || first.HeapSysBytes == 0 || first.SysBytes == 0 {
		t.Errorf("runtime memory metrics missing: %+v", first)
	}
	if !first.RSSUnsupported && first.RSSBytes <= 0 {
		t.Errorf("RSSBytes = %d, want > 0", first.RSSBytes)
	}
	if first.RSSUnsupported && first.RSSBytes != 0 {
		t.Errorf("unsupported RSSBytes = %d, want 0", first.RSSBytes)
	}

	// Busy loop briefly so a second sample can observe CPU time and wall time.
	deadline := time.Now().Add(30 * time.Millisecond)
	x := 0
	for time.Now().Before(deadline) {
		x++
	}
	_ = x
	second := sampler.Sample()
	if second.CPUPercent < 0 {
		t.Errorf("second sample CPUPercent = %v, want >= 0", second.CPUPercent)
	}
	if second.Goroutines <= 0 {
		t.Errorf("second sample goroutines = %d", second.Goroutines)
	}
	if second.RSSBytes < 0 {
		t.Errorf("second sample RSS = %d", second.RSSBytes)
	}
}

func TestDirSizeAndCollectDiskMetrics(t *testing.T) {
	root := t.TempDir()
	projects := filepath.Join(root, "projects")
	repos := filepath.Join(root, "repos")
	logs := filepath.Join(root, "logs")
	data := filepath.Join(root, "data")
	for _, d := range []string{projects, repos, logs, data} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p string, size int) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(projects, "a.txt"), 100)
	write(filepath.Join(projects, "sub", "b.txt"), 50)
	write(filepath.Join(repos, "c.bin"), 7)
	write(filepath.Join(logs, "gitage.log"), 13)
	write(filepath.Join(data, "gitage.db"), 21)

	if got := DirSize(projects); got != 150 {
		t.Errorf("DirSize(projects) = %d, want 150", got)
	}
	if got := DirSize(filepath.Join(root, "missing")); got != 0 {
		t.Errorf("DirSize(missing) = %d, want 0", got)
	}

	metrics := CollectDiskMetrics([]DiskDirSpec{
		{Name: "projects", Path: projects},
		{Name: "repos", Path: repos},
		{Name: "logs", Path: logs},
		{Name: "data", Path: data},
	}, data)
	if len(metrics.Directories) != 4 {
		t.Fatalf("expected 4 directories, got %d", len(metrics.Directories))
	}
	wantSizes := map[string]int64{"projects": 150, "repos": 7, "logs": 13, "data": 21}
	for i, dir := range metrics.Directories {
		if dir.Name != []string{"projects", "repos", "logs", "data"}[i] {
			t.Errorf("directory order[%d] = %q", i, dir.Name)
		}
		if dir.SizeBytes != wantSizes[dir.Name] {
			t.Errorf("directory %s size = %d, want %d", dir.Name, dir.SizeBytes, wantSizes[dir.Name])
		}
	}
	fs := metrics.Filesystem
	if !fs.UsageUnsupported {
		if fs.TotalBytes == 0 {
			t.Errorf("filesystem totalBytes = 0: %+v", fs)
		}
		if fs.UsedBytes > fs.TotalBytes || fs.FreeBytes > fs.TotalBytes {
			t.Errorf("filesystem usage inconsistent: %+v", fs)
		}
		if fs.UsedPercent < 0 || fs.UsedPercent > 100 {
			t.Errorf("filesystem usedPercent out of range: %v", fs.UsedPercent)
		}
	} else if fs.TotalBytes != 0 || fs.UsedBytes != 0 || fs.FreeBytes != 0 {
		t.Errorf("unsupported filesystem should report zero capacity: %+v", fs)
	}
}
