package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"gitage/internal/model"
)

// TestMigrationV6BackfillsTerminalDeployStages simulates a database at schema
// version 3 with completed/failed deploy tasks, then verifies Open() applies
// v4-v6 and backfills their terminal progress stage so they no longer appear
// as queued.
func TestMigrationV6BackfillsTerminalDeployStages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old-v3.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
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
	insertTask := func(id, status string) {
		t.Helper()
		mustExec(`INSERT INTO deploy_task (id, repository_binding_id, delivery_id, event, ref, branch, commit_before, commit_after, status, error, attempt, payload_json, push_json, created_at, started_at, finished_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, "b1", "del-"+id, "push", "refs/heads/master", "master", "", "abc123", status, "", 0, "{}", "{}", now, now, now)
	}
	insertTask("task_ok", model.TaskSuccess)
	insertTask("task_fail", model.TaskFailed)
	insertTask("task_queued", model.TaskQueued)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatalf("open upgraded db: %v", err)
	}
	defer st.Close()

	ok, err := st.GetDeployTask("task_ok")
	if err != nil || ok == nil {
		t.Fatalf("get success task: %+v %v", ok, err)
	}
	if ok.ProgressStage != model.DeployStageDone || ok.Progress != 100 || ok.ProgressDetail != "部署完成" {
		t.Fatalf("success task progress not backfilled: %+v", ok)
	}
	fail, err := st.GetDeployTask("task_fail")
	if err != nil || fail == nil {
		t.Fatalf("get failed task: %+v %v", fail, err)
	}
	if fail.ProgressStage != model.DeployStageFailed {
		t.Fatalf("failed task stage not backfilled: %+v", fail)
	}
	queued, err := st.GetDeployTask("task_queued")
	if err != nil || queued == nil {
		t.Fatalf("get queued task: %+v %v", queued, err)
	}
	if queued.ProgressStage != model.DeployStageQueued || queued.Progress != 0 {
		t.Fatalf("queued task should stay queued: %+v", queued)
	}
}
