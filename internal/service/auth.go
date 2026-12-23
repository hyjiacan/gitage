package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

// Audit helper.

func writeAudit(st *store.Store, actorID, actorName, action, target, result, ip, detail string) {
	if st == nil {
		return
	}
	st.WriteAudit(actorID, actorName, action, target, result, ip, detail)
}

func actorOf(u *model.User) (string, string) {
	if u == nil {
		return "", ""
	}
	return u.ID, u.Username
}

// Password hashing (argon2id).

const (
	argonMemory  uint32 = 19456 // KiB
	argonTime    uint32 = 2
	argonThreads uint8  = 1
	argonKeyLen  uint32 = 32
	argonSaltLen        = 16
)

// HashPassword hashes a plaintext password with argon2id in PHC-like format.
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(hash)), nil
}

// VerifyPassword checks a plaintext password against an encoded argon2id hash in constant time.
func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var memory uint32
	var t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &t, &p); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, t, memory, p, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// ValidatePassword enforces the default minimum password strength (min 8 chars).
func ValidatePassword(password string) error {
	return ValidatePasswordWithPolicy(password, platform.PasswordPolicy{MinLength: 8})
}

// ValidatePasswordWithPolicy enforces the configured runtime password policy.
func ValidatePasswordWithPolicy(password string, policy platform.PasswordPolicy) error {
	minLen := policy.MinLength
	if minLen < 8 {
		minLen = 8
	}
	if minLen > 64 {
		minLen = 64
	}
	if utf8.RuneCountInString(password) < minLen {
		return model.ValidationField("password", fmt.Sprintf("密码长度至少 %d 位", minLen))
	}
	if len(password) > 256 {
		return model.ValidationField("password", "密码过长")
	}
	hasUpper, hasLower, hasDigit, hasSymbol := false, false, false, false
	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		default:
			hasSymbol = true
		}
	}
	if policy.RequireUpper && !hasUpper {
		return model.ValidationField("password", "密码必须包含至少一个大写字母")
	}
	if policy.RequireLower && !hasLower {
		return model.ValidationField("password", "密码必须包含至少一个小写字母")
	}
	if policy.RequireDigit && !hasDigit {
		return model.ValidationField("password", "密码必须包含至少一个数字")
	}
	if policy.RequireSymbol && !hasSymbol {
		return model.ValidationField("password", "密码必须包含至少一个符号（非字母数字字符）")
	}
	return nil
}

// ValidatePassword validates a password against the current runtime password policy.
func (a *AuthService) ValidatePassword(password string) error {
	if a == nil || a.Cfg == nil {
		return ValidatePassword(password)
	}
	return ValidatePasswordWithPolicy(password, a.Cfg.PasswordPolicy())
}

// ValidateUsername validates account names.
func ValidateUsername(username string) error {
	if len(username) < 2 || len(username) > 64 {
		return model.ValidationField("username", "用户名长度需为 2-64 个字符")
	}
	for _, r := range username {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' || r == '@'
		if !ok {
			return model.ValidationField("username", "用户名只能包含字母、数字与 . _ - @")
		}
	}
	return nil
}

// ValidateEmail validates an optional email address for registration/setup.
func ValidateEmail(email string) error {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil
	}
	invalid := model.ValidationField("email", "邮箱格式不正确")
	if len(email) > 254 || strings.ContainsAny(email, " \t\r\n") {
		return invalid
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Name != "" || addr.Address != email {
		return invalid
	}
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return invalid
	}
	local, domain := email[:at], email[at+1:]
	if len(local) > 64 || strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return invalid
	}
	for _, r := range local {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("!#$%&'*+-/=?^_`{|}~.", r) {
			continue
		}
		return invalid
	}
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return invalid
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return invalid
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
				continue
			}
			return invalid
		}
	}
	return nil
}

const maxDisplayNameLength = 100

// ValidateDisplayName bounds display names on user create/update/profile endpoints.
func ValidateDisplayName(displayName string) error {
	if utf8.RuneCountInString(strings.TrimSpace(displayName)) > maxDisplayNameLength {
		return model.ValidationField("displayName", "显示名称不能超过 100 个字符")
	}
	return nil
}

// LoginRateLimiter is an in-memory fixed-window limiter for failed logins.
type LoginRateLimiter struct {
	mu       sync.Mutex
	limit    int
	window   time.Duration
	attempts map[string]*rateEntry
}

type rateEntry struct {
	count int
	start time.Time
}

func NewLoginRateLimiter(limit int, window time.Duration) *LoginRateLimiter {
	if limit <= 0 {
		limit = 10
	}
	if window <= 0 {
		window = 5 * time.Minute
	}
	return &LoginRateLimiter{limit: limit, window: window, attempts: map[string]*rateEntry{}}
}

const rateLimiterPruneThreshold = 1024

// pruneLocked removes expired entries once the map grows beyond a threshold so
// arbitrary keys (random usernames/IPs) cannot leak memory indefinitely.
func (l *LoginRateLimiter) pruneLocked(now time.Time) {
	if len(l.attempts) < rateLimiterPruneThreshold {
		return
	}
	for k, e := range l.attempts {
		if now.Sub(e.start) > l.window {
			delete(l.attempts, k)
		}
	}
}

// SetLimit updates the effective attempt limit (runtime configurable).
func (l *LoginRateLimiter) SetLimit(limit int) {
	if limit <= 0 {
		return
	}
	l.mu.Lock()
	l.limit = limit
	l.mu.Unlock()
}

// Limit returns the effective attempt limit.
func (l *LoginRateLimiter) Limit() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.limit
}

func (l *LoginRateLimiter) Allowed(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.pruneLocked(now)
	e, ok := l.attempts[key]
	if !ok {
		return true
	}
	if now.Sub(e.start) > l.window {
		delete(l.attempts, key)
		return true
	}
	return e.count < l.limit
}

func (l *LoginRateLimiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.pruneLocked(now)
	e, ok := l.attempts[key]
	if !ok || now.Sub(e.start) > l.window {
		l.attempts[key] = &rateEntry{count: 1, start: now}
		return
	}
	e.count++
}

