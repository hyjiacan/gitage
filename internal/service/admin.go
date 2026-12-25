package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

const (
	diskCacheTTL        = 60 * time.Second
	settingSecretField  = "secret"
	settingSecretPrefix = "setting:"
)

// Runtime-configurable key names (also persisted verbatim in the settings table).
const (
	settingSiteName        = "site.name"
	settingSiteDescription = "site.description"
	settingKKFileViewURL   = "preview.kkfileview_url"

	settingAuthLocalRegistration       = "auth.local.registration_enabled"
	settingAuthLocalRegistrationApprov = "auth.local.registration_approval"
	settingAuthPasswordMinLength       = "auth.local.password_min_length"
	settingAuthPasswordRequireUpper    = "auth.local.password_require_upper"
	settingAuthPasswordRequireLower    = "auth.local.password_require_lower"
	settingAuthPasswordRequireDigit    = "auth.local.password_require_digit"
	settingAuthPasswordRequireSymbol   = "auth.local.password_require_symbol"
	settingAuthUserMaxCredentials      = "auth.local.user_max_credentials"
	settingAuthUserMaxBindings         = "auth.local.user_max_bindings"

	settingSecuritySessionTTL     = "security.session_ttl_hours"
	settingSecurityLoginRateLimit = "security.login_rate_limit"

	settingServerPublicURL = "server.public_url"

	settingSiteMaintenanceMode    = "site.maintenance_mode"
	settingSiteMaintenanceMessage = "site.maintenance_message"
	settingSiteAnnouncement       = "site.announcement"
	settingSiteTimezone           = "site.timezone"

	settingContentAllowDownload     = "content.allow_download"
	settingContentAllowAnonymous    = "content.allow_anonymous"
	settingContentDefaultVisibility = "content.default_visibility"
	settingContentDefaultType       = "content.default_type"
	settingContentDefaultPath       = "content.default_path"
	settingContentDefaultIndex      = "content.default_index"
	settingContentDefaultTag        = "content.default_tag"
	settingContentDefaultIgnore     = "content.default_ignore"

	settingDeployMaxConcurrent      = "deploy.max_concurrent"
	settingDeployAutoEnabledDefault = "deploy.auto_enabled_default"
	settingDeployRetentionDays      = "deploy.retention_days"
	settingDeployMaxTasks           = "deploy.max_tasks"
	settingHookAutoSync             = "hook.auto_sync"
	settingHookVerifySignature      = "hook.verify_signature"
	settingNotifyDeployFailureURL   = "notify.deploy_failure_webhook_url"
	settingPlatformUserFeatures     = "platform.user_features_enabled"
	settingAuditRetentionDays       = "audit.retention_days"
	settingLogLevel                 = "log.level"

	settingOIDCEnabled        = "auth.oidc.enabled"
	settingOIDCIssuerURL      = "auth.oidc.issuer_url"
	settingOIDCClientID       = "auth.oidc.client_id"
	settingOIDCClientSecret   = "auth.oidc.client_secret"
	settingOIDCScopes         = "auth.oidc.scopes"
	settingOIDCAllowedDomains = "auth.oidc.allowed_email_domains"

	settingOAuth2Enabled        = "auth.oauth2.enabled"
	settingOAuth2AuthURL        = "auth.oauth2.auth_url"
	settingOAuth2TokenURL       = "auth.oauth2.token_url"
	settingOAuth2UserinfoURL    = "auth.oauth2.userinfo_url"
	settingOAuth2ClientID       = "auth.oauth2.client_id"
	settingOAuth2ClientSecret   = "auth.oauth2.client_secret"
	settingOAuth2UsernameField  = "auth.oauth2.username_field"
	settingOAuth2EmailField     = "auth.oauth2.email_field"
	settingOAuth2DisplayName    = "auth.oauth2.display_name_field"
	settingOAuth2AllowedDomains = "auth.oauth2.allowed_email_domains"

	settingLDAPEnabled        = "auth.ldap.enabled"
	settingLDAPURL            = "auth.ldap.url"
	settingLDAPStartTLS       = "auth.ldap.start_tls"
	settingLDAPBindDN         = "auth.ldap.bind_dn"
	settingLDAPBindPassword   = "auth.ldap.bind_password"
	settingLDAPBaseDN         = "auth.ldap.base_dn"
	settingLDAPUserFilter     = "auth.ldap.user_filter"
	settingLDAPDisplayName    = "auth.ldap.display_name_attr"
	settingLDAPEmailAttr      = "auth.ldap.email_attr"
	settingLDAPAllowedDomains = "auth.ldap.allowed_email_domains"
)

var runtimeConfigKeys = []string{
	settingSiteName,
	settingSiteDescription,
	settingKKFileViewURL,
	settingAuthLocalRegistration,
	settingAuthLocalRegistrationApprov,
	settingAuthPasswordMinLength,
	settingAuthPasswordRequireUpper,
	settingAuthPasswordRequireLower,
	settingAuthPasswordRequireDigit,
	settingAuthPasswordRequireSymbol,
	settingAuthUserMaxCredentials,
	settingAuthUserMaxBindings,
	settingSecuritySessionTTL,
	settingSecurityLoginRateLimit,
	settingServerPublicURL,
	settingSiteMaintenanceMode,
	settingSiteMaintenanceMessage,
	settingSiteAnnouncement,
	settingSiteTimezone,
	settingContentAllowDownload,
	settingContentAllowAnonymous,
	settingContentDefaultVisibility,
	settingContentDefaultType,
	settingContentDefaultPath,
	settingContentDefaultIndex,
	settingContentDefaultTag,
	settingContentDefaultIgnore,
	settingDeployMaxConcurrent,
	settingDeployAutoEnabledDefault,
	settingDeployRetentionDays,
	settingDeployMaxTasks,
	settingHookAutoSync,
	settingHookVerifySignature,
	settingNotifyDeployFailureURL,
	settingPlatformUserFeatures,
	settingAuditRetentionDays,
	settingLogLevel,
	settingOIDCEnabled,
	settingOIDCIssuerURL,
	settingOIDCClientID,
	settingOIDCClientSecret,
	settingOIDCScopes,
	settingOIDCAllowedDomains,
	settingOAuth2Enabled,
	settingOAuth2AuthURL,
	settingOAuth2TokenURL,
	settingOAuth2UserinfoURL,
	settingOAuth2ClientID,
	settingOAuth2ClientSecret,
	settingOAuth2UsernameField,
	settingOAuth2EmailField,
	settingOAuth2DisplayName,
	settingOAuth2AllowedDomains,
	settingLDAPEnabled,
	settingLDAPURL,
	settingLDAPStartTLS,
	settingLDAPBindDN,
	settingLDAPBindPassword,
	settingLDAPBaseDN,
	settingLDAPUserFilter,
	settingLDAPDisplayName,
	settingLDAPEmailAttr,
	settingLDAPAllowedDomains,
}

var runtimeConfigKeySet = func() map[string]bool {
	m := make(map[string]bool, len(runtimeConfigKeys))
	for _, k := range runtimeConfigKeys {
		m[k] = true
	}
	return m
}()

// AdminService provides user administration, system config views, and health checks.
type AdminService struct {
	Store       *store.Store
	Auth        *AuthService
	Cfg         *platform.Config
	Content     *ContentService
	Deploy      *DeployService
	PlatformSvc *PlatformService
	Box         *platform.SecretBox
	Log         *platform.Logger
	StartedAt   time.Time
	Version     string

	processSampler *platform.ProcessSampler
	metricsMu      sync.Mutex
	diskCache      platform.DiskMetrics
	diskCacheAt    time.Time

	// userMu serialises admin-affecting user mutations (last-admin checks).
	userMu sync.Mutex
}

func NewAdminService(st *store.Store, auth *AuthService, cfg *platform.Config, content *ContentService, deploy *DeployService, box *platform.SecretBox, log *platform.Logger, version string) *AdminService {
	return &AdminService{
		Store:          st,
		Auth:           auth,
		Cfg:            cfg,
		Content:        content,
		Deploy:         deploy,
		Box:            box,
		Log:            log,
		StartedAt:      time.Now(),
		Version:        version,
		processSampler: platform.NewProcessSampler(),
	}
}

// LoadRuntimeOverrides applies runtime settings stored in SQLite onto the config.
// Encrypted auth secrets are only loaded when a SecretBox is available via
// LoadRuntimeOverridesWithBox.
func LoadRuntimeOverrides(st *store.Store, cfg *platform.Config) {
	loadRuntimeOverrides(st, cfg, nil, nil)
}

// LoadRuntimeOverridesWithBox applies runtime settings including decrypted
// external-auth secrets onto the config.
func LoadRuntimeOverridesWithBox(st *store.Store, cfg *platform.Config, box *platform.SecretBox) {
	loadRuntimeOverrides(st, cfg, box, nil)
}

// LoadRuntimeOverridesWithBoxAndLog is LoadRuntimeOverridesWithBox with warning
// logging for runtime auth secrets that exist but cannot be decrypted.
func LoadRuntimeOverridesWithBoxAndLog(st *store.Store, cfg *platform.Config, box *platform.SecretBox, log *platform.Logger) {
	loadRuntimeOverrides(st, cfg, box, log)
}

func settingValue(st *store.Store, key string) (string, bool) {
	v, ok, err := st.GetSetting(key)
	if err != nil || !ok {
		return "", false
	}
	return v, true
}

