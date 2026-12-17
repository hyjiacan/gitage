package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

// AdminService provides user administration, system config views, and health checks.
type AdminService struct {
	Store     *store.Store
	Auth      *AuthService
	Cfg       *platform.Config
	Content   *ContentService
	Deploy    *DeployService
	Box       *platform.SecretBox
	Log       *platform.Logger
	StartedAt time.Time
	Version   string
}

func NewAdminService(st *store.Store, auth *AuthService, cfg *platform.Config, content *ContentService, deploy *DeployService, box *platform.SecretBox, log *platform.Logger, version string) *AdminService {
	return &AdminService{Store: st, Auth: auth, Cfg: cfg, Content: content, Deploy: deploy, Box: box, Log: log, StartedAt: time.Now(), Version: version}
}

// LoadRuntimeOverrides applies runtime settings stored in SQLite onto the config.
func LoadRuntimeOverrides(st *store.Store, cfg *platform.Config) {
	if v, ok, err := st.GetSetting("site.name"); err == nil && ok && strings.TrimSpace(v) != "" {
		cfg.Site.Name = v
	}
	if v, ok, err := st.GetSetting("site.description"); err == nil && ok && strings.TrimSpace(v) != "" {
		cfg.Site.Description = v
	}
	if v, ok, err := st.GetSetting("preview.kkfileview_url"); err == nil && ok {
		cfg.Preview.KKFileViewURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
}

// UserInput is the admin user creation payload.
type UserInput struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Role        string `json:"role"`
}

// UserUpdateInput is the admin user update payload.
type UserUpdateInput struct {
	DisplayName *string `json:"displayName"`
	Email       *string `json:"email"`
	Role        *string `json:"role"`
	Enabled     *bool   `json:"enabled"`
}

// ListUsers returns paginated users.
func (a *AdminService) ListUsers(q string, page, pageSize int) ([]model.User, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return a.Store.ListUsers(q, (page-1)*pageSize, pageSize)
}

// GetUser returns one user.
func (a *AdminService) GetUser(id string) (*model.User, error) {
	u, err := a.Store.GetUser(id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, model.ErrNotFound("用户不存在")
	}
	if ids, err := a.Store.ListIdentitiesByUser(id); err == nil {
		u.Identities = ids
	}
	return u, nil
}

