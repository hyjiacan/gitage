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
	var enabled, selfRegistered, trusted, pendingApproval, auditor int
	var created, updated string
	err := scanner.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.Email, &u.Role, &enabled, &selfRegistered, &trusted, &pendingApproval, &auditor, &created, &updated)
	if err != nil {
		return nil, err
	}
	u.Enabled = enabled != 0
	u.SelfRegistered = selfRegistered != 0
	u.Trusted = trusted != 0
	u.PendingApproval = pendingApproval != 0
	if u.Role != model.RoleAdmin && auditor != 0 {
		u.Role = model.RoleAuditor
	}
	u.CreatedAt = parseTimeStr(created)
	u.UpdatedAt = parseTimeStr(updated)
	return &u, nil
}

const userCols = `id, username, password_hash, display_name, email, role, enabled, self_registered, trusted, pending_approval, auditor, created_at, updated_at`

// dbRole splits the model role into the legacy DB role column and the auditor flag.
func dbRole(role string) (string, int) {
	if role == model.RoleAuditor {
		return model.RoleUser, 1
	}
	return role, 0
}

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
	selfRegistered := 0
	if u.SelfRegistered {
		selfRegistered = 1
	}
	trusted := 0
	if u.Trusted {
		trusted = 1
	}
	pendingApproval := 0
	if u.PendingApproval {
		pendingApproval = 1
	}
	roleCol, auditorCol := dbRole(u.Role)
	_, err := s.DB.Exec(`INSERT INTO admin_user (id, username, password_hash, display_name, email, role, enabled, self_registered, trusted, pending_approval, auditor, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		u.ID, u.Username, u.PasswordHash, u.DisplayName, u.Email, roleCol, enabled, selfRegistered, trusted, pendingApproval, auditorCol, timeStr(u.CreatedAt), timeStr(u.UpdatedAt))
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

// CountAdmins counts all admin accounts regardless of enabled state.
func (s *Store) CountAdmins() (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM admin_user WHERE role = 'admin'`).Scan(&n)
	return n, err
}

// CountUsersByProviderSubject checks identities etc. (not needed).

// ListUsers lists users optionally filtered by keyword, with pagination.
func (s *Store) ListUsers(q string, offset, limit int) ([]model.User, int, error) {
	return s.ListUsersFiltered(q, "", "", offset, limit)
}

