package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"gitage/internal/model"
)

// Config is the runtime YAML configuration.
type Config struct {
	Site     SiteConfig     `yaml:"site"`
	Server   ServerConfig   `yaml:"server"`
	Paths    PathsConfig    `yaml:"paths"`
	Database DatabaseConfig `yaml:"database"`
	Log      LogConfig      `yaml:"log"`
	Preview  PreviewConfig  `yaml:"preview"`
	Security SecurityConfig `yaml:"security"`
	Auth     AuthConfig     `yaml:"auth"`
	Content  ContentConfig  `yaml:"content"`
	Deploy   DeployConfig   `yaml:"deploy"`
	Hook     HookConfig     `yaml:"hook"`
	Notify   NotifyConfig   `yaml:"notify"`
	Platform PlatformConfig `yaml:"platform"`
	Audit    AuditConfig    `yaml:"audit"`
	FileInfo FileInfoConfig `yaml:"file_info"`

	// ConfigDir is the directory of the loaded config file (or cwd if none).
	ConfigDir string `yaml:"-"`

	// Runtime mutation guards. Pointers are shared across shallow copies of Config
	// (including the default-seeded YAML unmarshal copy) so all readers observe
	// the same synchronisation domain.
	runtimeMu       *sync.RWMutex
	runtimeUpdateMu *sync.Mutex
}

type SiteConfig struct {
	Name               string `yaml:"name"`
	Description        string `yaml:"description"`
	MaintenanceMode    bool   `yaml:"maintenance_mode"`
	MaintenanceMessage string `yaml:"maintenance_message"`
	Announcement       string `yaml:"announcement"`
	Timezone           string `yaml:"timezone"`
}

type ServerConfig struct {
	Host      string `yaml:"host"`
	Port      int    `yaml:"port"`
	PublicURL string `yaml:"public_url"`
}

type PathsConfig struct {
	ProjectRoot  string `yaml:"project_root"`
	CheckoutRoot string `yaml:"checkout_root"`
	LogDir       string `yaml:"log_dir"`
	DataDir      string `yaml:"data_dir"`
}

type DatabaseConfig struct {
	Path string `yaml:"path"`
}

type LogConfig struct {
	Level string `yaml:"level"`
	File  bool   `yaml:"file"`
}

type PreviewConfig struct {
	KKFileViewURL string `yaml:"kkfileview_url"`
}

type SecurityConfig struct {
	MasterKey       string `yaml:"master_key"`
	CookieSecure    *bool  `yaml:"cookie_secure"`
	SessionTTLHours int    `yaml:"session_ttl_hours"`
	LoginRateLimit  int    `yaml:"login_rate_limit"`
}

type AuthConfig struct {
	Local  LocalAuthConfig `yaml:"local"`
	OIDC   OIDCConfig      `yaml:"oidc"`
	OAuth2 OAuth2Config    `yaml:"oauth2"`
	LDAP   LDAPConfig      `yaml:"ldap"`

	// SecretLoadErrors records runtime secret settings that exist but could not
	// be decrypted (keyed by setting name). It is runtime-only and never serialized.
	SecretLoadErrors map[string]string `yaml:"-"`
}

type LocalAuthConfig struct {
	Enabled               *bool `yaml:"enabled"`
	RegistrationEnabled   *bool `yaml:"registration_enabled"`
	RegistrationApproval  *bool `yaml:"registration_approval"`
	PasswordMinLength     int   `yaml:"password_min_length"`
	PasswordRequireUpper  bool  `yaml:"password_require_upper"`
	PasswordRequireLower  bool  `yaml:"password_require_lower"`
	PasswordRequireDigit  bool  `yaml:"password_require_digit"`
	PasswordRequireSymbol bool  `yaml:"password_require_symbol"`
	UserMaxCredentials    int   `yaml:"user_max_credentials"`
	UserMaxBindings       int   `yaml:"user_max_bindings"`
}

type OIDCConfig struct {
	Enabled             bool     `yaml:"enabled"`
	IssuerURL           string   `yaml:"issuer_url"`
	ClientID            string   `yaml:"client_id"`
	ClientSecret        string   `yaml:"client_secret"`
	Scopes              []string `yaml:"scopes"`
	AllowedEmailDomains []string `yaml:"allowed_email_domains"`
}

type OAuth2Config struct {
	Enabled             bool     `yaml:"enabled"`
	AuthURL             string   `yaml:"auth_url"`
	TokenURL            string   `yaml:"token_url"`
	UserinfoURL         string   `yaml:"userinfo_url"`
	ClientID            string   `yaml:"client_id"`
	ClientSecret        string   `yaml:"client_secret"`
	UsernameField       string   `yaml:"username_field"`
	EmailField          string   `yaml:"email_field"`
	DisplayNameField    string   `yaml:"display_name_field"`
	AllowedEmailDomains []string `yaml:"allowed_email_domains"`
}

