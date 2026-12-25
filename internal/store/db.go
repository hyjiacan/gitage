// Package store owns SQLite persistence and in-memory derived caches.
package store

import (
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store wraps the SQLite database.
type Store struct {
	DB  *sql.DB
	Log *slog.Logger
}

// Open opens (creating if needed) the SQLite database at path and runs embedded migrations.
// An optional slog.Logger receives migration version and audit write failure logs.
func Open(path string, logs ...*slog.Logger) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("创建数据目录失败: %w", err)
		}
	}
	dsn := path
	if path != ":memory:" {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		dsn = path + sep + "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	} else {
		dsn = "file::memory:?cache=shared&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	// modernc sqlite is single-writer friendly; keep a modest pool.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}
	s := &Store{DB: db}
	for _, l := range logs {
		if l != nil {
			s.Log = l
			break
		}
	}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// SetLogger configures the logger used for audit write failure visibility.
func (s *Store) SetLogger(l *slog.Logger) {
	if s != nil {
		s.Log = l
	}
}

// Close closes the database.
func (s *Store) Close() error {
	if s == nil || s.DB == nil {
		return nil
	}
	return s.DB.Close()
}

// Ping verifies connectivity.
func (s *Store) Ping() error { return s.DB.Ping() }

var migrations = [][]string{
	// Version 1: initial schema
	{
		`CREATE TABLE IF NOT EXISTS admin_user (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL UNIQUE COLLATE NOCASE,
			password_hash TEXT NOT NULL DEFAULT '',
			display_name TEXT NOT NULL DEFAULT '',
			email TEXT NOT NULL DEFAULT '',
			role TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin','user')),
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS auth_identity (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES admin_user(id) ON DELETE CASCADE,
			provider TEXT NOT NULL CHECK (provider IN ('oidc','oauth2','ldap')),
			subject TEXT NOT NULL,
			email TEXT NOT NULL DEFAULT '',
			display_name TEXT NOT NULL DEFAULT '',
			raw_json TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL,
			UNIQUE (provider, subject)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_auth_identity_user ON auth_identity(user_id)`,
		`CREATE TABLE IF NOT EXISTS session (
			id_hash TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES admin_user(id) ON DELETE CASCADE,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL,
			user_agent TEXT NOT NULL DEFAULT '',
			ip TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_session_user ON session(user_id)`,
		`CREATE TABLE IF NOT EXISTS platform_credential (
			id TEXT PRIMARY KEY,
			platform TEXT NOT NULL CHECK (platform IN ('gitea','gogs','gitlab','github')),
			base_url TEXT NOT NULL,
			auth_type TEXT NOT NULL DEFAULT 'token' CHECK (auth_type IN ('token','basic')),
			username TEXT NOT NULL DEFAULT '',
			secret_enc TEXT NOT NULL,
			name TEXT NOT NULL,
			owner_user_id TEXT REFERENCES admin_user(id) ON DELETE SET NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE (platform, base_url, name)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_credential_owner ON platform_credential(owner_user_id)`,
		`CREATE TABLE IF NOT EXISTS repository_binding (
			id TEXT PRIMARY KEY,
			credential_id TEXT NOT NULL REFERENCES platform_credential(id) ON DELETE RESTRICT,
			owner TEXT NOT NULL,
			repo TEXT NOT NULL,
			branch TEXT NOT NULL,
			branch_key TEXT NOT NULL,
			webhook_secret_enc TEXT NOT NULL DEFAULT '',
			hook_url TEXT NOT NULL DEFAULT '',
			webhook_id TEXT NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			owner_user_id TEXT REFERENCES admin_user(id) ON DELETE SET NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE (credential_id, owner, repo, branch)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_binding_repo ON repository_binding(owner, repo)`,
		`CREATE INDEX IF NOT EXISTS idx_binding_owner ON repository_binding(owner_user_id)`,
		`CREATE TABLE IF NOT EXISTS deploy_task (
			id TEXT PRIMARY KEY,
			repository_binding_id TEXT NOT NULL REFERENCES repository_binding(id) ON DELETE CASCADE,
			delivery_id TEXT NOT NULL DEFAULT '',
			event TEXT NOT NULL DEFAULT '',
			ref TEXT NOT NULL DEFAULT '',
			branch TEXT NOT NULL DEFAULT '',
			commit_before TEXT NOT NULL DEFAULT '',
			commit_after TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','success','failed')),
			error TEXT NOT NULL DEFAULT '',
			attempt INTEGER NOT NULL DEFAULT 0,
			payload_json TEXT NOT NULL DEFAULT '{}',
			push_json TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL,
			started_at TEXT NOT NULL DEFAULT '',
			finished_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_deploy_dedupe ON deploy_task(repository_binding_id, delivery_id) WHERE delivery_id <> ''`,
		`CREATE INDEX IF NOT EXISTS idx_deploy_status ON deploy_task(status, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_deploy_binding ON deploy_task(repository_binding_id, created_at)`,
		`CREATE TABLE IF NOT EXISTS audit_log (
			id TEXT PRIMARY KEY,
			actor_user_id TEXT NOT NULL DEFAULT '',
			actor_username TEXT NOT NULL DEFAULT '',
			action TEXT NOT NULL,
			target TEXT NOT NULL DEFAULT '',
			result TEXT NOT NULL DEFAULT 'success',
			ip TEXT NOT NULL DEFAULT '',
			detail TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_log(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_action ON audit_log(action)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS file_meta_index (
			owner TEXT NOT NULL,
			repo TEXT NOT NULL,
			branch_key TEXT NOT NULL,
			path TEXT NOT NULL,
			commit_hash TEXT NOT NULL,
			author TEXT NOT NULL DEFAULT '',
			date TEXT NOT NULL DEFAULT '',
			message TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (owner, repo, branch_key, path)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_file_meta_date ON file_meta_index(owner, repo, branch_key, date)`,
		`CREATE TABLE IF NOT EXISTS file_index_state (
			owner TEXT NOT NULL,
			repo TEXT NOT NULL,
			branch_key TEXT NOT NULL,
			last_indexed_commit TEXT NOT NULL DEFAULT '',
			indexed_at TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'idle',
			PRIMARY KEY (owner, repo, branch_key)
		)`,
	},
	// Version 2: distinguish self-registered accounts from admin-created users.
	{
		`ALTER TABLE admin_user ADD COLUMN self_registered INTEGER NOT NULL DEFAULT 0`,
	},
	// Version 3: auditor role, trusted flag, registration approval, credential
	// enable flag, repository binding visibility/auto-deploy and authorized users.
	// The auditor role is stored in a dedicated column so the original role
	// CHECK constraint stays valid without rebuilding the table.
	{
		`ALTER TABLE admin_user ADD COLUMN trusted INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE admin_user ADD COLUMN pending_approval INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE admin_user ADD COLUMN auditor INTEGER NOT NULL DEFAULT 0`,
		`UPDATE admin_user SET trusted = 0 WHERE self_registered = 1 AND role <> 'admin'`,
		`ALTER TABLE platform_credential ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE repository_binding ADD COLUMN visibility TEXT NOT NULL DEFAULT 'public'`,
		`ALTER TABLE repository_binding ADD COLUMN auto_deploy INTEGER NOT NULL DEFAULT 1`,
		`CREATE TABLE IF NOT EXISTS repository_visibility_user (
			binding_id TEXT NOT NULL REFERENCES repository_binding(id) ON DELETE CASCADE,
			user_id TEXT NOT NULL REFERENCES admin_user(id) ON DELETE CASCADE,
			created_at TEXT NOT NULL,
			PRIMARY KEY (binding_id, user_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_binding_visibility_user ON repository_visibility_user(user_id)`,
	},
	// Version 4: deployment task progress.
	{
		`ALTER TABLE deploy_task ADD COLUMN progress INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE deploy_task ADD COLUMN progress_stage TEXT NOT NULL DEFAULT 'queued'`,
		`ALTER TABLE deploy_task ADD COLUMN progress_detail TEXT NOT NULL DEFAULT ''`,
	},
	// Version 5: session-only external identities. External logins must not
	// create local admin_user rows, so the session table drops its foreign key
	// to admin_user and carries the minimal external identity fields itself.
	// Local user deletion cleans up sessions explicitly in the store layer.
	{
		`CREATE TABLE session_v5 (
			id_hash TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL,
			user_agent TEXT NOT NULL DEFAULT '',
			ip TEXT NOT NULL DEFAULT '',
			external_provider TEXT NOT NULL DEFAULT '',
			external_subject TEXT NOT NULL DEFAULT '',
			external_username TEXT NOT NULL DEFAULT '',
			external_display_name TEXT NOT NULL DEFAULT '',
			external_email TEXT NOT NULL DEFAULT '',
			external_role TEXT NOT NULL DEFAULT 'user'
		)`,
		`INSERT INTO session_v5 (id_hash, user_id, expires_at, created_at, user_agent, ip)
			SELECT id_hash, user_id, expires_at, created_at, user_agent, ip FROM session`,
		`DROP TABLE session`,
		`ALTER TABLE session_v5 RENAME TO session`,
		`CREATE INDEX IF NOT EXISTS idx_session_user ON session(user_id)`,
	},
	// Version 6: backfill terminal deploy task progress fields for rows that
	// existed before version 4. The v4 ALTER TABLE defaults set every old row's
	// progress_stage to 'queued', so completed tasks were rendered as queued.
	{
		`UPDATE deploy_task
		 SET progress = 100,
		     progress_stage = 'done',
		     progress_detail = CASE WHEN progress_detail IN ('', '等待执行') THEN '部署完成' ELSE progress_detail END
		 WHERE status = 'success' AND (progress_stage <> 'done' OR progress < 100)`,
		`UPDATE deploy_task
		 SET progress_stage = 'failed'
		 WHERE status = 'failed' AND progress_stage <> 'failed'`,
	},
	// Version 7: optional custom platform hook name per repository binding.
	// Empty value means the auto-generated default name.
	{
		`ALTER TABLE repository_binding ADD COLUMN hook_name TEXT NOT NULL DEFAULT ''`,
	},
}

func (s *Store) migrate() error {
	if _, err := s.DB.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("创建迁移表失败: %w", err)
	}
	var current int
	if err := s.DB.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("读取迁移版本失败: %w", err)
	}
	applied := 0
	for i := current; i < len(migrations); i++ {
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		for _, stmt := range migrations[i] {
			if _, err := tx.Exec(stmt); err != nil {
				tx.Rollback()
				return fmt.Errorf("执行迁移 %d 失败: %w", i+1, err)
			}
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)`, i+1, nowStr()); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		applied++
	}
	if s.Log != nil {
		if applied > 0 {
			s.Log.Info("数据库迁移完成",
				"event", "db.migrated",
				"component", "store",
				"fromVersion", current,
				"toVersion", len(migrations),
				"applied", applied,
			)
		} else {
			s.Log.Debug("数据库结构已是最新",
				"event", "db.migrated",
				"component", "store",
				"version", current,
			)
		}
	}
	return nil
}

func nowStr() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func timeStr(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTimeStr(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	return time.Time{}
}

// isUniqueErr detects SQLite unique constraint violations.
func isUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") || strings.Contains(msg, "constraint failed")
}

// IsUniqueErr is exported for services.
func IsUniqueErr(err error) bool { return isUniqueErr(err) }