func (l *LoginRateLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}

// ExternalProvider is the single explicit interface (AD-3) for pluggable login providers.
type ExternalProvider interface {
	Name() string
	Kind() string // oidc | oauth2 | ldap
	Enabled() bool
	BeginLogin(ctx context.Context, state, nonce, verifier, redirectURI string) (string, error)
	HandleCallback(ctx context.Context, code, nonce, verifier, redirectURI string) (*model.AuthIdentity, error)
	Authenticate(ctx context.Context, username, password string) (*model.AuthIdentity, error)
}

type pendingLogin struct {
	provider string
	nonce    string
	verifier string
	expires  time.Time
}

// ProviderRuntimeStatus exposes external provider initialization state without
// leaking secrets. State is one of: ready, initializing, error.
type ProviderRuntimeStatus struct {
	Name              string `json:"name"`
	Kind              string `json:"kind"`
	ConfiguredEnabled bool   `json:"configuredEnabled"`
	Enabled           bool   `json:"enabled"`
	Ready             bool   `json:"ready"`
	State             string `json:"state"`
	Error             string `json:"error,omitempty"`
}

type providerStatusReporter interface {
	Ready() bool
	InitError() string
	State() string
}

// AuthService owns authentication, sessions, and authorization helpers.
type AuthService struct {
	Store           *store.Store
	Cfg             *platform.Config
	Box             *platform.SecretBox
	Log             *platform.Logger
	Limiter         *LoginRateLimiter
	IPLimiter       *LoginRateLimiter
	RegisterLimiter *LoginRateLimiter
	SetupLimiter    *LoginRateLimiter
	Providers       map[string]ExternalProvider
	pendingMu       sync.Mutex
	pending         map[string]pendingLogin
	setupMu         sync.Mutex
	provMu          sync.RWMutex
	setupToken string
}

// NewAuthService wires local auth and any configured external providers.
func NewAuthService(st *store.Store, cfg *platform.Config, box *platform.SecretBox, log *platform.Logger) *AuthService {
	limit := cfg.Security.LoginRateLimit
	// Argon2-cost endpoints get a lower per-IP threshold than regular login attempts.
	argonLimit := limit
	if argonLimit <= 0 || argonLimit > 5 {
		argonLimit = 5
	}
	// Overall per-IP login cap (across usernames) to prevent password spraying.
	ipLimit := limit * 5
	if ipLimit < 20 {
		ipLimit = 20
	}
	a := &AuthService{
		Store:           st,
		Cfg:             cfg,
		Box:             box,
		Log:             log,
		Limiter:         NewLoginRateLimiter(limit, 5*time.Minute),
		IPLimiter:       NewLoginRateLimiter(ipLimit, 5*time.Minute),
		RegisterLimiter: NewLoginRateLimiter(argonLimit, 15*time.Minute),
		SetupLimiter:    NewLoginRateLimiter(argonLimit, 15*time.Minute),
		pending:         map[string]pendingLogin{},
		setupToken:      strings.TrimSpace(cfg.Security.SetupToken),
	}
	a.Providers = a.buildProviders()
	a.ApplyRateLimits()
	if a.RegistrationEnabled() && log != nil {
		log.With("component", componentAuth).Warn("本地自助注册已开启：任何可访问站点的人都可以注册账号；自助注册账号默认不可使用平台凭据、仓库绑定或手动部署功能",
			"event", "auth.register.enabled")
	}
	return a
}

// ApplyRateLimits refreshes limiter thresholds from the runtime configuration so
// changes to security.login_rate_limit take effect immediately.
func (a *AuthService) ApplyRateLimits() {
	if a == nil || a.Cfg == nil {
		return
	}
	limit := a.Cfg.LoginRateLimitValue()
	if a.Limiter != nil {
		a.Limiter.SetLimit(limit)
	}
	if a.IPLimiter != nil {
		ipLimit := limit * 5
		if ipLimit < 20 {
			ipLimit = 20
		}
		a.IPLimiter.SetLimit(ipLimit)
	}
	argonLimit := limit
	if argonLimit > 5 {
		argonLimit = 5
	}
	if a.RegisterLimiter != nil {
		a.RegisterLimiter.SetLimit(argonLimit)
	}
	if a.SetupLimiter != nil {
		a.SetupLimiter.SetLimit(argonLimit)
	}
}

// SetupToken returns the optional setup token configured via security.setup_token.
func (a *AuthService) SetupToken() string { return a.setupToken }

func (a *AuthService) buildProviders() map[string]ExternalProvider {
	authCfg := a.Cfg.AuthSnapshot()
	providers := map[string]ExternalProvider{}
	if authCfg.OIDC.Enabled && authCfg.SecretLoadErrors[settingOIDCClientSecret] == "" {
		providers["oidc"] = newOIDCProvider(authCfg.OIDC, a.Log)
	}
	if authCfg.OAuth2.Enabled && authCfg.SecretLoadErrors[settingOAuth2ClientSecret] == "" {
		providers["oauth2"] = newOAuth2Provider(authCfg.OAuth2)
	}
	if authCfg.LDAP.Enabled && authCfg.SecretLoadErrors[settingLDAPBindPassword] == "" {
		providers["ldap"] = newLDAPProvider(authCfg.LDAP)
	}
	return providers
}

// ReloadProviders rebuilds the external provider registry after configuration changes.
// Provider construction is non-blocking: OIDC discovery runs in the background and retries.
func (a *AuthService) ReloadProviders() {
	providers := a.buildProviders()
	a.provMu.Lock()
	old := a.Providers
	a.Providers = providers
	a.provMu.Unlock()
	for _, p := range old {
		if stopper, ok := p.(interface{ Stop() }); ok {
			stopper.Stop()
		}
	}
}

func (a *AuthService) provider(name string) (ExternalProvider, bool) {
	a.provMu.RLock()
	defer a.provMu.RUnlock()
	p, ok := a.Providers[name]
	return p, ok
}