type LDAPConfig struct {
	Enabled             bool     `yaml:"enabled"`
	URL                 string   `yaml:"url"`
	StartTLS            bool     `yaml:"start_tls"`
	BindDN              string   `yaml:"bind_dn"`
	BindPassword        string   `yaml:"bind_password"`
	BaseDN              string   `yaml:"base_dn"`
	UserFilter          string   `yaml:"user_filter"`
	DisplayNameAttr     string   `yaml:"display_name_attr"`
	EmailAttr           string   `yaml:"email_attr"`
	AllowedEmailDomains []string `yaml:"allowed_email_domains"`
}

type ContentConfig struct {
	AllowDownload     bool     `yaml:"allow_download"`
	AllowAnonymous    *bool    `yaml:"allow_anonymous"`
	DefaultVisibility string   `yaml:"default_visibility"`
	DefaultType       string   `yaml:"default_type"`
	DefaultPath       string   `yaml:"default_path"`
	DefaultIndex      string   `yaml:"default_index"`
	DefaultTag        bool     `yaml:"default_tag"`
	DefaultIgnore     []string `yaml:"default_ignore"`
}

type DeployConfig struct {
	MaxConcurrent      int   `yaml:"max_concurrent"`
	AutoEnabledDefault *bool `yaml:"auto_enabled_default"`
	RetentionDays      int   `yaml:"retention_days"`
	MaxTasks           int   `yaml:"max_tasks"`
}

type HookConfig struct {
	AutoSync *bool `yaml:"auto_sync"`
}

type NotifyConfig struct {
	DeployFailureWebhookURL string `yaml:"deploy_failure_webhook_url"`
}

type PlatformConfig struct {
	UserFeaturesEnabled *bool `yaml:"user_features_enabled"`
}

type AuditConfig struct {
	RetentionDays int `yaml:"retention_days"`
}

type FileInfoConfig struct {
	Mode                  string `yaml:"mode"`
	InitialScanDays       int    `yaml:"initial_scan_days"`
	InitialScanMaxCommits int    `yaml:"initial_scan_max_commits"`
}

func boolPtr(v bool) *bool { return &v }

