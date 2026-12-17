package service

import (
	"os"
	"path/filepath"
	"testing"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

func testConfig(t *testing.T) *platform.Config {
	t.Helper()
	dir := t.TempDir()
	cfg := platform.DefaultConfig()
	cfg.ConfigDir = dir
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = 1997
	cfg.Server.PublicURL = "http://test.local"
	cfg.Paths.ProjectRoot = filepath.Join(dir, "projects")
	cfg.Paths.CheckoutRoot = filepath.Join(dir, "repos")
	cfg.Paths.LogDir = filepath.Join(dir, "logs")
	cfg.Paths.DataDir = filepath.Join(dir, "data")
	cfg.Database.Path = filepath.Join(dir, "data", "gitage.db")
	cfg.Security.MasterKey = "unit-test-master-key"
	falseVal := false
	cfg.Security.CookieSecure = &falseVal
	cfg.FileInfo.Mode = model.FileInfoLazy
	cfg.Deploy.MaxConcurrent = 2
	if err := cfg.NormalizeAndValidate(); err != nil {
		t.Fatalf("normalize config: %v", err)
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("ensure dirs: %v", err)
	}
	return cfg
}

func testStore(t *testing.T, cfg *platform.Config) *store.Store {
	t.Helper()
	st, err := store.Open(cfg.Database.Path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func testBox(t *testing.T, cfg *platform.Config) *platform.SecretBox {
	t.Helper()
	box, err := platform.NewSecretBox(cfg.Security.MasterKey)
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}
	return box
}

func testLogger() *platform.Logger { return platform.NopLogger() }

func createTestAdmin(t *testing.T, st *store.Store, cfg *platform.Config) *model.User {
	t.Helper()
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	u, err := auth.CreateAdmin("admin", "admin12345", "管理员", "admin@example.com")
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	return u
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func hashForTest(raw string) string { return platform.HashSessionID(raw) }
