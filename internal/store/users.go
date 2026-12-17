package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"gitage/internal/model"
)

func scanUser(scanner interface{ Scan(...any) error }) (*model.User, error) {
	var u model.User
	var enabled int
	var created, updated string
	err := scanner.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.Email, &u.Role, &enabled, &created, &updated)
	if err != nil {
		return nil, err
	}
	u.Enabled = enabled != 0
	u.CreatedAt = parseTimeStr(created)
	u.UpdatedAt = parseTimeStr(updated)
	return &u, nil
}

const userCols = `id, username, password_hash, display_name, email, role, enabled, created_at, updated_at`

// CreateUser inserts a user.
func (s *Store) CreateUser(u *model.User) error {
	if u.ID == "" {
		return errors.New("user id required")
	}
	now := time.Now().UTC()
	if u.CreatedAt.IsZero() {
		u.CreatedAt = now
	}
	u.UpdatedAt = now
	enabled := 0
	if u.Enabled {
		enabled = 1
	}
	_, err := s.DB.Exec(`INSERT INTO admin_user (id, username, password_hash, display_name, email, role, enabled, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		u.ID, u.Username, u.PasswordHash, u.DisplayName, u.Email, u.Role, enabled, timeStr(u.CreatedAt), timeStr(u.UpdatedAt))
	if err != nil && isUniqueErr(err) {
		return fmt.Errorf("用户名已存在: %w", err)
	}
	return err
}

// GetUser loads a user by id.
func (s *Store) GetUser(id string) (*model.User, error) {
	row := s.DB.QueryRow(`SELECT `+userCols+` FROM admin_user WHERE id = ?`, id)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

// GetUserByUsername loads a user by username (case-insensitive).
func (s *Store) GetUserByUsername(username string) (*model.User, error) {
	row := s.DB.QueryRow(`SELECT `+userCols+` FROM admin_user WHERE username = ? COLLATE NOCASE`, username)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

// CountUsers returns total users.
func (s *Store) CountUsers() (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM admin_user`).Scan(&n)
	return n, err
}

// CountEnabledAdmins counts enabled admin accounts.
func (s *Store) CountEnabledAdmins() (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM admin_user WHERE role = 'admin' AND enabled = 1`).Scan(&n)
	return n, err
}

// CountUsersByProviderSubject checks identities etc. (not needed).

// ListUsers lists users optionally filtered by keyword, with pagination.
func (s *Store) ListUsers(q string, offset, limit int) ([]model.User, int, error) {
	where := ""
	args := []any{}
	if strings.TrimSpace(q) != "" {
		like := "%" + strings.TrimSpace(q) + "%"
		where = ` WHERE username LIKE ? OR display_name LIKE ? OR email LIKE ?`
		args = append(args, like, like, like)
	}
	var total int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM admin_user`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	qargs := append(append([]any{}, args...), limit, offset)
	rows, err := s.DB.Query(`SELECT `+userCols+` FROM admin_user`+where+` ORDER BY created_at ASC LIMIT ? OFFSET ?`, qargs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []model.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, 0, err
		}
		ids, _ := s.ListIdentitiesByUser(u.ID)
		u.Identities = ids
		out = append(out, *u)
	}
	return out, total, rows.Err()
}

// UpdateUser updates mutable fields of a user.
func (s *Store) UpdateUser(u *model.User) error {
	u.UpdatedAt = time.Now().UTC()
	enabled := 0
	if u.Enabled {
		enabled = 1
	}
	res, err := s.DB.Exec(`UPDATE admin_user SET username=?, password_hash=?, display_name=?, email=?, role=?, enabled=?, updated_at=? WHERE id=?`,
		u.Username, u.PasswordHash, u.DisplayName, u.Email, u.Role, enabled, timeStr(u.UpdatedAt), u.ID)
	if err != nil {
		if isUniqueErr(err) {
			return fmt.Errorf("用户名已存在: %w", err)
		}
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DeleteUser deletes a user by id.
func (s *Store) DeleteUser(id string) error {
	_, err := s.DB.Exec(`DELETE FROM admin_user WHERE id = ?`, id)
	return err
}

// UpdatePasswordHash sets a new password hash.
func (s *Store) UpdatePasswordHash(id, hash string) error {
	_, err := s.DB.Exec(`UPDATE admin_user SET password_hash=?, updated_at=? WHERE id=?`, hash, nowStr(), id)
	return err
}

// ClearOwnerReferences nulls out owner_user_id references when a user is deleted (handled by FK SET NULL too).

// CreateIdentity inserts an auth identity.
func (s *Store) CreateIdentity(id *model.AuthIdentity) error {
	if id.ID == "" {
		id.ID = "idn_" + id.UserID + "_" + id.Provider
	}
	if id.CreatedAt.IsZero() {
		id.CreatedAt = time.Now().UTC()
	}
	_, err := s.DB.Exec(`INSERT INTO auth_identity (id, user_id, provider, subject, email, display_name, raw_json, created_at) VALUES (?,?,?,?,?,?,?,?)`,
		id.ID, id.UserID, id.Provider, id.Subject, id.Email, id.DisplayName, id.RawJSON, timeStr(id.CreatedAt))
	return err
}

// GetIdentityBySubject finds an identity by provider + immutable subject.
func (s *Store) GetIdentityBySubject(provider, subject string) (*model.AuthIdentity, error) {
	var id model.AuthIdentity
	var created string
	err := s.DB.QueryRow(`SELECT id, user_id, provider, subject, email, display_name, raw_json, created_at FROM auth_identity WHERE provider=? AND subject=?`, provider, subject).
		Scan(&id.ID, &id.UserID, &id.Provider, &id.Subject, &id.Email, &id.DisplayName, &id.RawJSON, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	id.CreatedAt = parseTimeStr(created)
	return &id, nil
}

// ListIdentitiesByUser lists identities linked to a user.
func (s *Store) ListIdentitiesByUser(userID string) ([]model.AuthIdentity, error) {
	rows, err := s.DB.Query(`SELECT id, user_id, provider, subject, email, display_name, raw_json, created_at FROM auth_identity WHERE user_id=? ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.AuthIdentity
	for rows.Next() {
		var id model.AuthIdentity
		var created string
		if err := rows.Scan(&id.ID, &id.UserID, &id.Provider, &id.Subject, &id.Email, &id.DisplayName, &id.RawJSON, &created); err != nil {
			return nil, err
		}
		id.CreatedAt = parseTimeStr(created)
		out = append(out, id)
	}
	return out, rows.Err()
}

// DeleteIdentity removes an identity.
func (s *Store) DeleteIdentity(id string) error {
	_, err := s.DB.Exec(`DELETE FROM auth_identity WHERE id = ?`, id)
	return err
}