// BoolValue resolves a nullable boolean with a default.
func BoolValue(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// DefaultConfig returns the built-in defaults (no credentials embedded).
func DefaultConfig() *Config {
	enabled := true
	secure := true
	// Self-registration is opt-in: exposing it widens the attack surface
	// (untrusted accounts, SSRF via credentials) unless deliberately enabled.
	regEnabled := false
	return &Config{
		Site:   SiteConfig{Name: "Gitage", Description: "Git 驱动的内网静态站点与文档服务"},
		Server: ServerConfig{Host: "0.0.0.0", Port: 1997},
		Paths: PathsConfig{
			ProjectRoot:  "projects",
			CheckoutRoot: "repos",
			LogDir:       "logs",
			DataDir:      "data",
		},
		Log:      LogConfig{Level: "info", File: true},
		Security: SecurityConfig{CookieSecure: &secure, SessionTTLHours: 168, LoginRateLimit: 10},
		Auth: AuthConfig{
			Local: LocalAuthConfig{
				Enabled:              &enabled,
				RegistrationEnabled:  &regEnabled,
				RegistrationApproval: boolPtr(true),
				PasswordMinLength:    8,
			},
			OIDC: OIDCConfig{Scopes: []string{"openid", "profile", "email"}},
			OAuth2: OAuth2Config{
				UsernameField:    "login",
				EmailField:       "email",
				DisplayNameField: "name",
			},
			LDAP: LDAPConfig{
				StartTLS:        true,
				UserFilter:      "(uid=%s)",
				DisplayNameAttr: "displayName",
				EmailAttr:       "mail",
			},
		},
		Content: ContentConfig{
			AllowDownload:     false,
			AllowAnonymous:    boolPtr(true),
			DefaultVisibility: model.VisibilityPublic,
			DefaultType:       "",
			DefaultPath:       "docs",
			DefaultIndex:      "",
			DefaultTag:        false,
			DefaultIgnore:     []string{},
		},
		Deploy: DeployConfig{
			MaxConcurrent:      3,
			AutoEnabledDefault: boolPtr(true),
			RetentionDays:      90,
			MaxTasks:           1000,
		},
		Hook:     HookConfig{AutoSync: boolPtr(true)},
		Notify:   NotifyConfig{DeployFailureWebhookURL: ""},
		Platform: PlatformConfig{UserFeaturesEnabled: boolPtr(true)},
		Audit:    AuditConfig{RetentionDays: 180},
		FileInfo: FileInfoConfig{Mode: model.FileInfoIndexed, InitialScanDays: 365, InitialScanMaxCommits: 1000},
		runtimeMu:       &sync.RWMutex{},
		runtimeUpdateMu: &sync.Mutex{},
	}
}

// LoadConfig loads YAML from path (may be empty -> defaults + env), applies env overrides and validates.
func LoadConfig(path string) (*Config, error) {
	cfg := DefaultConfig()
	cfg.ConfigDir, _ = os.Getwd()
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("读取配置文件失败: %w", err)
		}
		// Start from defaults: unmarshal into a copy of defaults so zero values don't wipe defaults.
		zero := *cfg
		if err := yaml.Unmarshal(data, &zero); err != nil {
			return nil, fmt.Errorf("解析配置文件失败: %w", err)
		}
		cfg = &zero
		cfg.ConfigDir = filepath.Dir(path)
	}
	if cfg.Security.CookieSecure == nil {
		b := true
		cfg.Security.CookieSecure = &b
	}
	applyEnvOverrides(cfg)
	if err := cfg.NormalizeAndValidate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func applyEnvOverrides(cfg *Config) {
	envStr := func(key string, dst *string) {
		if v, ok := os.LookupEnv(key); ok {
			*dst = v
		}
	}
	envBool := func(key string, dst **bool) {
		if v, ok := os.LookupEnv(key); ok {
			if b, err := strconv.ParseBool(v); err == nil {
				*dst = boolPtr(b)
			}
		}
	}
	envBoolVal := func(key string, dst *bool) {
		if v, ok := os.LookupEnv(key); ok {
			if b, err := strconv.ParseBool(v); err == nil {
				*dst = b
			}
		}
	}
	envStr("GITAGE_SITE_NAME", &cfg.Site.Name)
	envStr("GITAGE_SITE_DESCRIPTION", &cfg.Site.Description)
	envStr("GITAGE_SITE_TIMEZONE", &cfg.Site.Timezone)
	envBoolVal("GITAGE_SITE_MAINTENANCE_MODE", &cfg.Site.MaintenanceMode)
	envStr("GITAGE_SITE_MAINTENANCE_MESSAGE", &cfg.Site.MaintenanceMessage)
	envStr("GITAGE_SITE_ANNOUNCEMENT", &cfg.Site.Announcement)
	envStr("GITAGE_SERVER_HOST", &cfg.Server.Host)
	envInt := func(key string, dst *int) {
		if v, ok := os.LookupEnv(key); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				*dst = n
			}
		}
	}
	envInt("GITAGE_SERVER_PORT", &cfg.Server.Port)
	envStr("GITAGE_SERVER_PUBLIC_URL", &cfg.Server.PublicURL)
	envStr("GITAGE_PATHS_PROJECT_ROOT", &cfg.Paths.ProjectRoot)
	envStr("GITAGE_PATHS_CHECKOUT_ROOT", &cfg.Paths.CheckoutRoot)
	envStr("GITAGE_PATHS_LOG_DIR", &cfg.Paths.LogDir)
	envStr("GITAGE_PATHS_DATA_DIR", &cfg.Paths.DataDir)
	envStr("GITAGE_DATABASE_PATH", &cfg.Database.Path)
	envStr("GITAGE_LOG_LEVEL", &cfg.Log.Level)
	envStr("GITAGE_PREVIEW_KKFILEVIEW_URL", &cfg.Preview.KKFileViewURL)
	envStr("GITAGE_SECURITY_MASTER_KEY", &cfg.Security.MasterKey)
	if v, ok := os.LookupEnv("GITAGE_MASTER_KEY"); ok && cfg.Security.MasterKey == "" {
		cfg.Security.MasterKey = v
	}
	envBool("GITAGE_SECURITY_COOKIE_SECURE", &cfg.Security.CookieSecure)
	envInt("GITAGE_SECURITY_SESSION_TTL_HOURS", &cfg.Security.SessionTTLHours)
	envInt("GITAGE_SECURITY_LOGIN_RATE_LIMIT", &cfg.Security.LoginRateLimit)
	envInt("GITAGE_DEPLOY_MAX_CONCURRENT", &cfg.Deploy.MaxConcurrent)
	envInt("GITAGE_DEPLOY_RETENTION_DAYS", &cfg.Deploy.RetentionDays)
	envInt("GITAGE_DEPLOY_MAX_TASKS", &cfg.Deploy.MaxTasks)
	envBool("GITAGE_DEPLOY_AUTO_ENABLED_DEFAULT", &cfg.Deploy.AutoEnabledDefault)
	envBoolVal("GITAGE_CONTENT_ALLOW_DOWNLOAD", &cfg.Content.AllowDownload)
	envBool("GITAGE_CONTENT_ALLOW_ANONYMOUS", &cfg.Content.AllowAnonymous)
	envStr("GITAGE_CONTENT_DEFAULT_VISIBILITY", &cfg.Content.DefaultVisibility)
	envBool("GITAGE_HOOK_AUTO_SYNC", &cfg.Hook.AutoSync)
	envStr("GITAGE_NOTIFY_DEPLOY_FAILURE_WEBHOOK_URL", &cfg.Notify.DeployFailureWebhookURL)
	envBool("GITAGE_PLATFORM_USER_FEATURES_ENABLED", &cfg.Platform.UserFeaturesEnabled)
	envInt("GITAGE_AUDIT_RETENTION_DAYS", &cfg.Audit.RetentionDays)
	envStr("GITAGE_FILE_INFO_MODE", &cfg.FileInfo.Mode)
	envInt("GITAGE_FILE_INFO_INITIAL_SCAN_DAYS", &cfg.FileInfo.InitialScanDays)
	envInt("GITAGE_FILE_INFO_INITIAL_SCAN_MAX_COMMITS", &cfg.FileInfo.InitialScanMaxCommits)
	envBool("GITAGE_AUTH_LOCAL_ENABLED", &cfg.Auth.Local.Enabled)
	envBool("GITAGE_AUTH_LOCAL_REGISTRATION_ENABLED", &cfg.Auth.Local.RegistrationEnabled)
	envBool("GITAGE_AUTH_LOCAL_REGISTRATION_APPROVAL", &cfg.Auth.Local.RegistrationApproval)
	envInt("GITAGE_AUTH_LOCAL_PASSWORD_MIN_LENGTH", &cfg.Auth.Local.PasswordMinLength)
}

