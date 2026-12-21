package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"gitage/internal/model"
)

// TestMigrationV3UpgradesExistingDatabase creates a database at schema version 2
// (using the historical migration statements) and verifies that Open() upgrades
// it smoothly: new columns exist, existing rows get backward-compatible defaults,
// and self-registered users are marked untrusted.
func TestMigrationV3UpgradesExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		for _, stmt := range migrations[i] {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("apply v%d: %v", i+1, err)
			}
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)`, i+1, "2026-01-01T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	// Seed users (admin + admin-created user + self-registered user) and data.
	now := "2026-01-01T00:00:00Z"
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	mustExec(`INSERT INTO admin_user (id, username, password_hash, display_name, email, role, enabled, created_at, updated_at, self_registered) VALUES ('u_admin','admin','h','','','admin',1,?,?,0)`, now, now)
	mustExec(`INSERT INTO admin_user (id, username, password_hash, display_name, email, role, enabled, created_at, updated_at, self_registered) VALUES ('u_normal','normal','h','','','user',1,?,?,0)`, now, now)
	mustExec(`INSERT INTO admin_user (id, username, password_hash, display_name, email, role, enabled, created_at, updated_at, self_registered) VALUES ('u_self','self','h','','','user',1,?,?,1)`, now, now)
	mustExec(`INSERT INTO platform_credential (id, platform, base_url, auth_type, username, secret_enc, name, owner_user_id, created_at, updated_at) VALUES ('c1','gitea','https://git.example.com','token','','enc','cred','u_normal',?,?)`, now, now)
	mustExec(`INSERT INTO repository_binding (id, credential_id, owner, repo, branch, branch_key, webhook_secret_enc, hook_url, webhook_id, enabled, owner_user_id, created_at, updated_at) VALUES ('b1','c1','o','r','master','master','enc','','',1,'u_normal',?,?)`, now, now)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatalf("open upgraded db: %v", err)
	}
	defer st.Close()

	admin, err := st.GetUser("u_admin")
	if err != nil || admin == nil || !admin.Trusted || admin.Role != model.RoleAdmin {
		t.Fatalf("admin after upgrade: %+v %v", admin, err)
	}
	normal, err := st.GetUser("u_normal")
	if err != nil || normal == nil || !normal.Trusted {
		t.Fatalf("admin-created user should stay trusted: %+v %v", normal, err)
	}
	self, err := st.GetUser("u_self")
	if err != nil || self == nil || self.Trusted {
		t.Fatalf("self-registered user should be untrusted after upgrade: %+v %v", self, err)
	}
	cred, err := st.GetCredential("c1")
	if err != nil || cred == nil || !cred.Enabled {
		t.Fatalf("credential should default enabled: %+v %v", cred, err)
	}
	b, err := st.GetBinding("b1")
	if err != nil || b == nil || b.Visibility != model.VisibilityPublic || !b.AutoDeploy {
		t.Fatalf("binding defaults wrong after upgrade: %+v %v", b, err)
	}
	// New auditor role can be persisted on the upgraded schema.
	aud := &model.User{ID: "u_aud", Username: "aud", Role: model.RoleAuditor, Enabled: true, Trusted: false}
	if err := st.CreateUser(aud); err != nil {
		t.Fatalf("create auditor on upgraded schema: %v", err)
	}
	got, err := st.GetUser("u_aud")
	if err != nil || got == nil || got.Role != model.RoleAuditor {
		t.Fatalf("auditor roundtrip: %+v %v", got, err)
	}
}