func loadRuntimeOverrides(st *store.Store, cfg *platform.Config, box *platform.SecretBox, log *platform.Logger) {
	if st == nil || cfg == nil {
		return
	}
	// Build the runtime snapshot separately then apply it atomically.
	site := cfg.SiteSnapshot()
	preview := cfg.PreviewSnapshot()
	auth := cfg.AuthSnapshot()
	server := cfg.ServerSnapshot()
	security := cfg.SecuritySnapshot()
	content := cfg.ContentSnapshot()
	deploy := cfg.DeploySnapshot()
	hook := cfg.HookSnapshot()
	notify := cfg.NotifySnapshot()
	platformCfg := cfg.PlatformFeaturesSnapshot()
	audit := cfg.AuditSnapshot()
	auth.SecretLoadErrors = map[string]string{}
	loadBool := func(key string, dst **bool) {
		if v, ok := settingValue(st, key); ok {
			if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
				*dst = boolPtr(b)
			}
		}
	}
	loadBoolVal := func(key string, dst *bool) {
		if v, ok := settingValue(st, key); ok {
			if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
				*dst = b
			}
		}
	}
	loadInt := func(key string, dst *int) {
		if v, ok := settingValue(st, key); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				*dst = n
			}
		}
	}
	loadStr := func(key string, dst *string) {
		if v, ok := settingValue(st, key); ok {
			*dst = strings.TrimSpace(v)
		}
	}
	if v, ok := settingValue(st, settingSiteName); ok && strings.TrimSpace(v) != "" {
		site.Name = v
	}
	if v, ok := settingValue(st, settingSiteDescription); ok && strings.TrimSpace(v) != "" {
		site.Description = v
	}
	if v, ok := settingValue(st, settingKKFileViewURL); ok {
		preview.KKFileViewURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	loadBoolVal(settingSiteMaintenanceMode, &site.MaintenanceMode)
	loadStr(settingSiteMaintenanceMessage, &site.MaintenanceMessage)
	loadStr(settingSiteAnnouncement, &site.Announcement)
	loadStr(settingSiteTimezone, &site.Timezone)

	// Runtime general settings.
	loadStr(settingServerPublicURL, &server.PublicURL)
	server.PublicURL = strings.TrimRight(server.PublicURL, "/")
	loadInt(settingSecuritySessionTTL, &security.SessionTTLHours)
	loadInt(settingSecurityLoginRateLimit, &security.LoginRateLimit)
	loadBoolVal(settingContentAllowDownload, &content.AllowDownload)
	loadBool(settingContentAllowAnonymous, &content.AllowAnonymous)
	if v, ok := settingValue(st, settingContentDefaultVisibility); ok && strings.TrimSpace(v) != "" {
		content.DefaultVisibility = strings.TrimSpace(v)
	}
	loadStr(settingContentDefaultType, &content.DefaultType)
	loadStr(settingContentDefaultPath, &content.DefaultPath)
	loadStr(settingContentDefaultIndex, &content.DefaultIndex)
	loadBoolVal(settingContentDefaultTag, &content.DefaultTag)
	if v, ok := settingValue(st, settingContentDefaultIgnore); ok {
		content.DefaultIgnore = decodeStringList(v)
	}
	loadInt(settingDeployMaxConcurrent, &deploy.MaxConcurrent)
	loadBool(settingDeployAutoEnabledDefault, &deploy.AutoEnabledDefault)
	loadInt(settingDeployRetentionDays, &deploy.RetentionDays)
	loadInt(settingDeployMaxTasks, &deploy.MaxTasks)
	loadBool(settingHookAutoSync, &hook.AutoSync)
	loadBool(settingHookVerifySignature, &hook.VerifySignature)
	loadStr(settingNotifyDeployFailureURL, &notify.DeployFailureWebhookURL)
	loadBool(settingPlatformUserFeatures, &platformCfg.UserFeaturesEnabled)
	loadInt(settingAuditRetentionDays, &audit.RetentionDays)
	if v, ok := settingValue(st, settingLogLevel); ok && platform.ValidLogLevel(v) {
		cfg.Log.Level = platform.NormalizeLevel(v)
	}

	// Local registration.
	if v, ok := settingValue(st, settingAuthLocalRegistration); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			auth.Local.RegistrationEnabled = boolPtr(b)
		}
	}
	loadBool(settingAuthLocalRegistrationApprov, &auth.Local.RegistrationApproval)
	loadInt(settingAuthPasswordMinLength, &auth.Local.PasswordMinLength)
	loadBoolVal(settingAuthPasswordRequireUpper, &auth.Local.PasswordRequireUpper)
	loadBoolVal(settingAuthPasswordRequireLower, &auth.Local.PasswordRequireLower)
	loadBoolVal(settingAuthPasswordRequireDigit, &auth.Local.PasswordRequireDigit)
	loadBoolVal(settingAuthPasswordRequireSymbol, &auth.Local.PasswordRequireSymbol)
	loadInt(settingAuthUserMaxCredentials, &auth.Local.UserMaxCredentials)
	loadInt(settingAuthUserMaxBindings, &auth.Local.UserMaxBindings)

	// OIDC.
	if v, ok := settingValue(st, settingOIDCEnabled); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			auth.OIDC.Enabled = b
		}
	}
	if v, ok := settingValue(st, settingOIDCIssuerURL); ok {
		auth.OIDC.IssuerURL = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingOIDCClientID); ok {
		auth.OIDC.ClientID = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingOIDCScopes); ok {
		auth.OIDC.Scopes = decodeStringList(v)
	}
	if v, ok := settingValue(st, settingOIDCAllowedDomains); ok {
		auth.OIDC.AllowedEmailDomains = decodeStringList(v)
	}
	loadSecretSetting(st, box, log, settingOIDCClientSecret, &auth.OIDC.ClientSecret, auth.SecretLoadErrors)

	// OAuth2.
	if v, ok := settingValue(st, settingOAuth2Enabled); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			auth.OAuth2.Enabled = b
		}
	}
	if v, ok := settingValue(st, settingOAuth2AuthURL); ok {
		auth.OAuth2.AuthURL = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingOAuth2TokenURL); ok {
		auth.OAuth2.TokenURL = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingOAuth2UserinfoURL); ok {
		auth.OAuth2.UserinfoURL = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingOAuth2ClientID); ok {
		auth.OAuth2.ClientID = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingOAuth2UsernameField); ok {
		auth.OAuth2.UsernameField = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingOAuth2EmailField); ok {
		auth.OAuth2.EmailField = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingOAuth2DisplayName); ok {
		auth.OAuth2.DisplayNameField = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingOAuth2AllowedDomains); ok {
		auth.OAuth2.AllowedEmailDomains = decodeStringList(v)
	}
	loadSecretSetting(st, box, log, settingOAuth2ClientSecret, &auth.OAuth2.ClientSecret, auth.SecretLoadErrors)

	// LDAP.
	if v, ok := settingValue(st, settingLDAPEnabled); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			auth.LDAP.Enabled = b
		}
	}
	if v, ok := settingValue(st, settingLDAPURL); ok {
		auth.LDAP.URL = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingLDAPStartTLS); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			auth.LDAP.StartTLS = b
		}
	}
	if v, ok := settingValue(st, settingLDAPBindDN); ok {
		auth.LDAP.BindDN = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingLDAPBaseDN); ok {
		auth.LDAP.BaseDN = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingLDAPUserFilter); ok {
		auth.LDAP.UserFilter = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingLDAPDisplayName); ok {
		auth.LDAP.DisplayNameAttr = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingLDAPEmailAttr); ok {
		auth.LDAP.EmailAttr = strings.TrimSpace(v)
	}
	if v, ok := settingValue(st, settingLDAPAllowedDomains); ok {
		auth.LDAP.AllowedEmailDomains = decodeStringList(v)
	}
	loadSecretSetting(st, box, log, settingLDAPBindPassword, &auth.LDAP.BindPassword, auth.SecretLoadErrors)

	cfg.ApplyRuntimeUpdate(platform.RuntimeConfigUpdate{
		Site:     &site,
		Server:   &server,
		Security: &security,
		Preview:  &preview,
		Auth:     &auth,
		Content:  &content,
		Deploy:   &deploy,
		Hook:     &hook,
		Notify:   &notify,
		Platform: &platformCfg,
		Audit:    &audit,
	})
}

// loadSecretSetting loads one encrypted runtime secret. It returns true when a
// stored secret was present but failed to decrypt; on failure dst is cleared
// and an explicit warning (never including ciphertext) is recorded.
func loadSecretSetting(st *store.Store, box *platform.SecretBox, log *platform.Logger, key string, dst *string, failures map[string]string) {
	if box == nil || !box.Enabled() || dst == nil {
		return
	}
	v, ok := settingValue(st, key)
	if !ok || strings.TrimSpace(v) == "" {
		return
	}
	plain, err := decryptSettingSecret(box, key, v)
	if err == nil {
		*dst = plain
		return
	}
	*dst = ""
	msg := providerErrorText(err)
	if failures != nil {
		failures[key] = msg
	}
	if log != nil {
		log.Warn("运行期认证密钥解密失败，对应提供方已标记为不可用；请检查主密钥是否正确", "setting", key, "error", msg)
	}
}

func settingSecretEntity(key string) string { return settingSecretPrefix + key }

func encryptSettingSecret(box *platform.SecretBox, key, plaintext string) (string, error) {
	if box == nil || !box.Enabled() {
		return "", model.ErrMasterKeyNeeded
	}
	return box.Encrypt(plaintext, settingSecretEntity(key), settingSecretField)
}