// NormalizeAndValidate resolves relative paths against ConfigDir and validates values.
func (c *Config) NormalizeAndValidate() error {
	resolve := func(p string) string {
		if p == "" {
			return p
		}
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		if c.ConfigDir != "" {
			return filepath.Clean(filepath.Join(c.ConfigDir, p))
		}
		return filepath.Clean(p)
	}
	c.Paths.ProjectRoot = resolve(c.Paths.ProjectRoot)
	c.Paths.CheckoutRoot = resolve(c.Paths.CheckoutRoot)
	c.Paths.LogDir = resolve(c.Paths.LogDir)
	c.Paths.DataDir = resolve(c.Paths.DataDir)
	if c.Database.Path == "" {
		c.Database.Path = filepath.Join(c.Paths.DataDir, "gitage.db")
	} else {
		c.Database.Path = resolve(c.Database.Path)
	}
	if c.Server.Port <= 0 || c.Server.Port > 65535 {
		return fmt.Errorf("server.port 非法: %d", c.Server.Port)
	}
	if c.Deploy.MaxConcurrent <= 0 {
		c.Deploy.MaxConcurrent = 1
	}
	if c.Deploy.MaxConcurrent > 16 {
		c.Deploy.MaxConcurrent = 16
	}
	if c.Deploy.RetentionDays < 0 {
		c.Deploy.RetentionDays = 90
	}
	if c.Deploy.MaxTasks < 0 {
		c.Deploy.MaxTasks = 1000
	}
	if c.Audit.RetentionDays < 0 {
		c.Audit.RetentionDays = 180
	}
	if c.Security.SessionTTLHours <= 0 {
		c.Security.SessionTTLHours = 168
	}
	if c.Security.SessionTTLHours > 8760 {
		c.Security.SessionTTLHours = 8760
	}
	if c.Security.LoginRateLimit <= 0 {
		c.Security.LoginRateLimit = 10
	}
	if c.Auth.Local.PasswordMinLength == 0 {
		c.Auth.Local.PasswordMinLength = 8
	}
	if c.Auth.Local.PasswordMinLength < 8 {
		c.Auth.Local.PasswordMinLength = 8
	}
	if c.Auth.Local.PasswordMinLength > 64 {
		c.Auth.Local.PasswordMinLength = 64
	}
	if c.Auth.Local.UserMaxCredentials < 0 {
		c.Auth.Local.UserMaxCredentials = 0
	}
	if c.Auth.Local.UserMaxBindings < 0 {
		c.Auth.Local.UserMaxBindings = 0
	}
	if c.Content.DefaultVisibility == "" {
		c.Content.DefaultVisibility = model.VisibilityPublic
	}
	if !model.ValidVisibility(c.Content.DefaultVisibility) {
		return fmt.Errorf("content.default_visibility 非法: %s (允许 public|logged_in|restricted|admin_only)", c.Content.DefaultVisibility)
	}
	if c.Content.DefaultPath == "" {
		c.Content.DefaultPath = "docs"
	}
	if c.Content.DefaultIgnore == nil {
		c.Content.DefaultIgnore = []string{}
	}
	if strings.TrimSpace(c.Notify.DeployFailureWebhookURL) != "" {
		if err := ValidatePublicHTTPURL(c.Notify.DeployFailureWebhookURL); err != nil {
			return fmt.Errorf("notify.deploy_failure_webhook_url 非法: %w", err)
		}
		c.Notify.DeployFailureWebhookURL = strings.TrimSpace(c.Notify.DeployFailureWebhookURL)
	}
	c.Site.Timezone = strings.TrimSpace(c.Site.Timezone)
	if c.Site.Timezone != "" {
		if _, err := time.LoadLocation(c.Site.Timezone); err != nil {
			return fmt.Errorf("site.timezone 非法: %s（需为 IANA 时区名，如 Asia/Shanghai）", c.Site.Timezone)
		}
	}
	if c.FileInfo.Mode == "" {
		c.FileInfo.Mode = model.FileInfoIndexed
	}
	switch c.FileInfo.Mode {
	case model.FileInfoOff, model.FileInfoLazy, model.FileInfoIndexed:
	default:
		return fmt.Errorf("file_info.mode 非法: %s (允许 off|lazy|indexed)", c.FileInfo.Mode)
	}
	if c.Server.PublicURL != "" {
		c.Server.PublicURL = strings.TrimRight(c.Server.PublicURL, "/")
		if !strings.HasPrefix(c.Server.PublicURL, "http://") && !strings.HasPrefix(c.Server.PublicURL, "https://") {
			return fmt.Errorf("server.public_url 必须以 http:// 或 https:// 开头")
		}
	}
	if c.Preview.KKFileViewURL != "" {
		c.Preview.KKFileViewURL = strings.TrimRight(c.Preview.KKFileViewURL, "/")
	}
	c.Log.Level = strings.ToLower(strings.TrimSpace(c.Log.Level))
	if c.Log.Level == "" {
		c.Log.Level = "info"
	}
	// Ensure nullable defaults survive YAML zero values.
	if c.Content.AllowAnonymous == nil {
		c.Content.AllowAnonymous = boolPtr(true)
	}
	if c.Auth.Local.RegistrationApproval == nil {
		c.Auth.Local.RegistrationApproval = boolPtr(true)
	}
	if c.Deploy.AutoEnabledDefault == nil {
		c.Deploy.AutoEnabledDefault = boolPtr(true)
	}
	if c.Hook.AutoSync == nil {
		c.Hook.AutoSync = boolPtr(true)
	}
	if c.Platform.UserFeaturesEnabled == nil {
		c.Platform.UserFeaturesEnabled = boolPtr(true)
	}
	return nil
}