func (a *AuthService) providerSnapshot() map[string]ExternalProvider {
	a.provMu.RLock()
	defer a.provMu.RUnlock()
	out := make(map[string]ExternalProvider, len(a.Providers))
	for k, v := range a.Providers {
		out[k] = v
	}
	return out
}

// ProviderNames returns the names of currently enabled external providers.
func (a *AuthService) ProviderNames() []string {
	snapshot := a.providerSnapshot()
	out := []string{"local"}
	for _, name := range []string{"oidc", "oauth2", "ldap"} {
		if p, ok := snapshot[name]; ok && p.Enabled() {
			out = append(out, name)
		}
	}
	return out
}

// ProviderStatuses returns runtime initialization status for configured external providers.
func (a *AuthService) ProviderStatuses() []ProviderRuntimeStatus {
	snapshot := a.providerSnapshot()
	out := make([]ProviderRuntimeStatus, 0, 3)
	for _, name := range []string{"oidc", "oauth2", "ldap"} {
		p, ok := snapshot[name]
		if !ok {
			continue
		}
		st := ProviderRuntimeStatus{
			Name:              name,
			Kind:              p.Kind(),
			ConfiguredEnabled: true,
			Enabled:           p.Enabled(),
			Ready:             p.Enabled(),
			State:             "ready",
		}
		if p.Enabled() {
			st.State = "ready"
		} else {
			st.State = "error"
		}
		if rep, ok := p.(providerStatusReporter); ok {
			st.Ready = rep.Ready()
			st.State = rep.State()
			st.Error = rep.InitError()
		}
		if st.Enabled && !st.Ready && st.Error == "" {
			st.State = "initializing"
		}
		out = append(out, st)
	}
	return out
}

// ProviderStatusByName returns a single provider status when present.
func (a *AuthService) ProviderStatusByName(name string) (ProviderRuntimeStatus, bool) {
	for _, st := range a.ProviderStatuses() {
		if st.Name == name {
			return st, true
		}
	}
	return ProviderRuntimeStatus{}, false
}

// SessionTTL returns the configured session lifetime (runtime configurable).
func (a *AuthService) SessionTTL() time.Duration {
	hours := 168
	if a != nil && a.Cfg != nil {
		hours = a.Cfg.SessionTTLHours()
	}
	return time.Duration(hours) * time.Hour
}

// HasAdmin reports whether at least one enabled admin exists.
func (a *AuthService) HasAdmin() bool {
	n, err := a.Store.CountEnabledAdmins()
	return err == nil && n > 0
}

// SetupState reports first-run initialization state based on total user count.
// initialized and setupRequired are mutually exclusive for a healthy store.
func (a *AuthService) SetupState() (initialized, setupRequired bool) {
	n, err := a.Store.CountUsers()
	if err != nil {
		return false, false
	}
	return n > 0, n == 0
}

// SetupRequired reports whether no user account exists yet (first-run setup needed).
func (a *AuthService) SetupRequired() bool {
	_, required := a.SetupState()
	return required
}

// Initialized reports whether at least one user account exists (setup completed).
func (a *AuthService) Initialized() bool {
	initialized, _ := a.SetupState()
	return initialized
}

// RegistrationEnabled reports whether public self-registration is currently allowed by config.
func (a *AuthService) RegistrationEnabled() bool {
	authCfg := a.Cfg.AuthSnapshot()
	localEnabled := authCfg.Local.Enabled == nil || *authCfg.Local.Enabled
	registrationEnabled := authCfg.Local.RegistrationEnabled != nil && *authCfg.Local.RegistrationEnabled
	return localEnabled && registrationEnabled
}

