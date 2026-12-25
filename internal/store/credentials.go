package store

import (
	"database/sql"
	"errors"
	"time"

	"gitage/internal/model"
)

const credCols = `c.id, c.platform, c.base_url, c.auth_type, c.username, c.secret_enc, c.name, COALESCE(c.owner_user_id,''), c.enabled, c.created_at, c.updated_at`

func scanCredential(scanner interface{ Scan(...any) error }, withOwner bool) (*model.CredentialView, error) {
	var cv model.CredentialView
	var created, updated, secretEnc string
	var enabled int
	var ownerName sql.NullString
	dest := []any{&cv.ID, &cv.Platform, &cv.BaseURL, &cv.AuthType, &cv.Username, &secretEnc, &cv.Name, &cv.OwnerUserID, &enabled, &created, &updated}
	if withOwner {
		dest = append(dest, &ownerName)
	}
	if err := scanner.Scan(dest...); err != nil {
		return nil, err
	}
	cv.Enabled = enabled != 0
	cv.CreatedAt = parseTimeStr(created)
	cv.UpdatedAt = parseTimeStr(updated)
	if ownerName.Valid {
		cv.OwnerName = ownerName.String
	}
	return &cv, nil
}

// CreateCredential inserts a credential (with encrypted secret).
func (s *Store) CreateCredential(c *model.PlatformCredential) error {
	now := time.Now().UTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	enabled := 0
	if c.Enabled {
		enabled = 1
	}
	_, err := s.DB.Exec(`INSERT INTO platform_credential (id, platform, base_url, auth_type, username, secret_enc, name, owner_user_id, enabled, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.Platform, c.BaseURL, c.AuthType, c.Username, c.SecretEnc, c.Name, nullableString(c.OwnerUserID), enabled, timeStr(c.CreatedAt), timeStr(c.UpdatedAt))
	if err != nil && isUniqueErr(err) {
		return model.ErrConflict("同名凭据已存在（平台 + 地址 + 名称）")
	}
	return err
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// GetCredential returns the full credential (including encrypted secret) by id.
func (s *Store) GetCredential(id string) (*model.PlatformCredential, error) {
	var c model.PlatformCredential
	var owner sql.NullString
	var enabled int
	var created, updated string
	err := s.DB.QueryRow(`SELECT id, platform, base_url, auth_type, username, secret_enc, name, owner_user_id, enabled, created_at, updated_at FROM platform_credential WHERE id = ?`, id).
		Scan(&c.ID, &c.Platform, &c.BaseURL, &c.AuthType, &c.Username, &c.SecretEnc, &c.Name, &owner, &enabled, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.OwnerUserID = owner.String
	c.Enabled = enabled != 0
	c.CreatedAt = parseTimeStr(created)
	c.UpdatedAt = parseTimeStr(updated)
	return &c, nil
}

// UpdateCredential updates a credential.
func (s *Store) UpdateCredential(c *model.PlatformCredential) error {
	c.UpdatedAt = time.Now().UTC()
	enabled := 0
	if c.Enabled {
		enabled = 1
	}
	_, err := s.DB.Exec(`UPDATE platform_credential SET platform=?, base_url=?, auth_type=?, username=?, secret_enc=?, name=?, enabled=?, updated_at=? WHERE id=?`,
		c.Platform, c.BaseURL, c.AuthType, c.Username, c.SecretEnc, c.Name, enabled, timeStr(c.UpdatedAt), c.ID)
	if err != nil && isUniqueErr(err) {
		return model.ErrConflict("同名凭据已存在（平台 + 地址 + 名称）")
	}
	return err
}

// SetCredentialEnabled force-enables or disables a credential (admin governance).
func (s *Store) SetCredentialEnabled(id string, enabled bool) (bool, error) {
	v := 0
	if enabled {
		v = 1
	}
	res, err := s.DB.Exec(`UPDATE platform_credential SET enabled=?, updated_at=? WHERE id=?`, v, nowStr(), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// CountCredentialsByOwner returns the number of credentials owned by a user.
func (s *Store) CountCredentialsByOwner(ownerID string) (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM platform_credential WHERE owner_user_id = ?`, ownerID).Scan(&n)
	return n, err
}

// DeleteCredential deletes a credential if it has no bindings.
func (s *Store) DeleteCredential(id string) error {
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM repository_binding WHERE credential_id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return model.ErrConflict("该凭据仍被仓库绑定使用，请先解绑仓库")
	}
	_, err := s.DB.Exec(`DELETE FROM platform_credential WHERE id = ?`, id)
	return err
}

// ListCredentials returns credentials (masked views); if ownerID != "" filters by owner.
func (s *Store) ListCredentials(ownerID string) ([]model.CredentialView, error) {
	q := `SELECT ` + credCols + `, u.username FROM platform_credential c LEFT JOIN admin_user u ON u.id = c.owner_user_id`
	args := []any{}
	if ownerID != "" {
		q += ` WHERE c.owner_user_id = ?`
		args = append(args, ownerID)
	}
	q += ` ORDER BY c.created_at ASC`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.CredentialView
	for rows.Next() {
		cv, err := scanCredential(rows, true)
		if err != nil {
			return nil, err
		}
		out = append(out, *cv)
	}
	return out, rows.Err()
}

