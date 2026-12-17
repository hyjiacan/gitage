package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

// Audit helper.

func writeAudit(st *store.Store, actorID, actorName, action, target, result, ip, detail string) {
	_ = st.AppendAudit(&model.AuditLog{
		ActorUserID:   actorID,
		ActorUsername: actorName,
		Action:        action,
		Target:        target,
		Result:        result,
		IP:            ip,
		Detail:        detail,
	})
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

// ValidatePassword enforces minimum password strength.
func ValidatePassword(password string) error {
	if len(password) < 8 {
		return model.ValidationField("password", "密码长度至少 8 位")
	}
	if len(password) > 256 {
		return model.ValidationField("password", "密码过长")
	}
	return nil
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

func (l *LoginRateLimiter) Allowed(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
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

// AuthService owns authentication, sessions, and authorization helpers.
type AuthService struct {
	Store     *store.Store
	Cfg       *platform.Config
	Box       *platform.SecretBox
	Log       *platform.Logger
	Limiter   *LoginRateLimiter
	Providers map[string]ExternalProvider
	pendingMu sync.Mutex
	pending   map[string]pendingLogin
}

// NewAuthService wires local auth and any configured external providers.
func NewAuthService(st *store.Store, cfg *platform.Config, box *platform.SecretBox, log *platform.Logger) *AuthService {
	a := &AuthService{
		Store:     st,
		Cfg:       cfg,
		Box:       box,
		Log:       log,
		Limiter:   NewLoginRateLimiter(cfg.Security.LoginRateLimit, 5*time.Minute),
		Providers: map[string]ExternalProvider{},
		pending:   map[string]pendingLogin{},
	}
	if cfg.Auth.OIDC.Enabled {
		p := newOIDCProvider(cfg, log)
		if p.Enabled() {
			a.Providers["oidc"] = p
		}
	}
	if cfg.Auth.OAuth2.Enabled {
		p := newOAuth2Provider(cfg)
		if p.Enabled() {
			a.Providers["oauth2"] = p
		}
	}
	if cfg.Auth.LDAP.Enabled {
		p := newLDAPProvider(cfg)
		if p.Enabled() {
			a.Providers["ldap"] = p
		}
	}
	return a
}

// SessionTTL returns the configured session lifetime.
func (a *AuthService) SessionTTL() time.Duration {
	return time.Duration(a.Cfg.Security.SessionTTLHours) * time.Hour
}

// HasAdmin reports whether at least one enabled admin exists.
func (a *AuthService) HasAdmin() bool {
	n, err := a.Store.CountEnabledAdmins()
	return err == nil && n > 0
}

// LoginLocal authenticates a local username/password and creates a session.
func (a *AuthService) LoginLocal(ctx context.Context, username, password, ip, userAgent string) (*model.User, string, error) {
	if !a.Cfg.LocalAuthEnabled() {
		return nil, "", model.ErrForbidden("本地登录已禁用")
	}
	if !a.HasAdmin() {
		return nil, "", model.ErrNoAdmin
	}
	key := "local|" + ip + "|" + strings.ToLower(strings.TrimSpace(username))
	if !a.Limiter.Allowed(key) {
		return nil, "", model.NewError(429, model.CodeRateLimited, "登录尝试过于频繁，请稍后再试")
	}
	u, err := a.Store.GetUserByUsername(strings.TrimSpace(username))
	if err != nil {
		return nil, "", err
	}
	if u == nil || !u.Enabled || u.PasswordHash == "" || !VerifyPassword(u.PasswordHash, password) {
		a.Limiter.Fail(key)
		au, an := actorOf(u)
		writeAudit(a.Store, au, an, "auth.login", username, "failure", ip, "invalid credentials")
		return nil, "", model.ErrUnauthorized("用户名或密码错误")
	}
	a.Limiter.Reset(key)
	token, err := a.createSession(u, ip, userAgent)
	if err != nil {
		return nil, "", err
	}
	writeAudit(a.Store, u.ID, u.Username, "auth.login", u.Username, "success", ip, "")
	return u, token, nil
}

// LoginLDAP authenticates against the LDAP provider if enabled.
func (a *AuthService) LoginLDAP(ctx context.Context, username, password, ip, userAgent string) (*model.User, string, error) {
	if !a.HasAdmin() {
		return nil, "", model.ErrNoAdmin
	}
	p, ok := a.Providers["ldap"]
	if !ok {
		return nil, "", model.ErrNotFound("LDAP 登录未启用")
	}
	key := "ldap|" + ip + "|" + strings.ToLower(strings.TrimSpace(username))
	if !a.Limiter.Allowed(key) {
		return nil, "", model.NewError(429, model.CodeRateLimited, "登录尝试过于频繁，请稍后再试")
	}
	ident, err := p.Authenticate(ctx, username, password)
	if err != nil {
		a.Limiter.Fail(key)
		writeAudit(a.Store, "", "", "auth.login", "ldap:"+username, "failure", ip, "")
		return nil, "", model.ErrUnauthorized("用户名或密码错误")
	}
	a.Limiter.Reset(key)
	u, err := a.resolveExternalIdentity("ldap", ident, a.Cfg.Auth.LDAP.AllowedEmailDomains)
	if err != nil {
		return nil, "", err
	}
	token, err := a.createSession(u, ip, userAgent)
	if err != nil {
		return nil, "", err
	}
	writeAudit(a.Store, u.ID, u.Username, "auth.login", "ldap:"+u.Username, "success", ip, "")
	return u, token, nil
}

// BeginExternal starts an OIDC/OAuth2 login flow and returns the provider redirect URL and state.
func (a *AuthService) BeginExternal(providerName, redirectURI string) (authURL, state string, err error) {
	p, ok := a.Providers[providerName]
	if !ok || p.Kind() == "ldap" {
		return "", "", model.ErrNotFound("登录方式不存在或未启用")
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
		return "", "", err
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
	p, ok := a.Providers[providerName]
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
		return nil, "", "", model.ErrForbidden("登录状态无效或已过期，请重新登录")
	}
	redirectURI := a.redirectURI(providerName)
	ident, err := p.HandleCallback(context.Background(), code, pending.nonce, pending.verifier, redirectURI)
	if err != nil {
		writeAudit(a.Store, "", "", "auth.login", providerName+":callback", "failure", ip, "")
		return nil, "", "", model.ErrUnauthorized("外部登录校验失败")
	}
	var domains []string
	if providerName == "oidc" {
		domains = a.Cfg.Auth.OIDC.AllowedEmailDomains
	} else {
		domains = a.Cfg.Auth.OAuth2.AllowedEmailDomains
	}
	// The verifier may have been bound inside the provider only if it knew it; provider uses redirectURI helper below.
	_ = redirectURI
	u, err := a.resolveExternalIdentity(providerName, ident, domains)
	if err != nil {
		return nil, "", "", err
	}
	token, err := a.createSession(u, ip, userAgent)
	if err != nil {
		return nil, "", "", err
	}
	writeAudit(a.Store, u.ID, u.Username, "auth.login", providerName+":"+u.Username, "success", ip, "")
	return u, token, "", nil
}

// ExternalRedirectURI computes the callback URL for a provider.
func (a *AuthService) ExternalRedirectURI(providerName string) string {
	return a.redirectURI(providerName)
}

func (a *AuthService) redirectURI(providerName string) string {
	base := a.Cfg.Server.PublicURL
	if base == "" {
		base = fmt.Sprintf("http://%s:%d", a.Cfg.Server.Host, a.Cfg.Server.Port)
		if a.Cfg.Server.Host == "0.0.0.0" || a.Cfg.Server.Host == "" {
			base = fmt.Sprintf("http://localhost:%d", a.Cfg.Server.Port)
		}
	}
	return strings.TrimRight(base, "/") + "/api/v1/auth/callback/" + providerName
}

// resolveExternalIdentity maps an external identity to a local user according to AD-7 rules.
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
		// Refresh identity attributes.
		if existing.Email != ident.Email || existing.DisplayName != ident.DisplayName {
			existing.Email = ident.Email
			existing.DisplayName = ident.DisplayName
		}
		return u, nil
	}
	// New identity: only auto-provision when email domain is allowed. Never auto-link to existing accounts.
	if len(allowedDomains) == 0 || ident.Email == "" || !emailDomainAllowed(ident.Email, allowedDomains) {
		return nil, model.ErrForbidden("该外部账号未绑定本地用户，请联系管理员")
	}
	// Generate a unique username.
	base := sanitizeUsername(ident.DisplayName)
	if base == "" {
		base = sanitizeUsername(strings.Split(ident.Email, "@")[0])
	}
	if base == "" {
		base = provider + "user"
	}
	username := base
	for i := 1; i < 100; i++ {
		ex, err := a.Store.GetUserByUsername(username)
		if err != nil {
			return nil, err
		}
		if ex == nil {
			break
		}
		username = fmt.Sprintf("%s_%d", base, i)
	}
	u := &model.User{
		ID:          platform.NewID("usr"),
		Username:    username,
		DisplayName: ident.DisplayName,
		Email:       ident.Email,
		Role:        model.RoleUser,
		Enabled:     true,
	}
	if err := a.Store.CreateUser(u); err != nil {
		return nil, err
	}
	ident.UserID = u.ID
	ident.Provider = provider
	if err := a.Store.CreateIdentity(ident); err != nil {
		return nil, err
	}
	return u, nil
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
	if err := a.Store.CreateSession(sess); err != nil {
		return "", err
	}
	return raw, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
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
	u, err := a.Store.GetUser(sess.UserID)
	if err != nil || u == nil || !u.Enabled {
		return nil, nil, err
	}
	ttl := a.SessionTTL()
	if sess.ExpiresAt.Sub(now) < ttl/2 {
		newExp := now.Add(ttl)
		if err := a.Store.TouchSession(hash, newExp); err == nil {
			sess.ExpiresAt = newExp
		}
	}
	return u, sess, nil
}

// Logout deletes a session by its raw token (idempotent).
func (a *AuthService) Logout(raw string) {
	if raw == "" {
		return
	}
	_ = a.Store.DeleteSession(platform.HashSessionID(raw))
}

// ChangePassword verifies the current password and updates the hash.
func (a *AuthService) ChangePassword(userID, current, newPassword string) error {
	if err := ValidatePassword(newPassword); err != nil {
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
		return err
	}
	// Invalidate other sessions except current is handled by caller if desired.
	return nil
}

// CreateAdmin creates the initial (or additional) admin account.
func (a *AuthService) CreateAdmin(username, password, displayName, email string) (*model.User, error) {
	if err := ValidateUsername(username); err != nil {
		return nil, err
	}
	if err := ValidatePassword(password); err != nil {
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
	}
	if err := a.Store.CreateUser(u); err != nil {
		return nil, err
	}
	return u, nil
}

// ProviderInfo describes an available login provider for the login page.
func (a *AuthService) ProviderInfo() []map[string]any {
	out := []map[string]any{{"name": "local", "enabled": a.Cfg.LocalAuthEnabled(), "kind": "password"}}
	order := []string{"oidc", "oauth2", "ldap"}
	for _, name := range order {
		p, ok := a.Providers[name]
		if !ok {
			continue
		}
		url := ""
		if p.Kind() != "ldap" {
			url = "/api/v1/auth/login/" + name
		}
		out = append(out, map[string]any{"name": name, "enabled": p.Enabled(), "kind": p.Kind(), "loginUrl": url})
	}
	return out
}

// ErrMarker helps tests detect wrapped errors; unused otherwise.
var errPlaceholder = errors.New("placeholder")

func hexHash(raw string) string {
	return hex.EncodeToString([]byte(raw))
}