// ValidatePublicHTTPURL validates an http(s) URL without credentials.
func ValidatePublicHTTPURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("地址不能为空")
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return fmt.Errorf("地址格式不正确")
	}
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return fmt.Errorf("仅支持 http:// 或 https:// 地址")
	}
	// Reject embedded userinfo (credentials in URL).
	rest := raw[strings.Index(raw, "://")+3:]
	hostPart := rest
	if i := strings.IndexAny(hostPart, "/?#"); i >= 0 {
		hostPart = hostPart[:i]
	}
	if strings.Contains(hostPart, "@") {
		return fmt.Errorf("地址不能包含用户名或密码")
	}
	if hostPart == "" {
		return fmt.Errorf("地址格式不正确")
	}
	return nil
}

// CookieSecure reports whether session cookies carry the Secure attribute.
func (c *Config) CookieSecureEnabled() bool {
	if c.Security.CookieSecure == nil {
		return true
	}
	return *c.Security.CookieSecure
}

// RuntimeConfigSnapshot is a consistent copy of runtime-mutable configuration.
type RuntimeConfigSnapshot struct {
	Site     SiteConfig
	Server   ServerConfig
	Security SecurityConfig
	Preview  PreviewConfig
	Auth     AuthConfig
	Content  ContentConfig
	Deploy   DeployConfig
	Hook     HookConfig
	Notify   NotifyConfig
	Platform PlatformConfig
	Audit    AuditConfig
}

// RuntimeConfigUpdate is a partial update to runtime-mutable configuration.
type RuntimeConfigUpdate struct {
	Site     *SiteConfig
	Server   *ServerConfig
	Security *SecurityConfig
	Preview  *PreviewConfig
	Auth     *AuthConfig
	Content  *ContentConfig
	Deploy   *DeployConfig
	Hook     *HookConfig
	Notify   *NotifyConfig
	Platform *PlatformConfig
	Audit    *AuditConfig
}

func (c *Config) locks() (*sync.RWMutex, *sync.Mutex) {
	if c.runtimeMu != nil && c.runtimeUpdateMu != nil {
		return c.runtimeMu, c.runtimeUpdateMu
	}
	// Fallback for zero-value Config values (not produced by DefaultConfig).
	c.runtimeMu = &sync.RWMutex{}
	c.runtimeUpdateMu = &sync.Mutex{}
	return c.runtimeMu, c.runtimeUpdateMu
}