// CreateUser creates a local user account.
func (a *AdminService) CreateUser(actor *model.User, ip string, in UserInput) (*model.User, error) {
	in.Username = strings.TrimSpace(in.Username)
	if err := ValidateUsername(in.Username); err != nil {
		return nil, err
	}
	if err := ValidatePassword(in.Password); err != nil {
		return nil, err
	}
	if in.Role == "" {
		in.Role = model.RoleUser
	}
	if in.Role != model.RoleAdmin && in.Role != model.RoleUser {
		return nil, model.ValidationField("role", "角色允许 admin 或 user")
	}
	ex, err := a.Store.GetUserByUsername(in.Username)
	if err != nil {
		return nil, err
	}
	if ex != nil {
		return nil, model.ErrConflict("用户名已存在")
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	display := strings.TrimSpace(in.DisplayName)
	if display == "" {
		display = in.Username
	}
	u := &model.User{
		ID:           platform.NewID("usr"),
		Username:     in.Username,
		PasswordHash: hash,
		DisplayName:  display,
		Email:        strings.TrimSpace(in.Email),
		Role:         in.Role,
		Enabled:      true,
	}
	if err := a.Store.CreateUser(u); err != nil {
		writeAudit(a.Store, actor.ID, actor.Username, "user.create", in.Username, "failure", ip, "")
		return nil, err
	}
	writeAudit(a.Store, actor.ID, actor.Username, "user.create", u.ID, "success", ip, "username="+u.Username+" role="+u.Role)
	return u, nil
}

// UpdateUser updates displayName/email/role/enabled with last-admin safeguards.
func (a *AdminService) UpdateUser(actor *model.User, ip, id string, in UserUpdateInput) (*model.User, error) {
	u, err := a.Store.GetUser(id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, model.ErrNotFound("用户不存在")
	}
	demotingAdmin := false
	disablingAdmin := false
	if in.DisplayName != nil {
		u.DisplayName = strings.TrimSpace(*in.DisplayName)
	}
	if in.Email != nil {
		u.Email = strings.TrimSpace(*in.Email)
	}
	if in.Role != nil {
		if *in.Role != model.RoleAdmin && *in.Role != model.RoleUser {
			return nil, model.ValidationField("role", "角色允许 admin 或 user")
		}
		if u.Role == model.RoleAdmin && *in.Role != model.RoleAdmin {
			demotingAdmin = true
		}
		u.Role = *in.Role
	}
	if in.Enabled != nil {
		if u.Role == model.RoleAdmin && u.Enabled && !*in.Enabled {
			disablingAdmin = true
		}
		u.Enabled = *in.Enabled
	}
	if demotingAdmin || disablingAdmin {
		if u.ID == actor.ID {
			return nil, model.ErrConflict("不能降级或禁用当前登录的管理员账号")
		}
		n, err := a.Store.CountEnabledAdmins()
		if err != nil {
			return nil, err
		}
		if n <= 1 {
			return nil, model.ErrConflict("至少保留一个可用的管理员账号")
		}
	}
	if err := a.Store.UpdateUser(u); err != nil {
		return nil, err
	}
	if ids, err := a.Store.ListIdentitiesByUser(u.ID); err == nil {
		u.Identities = ids
	}
	writeAudit(a.Store, actor.ID, actor.Username, "user.update", u.ID, "success", ip, "")
	return u, nil
}

// DeleteUser deletes a user with safeguards.
func (a *AdminService) DeleteUser(actor *model.User, ip, id string) error {
	u, err := a.Store.GetUser(id)
	if err != nil {
		return err
	}
	if u == nil {
		return model.ErrNotFound("用户不存在")
	}
	if u.ID == actor.ID {
		return model.ErrConflict("不能删除当前登录的账号")
	}
	if u.Role == model.RoleAdmin {
		n, err := a.Store.CountEnabledAdmins()
		if err != nil {
			return err
		}
		if u.Enabled && n <= 1 {
			return model.ErrConflict("至少保留一个可用的管理员账号")
		}
	}
	if err := a.Store.DeleteUser(id); err != nil {
		return err
	}
	writeAudit(a.Store, actor.ID, actor.Username, "user.delete", u.ID, "success", ip, "username="+u.Username)
	return nil
}

// ResetPassword sets a new password for a user and invalidates their sessions.
func (a *AdminService) ResetPassword(actor *model.User, ip, id, newPassword string) error {
	u, err := a.Store.GetUser(id)
	if err != nil {
		return err
	}
	if u == nil {
		return model.ErrNotFound("用户不存在")
	}
	if err := ValidatePassword(newPassword); err != nil {
		return err
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := a.Store.UpdatePasswordHash(id, hash); err != nil {
		return err
	}
	_ = a.Store.DeleteSessionsByUser(id, "")
	writeAudit(a.Store, actor.ID, actor.Username, "user.reset_password", u.ID, "success", ip, "username="+u.Username)
	return nil
}

// ToggleUser enables/disables a user.
func (a *AdminService) ToggleUser(actor *model.User, ip, id string) (*model.User, error) {
	u, err := a.Store.GetUser(id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, model.ErrNotFound("用户不存在")
	}
	newEnabled := !u.Enabled
	if !newEnabled {
		if u.ID == actor.ID {
			return nil, model.ErrConflict("不能禁用当前登录的账号")
		}
		if u.Role == model.RoleAdmin {
			n, err := a.Store.CountEnabledAdmins()
			if err != nil {
				return nil, err
			}
			if n <= 1 {
				return nil, model.ErrConflict("至少保留一个可用的管理员账号")
			}
		}
	}
	u.Enabled = newEnabled
	if err := a.Store.UpdateUser(u); err != nil {
		return nil, err
	}
	if !newEnabled {
		_ = a.Store.DeleteSessionsByUser(u.ID, "")
	}
	writeAudit(a.Store, actor.ID, actor.Username, "user.toggle", u.ID, "success", ip, "enabled="+boolStr(newEnabled))
	return u, nil
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// ConfigView returns the redacted system configuration view.
func (a *AdminService) ConfigView() map[string]any {
	cfg := a.Cfg
	secretState := func(v string) string {
		if strings.TrimSpace(v) == "" {
			return ""
		}
		return "***"
	}
	dirWritable := func(d string) bool {
		if d == "" {
			return false
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return false
		}
		f, err := os.CreateTemp(d, ".write-test-*")
		if err != nil {
			return false
		}
		name := f.Name()
		f.Close()
		_ = os.Remove(name)
		return true
	}
	return map[string]any{
		"site": map[string]any{
			"name":        cfg.Site.Name,
			"description": cfg.Site.Description,
		},
		"server": map[string]any{
			"host":      cfg.Server.Host,
			"port":      cfg.Server.Port,
			"publicUrl": cfg.Server.PublicURL,
		},
		"preview": map[string]any{
			"kkfileviewUrl": cfg.Preview.KKFileViewURL,
		},
		"paths": map[string]any{
			"projectRoot":  cfg.Paths.ProjectRoot,
			"checkoutRoot": cfg.Paths.CheckoutRoot,
			"logDir":       cfg.Paths.LogDir,
			"dataDir":      cfg.Paths.DataDir,
			"database":     cfg.Database.Path,
			"readonly":     true,
			"writable": map[string]bool{
				"projectRoot":  dirWritable(cfg.Paths.ProjectRoot),
				"checkoutRoot": dirWritable(cfg.Paths.CheckoutRoot),
				"logDir":       dirWritable(cfg.Paths.LogDir),
				"dataDir":      dirWritable(cfg.Paths.DataDir),
			},
		},
		"security": map[string]any{
			"masterKeyConfigured": a.Box.Enabled(),
			"masterKeyId":         a.Box.KeyID(),
			"cookieSecure":        cfg.CookieSecureEnabled(),
			"sessionTtlHours":     cfg.Security.SessionTTLHours,
			"loginRateLimit":      cfg.Security.LoginRateLimit,
		},
		"auth": map[string]any{
			"local": map[string]any{"enabled": cfg.LocalAuthEnabled()},
			"oidc": map[string]any{
				"enabled":             cfg.Auth.OIDC.Enabled,
				"issuerUrl":           cfg.Auth.OIDC.IssuerURL,
				"clientId":            cfg.Auth.OIDC.ClientID,
				"clientSecret":        secretState(cfg.Auth.OIDC.ClientSecret),
				"allowedEmailDomains": nonNilSlice(cfg.Auth.OIDC.AllowedEmailDomains),
			},
			"oauth2": map[string]any{
				"enabled":             cfg.Auth.OAuth2.Enabled,
				"authUrl":             cfg.Auth.OAuth2.AuthURL,
				"tokenUrl":            cfg.Auth.OAuth2.TokenURL,
				"userinfoUrl":         cfg.Auth.OAuth2.UserinfoURL,
				"clientId":            cfg.Auth.OAuth2.ClientID,
				"clientSecret":        secretState(cfg.Auth.OAuth2.ClientSecret),
				"allowedEmailDomains": nonNilSlice(cfg.Auth.OAuth2.AllowedEmailDomains),
			},
			"ldap": map[string]any{
				"enabled":             cfg.Auth.LDAP.Enabled,
				"url":                 cfg.Auth.LDAP.URL,
				"startTls":            cfg.Auth.LDAP.StartTLS,
				"bindDn":              cfg.Auth.LDAP.BindDN,
				"bindPassword":        secretState(cfg.Auth.LDAP.BindPassword),
				"baseDn":              cfg.Auth.LDAP.BaseDN,
				"userFilter":          cfg.Auth.LDAP.UserFilter,
				"allowedEmailDomains": nonNilSlice(cfg.Auth.LDAP.AllowedEmailDomains),
			},
		},
		"deploy": map[string]any{
			"maxConcurrent": cfg.Deploy.MaxConcurrent,
		},
		"fileInfo": map[string]any{
			"mode":                  cfg.FileInfo.Mode,
			"initialScanDays":       cfg.FileInfo.InitialScanDays,
			"initialScanMaxCommits": cfg.FileInfo.InitialScanMaxCommits,
		},
		"log": map[string]any{
			"level": cfg.Log.Level,
			"file":  cfg.Log.File,
		},
		"runtimeEditableKeys": []string{"site.name", "site.description", "preview.kkfileview_url"},
	}
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// RuntimeConfigPatch is the runtime-editable subset.
type RuntimeConfigPatch struct {
	SiteName        *string `json:"site.name"`
	SiteDescription *string `json:"site.description"`
	KKFileViewURL   *string `json:"preview.kkfileview_url"`
}

// UpdateRuntimeConfig applies runtime-editable settings persisted in SQLite.
func (a *AdminService) UpdateRuntimeConfig(actor *model.User, ip string, patch map[string]any) error {
	allowed := map[string]bool{"site.name": true, "site.description": true, "preview.kkfileview_url": true}
	for k, v := range patch {
		if !allowed[k] {
			return model.ValidationField(k, "该配置项不支持运行期修改")
		}
		s, ok := v.(string)
		if !ok {
			return model.ValidationField(k, "值必须为字符串")
		}
		s = strings.TrimSpace(s)
		if k == "site.name" && s == "" {
			return model.ValidationField(k, "站点名称不能为空")
		}
		if k == "preview.kkfileview_url" {
			s = strings.TrimRight(s, "/")
			if s != "" && !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
				return model.ValidationField(k, "kkFileView 地址必须以 http:// 或 https:// 开头")
			}
		}
		if err := a.Store.SetSetting(k, s); err != nil {
			return err
		}
		switch k {
		case "site.name":
			a.Cfg.Site.Name = s
		case "site.description":
			a.Cfg.Site.Description = s
		case "preview.kkfileview_url":
			a.Cfg.Preview.KKFileViewURL = s
		}
	}
	writeAudit(a.Store, actor.ID, actor.Username, "config.update", "runtime", "success", ip, strings.Join(mapKeys(patch), ","))
	return nil
}

func mapKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// Health returns system health information.
func (a *AdminService) Health() map[string]any {
	dbOK := a.Store.Ping() == nil
	writable := func(d string) bool {
		if d == "" {
			return false
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return false
		}
		f, err := os.CreateTemp(d, ".health-*")
		if err != nil {
			return false
		}
		name := f.Name()
		f.Close()
		_ = os.Remove(name)
		return true
	}
	tasks, _, _ := a.Store.ListDeployTasks(store.TaskFilter{Status: model.TaskRunning, Page: 1, PageSize: 1})
	queued, _, _ := a.Store.ListDeployTasks(store.TaskFilter{Status: model.TaskQueued, Page: 1, PageSize: 1})
	indexedBranches := 0
	if snap, _, err := a.Content.ListProjects("", "name", 1, 200); err == nil {
		for _, p := range snap {
			if st, _ := a.Store.GetIndexState(p.Owner, p.Repo, p.BranchKey); st != nil && st.Status == "ready" {
				indexedBranches++
			}
		}
	}
	status := "ok"
	if !dbOK {
		status = "degraded"
	}
	return map[string]any{
		"status": status,
		"database": map[string]any{
			"ok":   dbOK,
			"path": a.Cfg.Database.Path,
		},
		"paths": map[string]any{
			"projectRoot":  map[string]any{"path": a.Cfg.Paths.ProjectRoot, "writable": writable(a.Cfg.Paths.ProjectRoot)},
			"checkoutRoot": map[string]any{"path": a.Cfg.Paths.CheckoutRoot, "writable": writable(a.Cfg.Paths.CheckoutRoot)},
			"logDir":       map[string]any{"path": a.Cfg.Paths.LogDir, "writable": writable(a.Cfg.Paths.LogDir)},
			"dataDir":      map[string]any{"path": a.Cfg.Paths.DataDir, "writable": writable(a.Cfg.Paths.DataDir)},
		},
		"deploy": map[string]any{
			"running":       len(tasks),
			"queued":        len(queued),
			"maxConcurrent": a.Cfg.Deploy.MaxConcurrent,
		},
		"fileInfo": map[string]any{
			"mode":            a.Cfg.FileInfo.Mode,
			"indexedBranches": indexedBranches,
		},
		"version":       a.Version,
		"uptimeSeconds": int(time.Since(a.StartedAt).Seconds()),
	}
}

// RebuildCaches clears derived caches and metadata index, then re-scans projects and re-triggers backfill.
func (a *AdminService) RebuildCaches(ctx context.Context, actor *model.User, ip string) (map[string]any, error) {
	start := time.Now()
	if err := a.Content.ClearFileMetaAndRebuild(); err != nil {
		return nil, err
	}
	projects, branches, err := a.Content.RebuildIndex()
	if err != nil {
		return nil, err
	}
	if a.Cfg.FileInfo.Mode == model.FileInfoIndexed {
		go func() {
			bctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			a.Content.BackfillIndexed(bctx)
		}()
	}
	writeAudit(a.Store, actor.ID, actor.Username, "cache.rebuild", "all", "success", ip, "")
	return map[string]any{
		"ok":        true,
		"projects":  projects,
		"branches":  branches,
		"elapsedMs": time.Since(start).Milliseconds(),
	}, nil
}

var _ = filepath.Join
