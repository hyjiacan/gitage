package store

import (
	"database/sql"
	"errors"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
)

// AppendAudit inserts an audit log row. Write failures are logged for visibility
// but never returned to callers (auditing must not block business flows).
func (s *Store) AppendAudit(a *model.AuditLog) error {
	if a.ID == "" {
		a.ID = "aud_" + time.Now().UTC().Format("20060102150405.000000000")
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now().UTC()
	}
	if a.Result == "" {
		a.Result = "success"
	}
	_, err := s.DB.Exec(`INSERT INTO audit_log (id, actor_user_id, actor_username, action, target, result, ip, detail, created_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		a.ID, a.ActorUserID, a.ActorUsername, a.Action, a.Target, a.Result, a.IP, a.Detail, timeStr(a.CreatedAt))
	if err != nil && s.Log != nil {
		s.Log.Error("审计日志写入失败",
			"event", "audit.write_failed",
			"component", "audit",
			"action", a.Action,
			"target", a.Target,
			"result", a.Result,
			"error", platform.ErrorString(err),
		)
	}
	return err
}

// WriteAudit is the unified audit write entry used by services and handlers.
// It records actor information, ignores the returned error after logging it.
func (s *Store) WriteAudit(actorID, actorName, action, target, result, ip, detail string) {
	if s == nil {
		return
	}
	_ = s.AppendAudit(&model.AuditLog{
		ActorUserID:   actorID,
		ActorUsername: actorName,
		Action:        action,
		Target:        target,
		Result:        result,
		IP:            ip,
		Detail:        detail,
	})
}

// AuditFilter filters audit log listings.
type AuditFilter struct {
	Action   string
	Actor    string // matches actor_username or actor_user_id
	Result   string
	From     time.Time // inclusive lower bound on created_at (zero = unset)
	To       time.Time // inclusive upper bound on created_at (zero = unset)
	Page     int
	PageSize int
	Limit    int // when set (export), overrides pagination and returns up to Limit rows
}

// ListAuditLogs lists audit rows newest first.
func (s *Store) ListAuditLogs(f AuditFilter) ([]model.AuditLog, int, error) {
	where := ` WHERE 1=1`
	args := []any{}
	if f.Action != "" {
		where += ` AND action = ?`
		args = append(args, f.Action)
	}
	if f.Actor != "" {
		where += ` AND (actor_username LIKE ? OR actor_user_id = ?)`
		args = append(args, "%"+f.Actor+"%", f.Actor)
	}
	if f.Result != "" {
		where += ` AND result = ?`
		args = append(args, f.Result)
	}
	if !f.From.IsZero() {
		where += ` AND unixepoch(created_at, 'subsec') >= unixepoch(?, 'subsec')`
		args = append(args, timeStr(f.From))
	}
	if !f.To.IsZero() {
		where += ` AND unixepoch(created_at, 'subsec') <= unixepoch(?, 'subsec')`
		args = append(args, timeStr(f.To))
	}
	var total int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM audit_log`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	pick := func(v, def int) int {
		if v <= 0 {
			return def
		}
		return v
	}
	pageSize := pick(f.PageSize, 20)
	page := pick(f.Page, 1)
	limit := pageSize
	offset := (page - 1) * pageSize
	if f.Limit > 0 {
		limit = f.Limit
		offset = 0
	}
	qargs := append(append([]any{}, args...), limit, offset)
	rows, err := s.DB.Query(`SELECT id, actor_user_id, actor_username, action, target, result, ip, detail, created_at FROM audit_log`+where+` ORDER BY created_at DESC LIMIT ? OFFSET ?`, qargs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []model.AuditLog
	for rows.Next() {
		var a model.AuditLog
		var created string
		if err := rows.Scan(&a.ID, &a.ActorUserID, &a.ActorUsername, &a.Action, &a.Target, &a.Result, &a.IP, &a.Detail, &created); err != nil {
			return nil, 0, err
		}
		a.CreatedAt = parseTimeStr(created)
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// GetSetting returns a runtime setting value.
func (s *Store) GetSetting(key string) (string, bool, error) {
	var v string
	err := s.DB.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// SetSetting upserts a runtime setting.
func (s *Store) SetSetting(key, value string) error {
	_, err := s.DB.Exec(`INSERT INTO settings (key, value, updated_at) VALUES (?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, key, value, nowStr())
	return err
}

// SettingsWrite is one key/value pair for a transactional runtime settings write.
type SettingsWrite struct {
	Key   string
	Value string
}

// SetSettings applies all runtime setting writes in a single transaction so a
// failure leaves no partial configuration persisted.
func (s *Store) SetSettings(writes []SettingsWrite) error {
	if len(writes) == 0 {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	now := nowStr()
	for _, w := range writes {
		if _, err := tx.Exec(`INSERT INTO settings (key, value, updated_at) VALUES (?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, w.Key, w.Value, now); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ListSettings returns all settings.
func (s *Store) ListSettings() (map[string]string, error) {
	rows, err := s.DB.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// DeleteAuditLogsBefore removes audit log rows older than cutoff.
func (s *Store) DeleteAuditLogsBefore(cutoff time.Time) (int64, error) {
	res, err := s.DB.Exec(`DELETE FROM audit_log WHERE unixepoch(created_at, 'subsec') < unixepoch(?, 'subsec')`, timeStr(cutoff))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