// CloneAuthConfig returns a deep copy of an AuthConfig.
func CloneAuthConfig(in AuthConfig) AuthConfig {
	out := in
	out.Local.Enabled = cloneBoolPtr(in.Local.Enabled)
	out.Local.RegistrationEnabled = cloneBoolPtr(in.Local.RegistrationEnabled)
	out.Local.RegistrationApproval = cloneBoolPtr(in.Local.RegistrationApproval)
	out.OIDC.Scopes = append([]string{}, in.OIDC.Scopes...)
	out.OIDC.AllowedEmailDomains = append([]string{}, in.OIDC.AllowedEmailDomains...)
	out.OAuth2.AllowedEmailDomains = append([]string{}, in.OAuth2.AllowedEmailDomains...)
	out.LDAP.AllowedEmailDomains = append([]string{}, in.LDAP.AllowedEmailDomains...)
	if in.SecretLoadErrors != nil {
		out.SecretLoadErrors = make(map[string]string, len(in.SecretLoadErrors))
		for k, v := range in.SecretLoadErrors {
			out.SecretLoadErrors[k] = v
		}
	}
	return out
}

func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// LockRuntimeUpdate serialises runtime read-modify-write cycles across callers
// sharing this Config. The returned function releases the lock.
func (c *Config) LockRuntimeUpdate() func() {
	_, updateMu := c.locks()
	updateMu.Lock()
	return updateMu.Unlock
}

func cloneSiteConfig(in SiteConfig) SiteConfig          { return in }
func clonePreviewConfig(in PreviewConfig) PreviewConfig { return in }
func cloneServerConfig(in ServerConfig) ServerConfig    { return in }
func cloneSecurityConfig(in SecurityConfig) SecurityConfig {
	out := in
	out.CookieSecure = cloneBoolPtr(in.CookieSecure)
	return out
}
func cloneContentConfig(in ContentConfig) ContentConfig {
	out := in
	out.AllowAnonymous = cloneBoolPtr(in.AllowAnonymous)
	out.DefaultIgnore = append([]string{}, in.DefaultIgnore...)
	return out
}
func cloneDeployConfig(in DeployConfig) DeployConfig {
	out := in
	out.AutoEnabledDefault = cloneBoolPtr(in.AutoEnabledDefault)
	return out
}
func cloneHookConfig(in HookConfig) HookConfig {
	out := in
	out.AutoSync = cloneBoolPtr(in.AutoSync)
	return out
}
func cloneNotifyConfig(in NotifyConfig) NotifyConfig     { return in }
func clonePlatformConfig(in PlatformConfig) PlatformConfig {
	out := in
	out.UserFeaturesEnabled = cloneBoolPtr(in.UserFeaturesEnabled)
	return out
}
func cloneAuditConfig(in AuditConfig) AuditConfig { return in }

// RuntimeSnapshot returns a consistent snapshot of runtime-mutable config.
func (c *Config) RuntimeSnapshot() RuntimeConfigSnapshot {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return RuntimeConfigSnapshot{
		Site:     cloneSiteConfig(c.Site),
		Server:   cloneServerConfig(c.Server),
		Security: cloneSecurityConfig(c.Security),
		Preview:  clonePreviewConfig(c.Preview),
		Auth:     CloneAuthConfig(c.Auth),
		Content:  cloneContentConfig(c.Content),
		Deploy:   cloneDeployConfig(c.Deploy),
		Hook:     cloneHookConfig(c.Hook),
		Notify:   cloneNotifyConfig(c.Notify),
		Platform: clonePlatformConfig(c.Platform),
		Audit:    cloneAuditConfig(c.Audit),
	}
}

// AuthSnapshot returns a deep copy of the current runtime auth configuration.
func (c *Config) AuthSnapshot() AuthConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return CloneAuthConfig(c.Auth)
}

// SiteSnapshot returns a copy of the current site configuration.
func (c *Config) SiteSnapshot() SiteConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return cloneSiteConfig(c.Site)
}

// ServerSnapshot returns a copy of the current server configuration.
func (c *Config) ServerSnapshot() ServerConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return cloneServerConfig(c.Server)
}

// SecuritySnapshot returns a copy of the current security configuration.
func (c *Config) SecuritySnapshot() SecurityConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return cloneSecurityConfig(c.Security)
}

// PreviewSnapshot returns a copy of the current preview configuration.
func (c *Config) PreviewSnapshot() PreviewConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return clonePreviewConfig(c.Preview)
}

// ContentSnapshot returns a copy of the current content configuration.
func (c *Config) ContentSnapshot() ContentConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return cloneContentConfig(c.Content)
}