// isLoopbackClientIP reports whether an IP string (optionally host:port) refers to loopback.
func isLoopbackClientIP(ip string) bool {
	s := strings.TrimSpace(ip)
	if s == "" {
		return false
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.Trim(s, "[]")
	if strings.EqualFold(s, "localhost") {
		return true
	}
	if i := strings.IndexByte(s, '%'); i >= 0 {
		s = s[:i]
	}
	parsed := net.ParseIP(s)
	return parsed != nil && parsed.IsLoopback()
}

// RegisterLocal creates a self-registered normal user and logs them in.
func (a *AuthService) RegisterLocal(username, password, displayName, email, ip, userAgent string) (*model.User, string, error) {
	authCfg := a.Cfg.AuthSnapshot()
	if authCfg.Local.Enabled != nil && !*authCfg.Local.Enabled {
		return nil, "", model.ErrForbidden("本地登录已禁用，无法注册")
	}
	if authCfg.Local.RegistrationEnabled == nil || !*authCfg.Local.RegistrationEnabled {
		return nil, "", model.ErrForbidden("自助注册已关闭，请联系管理员创建账号")
	}
	a.ApplyRateLimits()
	n, err := a.Store.CountUsers()
	if err != nil {
		return nil, "", err
	}
	if n == 0 {
		return nil, "", model.NewError(403, model.CodeForbidden, "系统尚未初始化，请先完成初始化")
	}
	key := "register|" + ip
	if !a.RegisterLimiter.Allowed(key) {
		a.Log.ForComponent(componentAuth).Warn("注册请求被限流",
			"event", "auth.rate_limited",
			"ip", ip,
			"username", strings.TrimSpace(username),
			"scope", "register",
			"limit", a.RegisterLimiter.Limit(),
		)
		return nil, "", model.NewError(429, model.CodeRateLimited, "注册请求过于频繁，请稍后再试")
	}
	// Count every accepted attempt (including validation failures) because each
	// request can trigger argon2id hashing.
	a.RegisterLimiter.Fail(key)
	username = strings.TrimSpace(username)
	if err := ValidateUsername(username); err != nil {
		a.Log.ForComponent(componentAuth).Warn("注册失败",
			"event", "auth.register.failure",
			"username", username,
			"ip", ip,
			"reason", "invalid_username",
		)
		return nil, "", err
	}
	if err := a.ValidatePassword(password); err != nil {
		a.Log.ForComponent(componentAuth).Warn("注册失败",
			"event", "auth.register.failure",
			"username", username,
			"ip", ip,
			"reason", "weak_password",
		)
		return nil, "", err
	}
	email = strings.TrimSpace(email)
	if err := ValidateEmail(email); err != nil {
		a.Log.ForComponent(componentAuth).Warn("注册失败",
			"event", "auth.register.failure",
			"username", username,
			"ip", ip,
			"reason", "invalid_email",
		)
		return nil, "", err
	}
	existing, err := a.Store.GetUserByUsername(username)
	if err != nil {
		return nil, "", err
	}
	if existing != nil {
		a.Log.ForComponent(componentAuth).Warn("注册失败",
			"event", "auth.register.failure",
			"username", username,
			"ip", ip,
			"reason", "username_exists",
		)
		return nil, "", model.ErrConflict("用户名已存在")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, "", err
	}
	display := strings.TrimSpace(displayName)
	if display == "" {
		display = username
	}
	needsApproval := a.Cfg.RegistrationApprovalRequired()
	u := &model.User{
		ID:              platform.NewID("usr"),
		Username:        username,
		PasswordHash:    hash,
		DisplayName:     display,
		Email:           email,
		Role:            model.RoleUser,
		Enabled:         !needsApproval,
		SelfRegistered:  true,
		Trusted:         false,
		PendingApproval: needsApproval,
	}
	if err := a.Store.CreateUser(u); err != nil {
		writeAudit(a.Store, "", username, "auth.register", username, "failure", ip, "")
		a.Log.ForComponent(componentAuth).Warn("注册失败",
			"event", "auth.register.failure",
			"username", username,
			"ip", ip,
			"reason", "create_user_failed",
			"error", platform.ErrorString(err),
		)
		if strings.Contains(err.Error(), "已存在") {
			return nil, "", model.ErrConflict("用户名已存在")
		}
		return nil, "", err
	}
	if needsApproval {
		// Account is created but disabled until an administrator approves it;
		// no session is issued.
		writeAudit(a.Store, u.ID, u.Username, "auth.register", u.Username, "success", ip, "pending_approval")
		a.Log.ForComponent(componentAuth).Info("用户注册成功，等待管理员审批",
			"event", "auth.register.success",
			"userId", u.ID,
			"username", u.Username,
			"ip", ip,
			"pendingApproval", true,
		)
		return u, "", nil
	}
	token, err := a.createSession(u, ip, userAgent)
	if err != nil {
		return nil, "", err
	}
	writeAudit(a.Store, u.ID, u.Username, "auth.register", u.Username, "success", ip, "")
	a.Log.ForComponent(componentAuth).Info("用户注册成功",
		"event", "auth.register.success",
		"userId", u.ID,
		"username", u.Username,
		"ip", ip,
		"pendingApproval", false,
	)
	return u, token, nil
}

// SetupInitialAdmin creates the first administrator when no user exists yet.
// Once initialized, the operation is permanently rejected.
func (a *AuthService) SetupInitialAdmin(username, password, displayName, email, ip, userAgent string) (*model.User, string, error) {
	return a.setupInitialAdmin(username, password, displayName, email, ip, userAgent, "")
}

// SetupInitialAdminWithToken is like SetupInitialAdmin but accepts a one-time
// setup token for remote (non-loopback) initialization.
func (a *AuthService) SetupInitialAdminWithToken(username, password, displayName, email, ip, userAgent, token string) (*model.User, string, error) {
	return a.setupInitialAdmin(username, password, displayName, email, ip, userAgent, token)
}

func (a *AuthService) setupInitialAdmin(username, password, displayName, email, ip, userAgent, providedToken string) (*model.User, string, error) {
	a.setupMu.Lock()
	defer a.setupMu.Unlock()
	n, err := a.Store.CountUsers()
	if err != nil {
		return nil, "", err
	}
	if n > 0 {
		return nil, "", model.NewError(403, model.CodeForbidden, "系统已完成初始化，初始化页面与接口已关闭")
	}
	key := "setup|" + ip
	if !a.SetupLimiter.Allowed(key) {
		a.Log.ForComponent(componentAuth).Warn("初始化请求被限流",
			"event", "auth.rate_limited",
			"ip", ip,
			"scope", "setup",
			"limit", a.SetupLimiter.Limit(),
		)
		return nil, "", model.NewError(429, model.CodeRateLimited, "初始化请求过于频繁，请稍后再试")
	}
	a.SetupLimiter.Fail(key)
	if !isLoopbackClientIP(ip) && a.setupToken != "" {
		provided := strings.TrimSpace(providedToken)
		if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(a.setupToken)) != 1 {
			return nil, "", model.NewError(403, model.CodeForbidden, "远程初始化需要提供 security.setup_token 配置的初始化令牌")
		}
	}
	username = strings.TrimSpace(username)
	if err := ValidateUsername(username); err != nil {
		return nil, "", err
	}
	if err := a.ValidatePassword(password); err != nil {
		return nil, "", err
	}
	email = strings.TrimSpace(email)
	if err := ValidateEmail(email); err != nil {
		return nil, "", err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, "", err
	}
	display := strings.TrimSpace(displayName)
	if display == "" {
		display = username
	}
	u := &model.User{
		ID:           platform.NewID("usr"),
		Username:     username,
		PasswordHash: hash,
		DisplayName:  display,
		Email:        email,
		Role:         model.RoleAdmin,
		Enabled:      true,
		Trusted:      true,
	}
	if err := a.Store.CreateUser(u); err != nil {
		writeAudit(a.Store, "", "system", "user.init_admin", username, "failure", ip, "")
		if strings.Contains(err.Error(), "已存在") {
			return nil, "", model.ErrConflict("用户名已存在")
		}
		return nil, "", err
	}
	sessionToken, err := a.createSession(u, ip, userAgent)
	if err != nil {
		return nil, "", err
	}
	writeAudit(a.Store, u.ID, u.Username, "user.init_admin", username, "success", ip, "username="+username)
	a.Log.ForComponent(componentAuth).Info("初始管理员已创建",
		"event", "auth.setup.success",
		"userId", u.ID,
		"username", u.Username,
		"ip", ip,
	)
	return u, sessionToken, nil
}