// CredentialSecret loads the encrypted secret for a credential.
func (s *Store) CredentialSecret(id string) (secretEnc string, platform, baseURL, authType, username string, err error) {
	err = s.DB.QueryRow(`SELECT secret_enc, platform, base_url, auth_type, username FROM platform_credential WHERE id = ?`, id).
		Scan(&secretEnc, &platform, &baseURL, &authType, &username)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", "", "", nil
	}
	return
}

// ---- Repository bindings ----

const bindingCols = `b.id, b.credential_id, COALESCE(c.name,''), COALESCE(c.platform,''), b.owner, b.repo, b.branch, b.branch_key, b.webhook_secret_enc, b.hook_url, b.hook_name, b.webhook_id, b.enabled, COALESCE(b.owner_user_id,''), b.visibility, b.auto_deploy, COALESCE(u.username,''), COALESCE(c.enabled, 0), b.created_at, b.updated_at`

func scanBinding(scanner interface{ Scan(...any) error }) (*model.RepositoryBinding, error) {
	var b model.RepositoryBinding
	var enabled, autoDeploy, credEnabled int
	var created, updated string
	err := scanner.Scan(&b.ID, &b.CredentialID, &b.CredentialName, &b.Platform, &b.Owner, &b.Repo, &b.Branch, &b.BranchKey, &b.WebhookSecretEnc, &b.HookURL, &b.HookName, &b.WebhookID, &enabled, &b.OwnerUserID, &b.Visibility, &autoDeploy, &b.OwnerUsername, &credEnabled, &created, &updated)
	if err != nil {
		return nil, err
	}
	b.Enabled = enabled != 0
	b.AutoDeploy = autoDeploy != 0
	b.CredentialEnabled = credEnabled != 0
	if !model.ValidVisibility(b.Visibility) {
		b.Visibility = model.VisibilityPublic
	}
	b.HookNameEffective = model.EffectiveHookName(b.HookName, b.Owner, b.Repo, b.Branch)
	b.CreatedAt = parseTimeStr(created)
	b.UpdatedAt = parseTimeStr(updated)
	return &b, nil
}

const bindingSelect = `SELECT ` + bindingCols + ` FROM repository_binding b LEFT JOIN platform_credential c ON c.id = b.credential_id LEFT JOIN admin_user u ON u.id = b.owner_user_id`

// CreateBinding inserts a binding.
func (s *Store) CreateBinding(b *model.RepositoryBinding) error {
	now := time.Now().UTC()
	if b.CreatedAt.IsZero() {
		b.CreatedAt = now
	}
	b.UpdatedAt = now
	enabled := 0
	if b.Enabled {
		enabled = 1
	}
	autoDeploy := 0
	if b.AutoDeploy {
		autoDeploy = 1
	}
	if b.Visibility == "" {
		b.Visibility = model.VisibilityPublic
	}
	_, err := s.DB.Exec(`INSERT INTO repository_binding (id, credential_id, owner, repo, branch, branch_key, webhook_secret_enc, hook_url, hook_name, webhook_id, enabled, owner_user_id, visibility, auto_deploy, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		b.ID, b.CredentialID, b.Owner, b.Repo, b.Branch, b.BranchKey, b.WebhookSecretEnc, b.HookURL, b.HookName, b.WebhookID, enabled, nullableString(b.OwnerUserID), b.Visibility, autoDeploy, timeStr(b.CreatedAt), timeStr(b.UpdatedAt))
	if err != nil && isUniqueErr(err) {
		return model.ErrConflict("该仓库分支已绑定")
	}
	if err == nil {
		b.HookNameEffective = model.EffectiveHookName(b.HookName, b.Owner, b.Repo, b.Branch)
	}
	return err
}

// GetBinding loads a binding with credential joins.
func (s *Store) GetBinding(id string) (*model.RepositoryBinding, error) {
	row := s.DB.QueryRow(bindingSelect+` WHERE b.id = ?`, id)
	b, err := scanBinding(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// UpdateBinding updates mutable binding fields.
func (s *Store) UpdateBinding(b *model.RepositoryBinding) error {
	b.UpdatedAt = time.Now().UTC()
	enabled := 0
	if b.Enabled {
		enabled = 1
	}
	autoDeploy := 0
	if b.AutoDeploy {
		autoDeploy = 1
	}
	if b.Visibility == "" {
		b.Visibility = model.VisibilityPublic
	}
	_, err := s.DB.Exec(`UPDATE repository_binding SET credential_id=?, owner=?, repo=?, branch=?, branch_key=?, webhook_secret_enc=?, hook_url=?, hook_name=?, webhook_id=?, enabled=?, visibility=?, auto_deploy=?, updated_at=? WHERE id=?`,
		b.CredentialID, b.Owner, b.Repo, b.Branch, b.BranchKey, b.WebhookSecretEnc, b.HookURL, b.HookName, b.WebhookID, enabled, b.Visibility, autoDeploy, timeStr(b.UpdatedAt), b.ID)
	if err != nil && isUniqueErr(err) {
		return model.ErrConflict("该仓库分支已绑定")
	}
	if err == nil {
		b.HookNameEffective = model.EffectiveHookName(b.HookName, b.Owner, b.Repo, b.Branch)
	}
	return err
}

// TransferBindingOwner changes the owner user of a binding (admin governance).
func (s *Store) TransferBindingOwner(id, userID string) (bool, error) {
	res, err := s.DB.Exec(`UPDATE repository_binding SET owner_user_id=?, updated_at=? WHERE id=?`, nullableString(userID), nowStr(), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteBinding deletes a binding (tasks cascade).
func (s *Store) DeleteBinding(id string) error {
	_, err := s.DB.Exec(`DELETE FROM repository_binding WHERE id = ?`, id)
	return err
}

// ListBindings lists bindings; ownerID != "" filters by owner; optional owner/repo filters.
func (s *Store) ListBindings(ownerID, owner, repo string) ([]model.RepositoryBinding, error) {
	q := bindingSelect + ` WHERE 1=1`
	args := []any{}
	if ownerID != "" {
		q += ` AND b.owner_user_id = ?`
		args = append(args, ownerID)
	}
	if owner != "" {
		q += ` AND b.owner = ?`
		args = append(args, owner)
	}
	if repo != "" {
		q += ` AND b.repo = ?`
		args = append(args, repo)
	}
	q += ` ORDER BY b.created_at ASC`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.RepositoryBinding
	for rows.Next() {
		b, err := scanBinding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// ListBindingsByRepo returns all bindings for owner/repo (used by webhook resolution).
func (s *Store) ListBindingsByRepo(owner, repo string) ([]model.RepositoryBinding, error) {
	return s.ListBindings("", owner, repo)
}

// CountBindingsByOwner returns the number of bindings owned by a user.
func (s *Store) CountBindingsByOwner(ownerID string) (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM repository_binding WHERE owner_user_id = ?`, ownerID).Scan(&n)
	return n, err
}