// DeploySnapshot returns a copy of the current deploy configuration.
func (c *Config) DeploySnapshot() DeployConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return cloneDeployConfig(c.Deploy)
}

// HookSnapshot returns a copy of the current hook configuration.
func (c *Config) HookSnapshot() HookConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return cloneHookConfig(c.Hook)
}

// NotifySnapshot returns a copy of the current notify configuration.
func (c *Config) NotifySnapshot() NotifyConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return cloneNotifyConfig(c.Notify)
}

// PlatformFeaturesSnapshot returns a copy of the current platform features configuration.
func (c *Config) PlatformFeaturesSnapshot() PlatformConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return clonePlatformConfig(c.Platform)
}

// AuditSnapshot returns a copy of the current audit configuration.
func (c *Config) AuditSnapshot() AuditConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return cloneAuditConfig(c.Audit)
}

// ApplyRuntimeSnapshot atomically replaces runtime-mutable configuration fields
// after the corresponding settings have been persisted successfully.
func (c *Config) ApplyRuntimeSnapshot(site *SiteConfig, preview *PreviewConfig, auth *AuthConfig) {
	c.ApplyRuntimeUpdate(RuntimeConfigUpdate{Site: site, Preview: preview, Auth: auth})
}

// ApplyRuntimeUpdate atomically replaces a set of runtime-mutable config fields.
func (c *Config) ApplyRuntimeUpdate(u RuntimeConfigUpdate) {
	mu, _ := c.locks()
	mu.Lock()
	defer mu.Unlock()
	if u.Site != nil {
		c.Site = cloneSiteConfig(*u.Site)
	}
	if u.Server != nil {
		c.Server = cloneServerConfig(*u.Server)
	}
	if u.Security != nil {
		c.Security = cloneSecurityConfig(*u.Security)
	}
	if u.Preview != nil {
		c.Preview = clonePreviewConfig(*u.Preview)
	}
	if u.Auth != nil {
		c.Auth = CloneAuthConfig(*u.Auth)
	}
	if u.Content != nil {
		c.Content = cloneContentConfig(*u.Content)
	}
	if u.Deploy != nil {
		c.Deploy = cloneDeployConfig(*u.Deploy)
	}
	if u.Hook != nil {
		c.Hook = cloneHookConfig(*u.Hook)
	}
	if u.Notify != nil {
		c.Notify = cloneNotifyConfig(*u.Notify)
	}
	if u.Platform != nil {
		c.Platform = clonePlatformConfig(*u.Platform)
	}
	if u.Audit != nil {
		c.Audit = cloneAuditConfig(*u.Audit)
	}
}

// LocalAuthEnabled reports whether local username/password login is enabled.
func (c *Config) LocalAuthEnabled() bool {
	a := c.AuthSnapshot()
	if a.Local.Enabled == nil {
		return true
	}
	return *a.Local.Enabled
}

// LocalRegistrationEnabled reports whether public self-registration is enabled.
// Defaults to false (opt-in) for safety.
func (c *Config) LocalRegistrationEnabled() bool {
	a := c.AuthSnapshot()
	if a.Local.RegistrationEnabled == nil {
		return false
	}
	return *a.Local.RegistrationEnabled
}

// RegistrationApprovalRequired reports whether new self-registered accounts
// must be approved by an administrator before they can log in. Defaults to true.
func (c *Config) RegistrationApprovalRequired() bool {
	return BoolValue(c.AuthSnapshot().Local.RegistrationApproval, true)
}

// PasswordPolicy describes the runtime password requirements.
type PasswordPolicy struct {
	MinLength     int
	RequireUpper  bool
	RequireLower  bool
	RequireDigit  bool
	RequireSymbol bool
}

// PasswordPolicy returns the current password policy.
func (c *Config) PasswordPolicy() PasswordPolicy {
	local := c.AuthSnapshot().Local
	minLen := local.PasswordMinLength
	if minLen < 8 {
		minLen = 8
	}
	if minLen > 64 {
		minLen = 64
	}
	return PasswordPolicy{
		MinLength:     minLen,
		RequireUpper:  local.PasswordRequireUpper,
		RequireLower:  local.PasswordRequireLower,
		RequireDigit:  local.PasswordRequireDigit,
		RequireSymbol: local.PasswordRequireSymbol,
	}
}

// SessionTTLHours returns the runtime session lifetime in hours.
func (c *Config) SessionTTLHours() int {
	v := c.SecuritySnapshot().SessionTTLHours
	if v <= 0 {
		return 168
	}
	return v
}

// LoginRateLimitValue returns the runtime login rate limit.
func (c *Config) LoginRateLimitValue() int {
	v := c.SecuritySnapshot().LoginRateLimit
	if v <= 0 {
		return 10
	}
	return v
}