// LoginLocal authenticates a local username/password and creates a session.
func (a *AuthService) LoginLocal(ctx context.Context, username, password, ip, userAgent string) (*model.User, string, error) {
	if !a.Cfg.LocalAuthEnabled() {
		return nil, "", model.ErrForbidden("本地登录已禁用")
	}
	if !a.HasAdmin() {
		return nil, "", model.ErrNoAdmin
	}
	a.ApplyRateLimits()
	log := a.Log.ForComponent(componentAuth)
	key := "local|" + ip + "|" + strings.ToLower(strings.TrimSpace(username))
	ipKey := "local-ip|" + ip
	if !a.Limiter.Allowed(key) || (a.IPLimiter != nil && !a.IPLimiter.Allowed(ipKey)) {
		log.Warn("登录尝试被限流",
			"event", "auth.rate_limited",
			"ip", ip,
			"username", strings.TrimSpace(username),
			"scope", "local",
			"limit", a.Limiter.Limit(),
			"ipLimit", a.IPLimiter.Limit(),
			"requestId", reqIDFromContext(ctx),
		)
		return nil, "", model.NewError(429, model.CodeRateLimited, "登录尝试过于频繁，请稍后再试")
	}
	u, err := a.Store.GetUserByUsername(strings.TrimSpace(username))
	if err != nil {
		log.Error("查询用户失败",
			"event", "auth.login.error",
			"provider", "local",
			"username", strings.TrimSpace(username),
			"ip", ip,
			"requestId", reqIDFromContext(ctx),
			"error", platform.ErrorString(err),
		)
		return nil, "", err
	}
	if u == nil || u.PasswordHash == "" || !VerifyPassword(u.PasswordHash, password) {
		a.Limiter.Fail(key)
		if a.IPLimiter != nil {
			a.IPLimiter.Fail(ipKey)
		}
		au, an := actorOf(u)
		target := strings.TrimSpace(username)
		writeAuditCtx(ctx, a.Store, au, an, "auth.login", target, "failure", ip, "invalid credentials")
		log.Warn("登录失败：用户名或密码错误",
			"event", "auth.login.failure",
			"provider", "local",
			"username", target,
			"ip", ip,
			"reason", "invalid_credentials",
			"requestId", reqIDFromContext(ctx),
		)
		return nil, "", model.ErrUnauthorized("用户名或密码错误")
	}
	if !u.Enabled {
		a.Limiter.Fail(key)
		if a.IPLimiter != nil {
			a.IPLimiter.Fail(ipKey)
		}
		au, an := actorOf(u)
		writeAuditCtx(ctx, a.Store, au, an, "auth.login", username, "failure", ip, "account disabled or pending approval")
		reason := "disabled"
		if u.PendingApproval {
			reason = "pending_approval"
		}
		log.Warn("登录失败：账号不可用",
			"event", "auth.login.failure",
			"provider", "local",
			"userId", u.ID,
			"username", u.Username,
			"ip", ip,
			"reason", reason,
			"requestId", reqIDFromContext(ctx),
		)
		if u.PendingApproval {
			return nil, "", model.NewError(http.StatusForbidden, model.CodeForbidden, "账号正在等待管理员审批，审批通过后方可登录")
		}
		return nil, "", model.NewError(http.StatusForbidden, model.CodeForbidden, "账号已被禁用，请联系管理员")
	}
	a.Limiter.Reset(key)
	if a.IPLimiter != nil {
		a.IPLimiter.Reset(ipKey)
	}
	token, err := a.createSession(u, ip, userAgent)
	if err != nil {
		log.Error("创建会话失败",
			"event", "auth.login.error",
			"provider", "local",
			"userId", u.ID,
			"username", u.Username,
			"ip", ip,
			"requestId", reqIDFromContext(ctx),
			"error", platform.ErrorString(err),
		)
		return nil, "", err
	}
	writeAuditCtx(ctx, a.Store, u.ID, u.Username, "auth.login", u.Username, "success", ip, "")
	log.Info("登录成功",
		"event", "auth.login.success",
		"provider", "local",
		"userId", u.ID,
		"username", u.Username,
		"ip", ip,
		"requestId", reqIDFromContext(ctx),
	)
	return u, token, nil
}

// LoginLDAP authenticates against the LDAP provider if enabled.
func (a *AuthService) LoginLDAP(ctx context.Context, username, password, ip, userAgent string) (*model.User, string, error) {
	if !a.HasAdmin() {
		return nil, "", model.ErrNoAdmin
	}
	a.ApplyRateLimits()
	p, ok := a.provider("ldap")
	if !ok {
		return nil, "", model.ErrNotFound("LDAP 登录未启用")
	}
	key := "ldap|" + ip + "|" + strings.ToLower(strings.TrimSpace(username))
	ipKey := "ldap-ip|" + ip
	log := a.Log.ForComponent(componentAuth)
	if !a.Limiter.Allowed(key) || (a.IPLimiter != nil && !a.IPLimiter.Allowed(ipKey)) {
		log.Warn("登录尝试被限流",
			"event", "auth.rate_limited",
			"ip", ip,
			"username", strings.TrimSpace(username),
			"scope", "ldap",
			"limit", a.Limiter.Limit(),
			"requestId", reqIDFromContext(ctx),
		)
		return nil, "", model.NewError(429, model.CodeRateLimited, "登录尝试过于频繁，请稍后再试")
	}
	ident, err := p.Authenticate(ctx, username, password)
	if err != nil {
		a.Limiter.Fail(key)
		if a.IPLimiter != nil {
			a.IPLimiter.Fail(ipKey)
		}
		writeAuditCtx(ctx, a.Store, "", "", "auth.login", "ldap:"+username, "failure", ip, "")
		log.Warn("登录失败：LDAP 认证未通过",
			"event", "auth.login.failure",
			"provider", "ldap",
			"username", username,
			"ip", ip,
			"reason", "invalid_credentials",
			"requestId", reqIDFromContext(ctx),
			"error", platform.ErrorString(err),
		)
		return nil, "", model.ErrUnauthorized("用户名或密码错误")
	}
	a.Limiter.Reset(key)
	if a.IPLimiter != nil {
		a.IPLimiter.Reset(ipKey)
	}
	authCfg := a.Cfg.AuthSnapshot()
	u, err := a.resolveExternalIdentity("ldap", ident, authCfg.LDAP.AllowedEmailDomains)
	if err != nil {
		log.Warn("外部身份映射失败",
			"event", "auth.login.failure",
			"provider", "ldap",
			"username", username,
			"ip", ip,
			"reason", "identity_rejected",
			"requestId", reqIDFromContext(ctx),
			"error", platform.ErrorString(err),
		)
		return nil, "", err
	}
	token, err := a.createSession(u, ip, userAgent)
	if err != nil {
		return nil, "", err
	}
	a.auditExternalLogin("ldap", u, ident, ip)
	log.Info("登录成功",
		"event", "auth.login.success",
		"provider", "ldap",
		"userId", u.ID,
		"username", u.Username,
		"ip", ip,
		"requestId", reqIDFromContext(ctx),
	)
	return u, token, nil
}

