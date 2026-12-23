package platform

import (
	"os"
	"path/filepath"
	"testing"

	"gitage/internal/model"
)

func TestCopyTreeWithIgnoreKeepsAllBranchConfigCandidates(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	for _, name := range model.BranchConfigFileNames {
		p := filepath.Join(src, name)
		if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	push := filepath.Join(src, "gitage.push.json")
	if err := os.WriteFile(push, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Ignore rules that explicitly try to exclude every config candidate.
	if _, err := CopyTreeWithIgnore(src, dst, []string{"gitage.config.*"}); err != nil {
		t.Fatalf("copy: %v", err)
	}
	for _, name := range model.BranchConfigFileNames {
		if _, err := os.Stat(filepath.Join(dst, name)); err != nil {
			t.Errorf("config candidate %s should always be kept: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "gitage.push.json")); err != nil {
		t.Errorf("gitage.push.json should always be kept: %v", err)
	}
}