func decryptSettingSecret(box *platform.SecretBox, key, envelope string) (string, error) {
	if box == nil || !box.Enabled() {
		return "", model.ErrMasterKeyNeeded
	}
	return box.Decrypt(envelope, settingSecretEntity(key), settingSecretField)
}

// UserInput is the admin user creation payload.
type UserInput struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Role        string `json:"role"`
	Trusted     *bool  `json:"trusted"`
}

// UserUpdateInput is the admin user update payload.
type UserUpdateInput struct {
	DisplayName *string `json:"displayName"`
	Email       *string `json:"email"`
	Role        *string `json:"role"`
	Enabled     *bool   `json:"enabled"`
	Trusted     *bool   `json:"trusted"`
}

// ListUsers returns paginated users.
func (a *AdminService) ListUsers(q string, page, pageSize int) ([]model.User, int, error) {
	return a.ListUsersFiltered(q, "", "", page, pageSize)
}

// ListUsersFiltered returns paginated users with optional status and trusted filters.
func (a *AdminService) ListUsersFiltered(q, status, trusted string, page, pageSize int) ([]model.User, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return a.Store.ListUsersFiltered(q, status, trusted, (page-1)*pageSize, pageSize)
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
	if err := a.validatePassword(in.Password); err != nil {
		return nil, err
	}
	display := strings.TrimSpace(in.DisplayName)
	if err := ValidateDisplayName(display); err != nil {
		return nil, err
	}
	email := strings.TrimSpace(in.Email)
	if err := ValidateEmail(email); err != nil {
		return nil, err
	}
	if in.Role == "" {
		in.Role = model.RoleUser
	}
	if in.Role != model.RoleAdmin && in.Role != model.RoleUser && in.Role != model.RoleAuditor {
		return nil, model.ValidationField("role", "角色允许 admin、user 或 auditor（只读审计员）")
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
	if display == "" {
		display = in.Username
	}
	// Admin-created accounts are trusted for platform features by default;
	// administrators may explicitly revoke trust when creating the account.
	trusted := true
	if in.Trusted != nil {
		trusted = *in.Trusted
	}
	u := &model.User{
		ID:           platform.NewID("usr"),
		Username:     in.Username,
		PasswordHash: hash,
		DisplayName:  display,
		Email:        email,
		Role:         in.Role,
		Enabled:      true,
		Trusted:      trusted,
	}
	if err := a.Store.CreateUser(u); err != nil {
		writeAudit(a.Store, actor.ID, actor.Username, "user.create", in.Username, "failure", ip, "")
		return nil, err
	}
	writeAudit(a.Store, actor.ID, actor.Username, "user.create", u.ID, "success", ip, "username="+u.Username+" role="+u.Role+" trusted="+boolStr(u.Trusted))
	return u, nil
}

// validatePassword applies the runtime password policy.
func (a *AdminService) validatePassword(password string) error {
	if a.Cfg != nil {
		return ValidatePasswordWithPolicy(password, a.Cfg.PasswordPolicy())
	}
	return ValidatePassword(password)
}

// UpdateUser updates displayName/email/role/enabled with last-admin safeguards.
func (a *AdminService) UpdateUser(actor *model.User, ip, id string, in UserUpdateInput) (*model.User, error) {
	a.userMu.Lock()
	defer a.userMu.Unlock()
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
		display := strings.TrimSpace(*in.DisplayName)
		if err := ValidateDisplayName(display); err != nil {
			return nil, err
		}
		u.DisplayName = display
	}
	if in.Email != nil {
		email := strings.TrimSpace(*in.Email)
		if err := ValidateEmail(email); err != nil {
			return nil, err
		}
		u.Email = email
	}
	if in.Role != nil {
		if *in.Role != model.RoleAdmin && *in.Role != model.RoleUser && *in.Role != model.RoleAuditor {
			return nil, model.ValidationField("role", "角色允许 admin、user 或 auditor（只读审计员）")
		}
		if u.Role == model.RoleAdmin && *in.Role != model.RoleAdmin {
			demotingAdmin = true
		}
		u.Role = *in.Role
	}
	if in.Trusted != nil {
		u.Trusted = *in.Trusted
	}
	if in.Enabled != nil {
		if u.Role == model.RoleAdmin && u.Enabled && !*in.Enabled {
			disablingAdmin = true
		}
		u.Enabled = *in.Enabled
		if u.Enabled {
			// Enabling an account also clears the pending-approval marker.
			u.PendingApproval = false
		}
	}
	guard := demotingAdmin || disablingAdmin
	if guard {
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
	updated, err := a.Store.UpdateUserIfKeepAdmin(u, guard)
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, model.ErrConflict("至少保留一个可用的管理员账号")
	}
	if ids, err := a.Store.ListIdentitiesByUser(u.ID); err == nil {
		u.Identities = ids
	}
	writeAudit(a.Store, actor.ID, actor.Username, "user.update", u.ID, "success", ip, "role="+u.Role+" trusted="+boolStr(u.Trusted)+" enabled="+boolStr(u.Enabled))
	return u, nil
}

// DeleteUser deletes a user with safeguards.
func (a *AdminService) DeleteUser(actor *model.User, ip, id string) error {
	a.userMu.Lock()
	defer a.userMu.Unlock()
	u, err := a.Store.GetUser(id)
	if err != nil {
		return err
	}
	if u == nil {
		return model.ErrNotFound("用户不存在")
	}
	if actor != nil && u.ID == actor.ID {
		return model.ErrConflict("不能删除当前登录的账号")
	}
	if u.Role == model.RoleAdmin {
		n, err := a.Store.CountAdmins()
		if err != nil {
			return err
		}
		if n <= 1 {
			return model.ErrConflict("至少保留一个管理员账号，不能删除最后一个管理员")
		}
	}
	deleted, err := a.Store.DeleteUserIfNotLastAdmin(id)
	if err != nil {
		return err
	}
	if !deleted {
		return model.ErrConflict("至少保留一个管理员账号，不能删除最后一个管理员")
	}
	actorID, actorName := actorOf(actor)
	writeAudit(a.Store, actorID, actorName, "user.delete", u.ID, "success", ip, "username="+u.Username)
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
	if err := a.validatePassword(newPassword); err != nil {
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
	a.Log.ForComponent(componentAuth).Info("管理员重置了用户密码",
		"event", "auth.password_reset",
		"actorId", actor.ID,
		"actor", actor.Username,
		"userId", u.ID,
		"username", u.Username,
		"ip", ip,
	)
	return nil
}

// ToggleUser enables/disables a user.
func (a *AdminService) ToggleUser(actor *model.User, ip, id string) (*model.User, error) {
	a.userMu.Lock()
	defer a.userMu.Unlock()
	u, err := a.Store.GetUser(id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, model.ErrNotFound("用户不存在")
	}
	newEnabled := !u.Enabled
	guard := false
	if !newEnabled {
		if actor != nil && u.ID == actor.ID {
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
			guard = true
		}
	}
	u.Enabled = newEnabled
	if newEnabled {
		u.PendingApproval = false
	}
	updated, err := a.Store.UpdateUserIfKeepAdmin(u, guard)
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, model.ErrConflict("至少保留一个可用的管理员账号")
	}
	if !newEnabled {
		_ = a.Store.DeleteSessionsByUser(u.ID, "")
	}
	writeAudit(a.Store, actor.ID, actor.Username, "user.toggle", u.ID, "success", ip, "enabled="+boolStr(newEnabled))
	return u, nil
}

// ApproveUser approves a pending self-registered account (enables it).
func (a *AdminService) ApproveUser(actor *model.User, ip, id string) (*model.User, error) {
	a.userMu.Lock()
	defer a.userMu.Unlock()
	u, err := a.Store.GetUser(id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, model.ErrNotFound("用户不存在")
	}
	if !u.PendingApproval && u.Enabled {
		return nil, model.ErrConflict("该用户无需审批")
	}
	u.Enabled = true
	u.PendingApproval = false
	updated, err := a.Store.UpdateUserIfKeepAdmin(u, false)
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, model.ErrNotFound("用户不存在")
	}
	writeAudit(a.Store, actor.ID, actor.Username, "user.approve", u.ID, "success", ip, "username="+u.Username)
	return u, nil
}