// ListUsersFiltered lists users with optional keyword, status and trusted filters.
// status may be "" (all), "pending" (awaiting approval), "enabled", "disabled";
// trusted may be "" (all), "trusted" or "untrusted".
func (s *Store) ListUsersFiltered(q, status, trusted string, offset, limit int) ([]model.User, int, error) {
	conds := []string{}
	args := []any{}
	if strings.TrimSpace(q) != "" {
		like := "%" + strings.TrimSpace(q) + "%"
		conds = append(conds, `(username LIKE ? OR display_name LIKE ? OR email LIKE ?)`)
		args = append(args, like, like, like)
	}
	switch strings.TrimSpace(status) {
	case "pending":
		conds = append(conds, `pending_approval = 1`)
	case "enabled":
		conds = append(conds, `enabled = 1 AND pending_approval = 0`)
	case "disabled":
		conds = append(conds, `enabled = 0 AND pending_approval = 0`)
	case "untrusted":
		conds = append(conds, `trusted = 0`)
	case "trusted":
		conds = append(conds, `trusted = 1`)
	}
	switch strings.TrimSpace(trusted) {
	case "trusted":
		conds = append(conds, `trusted = 1`)
	case "untrusted":
		conds = append(conds, `trusted = 0`)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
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
	var userIDs []string
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *u)
		userIDs = append(userIDs, u.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()
	idents, err := s.listIdentitiesByUsers(userIDs)
	if err != nil {
		return nil, 0, err
	}
	for i := range out {
		out[i].Identities = idents[out[i].ID]
	}
	return out, total, nil
}

// listIdentitiesByUsers batches identity lookup for a set of users, preserving
// per-user created_at ordering.
func (s *Store) listIdentitiesByUsers(userIDs []string) (map[string][]model.AuthIdentity, error) {
	out := make(map[string][]model.AuthIdentity, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(userIDs)), ",")
	args := make([]any, len(userIDs))
	for i, id := range userIDs {
		args[i] = id
	}
	rows, err := s.DB.Query(`SELECT id, user_id, provider, subject, email, display_name, raw_json, created_at FROM auth_identity WHERE user_id IN (`+placeholders+`) ORDER BY user_id, created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id model.AuthIdentity
		var created string
		if err := rows.Scan(&id.ID, &id.UserID, &id.Provider, &id.Subject, &id.Email, &id.DisplayName, &id.RawJSON, &created); err != nil {
			return nil, err
		}
		id.CreatedAt = parseTimeStr(created)
		out[id.UserID] = append(out[id.UserID], id)
	}
	return out, rows.Err()
}

// UpdateUser updates mutable fields of a user.
func (s *Store) UpdateUser(u *model.User) error {
	ok, err := s.UpdateUserIfKeepAdmin(u, false)
	if err != nil {
		return err
	}
	if !ok {
		return sql.ErrNoRows
	}
	return nil
}

// UpdateUserIfKeepAdmin updates a user atomically. When requireOtherEnabledAdmin
// is true, the UPDATE only applies if at least one other enabled admin exists,
// preventing concurrent demote/disable operations from removing the final admin.
func (s *Store) UpdateUserIfKeepAdmin(u *model.User, requireOtherEnabledAdmin bool) (bool, error) {
	u.UpdatedAt = time.Now().UTC()
	enabled := 0
	if u.Enabled {
		enabled = 1
	}
	selfRegistered := 0
	if u.SelfRegistered {
		selfRegistered = 1
	}
	trusted := 0
	if u.Trusted {
		trusted = 1
	}
	pendingApproval := 0
	if u.PendingApproval {
		pendingApproval = 1
	}
	roleCol, auditorCol := dbRole(u.Role)
	q := `UPDATE admin_user SET username=?, password_hash=?, display_name=?, email=?, role=?, enabled=?, self_registered=?, trusted=?, pending_approval=?, auditor=?, updated_at=? WHERE id=?`
	args := []any{u.Username, u.PasswordHash, u.DisplayName, u.Email, roleCol, enabled, selfRegistered, trusted, pendingApproval, auditorCol, timeStr(u.UpdatedAt), u.ID}
	if requireOtherEnabledAdmin {
		q += ` AND (SELECT COUNT(*) FROM admin_user WHERE role='admin' AND enabled=1 AND id <> ?) >= 1`
		args = append(args, u.ID)
	}
	res, err := s.DB.Exec(q, args...)
	if err != nil {
		if isUniqueErr(err) {
			return false, fmt.Errorf("用户名已存在: %w", err)
		}
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteUser deletes a user by id and its sessions (the session table no longer
// declares a foreign key so session-only external identities can coexist).
func (s *Store) DeleteUser(id string) error {
	if _, err := s.DB.Exec(`DELETE FROM admin_user WHERE id = ?`, id); err != nil {
		return err
	}
	_, err := s.DB.Exec(`DELETE FROM session WHERE user_id = ?`, id)
	return err
}

// DeleteUserIfNotLastAdmin deletes a user atomically, refusing to remove the
// last remaining admin account. It returns false when the row was not deleted
// (missing user or last-admin guard).
func (s *Store) DeleteUserIfNotLastAdmin(id string) (bool, error) {
	res, err := s.DB.Exec(`DELETE FROM admin_user WHERE id = ? AND (role <> 'admin' OR (SELECT COUNT(*) FROM admin_user WHERE role='admin') > 1)`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		_, _ = s.DB.Exec(`DELETE FROM session WHERE user_id = ?`, id)
	}
	return n > 0, nil
}

// UpdatePasswordHash sets a new password hash.
func (s *Store) UpdatePasswordHash(id, hash string) error {
	_, err := s.DB.Exec(`UPDATE admin_user SET password_hash=?, updated_at=? WHERE id=?`, hash, nowStr(), id)
	return err
}

// ListUserOptions searches active users for authorization pickers (limited).
func (s *Store) ListUserOptions(q string, limit int) ([]model.User, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	conds := []string{`pending_approval = 0`}
	args := []any{}
	if strings.TrimSpace(q) != "" {
		like := "%" + strings.TrimSpace(q) + "%"
		conds = append(conds, `(username LIKE ? OR display_name LIKE ?)`)
		args = append(args, like, like)
	}
	args = append(args, limit)
	rows, err := s.DB.Query(`SELECT `+userCols+` FROM admin_user WHERE `+strings.Join(conds, " AND ")+` ORDER BY username COLLATE NOCASE ASC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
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

// UpdateIdentityAttributes refreshes cached email/display name for an identity.
func (s *Store) UpdateIdentityAttributes(id, email, displayName string) error {
	_, err := s.DB.Exec(`UPDATE auth_identity SET email = ?, display_name = ? WHERE id = ?`, email, displayName, id)
	return err
}
