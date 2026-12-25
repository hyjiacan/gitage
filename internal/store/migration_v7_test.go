package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"gitage/internal/model"
)

// TestMigrationV7AddsHookNameColumn creates a database at schema version 6,
// seeds an existing binding, and verifies Open() applies migrations v7+: the
// new hook_name column defaults to an empty string and the binding exposes the auto default
// effective name.
func TestMigrationV7AddsHookNameColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old-v6.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		for _, stmt := range migrations[i] {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("apply v%d: %v", i+1, err)
			}
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)`, i+1, "2026-01-01T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	now := "2026-01-01T00:00:00Z"
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	mustExec(`INSERT INTO platform_credential (id, platform, base_url, auth_type, username, secret_enc, name, owner_user_id, created_at, updated_at) VALUES ('c1','gitea','https://git.example.com','token','','enc','cred','u1',?,?)`, now, now)
	mustExec(`INSERT INTO repository_binding (id, credential_id, owner, repo, branch, branch_key, webhook_secret_enc, hook_url, webhook_id, enabled, owner_user_id, created_at, updated_at) VALUES ('b1','c1','o','r','master','master','enc','','',1,'u1',?,?)`, now, now)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatalf("open upgraded db: %v", err)
	}
	defer st.Close()

	var version int
	if err := st.DB.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version < 7 {
		t.Fatalf("schema version = %d, want >= 7", version)
	}
	b, err := st.GetBinding("b1")
	if err != nil || b == nil {
		t.Fatalf("get binding after upgrade: %+v %v", b, err)
	}
	if b.HookName != "" {
		t.Fatalf("existing binding hook_name = %q, want empty default", b.HookName)
	}
	if b.HookNameEffective != "gitage-o/r-master" {
		t.Fatalf("effective hook name = %q, want auto default", b.HookNameEffective)
	}

	// The new column round-trips through UpdateBinding.
	b.HookName = "custom-hook"
	if err := st.UpdateBinding(b); err != nil {
		t.Fatalf("update hook name: %v", err)
	}
	got, err := st.GetBinding("b1")
	if err != nil || got == nil {
		t.Fatalf("reload binding: %+v %v", got, err)
	}
	if got.HookName != "custom-hook" || got.HookNameEffective != "custom-hook" {
		t.Fatalf("hook name roundtrip = %+v", got)
	}

	// A newly created binding defaults to an empty hook name as well.
	nb := &model.RepositoryBinding{ID: "b2", CredentialID: "c1", Owner: "o", Repo: "r2", Branch: "main", BranchKey: "main", Enabled: true}
	if err := st.CreateBinding(nb); err != nil {
		t.Fatalf("create binding: %v", err)
	}
	if nb.HookName != "" || nb.HookNameEffective != "gitage-o/r2-main" {
		t.Fatalf("new binding hook name defaults wrong: %+v", nb)
	}
}
