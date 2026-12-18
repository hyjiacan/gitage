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

func TestDirSizeExcludingAndFilesSize(t *testing.T) {
	root := t.TempDir()
	projects := filepath.Join(root, "projects")
	staging := filepath.Join(projects, ".staging")
	checkout := filepath.Join(projects, "checkout")
	write := func(p string, size int) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(projects, "index.html"), 100)
	write(filepath.Join(projects, "sub", "guide.md"), 20)
	write(filepath.Join(staging, "tmp.bin"), 40)
	write(filepath.Join(checkout, "c.bin"), 30)

	size, exists := DirSizeExcluding(projects, []string{staging, checkout}, nil)
	if !exists || size != 120 {
		t.Errorf("DirSizeExcluding with dir exclusions = (%d, %v), want (120, true)", size, exists)
	}
	// Exclude a single file.
	excludeFile := filepath.Join(projects, "index.html")
	size, exists = DirSizeExcluding(projects, []string{staging, checkout}, []string{excludeFile})
	if !exists || size != 20 {
		t.Errorf("DirSizeExcluding with file exclusion = (%d, %v), want (20, true)", size, exists)
	}
	// Missing and empty paths are safe.
	if size, exists := DirSizeExcluding(filepath.Join(root, "missing"), nil, nil); size != 0 || exists {
		t.Errorf("DirSizeExcluding(missing) = (%d, %v), want (0, false)", size, exists)
	}
	if size, exists := DirSizeExcluding("", nil, nil); size != 0 || exists {
		t.Errorf("DirSizeExcluding(empty) = (%d, %v), want (0, false)", size, exists)
	}

	db := filepath.Join(root, "data", "gitage.db")
	write(db, 11)
	write(db+"-wal", 7)
	// -shm intentionally missing.
	total, exists := FilesSize([]string{db, db + "-wal", db + "-shm"})
	if !exists || total != 18 {
		t.Errorf("FilesSize = (%d, %v), want (18, true)", total, exists)
	}
	if total, exists := FilesSize([]string{"", filepath.Join(root, "nope.db")}); total != 0 || exists {
		t.Errorf("FilesSize(missing) = (%d, %v), want (0, false)", total, exists)
	}

	if !IsPathWithin(projects, staging) || !IsPathStrictlyWithin(projects, staging) {
		t.Error("expected staging strictly within projects")
	}
	if IsPathStrictlyWithin(projects, projects) || !IsPathWithin(projects, projects) {
		t.Error("equal path should be within but not strictly within")
	}
	if IsPathWithin(projects, root) {
		t.Error("parent should not be within child")
	}
}