// BindingPlatformForBranch returns the platform of the credential referenced by
// the binding for owner/repo/branchKey. It returns "" when no binding exists.
// Enabled bindings are preferred when multiple exist.
func (s *Store) BindingPlatformForBranch(owner, repo, branchKey string) (string, error) {
	p, _, err := s.BindingSourceForBranch(owner, repo, branchKey)
	return p, err
}

// BindingSourceForBranch returns the platform and credential base URL of the
// binding for owner/repo/branchKey. Both values are empty when no binding or
// credential exists. Enabled bindings are preferred when multiple exist.
func (s *Store) BindingSourceForBranch(owner, repo, branchKey string) (platformName, baseURL string, err error) {
	err = s.DB.QueryRow(`SELECT COALESCE(c.platform, ''), COALESCE(c.base_url, '') FROM repository_binding b LEFT JOIN platform_credential c ON c.id = b.credential_id
		WHERE b.owner = ? AND b.repo = ? AND b.branch_key = ?
		ORDER BY b.enabled DESC, b.updated_at DESC LIMIT 1`, owner, repo, branchKey).Scan(&platformName, &baseURL)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	return platformName, baseURL, nil
}

// ---- Binding visibility authorized users ----

// SetBindingVisibilityUsers replaces the authorized user list for a restricted binding.
func (s *Store) SetBindingVisibilityUsers(bindingID string, userIDs []string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM repository_visibility_user WHERE binding_id = ?`, bindingID); err != nil {
		_ = tx.Rollback()
		return err
	}
	now := nowStr()
	seen := map[string]bool{}
	for _, uid := range userIDs {
		if uid == "" || seen[uid] {
			continue
		}
		seen[uid] = true
		if _, err := tx.Exec(`INSERT INTO repository_visibility_user (binding_id, user_id, created_at) VALUES (?,?,?)`, bindingID, uid, now); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ListBindingVisibilityUsers returns users explicitly authorized for a binding.
func (s *Store) ListBindingVisibilityUsers(bindingID string) ([]model.User, error) {
	rows, err := s.DB.Query(`SELECT u.id, u.username, u.display_name, u.email FROM repository_visibility_user v JOIN admin_user u ON u.id = v.user_id WHERE v.binding_id = ? ORDER BY u.username COLLATE NOCASE ASC`, bindingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.User
	for rows.Next() {
		var u model.User
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// BindingAllowsUser reports whether userID is explicitly authorized for a binding.
func (s *Store) BindingAllowsUser(bindingID, userID string) (bool, error) {
	if userID == "" {
		return false, nil
	}
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM repository_visibility_user WHERE binding_id = ? AND user_id = ?`, bindingID, userID).Scan(&n)
	return n > 0, err
}