// BeginExternal starts an OIDC/OAuth2 login flow and returns the provider redirect URL and state.
func (a *AuthService) BeginExternal(providerName, redirectURI string) (authURL, state string, err error) {
	p, ok := a.provider(providerName)
	if !ok || p.Kind() == "ldap" {
		return "", "", model.ErrNotFound("登录方式不存在或未启用")
	}
	if !p.Enabled() {
		return "", "", model.NewError(503, model.CodeServiceUnavailable, "外部登录提供方暂不可用，请稍后重试或检查系统配置")
	}
	state, err = platform.RandomToken(24)
	if err != nil {
		return "", "", err
	}
	nonce, err := platform.RandomToken(24)
	if err != nil {
		return "", "", err
	}
	verifier, err := platform.RandomToken(48)
	if err != nil {
		return "", "", err
	}
	authURL, err = p.BeginLogin(context.Background(), state, nonce, verifier, redirectURI)
	if err != nil {
		a.Log.ForComponent(componentAuth).Warn("外部登录提供方初始化失败",
			"event", "auth.provider.init_failed",
			"provider", providerName,
			"error", platform.ErrorString(err),
		)
		return "", "", model.NewError(503, model.CodeServiceUnavailable, "外部登录提供方初始化失败，请稍后重试或检查系统配置")
	}
	a.pendingMu.Lock()
	// prune expired
	for k, v := range a.pending {
		if time.Now().After(v.expires) {
			delete(a.pending, k)
		}
	}
	a.pending[state] = pendingLogin{provider: providerName, nonce: nonce, verifier: verifier, expires: time.Now().Add(10 * time.Minute)}
	a.pendingMu.Unlock()
	return authURL, state, nil
}

// FinishExternal completes an OIDC/OAuth2 login flow and returns a user and session token.
func (a *AuthService) FinishExternal(providerName, state, code, ip, userAgent string) (*model.User, string, string, error) {
	if !a.HasAdmin() {
		return nil, "", "", model.ErrNoAdmin
	}
	p, ok := a.provider(providerName)
	if !ok {
		return nil, "", "", model.ErrNotFound("登录方式不存在或未启用")
	}
	a.pendingMu.Lock()
	pending, found := a.pending[state]
	if found {
		delete(a.pending, state)
	}
	a.pendingMu.Unlock()
	if !found || pending.provider != providerName || time.Now().After(pending.expires) {
		a.Log.ForComponent(componentAuth).Warn("外部登录回调被拒绝：状态无效或已过期",
			"event", "auth.login.failure",
			"provider", providerName,
			"ip", ip,
			"reason", "invalid_state",
		)
		return nil, "", "", model.ErrForbidden("登录状态无效或已过期，请重新登录")
	}
	redirectURI := a.redirectURI(providerName)
	ident, err := p.HandleCallback(context.Background(), code, pending.nonce, pending.verifier, redirectURI)
	if err != nil {
		writeAudit(a.Store, "", "", "auth.login", providerName+":callback", "failure", ip, "")
		a.Log.ForComponent(componentAuth).Warn("外部登录回调失败",
			"event", "auth.login.failure",
			"provider", providerName,
			"ip", ip,
			"reason", "callback_failed",
			"error", platform.ErrorString(err),
		)
		return nil, "", "", model.ErrUnauthorized("外部登录校验失败")
	}
	var domains []string
	authCfg := a.Cfg.AuthSnapshot()
	if providerName == "oidc" {
		domains = authCfg.OIDC.AllowedEmailDomains
	} else {
		domains = authCfg.OAuth2.AllowedEmailDomains
	}
	// The verifier may have been bound inside the provider only if it knew it; provider uses redirectURI helper below.
	_ = redirectURI
	u, err := a.resolveExternalIdentity(providerName, ident, domains)
	if err != nil {
		a.Log.ForComponent(componentAuth).Warn("外部身份映射失败",
			"event", "auth.login.failure",
			"provider", providerName,
			"ip", ip,
			"reason", "identity_rejected",
			"error", platform.ErrorString(err),
		)
		return nil, "", "", err
	}
	token, err := a.createSession(u, ip, userAgent)
	if err != nil {
		a.Log.ForComponent(componentAuth).Error("创建外部登录会话失败",
			"event", "auth.login.error",
			"provider", providerName,
			"userId", u.ID,
			"ip", ip,
			"error", platform.ErrorString(err),
		)
		return nil, "", "", err
	}
	a.auditExternalLogin(providerName, u, ident, ip)
	a.Log.ForComponent(componentAuth).Info("登录成功",
		"event", "auth.login.success",
		"provider", providerName,
		"userId", u.ID,
		"username", u.Username,
		"ip", ip,
	)
	return u, token, "", nil
}

