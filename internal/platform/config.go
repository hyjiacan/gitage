package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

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
	Deploy   DeployConfig   `yaml:"deploy"`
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
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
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
	Enabled             *bool `yaml:"enabled"`
	RegistrationEnabled *bool `yaml:"registration_enabled"`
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

type DeployConfig struct {
	MaxConcurrent int `yaml:"max_concurrent"`
}

type FileInfoConfig struct {
	Mode                  string `yaml:"mode"`
	InitialScanDays       int    `yaml:"initial_scan_days"`
	InitialScanMaxCommits int    `yaml:"initial_scan_max_commits"`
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
			Local: LocalAuthConfig{Enabled: &enabled, RegistrationEnabled: &regEnabled},
			OIDC:  OIDCConfig{Scopes: []string{"openid", "profile", "email"}},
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
		Deploy:          DeployConfig{MaxConcurrent: 3},
		FileInfo:        FileInfoConfig{Mode: model.FileInfoIndexed, InitialScanDays: 365, InitialScanMaxCommits: 1000},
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
	envStr("GITAGE_SITE_NAME", &cfg.Site.Name)
	envStr("GITAGE_SITE_DESCRIPTION", &cfg.Site.Description)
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
	if v, ok := os.LookupEnv("GITAGE_SECURITY_COOKIE_SECURE"); ok {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Security.CookieSecure = &b
		}
	}
	envInt("GITAGE_SECURITY_SESSION_TTL_HOURS", &cfg.Security.SessionTTLHours)
	envInt("GITAGE_SECURITY_LOGIN_RATE_LIMIT", &cfg.Security.LoginRateLimit)
	envInt("GITAGE_DEPLOY_MAX_CONCURRENT", &cfg.Deploy.MaxConcurrent)
	envStr("GITAGE_FILE_INFO_MODE", &cfg.FileInfo.Mode)
	envInt("GITAGE_FILE_INFO_INITIAL_SCAN_DAYS", &cfg.FileInfo.InitialScanDays)
	envInt("GITAGE_FILE_INFO_INITIAL_SCAN_MAX_COMMITS", &cfg.FileInfo.InitialScanMaxCommits)
	if v, ok := os.LookupEnv("GITAGE_AUTH_LOCAL_ENABLED"); ok {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Auth.Local.Enabled = &b
		}
	}
	if v, ok := os.LookupEnv("GITAGE_AUTH_LOCAL_REGISTRATION_ENABLED"); ok {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Auth.Local.RegistrationEnabled = &b
		}
	}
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
	if c.Security.SessionTTLHours <= 0 {
		c.Security.SessionTTLHours = 168
	}
	if c.Security.LoginRateLimit <= 0 {
		c.Security.LoginRateLimit = 10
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
	Site    SiteConfig
	Preview PreviewConfig
	Auth    AuthConfig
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
	if in.Local.Enabled != nil {
		v := *in.Local.Enabled
		out.Local.Enabled = &v
	}
	if in.Local.RegistrationEnabled != nil {
		v := *in.Local.RegistrationEnabled
		out.Local.RegistrationEnabled = &v
	}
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

// LockRuntimeUpdate serialises runtime read-modify-write cycles across callers
// sharing this Config. The returned function releases the lock.
func (c *Config) LockRuntimeUpdate() func() {
	_, updateMu := c.locks()
	updateMu.Lock()
	return updateMu.Unlock
}

func cloneSiteConfig(in SiteConfig) SiteConfig          { return in }
func clonePreviewConfig(in PreviewConfig) PreviewConfig { return in }

// RuntimeSnapshot returns a consistent snapshot of runtime-mutable config.
func (c *Config) RuntimeSnapshot() RuntimeConfigSnapshot {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return RuntimeConfigSnapshot{
		Site:    cloneSiteConfig(c.Site),
		Preview: clonePreviewConfig(c.Preview),
		Auth:    CloneAuthConfig(c.Auth),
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

// PreviewSnapshot returns a copy of the current preview configuration.
func (c *Config) PreviewSnapshot() PreviewConfig {
	mu, _ := c.locks()
	mu.RLock()
	defer mu.RUnlock()
	return clonePreviewConfig(c.Preview)
}

// ApplyRuntimeSnapshot atomically replaces runtime-mutable configuration fields
// after the corresponding settings have been persisted successfully.
func (c *Config) ApplyRuntimeSnapshot(site *SiteConfig, preview *PreviewConfig, auth *AuthConfig) {
	mu, _ := c.locks()
	mu.Lock()
	defer mu.Unlock()
	if site != nil {
		c.Site = cloneSiteConfig(*site)
	}
	if preview != nil {
		c.Preview = clonePreviewConfig(*preview)
	}
	if auth != nil {
		c.Auth = CloneAuthConfig(*auth)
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