// UserMaxCredentials returns the per-user credential quota (0 = unlimited).
func (c *Config) UserMaxCredentials() int {
	v := c.AuthSnapshot().Local.UserMaxCredentials
	if v < 0 {
		return 0
	}
	return v
}

// UserMaxBindings returns the per-user binding quota (0 = unlimited).
func (c *Config) UserMaxBindings() int {
	v := c.AuthSnapshot().Local.UserMaxBindings
	if v < 0 {
		return 0
	}
	return v
}

// AllowDownload reports whether explicit file downloads are permitted.
func (c *Config) AllowDownload() bool { return c.ContentSnapshot().AllowDownload }

// AllowAnonymous reports whether anonymous visitors may access public content.
func (c *Config) AllowAnonymous() bool {
	return BoolValue(c.ContentSnapshot().AllowAnonymous, true)
}

// DefaultVisibility returns the default visibility for new repository bindings.
func (c *Config) DefaultVisibility() string {
	v := c.ContentSnapshot().DefaultVisibility
	if !model.ValidVisibility(v) {
		return model.VisibilityPublic
	}
	return v
}

// DefaultBranchConfig returns the content config template used when a branch
// has no gitage.config.json.
func (c *Config) DefaultBranchConfig() model.BranchConfig {
	content := c.ContentSnapshot()
	return model.BranchConfig{
		Type:   content.DefaultType,
		Path:   content.DefaultPath,
		Index:  content.DefaultIndex,
		Tag:    content.DefaultTag,
		Ignore: append([]string{}, content.DefaultIgnore...),
	}
}

// DeployMaxConcurrent returns the runtime deploy concurrency limit.
func (c *Config) DeployMaxConcurrent() int {
	v := c.DeploySnapshot().MaxConcurrent
	if v <= 0 {
		return 1
	}
	if v > 16 {
		return 16
	}
	return v
}

// DeployAutoEnabledDefault reports whether new bindings auto-deploy by default.
func (c *Config) DeployAutoEnabledDefault() bool {
	return BoolValue(c.DeploySnapshot().AutoEnabledDefault, true)
}

// DeployRetentionDays returns the deploy task retention in days (0 = keep forever).
func (c *Config) DeployRetentionDays() int {
	v := c.DeploySnapshot().RetentionDays
	if v < 0 {
		return 0
	}
	return v
}

// DeployMaxTasks returns the max retained deploy tasks (0 = unlimited).
func (c *Config) DeployMaxTasks() int {
	v := c.DeploySnapshot().MaxTasks
	if v < 0 {
		return 0
	}
	return v
}

// HookAutoSync reports whether platform hooks are auto-maintained.
func (c *Config) HookAutoSync() bool { return BoolValue(c.HookSnapshot().AutoSync, true) }

// DeployFailureWebhookURL returns the failure notification URL ("" = disabled).
func (c *Config) DeployFailureWebhookURL() string {
	return strings.TrimSpace(c.NotifySnapshot().DeployFailureWebhookURL)
}

// UserFeaturesEnabled reports whether non-admin users may use platform features.
func (c *Config) UserFeaturesEnabled() bool {
	return BoolValue(c.PlatformFeaturesSnapshot().UserFeaturesEnabled, true)
}

// PublicURL returns the configured external public URL.
func (c *Config) PublicURL() string { return c.ServerSnapshot().PublicURL }

// MaintenanceMode reports whether the public site is in maintenance mode.
func (c *Config) MaintenanceMode() bool { return c.SiteSnapshot().MaintenanceMode }

// MaintenanceMessage returns the maintenance notice text.
func (c *Config) MaintenanceMessage() string { return c.SiteSnapshot().MaintenanceMessage }

// Announcement returns the site announcement text.
func (c *Config) Announcement() string { return c.SiteSnapshot().Announcement }

// SiteTimezone returns the configured IANA timezone name ("" = server local).
func (c *Config) SiteTimezone() string { return c.SiteSnapshot().Timezone }

// AuditRetentionDays returns the audit log retention in days (0 = keep forever).
func (c *Config) AuditRetentionDays() int {
	v := c.AuditSnapshot().RetentionDays
	if v < 0 {
		return 0
	}
	return v
}

// EnsureDirs creates runtime directories.
func (c *Config) EnsureDirs() error {
	for _, d := range []string{c.Paths.ProjectRoot, c.Paths.CheckoutRoot, c.Paths.LogDir, c.Paths.DataDir, filepath.Dir(c.Database.Path)} {
		if d == "" {
			continue
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("创建目录 %s 失败: %w", d, err)
		}
	}
	return nil
}

// CloneConfigForRender returns a copy safe to serialize.
func (c *Config) CloneConfigForRender() *Config {
	cp := *c
	return &cp
}