// ListUserOptions returns active user options for authorization pickers.
func (a *AdminService) ListUserOptions(q string) ([]UserOption, error) {
	users, err := a.Store.ListUserOptions(q, 30)
	if err != nil {
		return nil, err
	}
	out := make([]UserOption, 0, len(users))
	for _, u := range users {
		out = append(out, UserOption{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName})
	}
	return out, nil
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func logLevelName(l *platform.Logger) string {
	if l == nil {
		return "info"
	}
	return l.LevelName()
}

func logWriteFailures(l *platform.Logger) int64 {
	if l == nil {
		return 0
	}
	return l.WriteFailures()
}

// ConfigView returns the redacted system configuration view.
func (a *AdminService) ConfigView() map[string]any {
	site := a.Cfg.SiteSnapshot()
	preview := a.Cfg.PreviewSnapshot()
	authCfg := a.Cfg.AuthSnapshot()
	secretStateFor := func(key, live string) (string, string) {
		if strings.TrimSpace(live) != "" {
			return "***", "configured"
		}
		if a.Store != nil {
			if raw, ok := settingValue(a.Store, key); ok && strings.TrimSpace(raw) != "" {
				if a.Box != nil && a.Box.Enabled() {
					if _, err := decryptSettingSecret(a.Box, key, raw); err == nil {
						return "***", "configured"
					}
				}
				return "", "decrypt_failed"
			}
		}
		return "", "unset"
	}
	providerStatus := func(name string) (ready bool, state, errMsg string) {
		if a.Auth != nil {
			if st, ok := a.Auth.ProviderStatusByName(name); ok {
				return st.Ready, st.State, st.Error
			}
		}
		enabled := false
		secretKey := ""
		switch name {
		case "oidc":
			enabled = authCfg.OIDC.Enabled
			secretKey = settingOIDCClientSecret
		case "oauth2":
			enabled = authCfg.OAuth2.Enabled
			secretKey = settingOAuth2ClientSecret
		case "ldap":
			enabled = authCfg.LDAP.Enabled
			secretKey = settingLDAPBindPassword
		}
		if !enabled {
			return false, "disabled", ""
		}
		if secretKey != "" && authCfg.SecretLoadErrors != nil {
			if msg := authCfg.SecretLoadErrors[secretKey]; msg != "" {
				return false, "error", "密钥解密失败：" + msg
			}
		}
		return false, "error", "提供方尚未初始化"
	}
	oidcMasked, oidcSecretState := secretStateFor(settingOIDCClientSecret, authCfg.OIDC.ClientSecret)
	oauth2Masked, oauth2SecretState := secretStateFor(settingOAuth2ClientSecret, authCfg.OAuth2.ClientSecret)
	ldapMasked, ldapSecretState := secretStateFor(settingLDAPBindPassword, authCfg.LDAP.BindPassword)
	oidcReady, oidcState, oidcErr := providerStatus("oidc")
	oauth2Ready, oauth2State, oauth2Err := providerStatus("oauth2")
	ldapReady, ldapState, ldapErr := providerStatus("ldap")
	warnings := []string{}
	localEnabled := true
	if authCfg.Local.Enabled != nil {
		localEnabled = *authCfg.Local.Enabled
	}
	localRegistration := false
	if authCfg.Local.RegistrationEnabled != nil {
		localRegistration = *authCfg.Local.RegistrationEnabled
	}
	if localRegistration {
		warnings = append(warnings, "本地自助注册已开启：任何可访问站点的人都可注册账号；自助注册账号默认不可创建平台凭据、仓库绑定或手动部署，需管理员提升为管理员后方可使用平台功能")
	}
	if authCfg.OIDC.Enabled && !oidcReady {
		if oidcErr != "" {
			warnings = append(warnings, "OIDC 已配置但尚未就绪："+oidcErr)
		} else {
			warnings = append(warnings, "OIDC 正在初始化，稍后会自动重试")
		}
	}
	if authCfg.OAuth2.Enabled && !oauth2Ready {
		warnings = append(warnings, "OAuth2 已配置但尚未就绪："+oauth2Err)
	}
	if authCfg.LDAP.Enabled && !ldapReady {
		warnings = append(warnings, "LDAP 已配置但尚未就绪："+ldapErr)
	}
	if authCfg.LDAP.Enabled {
		if u, err := url.Parse(authCfg.LDAP.URL); err == nil && u.Scheme == "ldap" && !authCfg.LDAP.StartTLS {
			warnings = append(warnings, "LDAP 使用未加密的 ldap:// 明文连接（未启用 start_tls）：Bind 凭据与用户密码将以明文传输，建议启用 StartTLS 或改用 ldaps://")
		}
	}
	for _, item := range []struct {
		label string
		state string
	}{
		{"OIDC Client Secret", oidcSecretState},
		{"OAuth2 Client Secret", oauth2SecretState},
		{"LDAP Bind Password", ldapSecretState},
	} {
		if item.state == "decrypt_failed" {
			warnings = append(warnings, item.label+" 已加密但无法解密，请检查主密钥配置（不要直接覆盖保存）")
		}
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
	serverCfg := a.Cfg.ServerSnapshot()
	securityCfg := a.Cfg.SecuritySnapshot()
	contentCfg := a.Cfg.ContentSnapshot()
	deployCfg := a.Cfg.DeploySnapshot()
	hookCfg := a.Cfg.HookSnapshot()
	notifyCfg := a.Cfg.NotifySnapshot()
	platformCfg := a.Cfg.PlatformFeaturesSnapshot()
	auditCfg := a.Cfg.AuditSnapshot()
	localCfg := authCfg.Local
	return map[string]any{
		"site": map[string]any{
			"name":               site.Name,
			"description":        site.Description,
			"maintenanceMode":    site.MaintenanceMode,
			"maintenanceMessage": site.MaintenanceMessage,
			"announcement":       site.Announcement,
			"timezone":           site.Timezone,
		},
		"server": map[string]any{
			"host":      serverCfg.Host,
			"port":      serverCfg.Port,
			"publicUrl": serverCfg.PublicURL,
		},
		"preview": map[string]any{
			"kkfileviewUrl": preview.KKFileViewURL,
		},
		"paths": map[string]any{
			"projectRoot":  a.Cfg.Paths.ProjectRoot,
			"checkoutRoot": a.Cfg.Paths.CheckoutRoot,
			"logDir":       a.Cfg.Paths.LogDir,
			"dataDir":      a.Cfg.Paths.DataDir,
			"database":     a.Cfg.Database.Path,
			"readonly":     true,
			"writable": map[string]bool{
				"projectRoot":  dirWritable(a.Cfg.Paths.ProjectRoot),
				"checkoutRoot": dirWritable(a.Cfg.Paths.CheckoutRoot),
				"logDir":       dirWritable(a.Cfg.Paths.LogDir),
				"dataDir":      dirWritable(a.Cfg.Paths.DataDir),
			},
		},
		"security": map[string]any{
			"masterKeyConfigured": a.Box.Enabled(),
			"masterKeyId":         a.Box.KeyID(),
			"cookieSecure":        a.Cfg.CookieSecureEnabled(),
			"sessionTtlHours":     securityCfg.SessionTTLHours,
			"loginRateLimit":      securityCfg.LoginRateLimit,
		},
		"content": map[string]any{
			"allowDownload":     contentCfg.AllowDownload,
			"allowAnonymous":    platform.BoolValue(contentCfg.AllowAnonymous, true),
			"defaultVisibility": contentCfg.DefaultVisibility,
			"defaultType":       contentCfg.DefaultType,
			"defaultPath":       contentCfg.DefaultPath,
			"defaultIndex":      contentCfg.DefaultIndex,
			"defaultTag":        contentCfg.DefaultTag,
			"defaultIgnore":     nonNilSlice(contentCfg.DefaultIgnore),
		},
		"hook": map[string]any{
			"autoSync":        platform.BoolValue(hookCfg.AutoSync, true),
			"verifySignature": platform.BoolValue(hookCfg.VerifySignature, true),
		},
		"notify": map[string]any{
			"deployFailureWebhookUrl": notifyCfg.DeployFailureWebhookURL,
		},
		"platform": map[string]any{
			"userFeaturesEnabled": platform.BoolValue(platformCfg.UserFeaturesEnabled, true),
		},
		"audit": map[string]any{
			"retentionDays": auditCfg.RetentionDays,
		},
		"auth": map[string]any{
			"local": map[string]any{
				"enabled":               localEnabled,
				"registrationEnabled":   localRegistration,
				"registrationApproval":  platform.BoolValue(localCfg.RegistrationApproval, true),
				"passwordMinLength":     localCfg.PasswordMinLength,
				"passwordRequireUpper":  localCfg.PasswordRequireUpper,
				"passwordRequireLower":  localCfg.PasswordRequireLower,
				"passwordRequireDigit":  localCfg.PasswordRequireDigit,
				"passwordRequireSymbol": localCfg.PasswordRequireSymbol,
				"userMaxCredentials":    localCfg.UserMaxCredentials,
				"userMaxBindings":       localCfg.UserMaxBindings,
			},
			"oidc": map[string]any{
				"enabled":             authCfg.OIDC.Enabled,
				"issuerUrl":           authCfg.OIDC.IssuerURL,
				"clientId":            authCfg.OIDC.ClientID,
				"clientSecret":        oidcMasked,
				"clientSecretState":   oidcSecretState,
				"scopes":              nonNilSlice(authCfg.OIDC.Scopes),
				"allowedEmailDomains": nonNilSlice(authCfg.OIDC.AllowedEmailDomains),
				"ready":               oidcReady,
				"status":              oidcState,
				"error":               oidcErr,
			},
			"oauth2": map[string]any{
				"enabled":             authCfg.OAuth2.Enabled,
				"authUrl":             authCfg.OAuth2.AuthURL,
				"tokenUrl":            authCfg.OAuth2.TokenURL,
				"userinfoUrl":         authCfg.OAuth2.UserinfoURL,
				"clientId":            authCfg.OAuth2.ClientID,
				"clientSecret":        oauth2Masked,
				"clientSecretState":   oauth2SecretState,
				"usernameField":       authCfg.OAuth2.UsernameField,
				"emailField":          authCfg.OAuth2.EmailField,
				"displayNameField":    authCfg.OAuth2.DisplayNameField,
				"allowedEmailDomains": nonNilSlice(authCfg.OAuth2.AllowedEmailDomains),
				"ready":               oauth2Ready,
				"status":              oauth2State,
				"error":               oauth2Err,
			},
			"ldap": map[string]any{
				"enabled":             authCfg.LDAP.Enabled,
				"url":                 authCfg.LDAP.URL,
				"startTls":            authCfg.LDAP.StartTLS,
				"bindDn":              authCfg.LDAP.BindDN,
				"bindPassword":        ldapMasked,
				"bindPasswordState":   ldapSecretState,
				"baseDn":              authCfg.LDAP.BaseDN,
				"userFilter":          authCfg.LDAP.UserFilter,
				"displayNameAttr":     authCfg.LDAP.DisplayNameAttr,
				"emailAttr":           authCfg.LDAP.EmailAttr,
				"allowedEmailDomains": nonNilSlice(authCfg.LDAP.AllowedEmailDomains),
				"ready":               ldapReady,
				"status":              ldapState,
				"error":               ldapErr,
			},
		},
		"warnings": warnings,
		"deploy": map[string]any{
			"maxConcurrent":      deployCfg.MaxConcurrent,
			"autoEnabledDefault": platform.BoolValue(deployCfg.AutoEnabledDefault, true),
			"retentionDays":      deployCfg.RetentionDays,
			"maxTasks":           deployCfg.MaxTasks,
		},
		"fileInfo": map[string]any{
			"mode":                  a.Cfg.FileInfo.Mode,
			"initialScanDays":       a.Cfg.FileInfo.InitialScanDays,
			"initialScanMaxCommits": a.Cfg.FileInfo.InitialScanMaxCommits,
		},
		"log": map[string]any{
			"level":           a.Cfg.LogLevel(),
			"effectiveLevel":  logLevelName(a.Log),
			"file":            a.Cfg.Log.File,
			"source":          a.Cfg.Log.Source,
			"access": map[string]any{
				"enabled":      a.Cfg.Log.AccessEnabled(),
				"separateFile": a.Cfg.Log.AccessSeparateFile(),
				"skipHealth":   a.Cfg.Log.SkipHealth(),
				"skipStatic":   a.Cfg.Log.SkipStatic(),
			},
			"rotation": map[string]any{
				"maxSizeMb":  a.Cfg.Log.Rotation.Normalized().MaxSizeMB,
				"maxBackups": a.Cfg.Log.Rotation.Normalized().MaxBackups,
				"maxAgeDays": a.Cfg.Log.Rotation.Normalized().MaxAgeDays,
				"compress":   a.Cfg.Log.Rotation.CompressValue(),
			},
			"files": map[string]any{
				"main":   filepath.Join(a.Cfg.Paths.LogDir, "gitage.log"),
				"access": filepath.Join(a.Cfg.Paths.LogDir, "access.log"),
			},
		},
		"runtimeEditableKeys": append([]string{}, runtimeConfigKeys...),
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

type pendingSetting struct {
	key   string
	value string
}

// UpdateRuntimeConfig applies runtime-editable settings persisted in SQLite.
// Auth changes are validated as a merged snapshot, persisted transactionally,
// applied to the live config, and reloaded into the provider registry (OIDC
// discovery runs asynchronously with retry).
func (a *AdminService) UpdateRuntimeConfig(actor *model.User, ip string, patch map[string]any) error {
	if len(patch) == 0 {
		return nil
	}
	// Serialise the entire read-modify-persist-swap cycle so concurrent PATCH
	// requests cannot lose each other's updates or observe mixed Auth snapshots.
	unlock := a.Cfg.LockRuntimeUpdate()
	defer unlock()
	keys := make([]string, 0, len(patch))
	for k := range patch {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	nextAuth := a.Cfg.AuthSnapshot()
	authChanged := false
	touched := map[string]bool{}

	nextSite := a.Cfg.SiteSnapshot()
	nextServer := a.Cfg.ServerSnapshot()
	nextSecurity := a.Cfg.SecuritySnapshot()
	nextContent := a.Cfg.ContentSnapshot()
	nextDeploy := a.Cfg.DeploySnapshot()
	nextHook := a.Cfg.HookSnapshot()
	nextNotify := a.Cfg.NotifySnapshot()
	nextPlatform := a.Cfg.PlatformFeaturesSnapshot()
	nextAudit := a.Cfg.AuditSnapshot()
	siteChanged, serverChanged, securityChanged, contentChanged := false, false, false, false
	deployChanged, hookChanged, hookAutoSyncChanged, notifyChanged, platformChanged, auditChanged := false, false, false, false, false, false

	var writes []pendingSetting
	var secrets []pendingSetting
	var newKK *string
	var nextLogLevel *string

	for _, k := range keys {
		if !runtimeConfigKeySet[k] {
			return model.ValidationField(k, "该配置项不支持运行期修改")
		}
		v := patch[k]
		if strings.HasPrefix(k, "auth.") {
			authChanged = true
		}
		switch k {
		case settingSiteName:
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if s == "" {
				return model.ValidationField(k, "站点名称不能为空")
			}
			nextSite.Name = s
			siteChanged = true
			writes = append(writes, pendingSetting{k, s})
		case settingSiteDescription:
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			nextSite.Description = s
			siteChanged = true
			writes = append(writes, pendingSetting{k, s})
		case settingSiteMaintenanceMode:
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextSite.MaintenanceMode = b
			siteChanged = true
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingSiteMaintenanceMessage:
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if len([]rune(s)) > 1000 {
				return model.ValidationField(k, "维护提示不能超过 1000 个字符")
			}
			nextSite.MaintenanceMessage = s
			siteChanged = true
			writes = append(writes, pendingSetting{k, s})
		case settingSiteAnnouncement:
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if len([]rune(s)) > 2000 {
				return model.ValidationField(k, "公告内容不能超过 2000 个字符")
			}
			nextSite.Announcement = s
			siteChanged = true
			writes = append(writes, pendingSetting{k, s})
		case settingSiteTimezone:
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if s != "" {
				if _, lerr := time.LoadLocation(s); lerr != nil {
					return model.ValidationField(k, "时区必须为合法 IANA 时区名（如 Asia/Shanghai），或留空使用服务器本地时区")
				}
			}
			nextSite.Timezone = s
			siteChanged = true
			writes = append(writes, pendingSetting{k, s})
		case settingServerPublicURL:
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			s = strings.TrimRight(s, "/")
			if s != "" && !isHTTPURL(s) {
				return model.ValidationField(k, "对外地址必须以 http:// 或 https:// 开头")
			}
			nextServer.PublicURL = s
			serverChanged = true
			writes = append(writes, pendingSetting{k, s})
		case settingSecuritySessionTTL:
			n, err := patchIntValue(v)
			if err != nil || n < 1 || n > 8760 {
				return model.ValidationField(k, "会话有效期必须为 1-8760 之间的整数（小时）")
			}
			nextSecurity.SessionTTLHours = n
			securityChanged = true
			writes = append(writes, pendingSetting{k, strconv.Itoa(n)})
		case settingSecurityLoginRateLimit:
			n, err := patchIntValue(v)
			if err != nil || n < 1 || n > 1000 {
				return model.ValidationField(k, "限流阈值必须为 1-1000 之间的整数")
			}
			nextSecurity.LoginRateLimit = n
			securityChanged = true
			writes = append(writes, pendingSetting{k, strconv.Itoa(n)})
		case settingContentAllowDownload:
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextContent.AllowDownload = b
			contentChanged = true
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingContentAllowAnonymous:
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextContent.AllowAnonymous = boolPtr(b)
			contentChanged = true
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingContentDefaultVisibility:
			s, err := patchStringValue(v)
			if err != nil || !model.ValidVisibility(s) {
				return model.ValidationField(k, "默认可见性允许 public|logged_in|restricted|admin_only")
			}
			nextContent.DefaultVisibility = s
			contentChanged = true
			writes = append(writes, pendingSetting{k, s})
		case settingContentDefaultType:
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			s = strings.TrimSpace(s)
			if len(s) > 50 {
				return model.ValidationField(k, "内容类型不能超过 50 个字符")
			}
			if s != "" && s != "markdown" && s != "static" {
				return model.ValidationField(k, "默认 type 允许留空、static 或 markdown")
			}
			nextContent.DefaultType = s
			contentChanged = true
			writes = append(writes, pendingSetting{k, s})
		case settingContentDefaultPath:
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			norm, ok := normalizeTemplatePath(s)
			if !ok {
				return model.ValidationField(k, "内容路径非法（不能为绝对路径、上级目录或隐藏目录）")
			}
			if norm == "" {
				norm = "docs"
			}
			nextContent.DefaultPath = norm
			contentChanged = true
			writes = append(writes, pendingSetting{k, norm})
		case settingContentDefaultIndex:
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			norm, ok := normalizeTemplatePath(s)
			if !ok {
				return model.ValidationField(k, "首页文件路径非法（不能为绝对路径、上级目录或隐藏目录）")
			}
			nextContent.DefaultIndex = norm
			contentChanged = true
			writes = append(writes, pendingSetting{k, norm})
		case settingContentDefaultTag:
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextContent.DefaultTag = b
			contentChanged = true
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingContentDefaultIgnore:
			list, err := patchStringListValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串数组或逗号/空白分隔字符串")
			}
			if len(list) > 100 {
				return model.ValidationField(k, "忽略规则不能超过 100 项")
			}
			for _, item := range list {
				if len(item) > 200 || strings.Contains(item, "..") {
					return model.ValidationField(k, "忽略规则项非法（不能包含 .. 且不超过 200 个字符）")
				}
			}
			nextContent.DefaultIgnore = list
			contentChanged = true
			writes = append(writes, pendingSetting{k, encodeStringList(list)})
		case settingDeployMaxConcurrent:
			n, err := patchIntValue(v)
			if err != nil || n < 1 || n > 16 {
				return model.ValidationField(k, "部署并发数必须为 1-16 之间的整数")
			}
			nextDeploy.MaxConcurrent = n
			deployChanged = true
			writes = append(writes, pendingSetting{k, strconv.Itoa(n)})
		case settingDeployAutoEnabledDefault:
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextDeploy.AutoEnabledDefault = boolPtr(b)
			deployChanged = true
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingDeployRetentionDays:
			n, err := patchIntValue(v)
			if err != nil || n < 0 || n > 3650 {
				return model.ValidationField(k, "部署任务保留天数必须为 0-3650 之间的整数（0 表示不按时间清理）")
			}
			nextDeploy.RetentionDays = n
			deployChanged = true
			writes = append(writes, pendingSetting{k, strconv.Itoa(n)})
		case settingDeployMaxTasks:
			n, err := patchIntValue(v)
			if err != nil || n < 0 || n > 100000 {
				return model.ValidationField(k, "部署任务最大保留条数必须为 0-100000 之间的整数（0 表示不限制）")
			}
			nextDeploy.MaxTasks = n
			deployChanged = true
			writes = append(writes, pendingSetting{k, strconv.Itoa(n)})
		case settingHookAutoSync:
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextHook.AutoSync = boolPtr(b)
			hookChanged = true
			hookAutoSyncChanged = true
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingHookVerifySignature:
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextHook.VerifySignature = boolPtr(b)
			hookChanged = true
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingNotifyDeployFailureURL:
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if s != "" {
				if verr := ValidateDeployNotifyURL(s); verr != nil {
					return model.ValidationField(k, "通知地址非法："+verr.Error())
				}
			}
			nextNotify.DeployFailureWebhookURL = s
			notifyChanged = true
			writes = append(writes, pendingSetting{k, s})
		case settingPlatformUserFeatures:
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextPlatform.UserFeaturesEnabled = boolPtr(b)
			platformChanged = true
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingAuditRetentionDays:
			n, err := patchIntValue(v)
			if err != nil || n < 0 || n > 3650 {
				return model.ValidationField(k, "审计日志保留天数必须为 0-3650 之间的整数（0 表示永久保留）")
			}
			nextAudit.RetentionDays = n
			auditChanged = true
			writes = append(writes, pendingSetting{k, strconv.Itoa(n)})
		case settingLogLevel:
			s, err := patchStringValue(v)
			if err != nil || !platform.ValidLogLevel(s) {
				return model.ValidationField(k, "日志级别允许 debug|info|warn|error")
			}
			normalized := platform.NormalizeLevel(s)
			nextLogLevel = &normalized
			writes = append(writes, pendingSetting{k, normalized})
		case settingAuthLocalRegistrationApprov:
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextAuth.Local.RegistrationApproval = boolPtr(b)
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingAuthPasswordMinLength:
			n, err := patchIntValue(v)
			if err != nil || n < 8 || n > 64 {
				return model.ValidationField(k, "密码最小长度必须为 8-64 之间的整数")
			}
			nextAuth.Local.PasswordMinLength = n
			writes = append(writes, pendingSetting{k, strconv.Itoa(n)})
		case settingAuthPasswordRequireUpper, settingAuthPasswordRequireLower, settingAuthPasswordRequireDigit, settingAuthPasswordRequireSymbol:
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			switch k {
			case settingAuthPasswordRequireUpper:
				nextAuth.Local.PasswordRequireUpper = b
			case settingAuthPasswordRequireLower:
				nextAuth.Local.PasswordRequireLower = b
			case settingAuthPasswordRequireDigit:
				nextAuth.Local.PasswordRequireDigit = b
			case settingAuthPasswordRequireSymbol:
				nextAuth.Local.PasswordRequireSymbol = b
			}
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingAuthUserMaxCredentials, settingAuthUserMaxBindings:
			n, err := patchIntValue(v)
			if err != nil || n < 0 || n > 100000 {
				return model.ValidationField(k, "配额必须为 0-100000 之间的整数（0 表示不限）")
			}
			if k == settingAuthUserMaxCredentials {
				nextAuth.Local.UserMaxCredentials = n
			} else {
				nextAuth.Local.UserMaxBindings = n
			}
			writes = append(writes, pendingSetting{k, strconv.Itoa(n)})
		case settingKKFileViewURL:
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			s = strings.TrimRight(s, "/")
			if s != "" && !isHTTPURL(s) {
				return model.ValidationField(k, "kkFileView 地址必须以 http:// 或 https:// 开头")
			}
			newKK = &s
			writes = append(writes, pendingSetting{k, s})
		case settingAuthLocalRegistration:
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextAuth.Local.RegistrationEnabled = boolPtr(b)
			writes = append(writes, pendingSetting{k, boolStr(b)})
		// ---- OIDC ----
		case settingOIDCEnabled:
			touched["oidc"] = true
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextAuth.OIDC.Enabled = b
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingOIDCIssuerURL:
			touched["oidc"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if err := validateHTTPURLValue(k, s); err != nil {
				return err
			}
			nextAuth.OIDC.IssuerURL = s
			writes = append(writes, pendingSetting{k, s})
		case settingOIDCClientID:
			touched["oidc"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			nextAuth.OIDC.ClientID = s
			writes = append(writes, pendingSetting{k, s})
		case settingOIDCClientSecret:
			touched["oidc"] = true
			raw, keep, err := patchSecretValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if !keep {
				nextAuth.OIDC.ClientSecret = raw
				secrets = append(secrets, pendingSetting{k, raw})
			}
		case settingOIDCScopes:
			touched["oidc"] = true
			list, err := patchStringListValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串数组或逗号/空白分隔字符串")
			}
			nextAuth.OIDC.Scopes = list
			writes = append(writes, pendingSetting{k, encodeStringList(list)})
		case settingOIDCAllowedDomains:
			touched["oidc"] = true
			list, err := patchStringListValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串数组或逗号/空白分隔字符串")
			}
			nextAuth.OIDC.AllowedEmailDomains = list
			writes = append(writes, pendingSetting{k, encodeStringList(list)})
		// ---- OAuth2 ----
		case settingOAuth2Enabled:
			touched["oauth2"] = true
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextAuth.OAuth2.Enabled = b
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingOAuth2AuthURL:
			touched["oauth2"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if err := validateHTTPURLValue(k, s); err != nil {
				return err
			}
			nextAuth.OAuth2.AuthURL = s
			writes = append(writes, pendingSetting{k, s})
		case settingOAuth2TokenURL:
			touched["oauth2"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if err := validateHTTPURLValue(k, s); err != nil {
				return err
			}
			nextAuth.OAuth2.TokenURL = s
			writes = append(writes, pendingSetting{k, s})
		case settingOAuth2UserinfoURL:
			touched["oauth2"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if err := validateHTTPURLValue(k, s); err != nil {
				return err
			}
			nextAuth.OAuth2.UserinfoURL = s
			writes = append(writes, pendingSetting{k, s})
		case settingOAuth2ClientID:
			touched["oauth2"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			nextAuth.OAuth2.ClientID = s
			writes = append(writes, pendingSetting{k, s})
		case settingOAuth2ClientSecret:
			touched["oauth2"] = true
			raw, keep, err := patchSecretValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if !keep {
				nextAuth.OAuth2.ClientSecret = raw
				secrets = append(secrets, pendingSetting{k, raw})
			}
		case settingOAuth2UsernameField:
			touched["oauth2"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			nextAuth.OAuth2.UsernameField = s
			writes = append(writes, pendingSetting{k, s})
		case settingOAuth2EmailField:
			touched["oauth2"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			nextAuth.OAuth2.EmailField = s
			writes = append(writes, pendingSetting{k, s})
		case settingOAuth2DisplayName:
			touched["oauth2"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			nextAuth.OAuth2.DisplayNameField = s
			writes = append(writes, pendingSetting{k, s})
		case settingOAuth2AllowedDomains:
			touched["oauth2"] = true
			list, err := patchStringListValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串数组或逗号/空白分隔字符串")
			}
			nextAuth.OAuth2.AllowedEmailDomains = list
			writes = append(writes, pendingSetting{k, encodeStringList(list)})
		// ---- LDAP ----
		case settingLDAPEnabled:
			touched["ldap"] = true
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextAuth.LDAP.Enabled = b
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingLDAPURL:
			touched["ldap"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if err := validateLDAPURLValue(k, s); err != nil {
				return err
			}
			nextAuth.LDAP.URL = s
			writes = append(writes, pendingSetting{k, s})
		case settingLDAPStartTLS:
			touched["ldap"] = true
			b, err := patchBoolValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为布尔值")
			}
			nextAuth.LDAP.StartTLS = b
			writes = append(writes, pendingSetting{k, boolStr(b)})
		case settingLDAPBindDN:
			touched["ldap"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			nextAuth.LDAP.BindDN = s
			writes = append(writes, pendingSetting{k, s})
		case settingLDAPBindPassword:
			touched["ldap"] = true
			raw, keep, err := patchSecretValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if !keep {
				nextAuth.LDAP.BindPassword = raw
				secrets = append(secrets, pendingSetting{k, raw})
			}
		case settingLDAPBaseDN:
			touched["ldap"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			nextAuth.LDAP.BaseDN = s
			writes = append(writes, pendingSetting{k, s})
		case settingLDAPUserFilter:
			touched["ldap"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			if strings.TrimSpace(s) != "" {
				if err := validateLDAPUserFilter(s); err != nil {
					return err
				}
			}
			nextAuth.LDAP.UserFilter = s
			writes = append(writes, pendingSetting{k, s})
		case settingLDAPDisplayName:
			touched["ldap"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			nextAuth.LDAP.DisplayNameAttr = s
			writes = append(writes, pendingSetting{k, s})
		case settingLDAPEmailAttr:
			touched["ldap"] = true
			s, err := patchStringValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串")
			}
			nextAuth.LDAP.EmailAttr = s
			writes = append(writes, pendingSetting{k, s})
		case settingLDAPAllowedDomains:
			touched["ldap"] = true
			list, err := patchStringListValue(v)
			if err != nil {
				return model.ValidationField(k, "值必须为字符串数组或逗号/空白分隔字符串")
			}
			nextAuth.LDAP.AllowedEmailDomains = list
			writes = append(writes, pendingSetting{k, encodeStringList(list)})
		}
	}

	if err := validateTouchedAuthProviders(nextAuth, touched); err != nil {
		return err
	}

	// Encrypt all new secrets before persisting anything so failures leave no partial writes.
	for _, sec := range secrets {
		env, err := encryptSettingSecret(a.Box, sec.key, sec.value)
		if err != nil {
			return err
		}
		writes = append(writes, pendingSetting{sec.key, env})
		if nextAuth.SecretLoadErrors != nil {
			delete(nextAuth.SecretLoadErrors, sec.key)
		}
	}

	// Persist all settings in one transaction; memory is only replaced after commit.
	txWrites := make([]store.SettingsWrite, 0, len(writes))
	for _, w := range writes {
		txWrites = append(txWrites, store.SettingsWrite{Key: w.key, Value: w.value})
	}
	if err := a.Store.SetSettings(txWrites); err != nil {
		return err
	}

	var previewUpdate *platform.PreviewConfig
	if newKK != nil {
		p := a.Cfg.PreviewSnapshot()
		p.KKFileViewURL = *newKK
		previewUpdate = &p
	}
	var authUpdate *platform.AuthConfig
	if authChanged {
		authUpdate = &nextAuth
	}
	update := platform.RuntimeConfigUpdate{Preview: previewUpdate, Auth: authUpdate}
	if siteChanged {
		update.Site = &nextSite
	}
	if serverChanged {
		update.Server = &nextServer
	}
	if securityChanged {
		update.Security = &nextSecurity
	}
	if contentChanged {
		update.Content = &nextContent
	}
	if deployChanged {
		update.Deploy = &nextDeploy
	}
	if hookChanged {
		update.Hook = &nextHook
	}
	if notifyChanged {
		update.Notify = &nextNotify
	}
	if platformChanged {
		update.Platform = &nextPlatform
	}
	if auditChanged {
		update.Audit = &nextAudit
	}
	a.Cfg.ApplyRuntimeUpdate(update)
	if nextLogLevel != nil {
		a.Cfg.SetLogLevel(*nextLogLevel)
		if a.Log != nil {
			a.Log.SetLevel(*nextLogLevel)
		}
	}
	if authChanged && a.Auth != nil {
		if a.Auth.Cfg != nil && a.Auth.Cfg != a.Cfg {
			a.Auth.Cfg.ApplyRuntimeSnapshot(nil, nil, &nextAuth)
		}
		a.Auth.ApplyRateLimits()
		if len(touched) > 0 {
			a.Auth.ReloadProviders()
			if touched["oidc"] && nextAuth.OIDC.Enabled {
				// Give a fast discovery failure/success a short chance to settle so
				// the PATCH response can surface the real provider state without
				// blocking on a slow/unreachable IdP (background retry continues).
				a.waitProviderStatus("oidc", 200*time.Millisecond)
			}
		}
	}
	if securityChanged && a.Auth != nil {
		a.Auth.ApplyRateLimits()
	}
	if deployChanged && a.Deploy != nil {
		a.Deploy.Notify()
	}
	if contentChanged && a.Content != nil {
		// Default content template / visibility-affecting settings changed:
		// clear derived content caches so new reads take effect immediately.
		a.Content.Cache.Clear()
		a.Content.BumpGlobal()
	}
	if (serverChanged || hookAutoSyncChanged) && a.Cfg.HookAutoSync() && a.Cfg.PublicURL() != "" {
		ps := a.PlatformService()
		if ps != nil {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				ps.SyncAllHooks(ctx, actor, ip)
			}()
		}
	}

	actorID, actorName := actorOf(actor)
	writeAudit(a.Store, actorID, actorName, "config.update", "runtime", "success", ip, strings.Join(keys, ","))
	return nil
}

// PlatformService returns the platform service wired for admin side effects.
// AdminService keeps an optional reference set by NewAdminService callers.
func (a *AdminService) PlatformService() *PlatformService {
	return a.PlatformSvc
}

// normalizeTemplatePath normalizes a runtime content path template. The second
// result is false for unsafe values (absolute, traversal, backslash escapes,
// hidden segments or reserved artifact names).
func normalizeTemplatePath(p string) (string, bool) {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	p = strings.Trim(p, "/")
	if p == "." || p == "" {
		return "", true
	}
	if len(p) > 300 {
		return "", false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", false
		}
		if strings.HasPrefix(seg, ".") {
			return "", false
		}
		if model.IsBranchConfigFileName(seg) || seg == "gitage.push.json" {
			return "", false
		}
	}
	return p, true
}

func patchIntValue(v any) (int, error) {
	switch t := v.(type) {
	case float64:
		if t != math.Trunc(t) {
			return 0, errors.New("not an int")
		}
		return int(t), nil
	case int:
		return t, nil
	case int64:
		return int(t), nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		return n, err
	}
	return 0, errors.New("not an int")
}

func cloneAuthConfig(c platform.AuthConfig) platform.AuthConfig {
	return platform.CloneAuthConfig(c)
}

func (a *AdminService) waitProviderStatus(name string, timeout time.Duration) {
	if a == nil || a.Auth == nil {
		return
	}
	deadline := time.Now().Add(timeout)
	for {
		st, ok := a.Auth.ProviderStatusByName(name)
		if !ok || st.State != "initializing" || !time.Now().Before(deadline) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func boolPtr(b bool) *bool { return &b }

func patchStringValue(v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", errors.New("not a string")
	}
	return strings.TrimSpace(s), nil
}

// patchSecretValue returns (value, keepExisting, error). Empty values and the
// redaction placeholder "***" keep the stored secret unchanged.
func patchSecretValue(v any) (string, bool, error) {
	s, ok := v.(string)
	if !ok {
		return "", false, errors.New("not a string")
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || trimmed == "***" {
		return "", true, nil
	}
	return s, false, nil
}

func patchBoolValue(v any) (bool, error) {
	switch t := v.(type) {
	case bool:
		return t, nil
	case string:
		return strconv.ParseBool(strings.TrimSpace(t))
	case float64:
		if t == 0 {
			return false, nil
		}
		if t == 1 {
			return true, nil
		}
	case int:
		if t == 0 {
			return false, nil
		}
		if t == 1 {
			return true, nil
		}
	}
	return false, errors.New("not a bool")
}

func patchStringListValue(v any) ([]string, error) {
	switch t := v.(type) {
	case nil:
		return []string{}, nil
	case []string:
		return normalizeStringList(t), nil
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			s, ok := item.(string)
			if !ok {
				return nil, errors.New("list item is not a string")
			}
			out = append(out, s)
		}
		return normalizeStringList(out), nil
	case string:
		return decodeStringList(t), nil
	}
	return nil, errors.New("not a string list")
}

func normalizeStringList(list []string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func splitStringList(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
	return normalizeStringList(parts)
}

func encodeStringList(list []string) string {
	if list == nil {
		list = []string{}
	}
	b, err := json.Marshal(list)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeStringList(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return []string{}
	}
	if strings.HasPrefix(s, "[") {
		var list []string
		if err := json.Unmarshal([]byte(s), &list); err == nil {
			return normalizeStringList(list)
		}
	}
	return splitStringList(s)
}

func isHTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func isLDAPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "ldap" || u.Scheme == "ldaps") && u.Host != ""
}

func validateHTTPURLValue(key, s string) error {
	if s == "" {
		return nil
	}
	if !isHTTPURL(s) {
		return model.ValidationField(key, "必须是 http:// 或 https:// 开头的合法地址")
	}
	return nil
}

func validateLDAPURLValue(key, s string) error {
	if s == "" {
		return nil
	}
	if !isLDAPURL(s) {
		return model.ValidationField(key, "必须是 ldap:// 或 ldaps:// 开头的合法地址")
	}
	return nil
}

// validateTouchedAuthProviders enforces required fields for providers whose
// configuration was modified in this patch.
func validateTouchedAuthProviders(cfg platform.AuthConfig, touched map[string]bool) error {
	if touched["oidc"] && cfg.OIDC.Enabled {
		if strings.TrimSpace(cfg.OIDC.IssuerURL) == "" {
			return model.ValidationField(settingOIDCIssuerURL, "启用 OIDC 时必须配置 issuer_url")
		}
		if !isHTTPURL(cfg.OIDC.IssuerURL) {
			return model.ValidationField(settingOIDCIssuerURL, "issuer_url 必须是 http:// 或 https:// 开头的合法地址")
		}
		if strings.TrimSpace(cfg.OIDC.ClientID) == "" {
			return model.ValidationField(settingOIDCClientID, "启用 OIDC 时必须配置 client_id")
		}
	}
	if touched["oauth2"] && cfg.OAuth2.Enabled {
		required := []struct {
			key   string
			value string
			label string
		}{
			{settingOAuth2AuthURL, cfg.OAuth2.AuthURL, "auth_url"},
			{settingOAuth2TokenURL, cfg.OAuth2.TokenURL, "token_url"},
			{settingOAuth2UserinfoURL, cfg.OAuth2.UserinfoURL, "userinfo_url"},
			{settingOAuth2ClientID, cfg.OAuth2.ClientID, "client_id"},
		}
		for _, req := range required {
			if strings.TrimSpace(req.value) == "" {
				return model.ValidationField(req.key, "启用 OAuth2 时必须配置 "+req.label)
			}
		}
		if !isHTTPURL(cfg.OAuth2.AuthURL) {
			return model.ValidationField(settingOAuth2AuthURL, "auth_url 必须是 http:// 或 https:// 开头的合法地址")
		}
		if !isHTTPURL(cfg.OAuth2.TokenURL) {
			return model.ValidationField(settingOAuth2TokenURL, "token_url 必须是 http:// 或 https:// 开头的合法地址")
		}
		if !isHTTPURL(cfg.OAuth2.UserinfoURL) {
			return model.ValidationField(settingOAuth2UserinfoURL, "userinfo_url 必须是 http:// 或 https:// 开头的合法地址")
		}
	}
	if touched["ldap"] && cfg.LDAP.Enabled {
		if strings.TrimSpace(cfg.LDAP.URL) == "" {
			return model.ValidationField(settingLDAPURL, "启用 LDAP 时必须配置 url")
		}
		if !isLDAPURL(cfg.LDAP.URL) {
			return model.ValidationField(settingLDAPURL, "url 必须是 ldap:// 或 ldaps:// 开头的合法地址")
		}
		if strings.TrimSpace(cfg.LDAP.BaseDN) == "" {
			return model.ValidationField(settingLDAPBaseDN, "启用 LDAP 时必须配置 base_dn")
		}
		if strings.TrimSpace(cfg.LDAP.UserFilter) == "" {
			return model.ValidationField(settingLDAPUserFilter, "启用 LDAP 时必须配置 user_filter")
		}
		if err := validateLDAPUserFilter(cfg.LDAP.UserFilter); err != nil {
			return err
		}
	}
	return nil
}

// processMetrics samples process CPU/memory/goroutine metrics safely.
func (a *AdminService) processMetrics() platform.ProcessMetrics {
	a.metricsMu.Lock()
	if a.processSampler == nil {
		a.processSampler = platform.NewProcessSampler()
	}
	sampler := a.processSampler
	a.metricsMu.Unlock()
	return sampler.Sample()
}

type diskDirDimension struct {
	key       string
	name      string
	root      string
	cacheable bool
}

// collectDiskBreakdown builds non-overlapping usage dimensions:
//   - project content: project_root excluding .staging (and nested managed dirs)
//   - publish staging: <project_root>/.staging (cacheable)
//   - checkout cache: checkout_root (cacheable)
//   - logs: log_dir
//   - database: SQLite db file plus -wal/-shm sidecars
//   - other data: data_dir excluding database files and nested managed dirs
//
// Nested configured roots are excluded from their parent dimension so files are
// attributed to the most specific dimension only. When two dimensions share the
// exact same root path, the first dimension in the fixed order owns the size and
// later duplicates report 0 (still reporting exists) to keep TotalBytes free of
// double counting. Empty/missing paths contribute 0 and exists=false.
func (a *AdminService) collectDiskBreakdown() ([]platform.DiskDirMetrics, int64) {
	paths := a.Cfg.Paths
	projectRoot := strings.TrimSpace(paths.ProjectRoot)
	checkoutRoot := strings.TrimSpace(paths.CheckoutRoot)
	logDir := strings.TrimSpace(paths.LogDir)
	dataDir := strings.TrimSpace(paths.DataDir)
	dbPath := strings.TrimSpace(a.Cfg.Database.Path)
	stagingPath := ""
	if projectRoot != "" {
		stagingPath = filepath.Join(projectRoot, ".staging")
	}
	dbFiles := make([]string, 0, 3)
	if dbPath != "" {
		dbFiles = append(dbFiles, dbPath, dbPath+"-wal", dbPath+"-shm")
	}

	projectDim := diskDirDimension{key: "project_content", name: "项目内容", root: projectRoot}
	stagingDim := diskDirDimension{key: "staging", name: "发布暂存", root: stagingPath, cacheable: true}
	checkoutDim := diskDirDimension{key: "checkout_cache", name: "仓库检出缓存", root: checkoutRoot, cacheable: true}
	logDim := diskDirDimension{key: "logs", name: "日志", root: logDir}
	dataDim := diskDirDimension{key: "data", name: "其他数据", root: dataDir}
	allRootDims := []diskDirDimension{projectDim, stagingDim, checkoutDim, logDim, dataDim}

	seenRoots := make([]string, 0, len(allRootDims))
	equalRoot := func(root string) bool {
		for _, seen := range seenRoots {
			if platform.IsPathWithin(seen, root) && platform.IsPathWithin(root, seen) {
				return true
			}
		}
		return false
	}
	computeDir := func(dim diskDirDimension) platform.DiskDirMetrics {
		item := platform.DiskDirMetrics{Key: dim.key, Name: dim.name, Path: dim.root, Cacheable: dim.cacheable}
		if dim.root == "" {
			return item
		}
		if equalRoot(dim.root) {
			item.Exists = platform.PathExists(dim.root)
			return item
		}
		excludeDirs := make([]string, 0, len(allRootDims))
		for _, other := range allRootDims {
			if other.key == dim.key || other.root == "" {
				continue
			}
			if platform.IsPathStrictlyWithin(dim.root, other.root) {
				excludeDirs = append(excludeDirs, other.root)
			}
		}
		excludeFiles := make([]string, 0, len(dbFiles))
		for _, f := range dbFiles {
			if platform.IsPathWithin(dim.root, f) {
				excludeFiles = append(excludeFiles, f)
			}
		}
		size, exists := platform.DirSizeExcluding(dim.root, excludeDirs, excludeFiles)
		item.SizeBytes = size
		item.Exists = exists
		seenRoots = append(seenRoots, dim.root)
		return item
	}

	breakdown := make([]platform.DiskDirMetrics, 0, 6)
	var total int64
	for _, dim := range []diskDirDimension{projectDim, stagingDim, checkoutDim, logDim} {
		item := computeDir(dim)
		breakdown = append(breakdown, item)
		total += item.SizeBytes
	}

	dbItem := platform.DiskDirMetrics{Key: "database", Name: "数据库", Path: dbPath}
	if dbPath != "" {
		size, exists := platform.FilesSize(dbFiles)
		dbItem.SizeBytes = size
		dbItem.Exists = exists
	}
	breakdown = append(breakdown, dbItem)
	total += dbItem.SizeBytes

	dataItem := computeDir(dataDim)
	breakdown = append(breakdown, dataItem)
	total += dataItem.SizeBytes
	return breakdown, total
}

// diskMetrics returns cached directory sizes, non-overlapping breakdown and
// filesystem usage (60s TTL).
func (a *AdminService) diskMetrics() platform.DiskMetrics {
	a.metricsMu.Lock()
	defer a.metricsMu.Unlock()
	now := time.Now()
	if a.diskCacheAt.IsZero() || now.Sub(a.diskCacheAt) >= diskCacheTTL {
		specs := []platform.DiskDirSpec{
			{Name: "projects", Path: a.Cfg.Paths.ProjectRoot},
			{Name: "repos", Path: a.Cfg.Paths.CheckoutRoot},
			{Name: "logs", Path: a.Cfg.Paths.LogDir},
			{Name: "data", Path: a.Cfg.Paths.DataDir},
		}
		fsPath := a.Cfg.Paths.DataDir
		if strings.TrimSpace(fsPath) == "" {
			fsPath = filepath.Dir(a.Cfg.Database.Path)
		}
		metrics := platform.CollectDiskMetrics(specs, fsPath)
		metrics.Breakdown, metrics.TotalBytes = a.collectDiskBreakdown()
		a.diskCache = metrics
		a.diskCacheAt = now
	}
	out := a.diskCache
	out.Directories = append([]platform.DiskDirMetrics(nil), a.diskCache.Directories...)
	out.Breakdown = append([]platform.DiskDirMetrics(nil), a.diskCache.Breakdown...)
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
	proc := a.processMetrics()
	disk := a.diskMetrics()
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
			"maxConcurrent": a.Cfg.DeployMaxConcurrent(),
		},
		"fileInfo": map[string]any{
			"mode":            a.Cfg.FileInfo.Mode,
			"indexedBranches": indexedBranches,
		},
		"log": map[string]any{
			"level":              logLevelName(a.Log),
			"file":               a.Cfg.Log.File,
			"source":             a.Cfg.Log.Source,
			"accessEnabled":      a.Cfg.Log.AccessEnabled(),
			"accessSeparateFile": a.Cfg.Log.AccessSeparateFile(),
			"skipHealth":         a.Cfg.Log.SkipHealth(),
			"skipStatic":         a.Cfg.Log.SkipStatic(),
			"rotation": map[string]any{
				"maxSizeMb":  a.Cfg.Log.Rotation.Normalized().MaxSizeMB,
				"maxBackups": a.Cfg.Log.Rotation.Normalized().MaxBackups,
				"maxAgeDays": a.Cfg.Log.Rotation.Normalized().MaxAgeDays,
				"compress":   a.Cfg.Log.Rotation.CompressValue(),
			},
			"mainFile":      filepath.Join(a.Cfg.Paths.LogDir, "gitage.log"),
			"accessFile":    filepath.Join(a.Cfg.Paths.LogDir, "access.log"),
			"writeFailures": logWriteFailures(a.Log),
		},
		"process":       proc,
		"disk":          disk,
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