// ExternalRedirectURI computes the callback URL for a provider.
func (a *AuthService) ExternalRedirectURI(providerName string) string {
	return a.redirectURI(providerName)
}

func (a *AuthService) redirectURI(providerName string) string {
	srv := a.Cfg.ServerSnapshot()
	base := srv.PublicURL
	if base == "" {
		base = fmt.Sprintf("http://%s:%d", srv.Host, srv.Port)
		if srv.Host == "0.0.0.0" || srv.Host == "" {
			base = fmt.Sprintf("http://localhost:%d", srv.Port)
		}
	}
	return strings.TrimRight(base, "/") + "/api/v1/auth/callback/" + providerName
}

// resolveExternalIdentity maps a verified external identity to the user for
// the new session. Existing linked local accounts (rows in auth_identity) keep
// working and retain their local role. Any other external identity gets a
// session-only, ephemeral user: no admin_user row and no auth_identity row is
// ever created. Ephemeral users are always untrusted regular users (role=user,
// trusted=false) and never receive admin/auditor privileges.
func (a *AuthService) resolveExternalIdentity(provider string, ident *model.AuthIdentity, allowedDomains []string) (*model.User, error) {
	if ident == nil || ident.Subject == "" {
		return nil, model.ErrUnauthorized("外部身份信息不完整")
	}
	existing, err := a.Store.GetIdentityBySubject(provider, ident.Subject)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		u, err := a.Store.GetUser(existing.UserID)
		if err != nil {
			return nil, err
		}
		if u == nil || !u.Enabled {
			return nil, model.ErrForbidden("账号已被禁用")
		}
		// Refresh identity attributes for linked local accounts.
		if existing.Email != ident.Email || existing.DisplayName != ident.DisplayName {
			existing.Email = ident.Email
			existing.DisplayName = ident.DisplayName
			if err := a.Store.UpdateIdentityAttributes(existing.ID, existing.Email, existing.DisplayName); err != nil && a.Log != nil {
				a.Log.ForComponent(componentAuth).Warn("更新外部身份属性失败", "identity", existing.ID, "error", platform.ErrorString(err))
			}
		}
		return u, nil
	}
	// Unlinked external identity: enforce the optional email-domain allowlist
	// (empty list means unrestricted), then build an ephemeral session user.
	if len(allowedDomains) > 0 {
		if ident.Email == "" || !emailDomainAllowed(ident.Email, allowedDomains) {
			return nil, model.ErrForbidden("该外部账号的邮箱域不在允许范围内，请联系管理员")
		}
	}
	return ephemeralExternalUser(provider, ident), nil
}

// ephemeralExternalUser builds the minimal in-memory identity carried by an
// external login session. The ID is deterministic per provider+subject so
// audit rows and session listings stay grouped without a local user row.
func ephemeralExternalUser(provider string, ident *model.AuthIdentity) *model.User {
	base := sanitizeUsername(ident.DisplayName)
	if base == "" {
		base = sanitizeUsername(strings.Split(ident.Email, "@")[0])
	}
	if base == "" {
		base = sanitizeUsername(ident.Subject)
	}
	if base == "" {
		base = "user"
	}
	display := strings.TrimSpace(ident.DisplayName)
	if display == "" {
		display = strings.TrimSpace(ident.Email)
	}
	if display == "" {
		display = base
	}
	sum := sha256.Sum256([]byte(provider + "\x00" + ident.Subject))
	return &model.User{
		ID:              "ext_" + provider + "_" + hex.EncodeToString(sum[:8]),
		Username:        provider + ":" + base,
		DisplayName:     display,
		Email:           ident.Email,
		Role:            model.RoleUser,
		Enabled:         true,
		Trusted:         false,
		External:        true,
		Provider:        provider,
		ExternalSubject: ident.Subject,
	}
}

// auditExternalLogin records a successful external login. Ephemeral actors are
// identified by provider-prefixed username plus provider/subject detail so the
// audit trail stays complete without a local user row.
func (a *AuthService) auditExternalLogin(provider string, u *model.User, ident *model.AuthIdentity, ip string) {
	if u == nil {
		return
	}
	if u.External {
		detail := "external provider=" + provider
		if ident != nil && ident.Subject != "" {
			detail += " subject=" + truncate(ident.Subject, 120)
		}
		writeAudit(a.Store, u.ID, u.Username, "auth.login", u.Username, "success", ip, detail)
		return
	}
	writeAudit(a.Store, u.ID, u.Username, "auth.login", provider+":"+u.Username, "success", ip, "linked_local_user")
}

func emailDomainAllowed(email string, domains []string) bool {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 {
		return false
	}
	domain := strings.ToLower(parts[1])
	for _, d := range domains {
		if strings.ToLower(strings.TrimSpace(d)) == domain {
			return true
		}
	}
	return false
}

func sanitizeUsername(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), ".-_")
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func (a *AuthService) createSession(u *model.User, ip, userAgent string) (string, error) {
	raw, err := platform.RandomToken(32)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	sess := &model.Session{
		IDHash:    platform.HashSessionID(raw),
		UserID:    u.ID,
		ExpiresAt: now.Add(a.SessionTTL()),
		CreatedAt: now,
		UserAgent: truncate(userAgent, 300),
		IP:        ip,
	}
	if u.External {
		sess.ExternalProvider = u.Provider
		sess.ExternalSubject = u.ExternalSubject
		sess.ExternalUsername = u.Username
		sess.ExternalDisplayName = u.DisplayName
		sess.ExternalEmail = u.Email
		sess.ExternalRole = model.RoleUser
	}
	if err := a.Store.CreateSession(sess); err != nil {
		return "", err
	}
	return raw, nil
}

