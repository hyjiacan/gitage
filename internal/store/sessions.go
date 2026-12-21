package store

import (
	"database/sql"
	"errors"
	"time"

	"gitage/internal/model"
)

// CreateSession stores a session row (id_hash only).
func (s *Store) CreateSession(sess *model.Session) error {
	if sess.CreatedAt.IsZero() {
		sess.CreatedAt = time.Now().UTC()
	}
	_, err := s.DB.Exec(`INSERT INTO session (id_hash, user_id, expires_at, created_at, user_agent, ip) VALUES (?,?,?,?,?,?)`,
		sess.IDHash, sess.UserID, timeStr(sess.ExpiresAt), timeStr(sess.CreatedAt), sess.UserAgent, sess.IP)
	return err
}

// GetSession returns a session row by id hash (nil if absent).
func (s *Store) GetSession(idHash string) (*model.Session, error) {
	var sess model.Session
	var expires, created string
	err := s.DB.QueryRow(`SELECT id_hash, user_id, expires_at, created_at, user_agent, ip FROM session WHERE id_hash = ?`, idHash).
		Scan(&sess.IDHash, &sess.UserID, &expires, &created, &sess.UserAgent, &sess.IP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sess.ExpiresAt = parseTimeStr(expires)
	sess.CreatedAt = parseTimeStr(created)
	return &sess, nil
}

// TouchSession updates expiry.
func (s *Store) TouchSession(idHash string, expiresAt time.Time) error {
	_, err := s.DB.Exec(`UPDATE session SET expires_at = ? WHERE id_hash = ?`, timeStr(expiresAt), idHash)
	return err
}

// DeleteSession deletes one session.
func (s *Store) DeleteSession(idHash string) error {
	_, err := s.DB.Exec(`DELETE FROM session WHERE id_hash = ?`, idHash)
	return err
}

// DeleteSessionsByUser deletes all sessions of a user, optionally except one hash.
func (s *Store) DeleteSessionsByUser(userID, exceptHash string) error {
	if exceptHash != "" {
		_, err := s.DB.Exec(`DELETE FROM session WHERE user_id = ? AND id_hash <> ?`, userID, exceptHash)
		return err
	}
	_, err := s.DB.Exec(`DELETE FROM session WHERE user_id = ?`, userID)
	return err
}

// ListSessionsByUser lists active sessions of a user.
// Timestamps are compared/ordered with unixepoch(...,'subsec') rather than as
// raw strings because stored RFC3339Nano values have variable-width fractions
// (e.g. "...:00Z" sorts after "...:00.5Z" lexicographically).
func (s *Store) ListSessionsByUser(userID string) ([]model.Session, error) {
	rows, err := s.DB.Query(`SELECT id_hash, user_id, expires_at, created_at, user_agent, ip FROM session WHERE user_id = ? AND unixepoch(expires_at, 'subsec') > unixepoch(?, 'subsec') ORDER BY unixepoch(created_at, 'subsec') DESC`, userID, nowStr())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Session
	for rows.Next() {
		var sess model.Session
		var expires, created string
		if err := rows.Scan(&sess.IDHash, &sess.UserID, &expires, &created, &sess.UserAgent, &sess.IP); err != nil {
			return nil, err
		}
		sess.ExpiresAt = parseTimeStr(expires)
		sess.CreatedAt = parseTimeStr(created)
		out = append(out, sess)
	}
	return out, rows.Err()
}

// DeleteExpiredSessions removes expired sessions.
func (s *Store) DeleteExpiredSessions() error {
	_, err := s.DB.Exec(`DELETE FROM session WHERE COALESCE(unixepoch(expires_at, 'subsec'), 0) <= unixepoch(?, 'subsec')`, nowStr())
	return err
}

// ListAllSessions lists active sessions across all users (optionally filtered
// by userID), newest first, with joined username/display name.
func (s *Store) ListAllSessions(userID string) ([]model.Session, error) {
	q := `SELECT s.id_hash, s.user_id, s.expires_at, s.created_at, s.user_agent, s.ip, COALESCE(u.username,''), COALESCE(u.display_name,'')
		FROM session s LEFT JOIN admin_user u ON u.id = s.user_id
		WHERE unixepoch(s.expires_at, 'subsec') > unixepoch(?, 'subsec')`
	args := []any{nowStr()}
	if userID != "" {
		q += ` AND s.user_id = ?`
		args = append(args, userID)
	}
	q += ` ORDER BY unixepoch(s.created_at, 'subsec') DESC`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Session
	for rows.Next() {
		var sess model.Session
		var expires, created string
		if err := rows.Scan(&sess.IDHash, &sess.UserID, &expires, &created, &sess.UserAgent, &sess.IP, &sess.Username, &sess.DisplayName); err != nil {
			return nil, err
		}
		sess.ExpiresAt = parseTimeStr(expires)
		sess.CreatedAt = parseTimeStr(created)
		out = append(out, sess)
	}
	return out, rows.Err()
}
