package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

// PlatformService manages Git platform credentials, repository bindings, and hooks.
type PlatformService struct {
	Store *store.Store
	Cfg   *platform.Config
	Box   *platform.SecretBox
	Log   *platform.Logger
}

func NewPlatformService(st *store.Store, cfg *platform.Config, box *platform.SecretBox, log *platform.Logger) *PlatformService {
	return &PlatformService{Store: st, Cfg: cfg, Box: box, Log: log}
}

// CredentialInput is the request payload for creating/updating a credential.
type CredentialInput struct {
	Platform string `json:"platform"`
	BaseURL  string `json:"baseUrl"`
	AuthType string `json:"authType"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Secret   string `json:"secret"`
}

func validateCredentialInput(in *CredentialInput, isCreate bool, actor *model.User) error {
	if !model.ValidPlatform(in.Platform) {
		return model.ValidationField("platform", "不支持的平台，允许 gitea/gogs/gitlab/github")
	}
	in.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if in.BaseURL == "" {
		return model.ValidationField("baseUrl", "平台地址不能为空")
	}
	u, err := url.Parse(in.BaseURL)
	if err != nil {
		return model.ValidationField("baseUrl", "平台地址格式不正确")
	}
	isAdmin := actor != nil && actor.Role == model.RoleAdmin
	scheme := strings.ToLower(u.Scheme)
	if scheme == "file" {
		if !isAdmin {
			return model.ValidationField("baseUrl", "平台地址仅支持 http/https；file:// 本地镜像仅管理员可用")
		}
		// Allow local file paths only; reject UNC-style file://host/share URLs.
		if u.Host != "" || u.Path == "" {
			return model.ValidationField("baseUrl", "file:// 地址仅支持本机路径（不支持 file://host/share 形式）")
		}
	} else if scheme != "http" && scheme != "https" {
		return model.ValidationField("baseUrl", "平台地址仅支持 http/https（管理员可使用 file:// 本地镜像）")
	} else if u.Host == "" {
		return model.ValidationField("baseUrl", "平台地址格式不正确")
	} else if !isAdmin && blockedNonAdminCredentialHost(u.Hostname()) {
		return model.ValidationField("baseUrl", "平台地址不允许指向本机、链路本地或组播地址")
	}
	if in.AuthType == "" {
		in.AuthType = model.AuthToken
	}
	if !model.ValidAuthType(in.AuthType) {
		return model.ValidationField("authType", "认证方式允许 token 或 basic")
	}
	if in.AuthType == model.AuthBasic && strings.TrimSpace(in.Username) == "" {
		return model.ValidationField("username", "basic 认证必须填写用户名")
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 64 {
		return model.ValidationField("name", "名称必填且不超过 64 个字符")
	}
	if isCreate && in.Secret == "" {
		return model.ValidationField("secret", "密钥/Token 不能为空")
	}
	return nil
}

// blockedNonAdminCredentialHost rejects loopback/link-local/multicast targets
// for non-admin credentials, limiting SSRF surface without blocking LAN Git hosts.
func blockedNonAdminCredentialHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" {
		return true
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast()
	}
	return false
}

// canUsePlatformFeatures reports whether the account may perform platform
// mutations (credentials/bindings/manual deploy): admins always, plus trusted
// regular users when the platform feature master switch is enabled. Auditors
// and untrusted users are rejected.
func canUsePlatformFeatures(actor *model.User) bool {
	if actor == nil || !actor.Enabled {
		return false
	}
	if actor.Role == model.RoleAdmin {
		return true
	}
	if actor.Role == model.RoleAuditor {
		return false
	}
	return actor.Trusted
}

// CheckPlatformAccess enforces platform feature access with clear messages.
func CheckPlatformAccess(cfg *platform.Config, actor *model.User) error {
	if actor == nil || !actor.Enabled {
		return model.ErrForbidden("账号不可用")
	}
	if actor.Role == model.RoleAuditor {
		return model.ErrForbidden("只读审计员无权执行写操作")
	}
	if actor.Role == model.RoleAdmin {
		return nil
	}
	if cfg != nil && !cfg.UserFeaturesEnabled() {
		return model.ErrForbidden("管理员已关闭平台功能，非管理员暂不可使用凭据、仓库绑定与手动部署")
	}
	if !actor.Trusted {
		return model.ErrForbidden("账号未获得平台功能权限（可信用户），请联系管理员授权")
	}
	return nil
}

func (s *PlatformService) ensurePlatformAccess(actor *model.User) error {
	return CheckPlatformAccess(s.Cfg, actor)
}

func ownerValidationError(owner string) error {
	if strings.Contains(owner, "/") && model.IsValidOwnerPath(owner) {
		return model.ValidationField("owner", "owner 格式非法（字母数字开头，仅含字母数字 . _ -，多级子组以 / 分隔）")
	}
	return model.ValidationField("owner", "owner 格式非法（字母数字开头，仅含字母数字 . _ -，支持 GitLab 多级子组 group/sub）")
}

func (s *PlatformService) credentialView(c *model.PlatformCredential, ownerName string) *model.CredentialView {
	v := &model.CredentialView{
		ID:          c.ID,
		Platform:    c.Platform,
		BaseURL:     c.BaseURL,
		AuthType:    c.AuthType,
		Username:    c.Username,
		Name:        c.Name,
		OwnerUserID: c.OwnerUserID,
		OwnerName:   ownerName,
		Enabled:     c.Enabled,
		CreatedAt:   c.CreatedAt,
		UpdatedAt:   c.UpdatedAt,
	}
	if plain, err := s.Box.Decrypt(c.SecretEnc, c.ID, "secret"); err == nil {
		v.SecretMasked, v.SecretLast4 = platform.MaskSecret(plain)
	} else {
		v.SecretMasked = "••••••••"
	}
	return v
}

// CreateCredential creates an encrypted credential owned by the actor.
func (s *PlatformService) CreateCredential(actor *model.User, ip string, in CredentialInput) (*model.CredentialView, error) {
	if err := s.ensurePlatformAccess(actor); err != nil {
		return nil, err
	}
	if err := validateCredentialInput(&in, true, actor); err != nil {
		return nil, err
	}
	if !s.Box.Enabled() {
		return nil, model.ErrMasterKeyNeeded
	}
	if actor.Role != model.RoleAdmin {
		if max := s.Cfg.UserMaxCredentials(); max > 0 {
			n, cerr := s.Store.CountCredentialsByOwner(actor.ID)
			if cerr != nil {
				return nil, cerr
			}
			if n >= max {
				return nil, model.ErrConflict(fmt.Sprintf("已达到凭据数量上限（%d 个），请联系管理员调整配额", max))
			}
		}
	}
	id := platform.NewID("cred")
	enc, err := s.Box.Encrypt(in.Secret, id, "secret")
	if err != nil {
		return nil, err
	}
	c := &model.PlatformCredential{
		ID:          id,
		Platform:    in.Platform,
		BaseURL:     in.BaseURL,
		AuthType:    in.AuthType,
		Username:    strings.TrimSpace(in.Username),
		SecretEnc:   enc,
		Name:        in.Name,
		OwnerUserID: actor.ID,
		Enabled:     true,
	}
	if err := s.Store.CreateCredential(c); err != nil {
		writeAudit(s.Store, actor.ID, actor.Username, "credential.create", c.Name, "failure", ip, "")
		return nil, err
	}
	writeAudit(s.Store, actor.ID, actor.Username, "credential.create", c.ID, "success", ip, c.Platform+" "+c.Name)
	return s.credentialView(c, actor.Username), nil
}

func (s *PlatformService) canManageCredential(actor *model.User, c *model.PlatformCredential) bool {
	return actor.Role == model.RoleAdmin || (c.OwnerUserID != "" && c.OwnerUserID == actor.ID)
}

// UpdateCredential updates a credential owned by actor (or any if admin).
func (s *PlatformService) UpdateCredential(actor *model.User, ip, id string, in CredentialInput) (*model.CredentialView, error) {
	if err := s.ensurePlatformAccess(actor); err != nil {
		return nil, err
	}
	c, err := s.Store.GetCredential(id)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, model.ErrNotFound("凭据不存在")
	}
	if !s.canManageCredential(actor, c) {
		return nil, model.ErrForbidden("无权修改该凭据")
	}
	if !c.Enabled {
		return nil, model.ErrConflict("平台凭据已被管理员禁用，无法修改或使用")
	}
	if in.Platform == "" {
		in.Platform = c.Platform
	}
	if in.BaseURL == "" {
		in.BaseURL = c.BaseURL
	}
	if in.Name == "" {
		in.Name = c.Name
	}
	if in.AuthType == "" {
		in.AuthType = c.AuthType
	}
	if in.Username == "" {
		in.Username = c.Username
	}
	// Allow keeping existing secret when left empty.
	if err := validateCredentialInput(&in, false, actor); err != nil {
		return nil, err
	}
	c.Platform = in.Platform
	c.BaseURL = in.BaseURL
	c.AuthType = in.AuthType
	c.Username = strings.TrimSpace(in.Username)
	c.Name = in.Name
	if in.Secret != "" {
		if !s.Box.Enabled() {
			return nil, model.ErrMasterKeyNeeded
		}
		enc, err := s.Box.Encrypt(in.Secret, c.ID, "secret")
		if err != nil {
			return nil, err
		}
		c.SecretEnc = enc
	}
	if err := s.Store.UpdateCredential(c); err != nil {
		writeAudit(s.Store, actor.ID, actor.Username, "credential.update", c.ID, "failure", ip, "")
		return nil, err
	}
	writeAudit(s.Store, actor.ID, actor.Username, "credential.update", c.ID, "success", ip, "")
	s.scheduleAutoSyncForCredential(c.ID, actor, ip)
	ownerName := ""
	if owner, _ := s.Store.GetUser(c.OwnerUserID); owner != nil {
		ownerName = owner.Username
	}
	return s.credentialView(c, ownerName), nil
}

// DeleteCredential deletes a credential if unused.
func (s *PlatformService) DeleteCredential(actor *model.User, ip, id string) error {
	if err := s.ensurePlatformAccess(actor); err != nil {
		return err
	}
	c, err := s.Store.GetCredential(id)
	if err != nil {
		return err
	}
	if c == nil {
		return model.ErrNotFound("凭据不存在")
	}
	if !s.canManageCredential(actor, c) {
		return model.ErrForbidden("无权删除该凭据")
	}
	if err := s.Store.DeleteCredential(id); err != nil {
		writeAudit(s.Store, actor.ID, actor.Username, "credential.delete", id, "failure", ip, "")
		return err
	}
	writeAudit(s.Store, actor.ID, actor.Username, "credential.delete", id, "success", ip, "")
	return nil
}

// ListCredentials lists credentials visible to actor.
func (s *PlatformService) ListCredentials(actor *model.User, all bool) ([]model.CredentialView, error) {
	var ownerFilter string
	if !(all && actor.Role == model.RoleAdmin) {
		ownerFilter = actor.ID
	}
	views, err := s.Store.ListCredentials(ownerFilter)
	if err != nil {
		return nil, err
	}
	for i := range views {
		if enc, _, _, _, _, err := s.Store.CredentialSecret(views[i].ID); err == nil && enc != "" {
			if plain, err := s.Box.Decrypt(enc, views[i].ID, "secret"); err == nil {
				views[i].SecretMasked, views[i].SecretLast4 = platform.MaskSecret(plain)
			}
		}
	}
	if views == nil {
		views = []model.CredentialView{}
	}
	return views, nil
}

// GetCredentialForActor fetches a credential with ownership check.
func (s *PlatformService) GetCredentialForActor(actor *model.User, id string) (*model.PlatformCredential, error) {
	if err := s.ensurePlatformAccess(actor); err != nil {
		return nil, err
	}
	c, err := s.Store.GetCredential(id)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, model.ErrNotFound("凭据不存在")
	}
	if !s.canManageCredential(actor, c) {
		return nil, model.ErrForbidden("无权访问该凭据")
	}
	if !c.Enabled {
		return nil, model.ErrConflict("平台凭据已被管理员禁用")
	}
	return c, nil
}

// credClient builds a HostClient from a stored credential.
func (s *PlatformService) credClient(c *model.PlatformCredential) (*platform.HostClient, string, error) {
	secret, err := s.Box.Decrypt(c.SecretEnc, c.ID, "secret")
	if err != nil {
		return nil, "", fmt.Errorf("解密凭据失败（请检查主密钥）: %w", err)
	}
	client := platform.NewHostClient(c.Platform, c.BaseURL, c.AuthType, c.Username, secret)
	client.Logger = s.Log.ForComponent(componentPlatform)
	client.CredentialID = c.ID
	if !s.credentialOwnerIsAdmin(c) {
		client.RestrictRedirects = true
	}
	return client, secret, nil
}

// credentialOwnerIsAdmin reports whether the credential belongs to an admin
// account; non-admin credentials get stricter redirect handling.
func (s *PlatformService) credentialOwnerIsAdmin(c *model.PlatformCredential) bool {
	if c == nil || c.OwnerUserID == "" {
		return false
	}
	owner, err := s.Store.GetUser(c.OwnerUserID)
	if err != nil || owner == nil {
		return false
	}
	return owner.Role == model.RoleAdmin
}

// TestCredential validates a stored credential against the platform API.
func (s *PlatformService) TestCredential(actor *model.User, ip, id string) (map[string]any, error) {
	return s.TestCredentialCtx(context.Background(), actor, ip, id)
}

// TestCredentialCtx is TestCredential with a caller-supplied context so request
// correlation identifiers reach platform API failure logs.
func (s *PlatformService) TestCredentialCtx(ctx context.Context, actor *model.User, ip, id string) (map[string]any, error) {
	if err := s.ensurePlatformAccess(actor); err != nil {
		return nil, err
	}
	c, err := s.Store.GetCredential(id)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, model.ErrNotFound("凭据不存在")
	}
	if !s.canManageCredential(actor, c) {
		return nil, model.ErrForbidden("无权访问该凭据")
	}
	if !c.Enabled {
		return nil, model.ErrConflict("平台凭据已被管理员禁用")
	}
	client, _, err := s.credClient(c)
	if err != nil {
		return map[string]any{"ok": false, "message": err.Error()}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	username, err := client.TestConnection(ctx)
	if err != nil {
		writeAudit(s.Store, actor.ID, actor.Username, "credential.test", c.ID, "failure", ip, "")
		return map[string]any{"ok": false, "message": platform.RedactString(err.Error())}, nil
	}
	writeAudit(s.Store, actor.ID, actor.Username, "credential.test", c.ID, "success", ip, "")
	return map[string]any{"ok": true, "message": "连接成功", "username": username}, nil
}

// ListCredentialRepos lists the first page of repositories visible to the
// credential's account (without a search keyword).
func (s *PlatformService) ListCredentialRepos(actor *model.User, credentialID string) ([]model.CredentialRepo, bool, error) {
	return s.ListCredentialReposCtx(context.Background(), actor, credentialID, "")
}

// ListCredentialReposCtx searches repositories visible to the credential's
// account. query is trimmed and length-bounded; empty returns the first page.
// At most 20 repositories are returned; the bool result reports that more
// matches may exist beyond the returned page.
func (s *PlatformService) ListCredentialReposCtx(ctx context.Context, actor *model.User, credentialID, query string) ([]model.CredentialRepo, bool, error) {
	cred, err := s.GetCredentialForActor(actor, credentialID)
	if err != nil {
		return nil, false, err
	}
	client, secret, err := s.credClient(cred)
	if err != nil {
		if errors.Is(err, model.ErrMasterKeyNeeded) {
			return nil, false, model.ErrMasterKeyNeeded
		}
		return nil, false, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	repos, truncated, err := client.ListRepos(ctx, platform.NormalizeRepoSearchQuery(query))
	if err != nil {
		return nil, false, model.NewError(502, model.CodeInternal, "获取平台仓库列表失败: "+platform.RedactString(err.Error(), secret))
	}
	items := make([]model.CredentialRepo, 0, len(repos))
	for _, r := range repos {
		items = append(items, model.CredentialRepo{
			Owner:         r.Owner,
			Repo:          r.Repo,
			FullName:      r.FullName,
			DefaultBranch: r.DefaultBranch,
			Description:   r.Description,
			Private:       r.Private,
			WebURL:        r.WebURL,
		})
	}
	return items, truncated, nil
}

// ListCredentialBranches lists branches for a repository accessible via the credential.
func (s *PlatformService) ListCredentialBranches(actor *model.User, credentialID, owner, repo string) ([]model.CredentialBranch, bool, error) {
	return s.ListCredentialBranchesCtx(context.Background(), actor, credentialID, owner, repo)
}

// ListCredentialBranchesCtx is ListCredentialBranches with a caller-supplied context.
func (s *PlatformService) ListCredentialBranchesCtx(ctx context.Context, actor *model.User, credentialID, owner, repo string) ([]model.CredentialBranch, bool, error) {
	cred, err := s.GetCredentialForActor(actor, credentialID)
	if err != nil {
		return nil, false, err
	}
	owner = strings.TrimSpace(owner)
	repo = strings.TrimSpace(repo)
	if owner == "" || !model.IsValidOwnerPath(owner) {
		return nil, false, ownerValidationError(owner)
	}
	if repo == "" || !model.IsValidOwnerOrRepo(repo) {
		return nil, false, model.ValidationField("repo", "repo 格式非法（字母数字开头，仅含字母数字 . _ -）")
	}
	client, secret, err := s.credClient(cred)
	if err != nil {
		if errors.Is(err, model.ErrMasterKeyNeeded) {
			return nil, false, model.ErrMasterKeyNeeded
		}
		return nil, false, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	branches, truncated, err := client.ListBranches(ctx, owner, repo)
	if err != nil {
		return nil, false, model.NewError(502, model.CodeInternal, "获取平台分支列表失败: "+platform.RedactString(err.Error(), secret))
	}
	items := make([]model.CredentialBranch, 0, len(branches))
	for _, b := range branches {
		items = append(items, model.CredentialBranch{Name: b.Name, Default: b.Default})
	}
	return items, truncated, nil
}

// ---- Bindings ----

// BindingInput is the request payload for creating a binding.
type BindingInput struct {
	CredentialID string `json:"credentialId"`
	Owner        string `json:"owner"`
	Repo         string `json:"repo"`
	Branch       string `json:"branch"`
	RegisterHook bool   `json:"registerHook"`
	Visibility   string `json:"visibility"`
	AutoDeploy   *bool  `json:"autoDeploy"`
	// HookName optionally names the platform hook. It is trimmed; an empty
	// value after trimming means "use the auto-generated default name".
	HookName string `json:"hookName,omitempty"`
}

// BindingUpdateInput updates mutable binding fields.
//
// HookName uses three-state pointer semantics:
//   - nil / omitted: leave the stored hook name unchanged;
//   - non-nil and empty after trimming: clear the custom name, reverting to the
//     auto-generated default name;
//   - non-nil and non-empty after trimming: set the custom hook name.
//
// UpdateBinding only persists binding settings and never mutates the platform
// hook. RegisterHook (or SyncAllHooks) pushes the current effective hook name
// to the platform; callers must re-register the hook to sync a renamed hook.
type BindingUpdateInput struct {
	CredentialID string  `json:"credentialId"`
	Branch       string  `json:"branch"`
	Enabled      *bool   `json:"enabled"`
	Visibility   *string `json:"visibility"`
	AutoDeploy   *bool   `json:"autoDeploy"`
	HookName     *string `json:"hookName,omitempty"`
}

func (s *PlatformService) canManageBinding(actor *model.User, b *model.RepositoryBinding) bool {
	return actor.Role == model.RoleAdmin || (b.OwnerUserID != "" && b.OwnerUserID == actor.ID)
}

// CreateBinding creates a repository binding with a freshly generated webhook secret.
func (s *PlatformService) CreateBinding(actor *model.User, ip string, in BindingInput, publicURL string) (*model.RepositoryBinding, string, error) {
	if err := s.ensurePlatformAccess(actor); err != nil {
		return nil, "", err
	}
	in.Owner = strings.TrimSpace(in.Owner)
	in.Repo = strings.TrimSpace(in.Repo)
	in.Branch = strings.TrimSpace(in.Branch)
	if in.CredentialID == "" {
		return nil, "", model.ValidationField("credentialId", "必须选择平台凭据")
	}
	cred, err := s.GetCredentialForActor(actor, in.CredentialID)
	if err != nil {
		return nil, "", err
	}
	if !model.IsValidOwnerPath(in.Owner) {
		return nil, "", ownerValidationError(in.Owner)
	}
	if !model.IsValidOwnerOrRepo(in.Repo) {
		return nil, "", model.ValidationField("repo", "repo 格式非法（字母数字开头，仅含字母数字 . _ -）")
	}
	if in.Branch == "" {
		in.Branch = "master"
	}
	if err := model.ValidateBranchName(in.Branch); err != nil {
		return nil, "", err
	}
	hookName, err := model.ValidateHookName(in.HookName)
	if err != nil {
		return nil, "", err
	}
	if !s.Box.Enabled() {
		return nil, "", model.ErrMasterKeyNeeded
	}
	if actor.Role != model.RoleAdmin {
		if max := s.Cfg.UserMaxBindings(); max > 0 {
			n, cerr := s.Store.CountBindingsByOwner(actor.ID)
			if cerr != nil {
				return nil, "", cerr
			}
			if n >= max {
				return nil, "", model.ErrConflict(fmt.Sprintf("已达到仓库绑定数量上限（%d 个），请联系管理员调整配额", max))
			}
		}
	}
	visibility := strings.TrimSpace(in.Visibility)
	if visibility == "" {
		visibility = s.Cfg.DefaultVisibility()
	}
	if !model.ValidVisibility(visibility) {
		return nil, "", model.ValidationField("visibility", "visibility 允许 public|logged_in|restricted|admin_only")
	}
	autoDeploy := s.Cfg.DeployAutoEnabledDefault()
	if in.AutoDeploy != nil {
		autoDeploy = *in.AutoDeploy
	}
	bindingID := platform.NewID("bind")
	secret, err := platform.RandomHex(32)
	if err != nil {
		return nil, "", err
	}
	secretEnc, err := s.Box.Encrypt(secret, bindingID, "webhook_secret")
	if err != nil {
		return nil, "", err
	}
	b := &model.RepositoryBinding{
		ID:               bindingID,
		CredentialID:     cred.ID,
		Owner:            in.Owner,
		Repo:             in.Repo,
		Branch:           in.Branch,
		BranchKey:        model.EncodeBranchKey(in.Branch),
		WebhookSecretEnc: secretEnc,
		HookName:         hookName,
		Enabled:          true,
		Visibility:       visibility,
		AutoDeploy:       autoDeploy,
		OwnerUserID:      actor.ID,
	}
	if err := s.Store.CreateBinding(b); err != nil {
		writeAudit(s.Store, actor.ID, actor.Username, "repository.create", in.Owner+"/"+in.Repo, "failure", ip, "")
		return nil, "", err
	}
	writeAudit(s.Store, actor.ID, actor.Username, "repository.create", b.ID, "success", ip, in.Owner+"/"+in.Repo+"@"+in.Branch)
	if in.RegisterHook {
		updated, hookSecret, err := s.RegisterHook(actor, ip, b.ID, publicURL)
		if err != nil {
			return b, "", err
		}
		return updated, hookSecret, nil
	}
	s.scheduleAutoSyncBinding(b.ID, actor, ip)
	return b, "", nil
}

// GetBindingForActor loads a binding with ownership check.
func (s *PlatformService) GetBindingForActor(actor *model.User, id string) (*model.RepositoryBinding, error) {
	if err := s.ensurePlatformAccess(actor); err != nil {
		return nil, err
	}
	b, err := s.Store.GetBinding(id)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, model.ErrNotFound("仓库绑定不存在")
	}
	if !s.canManageBinding(actor, b) {
		return nil, model.ErrForbidden("无权访问该仓库绑定")
	}
	return b, nil
}

// ListBindings lists bindings visible to actor.
func (s *PlatformService) ListBindings(actor *model.User, all bool, owner, repo string) ([]model.RepositoryBinding, error) {
	var ownerFilter string
	if !(all && actor.Role == model.RoleAdmin) {
		ownerFilter = actor.ID
	}
	list, err := s.Store.ListBindings(ownerFilter, owner, repo)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []model.RepositoryBinding{}
	}
	if s.Cfg != nil {
		for i := range list {
			b := &list[i]
			b.ContentSizeBytes = platform.DirSize(BranchDirPath(s.Cfg.Paths.ProjectRoot, b.Owner, b.Repo, b.BranchKey))
			b.CheckoutSizeBytes = platform.DirSize(BranchDirPath(s.Cfg.Paths.CheckoutRoot, b.Owner, b.Repo, b.BranchKey))
			b.SizeBytes = b.ContentSizeBytes + b.CheckoutSizeBytes
		}
	}
	return list, nil
}

// UpdateBinding updates branch/credential/enabled/visibility/auto-deploy and
// the optional hook name. It only persists binding settings in the database and
// never calls the platform API; changing the hook name (or the default name via
// branch/owner/repo changes) does not rename an existing remote hook until
// RegisterHook or SyncAllHooks runs.
func (s *PlatformService) UpdateBinding(actor *model.User, ip, id string, in BindingUpdateInput) (*model.RepositoryBinding, error) {
	b, err := s.GetBindingForActor(actor, id)
	if err != nil {
		return nil, err
	}
	if in.CredentialID != "" && in.CredentialID != b.CredentialID {
		cred, err := s.GetCredentialForActor(actor, in.CredentialID)
		if err != nil {
			return nil, err
		}
		b.CredentialID = cred.ID
	}
	if in.Branch != "" && in.Branch != b.Branch {
		if err := model.ValidateBranchName(in.Branch); err != nil {
			return nil, err
		}
		b.Branch = in.Branch
		b.BranchKey = model.EncodeBranchKey(in.Branch)
	}
	if in.HookName != nil {
		hookName, err := model.ValidateHookName(*in.HookName)
		if err != nil {
			return nil, err
		}
		b.HookName = hookName
	}
	if in.Enabled != nil {
		b.Enabled = *in.Enabled
	}
	if in.Visibility != nil {
		vis := strings.TrimSpace(*in.Visibility)
		if !model.ValidVisibility(vis) {
			return nil, model.ValidationField("visibility", "visibility 允许 public|logged_in|restricted|admin_only")
		}
		b.Visibility = vis
		if vis != model.VisibilityRestricted {
			if err := s.Store.SetBindingVisibilityUsers(b.ID, nil); err != nil {
				return nil, err
			}
		}
	}
	if in.AutoDeploy != nil {
		b.AutoDeploy = *in.AutoDeploy
	}
	if err := s.Store.UpdateBinding(b); err != nil {
		return nil, err
	}
	writeAudit(s.Store, actor.ID, actor.Username, "repository.update", b.ID, "success", ip, "visibility="+b.Visibility)
	return s.Store.GetBinding(id)
}

// DeleteBinding removes a binding, optionally deleting the platform hook first.
func (s *PlatformService) DeleteBinding(actor *model.User, ip, id string, deleteHook bool) error {
	b, err := s.GetBindingForActor(actor, id)
	if err != nil {
		return err
	}
	if deleteHook && b.WebhookID != "" {
		if err := s.deletePlatformHook(b); err != nil {
			writeAudit(s.Store, actor.ID, actor.Username, "hook.delete", b.ID, "failure", ip, "")
			return model.NewError(502, model.CodeInternal, "删除平台 Hook 失败: "+platform.RedactString(err.Error()))
		}
	}
	if !deleteHook && b.WebhookID != "" && s.Cfg.HookAutoSync() {
		// Hook auto-sync: remove the platform hook when the binding is deleted.
		if derr := s.deletePlatformHook(b); derr != nil {
			if s.Log != nil {
				s.Log.ForComponent(componentPlatform).Warn("自动清理平台 Hook 失败", "event", "platform.hook_delete_failed", "bindingId", b.ID, "repo", b.Owner+"/"+b.Repo, "error", platform.ErrorString(derr))
			}
			writeAudit(s.Store, actor.ID, actor.Username, "hook.delete", b.ID, "failure", ip, "auto-sync")
		} else {
			writeAudit(s.Store, "", "system", "hook.delete", b.ID, "success", ip, "auto-sync")
		}
	}
	if err := s.Store.DeleteBinding(b.ID); err != nil {
		return err
	}
	writeAudit(s.Store, actor.ID, actor.Username, "repository.delete", b.ID, "success", ip, "")
	return nil
}

func (s *PlatformService) deletePlatformHook(b *model.RepositoryBinding) error {
	cred, err := s.Store.GetCredential(b.CredentialID)
	if err != nil {
		return err
	}
	if cred == nil {
		return errors.New("凭据不存在")
	}
	client, _, err := s.credClient(cred)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return client.DeleteHook(ctx, b.Owner, b.Repo, b.WebhookID)
}

func hookPublicURL(s *PlatformService, override string) string {
	if override != "" {
		return strings.TrimRight(override, "/")
	}
	return strings.TrimRight(s.Cfg.PublicURL(), "/")
}

// hookAuditNameMaxRunes bounds hook names recorded in audit details.
const hookAuditNameMaxRunes = 64

// truncateHookAuditName shortens a hook name for audit details without
// splitting UTF-8 runes.
func truncateHookAuditName(name string) string {
	runes := []rune(name)
	if len(runes) <= hookAuditNameMaxRunes {
		return name
	}
	return string(runes[:hookAuditNameMaxRunes]) + "…"
}

// hookRegisterAuditDetail formats the non-secret audit detail for hook.register
// records. The hook name is truncated; the webhook secret is never included.
func hookRegisterAuditDetail(hookID, hookName string) string {
	detail := "name=" + truncateHookAuditName(hookName)
	if hookID != "" {
		detail = "hookId=" + hookID + " " + detail
	}
	return detail
}

// RegisterHook idempotently creates or updates the platform hook for a binding.
// It returns the updated binding and the plaintext webhook secret (shown once).
func (s *PlatformService) RegisterHook(actor *model.User, ip, id, publicURLOverride string) (*model.RepositoryBinding, string, error) {
	b, err := s.GetBindingForActor(actor, id)
	if err != nil {
		return nil, "", err
	}
	return s.registerHookCore(b, actor, ip, publicURLOverride)
}

func (s *PlatformService) registerHookCore(b *model.RepositoryBinding, actor *model.User, ip, publicURLOverride string) (*model.RepositoryBinding, string, error) {
	actorID, actorName := actorOf(actor)
	if actor == nil {
		actorName = "system"
	}
	if !s.Box.Enabled() {
		return nil, "", model.ErrMasterKeyNeeded
	}
	cred, err := s.Store.GetCredential(b.CredentialID)
	if err != nil {
		return nil, "", err
	}
	if cred == nil {
		return nil, "", model.ErrNotFound("凭据不存在")
	}
	if !cred.Enabled {
		return nil, "", model.ErrConflict("平台凭据已被管理员禁用，无法维护 Hook")
	}
	if !b.Enabled {
		return nil, "", model.ErrConflict("仓库绑定已禁用，无法注册 Hook")
	}
	// Always push the current effective hook name (custom name or auto default)
	// so re-registering after a rename (or after clearing a custom name) updates
	// the remote hook name even though matching/reuse is still URL-based.
	hookName := model.EffectiveHookName(b.HookName, b.Owner, b.Repo, b.Branch)
	auditDetail := hookRegisterAuditDetail("", hookName)
	publicURL := hookPublicURL(s, publicURLOverride)
	if publicURL == "" {
		return nil, "", model.NewError(412, model.CodePreconditionFailed, "未配置 server.public_url，无法确定 Webhook 回调地址")
	}
	hookURL := publicURL + "/hook/"
	var secret string
	if b.WebhookSecretEnc != "" {
		secret, err = s.Box.Decrypt(b.WebhookSecretEnc, b.ID, "webhook_secret")
		if err != nil {
			return nil, "", fmt.Errorf("解密 Webhook Secret 失败: %w", err)
		}
	}
	if secret == "" {
		secret, err = platform.RandomHex(32)
		if err != nil {
			return nil, "", err
		}
		enc, err := s.Box.Encrypt(secret, b.ID, "webhook_secret")
		if err != nil {
			return nil, "", err
		}
		b.WebhookSecretEnc = enc
	}
	client, _, err := s.credClient(cred)
	if err != nil {
		return nil, "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	platformHookURL := hookURL
	if cred.Platform == model.PlatformGogs {
		platformHookURL = hookURL + "?secret=" + secret
	}
	hooks, err := client.ListHooks(ctx, b.Owner, b.Repo)
	if err != nil {
		writeAudit(s.Store, actorID, actorName, "hook.register", b.ID, "failure", ip, auditDetail)
		return nil, "", model.NewError(502, model.CodeInternal, "列出平台 Hook 失败: "+platform.RedactString(err.Error(), secret))
	}
	existingID := ""
	want := platform.NormalizeHookURL(hookURL)
	for _, h := range hooks {
		if platform.NormalizeHookURL(h.URL) == want {
			existingID = h.ID
			break
		}
	}
	hookID := existingID
	if existingID != "" {
		if err := client.UpdateHook(ctx, b.Owner, b.Repo, existingID, platformHookURL, secret, hookName, []string{"push", "create"}); err != nil {
			writeAudit(s.Store, actorID, actorName, "hook.register", b.ID, "failure", ip, auditDetail)
			return nil, "", model.NewError(502, model.CodeInternal, "更新平台 Hook 失败: "+platform.RedactString(err.Error(), secret))
		}
	} else {
		hookID, err = client.CreateHook(ctx, b.Owner, b.Repo, platformHookURL, secret, hookName, []string{"push", "create"})
		if err != nil {
			writeAudit(s.Store, actorID, actorName, "hook.register", b.ID, "failure", ip, auditDetail)
			return nil, "", model.NewError(502, model.CodeInternal, "创建平台 Hook 失败: "+platform.RedactString(err.Error(), secret))
		}
		if hookID == "" {
			// Some platforms don't return the id; re-list to find it.
			if hooks2, err2 := client.ListHooks(ctx, b.Owner, b.Repo); err2 == nil {
				for _, h := range hooks2 {
					if platform.NormalizeHookURL(h.URL) == want {
						hookID = h.ID
						break
					}
				}
			}
		}
	}
	b.HookURL = hookURL
	b.WebhookID = hookID
	if err := s.Store.UpdateBinding(b); err != nil {
		return nil, "", err
	}
	writeAudit(s.Store, actorID, actorName, "hook.register", b.ID, "success", ip, hookRegisterAuditDetail(hookID, hookName))
	updated, err := s.Store.GetBinding(b.ID)
	if err != nil {
		return nil, "", err
	}
	return updated, secret, nil
}

// DeleteHook removes the platform hook for a binding and clears hook metadata.
func (s *PlatformService) DeleteHook(actor *model.User, ip, id string) (*model.RepositoryBinding, error) {
	b, err := s.GetBindingForActor(actor, id)
	if err != nil {
		return nil, err
	}
	if b.WebhookID != "" {
		if err := s.deletePlatformHook(b); err != nil {
			writeAudit(s.Store, actor.ID, actor.Username, "hook.delete", b.ID, "failure", ip, "")
			return nil, model.NewError(502, model.CodeInternal, "删除平台 Hook 失败: "+platform.RedactString(err.Error()))
		}
	}
	b.WebhookID = ""
	b.HookURL = ""
	if err := s.Store.UpdateBinding(b); err != nil {
		return nil, err
	}
	writeAudit(s.Store, actor.ID, actor.Username, "hook.delete", b.ID, "success", ip, "")
	return s.Store.GetBinding(b.ID)
}

// ReadBindingConfig returns the branch content config (gitage.config.*) for a
// binding without modification. Disk candidates are tried before platform API
// candidates; the response keeps config/raw/source/parseError semantics and
// adds file (the actual matched file name, "" when defaulted).
func (s *PlatformService) ReadBindingConfig(actor *model.User, id string) (map[string]any, error) {
	b, err := s.GetBindingForActor(actor, id)
	if err != nil {
		return nil, err
	}
	raw, source, file, err := s.readConfigFromDisk(b)
	if err != nil {
		return map[string]any{"config": model.BranchConfig{}, "raw": "", "source": source, "file": file, "parseError": err.Error()}, nil
	}
	if raw == nil {
		// Try platform API.
		if cred, cerr := s.Store.GetCredential(b.CredentialID); cerr == nil && cred != nil {
			if client, _, cerr2 := s.credClient(cred); cerr2 == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				data, name, found, ferr := fetchBranchConfigFromHost(ctx, client, b.Owner, b.Repo, b.Branch)
				cancel()
				if ferr == nil && found {
					raw = data
					source = "platform"
					file = name
				} else if ferr != nil {
					if found {
						return map[string]any{"config": model.BranchConfig{}, "raw": "", "source": "platform", "file": name, "parseError": ferr.Error()}, nil
					}
					if s.Log != nil {
						s.Log.ForComponent(componentPlatform).Warn("从平台 API 读取仓库配置失败",
							"event", "platform.config_fetch_failed",
							"bindingId", b.ID,
							"error", platform.ErrorString(ferr),
						)
					}
				}
			}
		}
	}
	if raw != nil {
		cfg, perr := ParseBranchConfigNamed(file, raw)
		if perr != nil {
			return map[string]any{"config": model.BranchConfig{}, "raw": string(raw), "source": source, "file": file, "parseError": perr.Error()}, nil
		}
		return map[string]any{"config": cfg, "raw": string(raw), "source": source, "file": file}, nil
	}
	source = "default"
	return map[string]any{"config": model.BranchConfig{}, "raw": "", "source": source, "file": ""}, nil
}

func (s *PlatformService) readConfigFromDisk(b *model.RepositoryBinding) ([]byte, string, string, error) {
	dir := BranchDirPath(s.Cfg.Paths.ProjectRoot, b.Owner, b.Repo, b.BranchKey)
	raw, name, found, err := readBranchConfigCandidates(dir)
	if err != nil {
		return nil, "deployed", name, err
	}
	if !found {
		return nil, "", "", nil
	}
	return raw, "deployed", name, nil
}

// BindingSecret returns the plaintext webhook secret for a binding (used by webhook verification).
func (s *PlatformService) BindingSecret(b *model.RepositoryBinding) (string, error) {
	if b.WebhookSecretEnc == "" {
		return "", errors.New("binding has no webhook secret")
	}
	if !s.Box.Enabled() {
		return "", model.ErrMasterKeyNeeded
	}
	return s.Box.Decrypt(b.WebhookSecretEnc, b.ID, "webhook_secret")
}

// HostClientForBinding builds a platform client for a binding.
func (s *PlatformService) HostClientForBinding(b *model.RepositoryBinding) (*platform.HostClient, error) {
	cred, err := s.Store.GetCredential(b.CredentialID)
	if err != nil {
		return nil, err
	}
	if cred == nil {
		return nil, errors.New("credential not found")
	}
	client, _, err := s.credClient(cred)
	return client, err
}

// CredentialPlainSecret decrypts a credential secret (internal use: git auth).
func (s *PlatformService) CredentialPlainSecret(cred *model.PlatformCredential) (string, error) {
	if !s.Box.Enabled() {
		return "", model.ErrMasterKeyNeeded
	}
	return s.Box.Decrypt(cred.SecretEnc, cred.ID, "secret")
}