// renewSessionIfNeeded slides the session expiry when less than half the TTL remains.
func (a *AuthService) renewSessionIfNeeded(hash string, sess *model.Session) {
	now := time.Now().UTC()
	ttl := a.SessionTTL()
	if sess.ExpiresAt.Sub(now) < ttl/2 {
		newExp := now.Add(ttl)
		if err := a.Store.TouchSession(hash, newExp); err == nil {
			sess.ExpiresAt = newExp
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}

// ValidateSession looks up a raw session token, returning the user if valid.
// It slides the session expiry when less than half the TTL remains.
func (a *AuthService) ValidateSession(raw string) (*model.User, *model.Session, error) {
	if raw == "" {
		return nil, nil, nil
	}
	hash := platform.HashSessionID(raw)
	sess, err := a.Store.GetSession(hash)
	if err != nil || sess == nil {
		return nil, nil, err
	}
	now := time.Now().UTC()
	if !sess.ExpiresAt.After(now) {
		_ = a.Store.DeleteSession(hash)
		return nil, nil, nil
	}
	if sess.ExternalProvider != "" {
		// Session-only external identity: rebuild the ephemeral user from the
		// session snapshot. Role is always clamped to regular untrusted user.
		u := &model.User{
			ID:              sess.UserID,
			Username:        sess.ExternalUsername,
			DisplayName:     sess.ExternalDisplayName,
			Email:           sess.ExternalEmail,
			Role:            model.RoleUser,
			Enabled:         true,
			Trusted:         false,
			External:        true,
			Provider:        sess.ExternalProvider,
			ExternalSubject: sess.ExternalSubject,
			CreatedAt:       sess.CreatedAt,
			UpdatedAt:       sess.CreatedAt,
		}
		a.renewSessionIfNeeded(hash, sess)
		return u, sess, nil
	}
	u, err := a.Store.GetUser(sess.UserID)
	if err != nil || u == nil || !u.Enabled {
		return nil, nil, err
	}
	a.renewSessionIfNeeded(hash, sess)
	return u, sess, nil
}

// Logout deletes a session by its raw token (idempotent).
func (a *AuthService) Logout(raw string) {
	if raw == "" {
		return
	}
	if err := a.Store.DeleteSession(platform.HashSessionID(raw)); err != nil && a.Log != nil {
		a.Log.ForComponent(componentAuth).Warn("登出时删除会话失败",
			"event", "auth.logout.error",
			"error", platform.ErrorString(err),
		)
	}
}

// ChangePassword verifies the current password and updates the hash.
func (a *AuthService) ChangePassword(userID, current, newPassword string) error {
	if err := a.ValidatePassword(newPassword); err != nil {
		a.Log.ForComponent(componentAuth).Warn("修改密码失败",
			"event", "auth.password_change.failure",
			"userId", userID,
			"reason", "policy_rejected",
		)
		return err
	}
	u, err := a.Store.GetUser(userID)
	if err != nil {
		return err
	}
	if u == nil {
		return model.ErrNotFound("用户不存在")
	}
	if u.PasswordHash != "" && !VerifyPassword(u.PasswordHash, current) {
		a.Log.ForComponent(componentAuth).Warn("修改密码失败：当前密码错误",
			"event", "auth.password_change.failure",
			"userId", userID,
			"username", u.Username,
			"reason", "invalid_current_password",
		)
		return model.ValidationField("currentPassword", "当前密码不正确")
	}
	if u.PasswordHash == "" && current != "" {
		return model.ValidationField("currentPassword", "当前密码不正确")
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := a.Store.UpdatePasswordHash(userID, hash); err != nil {
		a.Log.ForComponent(componentAuth).Error("修改密码失败：写入失败",
			"event", "auth.password_change.failure",
			"userId", userID,
			"username", u.Username,
			"reason", "store_error",
			"error", platform.ErrorString(err),
		)
		return err
	}
	// Invalidate other sessions except current is handled by caller if desired.
	a.Log.ForComponent(componentAuth).Info("密码已修改",
		"event", "auth.password_change.success",
		"userId", u.ID,
		"username", u.Username,
	)
	return nil
}

// CreateAdmin creates the initial (or additional) admin account.
func (a *AuthService) CreateAdmin(username, password, displayName, email string) (*model.User, error) {
	if err := ValidateUsername(username); err != nil {
		return nil, err
	}
	if err := a.ValidatePassword(password); err != nil {
		return nil, err
	}
	existing, err := a.Store.GetUserByUsername(username)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, model.ErrConflict("用户名已存在")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	if displayName == "" {
		displayName = username
	}
	u := &model.User{
		ID:           platform.NewID("usr"),
		Username:     username,
		PasswordHash: hash,
		DisplayName:  displayName,
		Email:        email,
		Role:         model.RoleAdmin,
		Enabled:      true,
		Trusted:      true,
	}
	if err := a.Store.CreateUser(u); err != nil {
		return nil, err
	}
	return u, nil
}

// ProviderInfo describes an available login provider for the login page.
func (a *AuthService) ProviderInfo() []map[string]any {
	out := []map[string]any{{"name": "local", "enabled": a.Cfg.LocalAuthEnabled(), "kind": "password", "ready": true, "state": "ready"}}
	snapshot := a.providerSnapshot()
	order := []string{"oidc", "oauth2", "ldap"}
	for _, name := range order {
		p, ok := snapshot[name]
		if !ok {
			continue
		}
		url := ""
		if p.Kind() != "ldap" {
			url = "/api/v1/auth/login/" + name
		}
		entry := map[string]any{"name": name, "enabled": p.Enabled(), "kind": p.Kind(), "loginUrl": url, "ready": p.Enabled(), "state": "ready"}
		if rep, ok := p.(providerStatusReporter); ok {
			entry["ready"] = rep.Ready()
			entry["state"] = rep.State()
			if msg := rep.InitError(); msg != "" {
				entry["error"] = msg
			}
		}
		out = append(out, entry)
	}
	return out
}

// ErrMarker helps tests detect wrapped errors; unused otherwise.
var errPlaceholder = errors.New("placeholder")

func hexHash(raw string) string {
	return hex.EncodeToString([]byte(raw))
}
