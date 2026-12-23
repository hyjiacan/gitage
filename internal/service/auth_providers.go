package service

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-ldap/ldap/v3"
	"golang.org/x/oauth2"

	"gitage/internal/model"
	"gitage/internal/platform"
)

// ---- OIDC ----

var (
	oidcDiscoveryTimeout = 10 * time.Second
	oidcRetryInterval    = 30 * time.Second
)

func providerErrorText(err error) string {
	if err == nil {
		return ""
	}
	msg := platform.RedactString(strings.TrimSpace(err.Error()))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}

// oidcProvider performs discovery lazily/in the background so runtime config
// updates never block on an unreachable IdP. Failures are exposed via status
// and retried automatically.
type oidcProvider struct {
	cfg    platform.OIDCConfig
	log    *platform.Logger
	ctx    context.Context
	cancel context.CancelFunc

	mu           sync.RWMutex
	provider     *oidc.Provider
	verifier     *oidc.IDTokenVerifier
	configured   bool
	ready        bool
	initializing bool
	initErr      error
	discoverWait chan struct{}

	stopOnce sync.Once
}

func newOIDCProvider(cfg platform.OIDCConfig, log *platform.Logger) *oidcProvider {
	ctx, cancel := context.WithCancel(context.Background())
	p := &oidcProvider{cfg: cfg, log: log, ctx: ctx, cancel: cancel}
	if strings.TrimSpace(cfg.IssuerURL) == "" || strings.TrimSpace(cfg.ClientID) == "" {
		p.initErr = errors.New("OIDC 配置不完整（需要 issuer_url 与 client_id）")
		return p
	}
	p.configured = true
	go p.initLoop()
	return p
}

func (p *oidcProvider) Stop() {
	p.stopOnce.Do(func() {
		if p.cancel != nil {
			p.cancel()
		}
	})
}

func (p *oidcProvider) initLoop() {
	for {
		if p.ctx.Err() != nil {
			return
		}
		err := p.discover()
		if p.ctx.Err() != nil {
			return
		}
		if err == nil {
			return
		}
		if p.log != nil {
			p.log.With("component", componentAuth).Warn("OIDC provider 初始化失败，将自动重试",
				"event", "auth.provider.init_failed",
				"provider", "oidc",
				"error", platform.ErrorString(err),
			)
		}
		timer := time.NewTimer(oidcRetryInterval)
		select {
		case <-p.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (p *oidcProvider) discover() error {
	if p.ctx.Err() != nil {
		return p.ctx.Err()
	}
	p.mu.Lock()
	if p.ready {
		p.mu.Unlock()
		return nil
	}
	if wait := p.discoverWait; wait != nil {
		// Another goroutine is already running discovery; coalesce onto it.
		p.mu.Unlock()
		select {
		case <-wait:
		case <-p.ctx.Done():
			return p.ctx.Err()
		}
		p.mu.RLock()
		ready := p.ready
		initErr := p.initErr
		p.mu.RUnlock()
		if ready {
			return nil
		}
		if initErr != nil {
			return initErr
		}
		return errors.New("oidc discovery incomplete")
	}
	wait := make(chan struct{})
	p.discoverWait = wait
	p.initializing = true
	p.mu.Unlock()

	ctx, cancel := context.WithTimeout(p.ctx, oidcDiscoveryTimeout)
	defer cancel()
	provider, err := oidc.NewProvider(ctx, p.cfg.IssuerURL)

	p.mu.Lock()
	p.initializing = false
	p.discoverWait = nil
	if err != nil {
		p.initErr = err
		p.ready = false
		close(wait)
		p.mu.Unlock()
		return err
	}
	p.provider = provider
	p.verifier = provider.Verifier(&oidc.Config{ClientID: p.cfg.ClientID})
	p.ready = true
	p.initErr = nil
	close(wait)
	p.mu.Unlock()
	if p.log != nil {
		p.log.Info("OIDC provider 初始化成功", "event", "auth.provider.ready", "provider", "oidc")
	}
	return nil
}

func (p *oidcProvider) ensureReady() error {
	p.mu.RLock()
	ready := p.ready
	configured := p.configured
	initErr := p.initErr
	p.mu.RUnlock()
	if ready {
		return nil
	}
	if !configured {
		if initErr != nil {
			return initErr
		}
		return errors.New("oidc provider not configured")
	}
	return p.discover()
}

func (p *oidcProvider) Name() string { return "oidc" }
func (p *oidcProvider) Kind() string { return "oidc" }
func (p *oidcProvider) Enabled() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if !p.configured {
		return false
	}
	if p.ready {
		return true
	}
	// Pending discovery counts as enabled so login/status surfaces it; once a
	// discovery attempt fails it is reported as unavailable until a retry succeeds.
	return p.initErr == nil
}
func (p *oidcProvider) Ready() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.ready
}
func (p *oidcProvider) InitError() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.initErr != nil {
		return providerErrorText(p.initErr)
	}
	return ""
}
func (p *oidcProvider) State() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.ready {
		return "ready"
	}
	if p.initErr != nil {
		return "error"
	}
	if p.configured {
		return "initializing"
	}
	return "error"
}

func (p *oidcProvider) oauthConfig(provider *oidc.Provider, redirectURI string) *oauth2.Config {
	scopes := p.cfg.Scopes
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email"}
	}
	return &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  redirectURI,
		Scopes:       scopes,
	}
}

func (p *oidcProvider) BeginLogin(ctx context.Context, state, nonce, verifier, redirectURI string) (string, error) {
	if err := p.ensureReady(); err != nil {
		return "", err
	}
	p.mu.RLock()
	provider := p.provider
	p.mu.RUnlock()
	if provider == nil {
		return "", errors.New("oidc provider not available")
	}
	cfg := p.oauthConfig(provider, redirectURI)
	return cfg.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), nil
}

func (p *oidcProvider) HandleCallback(ctx context.Context, code, nonce, verifier, redirectURI string) (*model.AuthIdentity, error) {
	if err := p.ensureReady(); err != nil {
		return nil, err
	}
	p.mu.RLock()
	provider := p.provider
	verifierObj := p.verifier
	p.mu.RUnlock()
	if provider == nil || verifierObj == nil {
		return nil, errors.New("oidc provider not available")
	}
	cfg := p.oauthConfig(provider, redirectURI)
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: 15 * time.Second})
	token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("oidc token exchange failed: %w", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return nil, errors.New("missing id_token")
	}
	idToken, err := verifierObj.Verify(ctx, rawIDToken)
	if err != nil {
		return nil, fmt.Errorf("id_token verification failed: %w", err)
	}
	if idToken.Nonce != nonce {
		return nil, errors.New("nonce mismatch")
	}
	var claims struct {
		Email             string `json:"email"`
		PreferredUsername string `json:"preferred_username"`
		Name              string `json:"name"`
		Sub               string `json:"sub"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return nil, err
	}
	display := claims.Name
	if display == "" {
		display = claims.PreferredUsername
	}
	if display == "" {
		display = claims.Email
	}
	return &model.AuthIdentity{
		Provider:    "oidc",
		Subject:     idToken.Subject,
		Email:       claims.Email,
		DisplayName: display,
	}, nil
}

func (p *oidcProvider) Authenticate(ctx context.Context, username, password string) (*model.AuthIdentity, error) {
	return nil, errors.New("not supported")
}

// ---- OAuth2 ----

type oauth2Provider struct {
	cfg     platform.OAuth2Config
	enabled bool
}

func newOAuth2Provider(c platform.OAuth2Config) *oauth2Provider {
	enabled := c.AuthURL != "" && c.TokenURL != "" && c.UserinfoURL != "" && c.ClientID != ""
	return &oauth2Provider{cfg: c, enabled: enabled}
}

func (p *oauth2Provider) Name() string  { return "oauth2" }
func (p *oauth2Provider) Kind() string  { return "oauth2" }
func (p *oauth2Provider) Enabled() bool { return p.enabled }
func (p *oauth2Provider) Ready() bool   { return p.enabled }
func (p *oauth2Provider) InitError() string {
	if p.enabled {
		return ""
	}
	return "OAuth2 配置不完整（需要 auth_url、token_url、userinfo_url 与 client_id）"
}
func (p *oauth2Provider) State() string {
	if p.enabled {
		return "ready"
	}
	return "error"
}

func (p *oauth2Provider) oauthConfig(redirectURI string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:  p.cfg.AuthURL,
			TokenURL: p.cfg.TokenURL,
		},
		RedirectURL: redirectURI,
		Scopes:      []string{"read:user", "user:email"},
	}
}

func (p *oauth2Provider) BeginLogin(ctx context.Context, state, nonce, verifier, redirectURI string) (string, error) {
	if !p.enabled {
		return "", errors.New("oauth2 provider not available")
	}
	cfg := p.oauthConfig(redirectURI)
	return cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier)), nil
}

func (p *oauth2Provider) HandleCallback(ctx context.Context, code, nonce, verifier, redirectURI string) (*model.AuthIdentity, error) {
	if !p.enabled {
		return nil, errors.New("oauth2 provider not available")
	}
	cfg := p.oauthConfig(redirectURI)
	httpClient := &http.Client{Timeout: 15 * time.Second}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, httpClient)
	token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("oauth2 token exchange failed: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.UserinfoURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("userinfo returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var info map[string]any
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, err
	}
	str := func(key, fallback string) string {
		if key == "" {
			key = fallback
		}
		if v, ok := info[key]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
			if f, ok := v.(float64); ok {
				return fmt.Sprintf("%.0f", f)
			}
		}
		return ""
	}
	username := str(p.cfg.UsernameField, "login")
	if username == "" {
		username = str("username", "username")
	}
	email := str(p.cfg.EmailField, "email")
	display := str(p.cfg.DisplayNameField, "name")
	subject := str("id", "id")
	if subject == "" {
		subject = str("sub", "sub")
	}
	if subject == "" {
		subject = username
	}
	if subject == "" {
		subject = email
	}
	if subject == "" {
		return nil, errors.New("cannot determine subject from userinfo")
	}
	if display == "" {
		display = username
	}
	if display == "" {
		display = email
	}
	return &model.AuthIdentity{Provider: "oauth2", Subject: subject, Email: email, DisplayName: display}, nil
}

func (p *oauth2Provider) Authenticate(ctx context.Context, username, password string) (*model.AuthIdentity, error) {
	return nil, errors.New("not supported")
}

// ---- LDAP ----

// validateLDAPUserFilter ensures the admin-configured user_filter has exactly
// one %s placeholder for the escaped username, instead of passing arbitrary
// format strings to fmt.Sprintf.
func validateLDAPUserFilter(filter string) error {
	filter = strings.TrimSpace(filter)
	if filter == "" {
		return model.ValidationField(settingLDAPUserFilter, "user_filter 不能为空")
	}
	if strings.Count(filter, "%s") != 1 || strings.Contains(strings.ReplaceAll(filter, "%s", ""), "%") {
		return model.ValidationField(settingLDAPUserFilter, "user_filter 必须包含且仅包含一个 %s 占位符")
	}
	return nil
}

func ldapUserFilterWithUsername(filter, username string) (string, error) {
	filter = strings.TrimSpace(filter)
	if err := validateLDAPUserFilter(filter); err != nil {
		return "", err
	}
	return strings.Replace(filter, "%s", ldap.EscapeFilter(username), 1), nil
}

type ldapProvider struct {
	cfg       platform.LDAPConfig
	enabled   bool
	filterErr error
}

func newLDAPProvider(c platform.LDAPConfig) *ldapProvider {
	// Both ldap:// (plaintext unless start_tls is enabled) and ldaps://
	// (TLS from the start) are supported.
	ok := c.URL != "" && c.BaseDN != "" && c.UserFilter != "" && isLDAPURL(c.URL)
	var filterErr error
	if ok {
		filterErr = validateLDAPUserFilter(c.UserFilter)
		if filterErr != nil {
			ok = false
		}
	}
	return &ldapProvider{cfg: c, enabled: ok, filterErr: filterErr}
}

func (p *ldapProvider) Name() string  { return "ldap" }
func (p *ldapProvider) Kind() string  { return "ldap" }
func (p *ldapProvider) Enabled() bool { return p.enabled }
func (p *ldapProvider) Ready() bool   { return p.enabled }
func (p *ldapProvider) InitError() string {
	if p.filterErr != nil {
		return model.AsAPIError(p.filterErr).Message
	}
	if p.enabled {
		return ""
	}
	return "LDAP 配置不完整（需要 ldap:// 或 ldaps:// 地址、base_dn、user_filter）"
}
func (p *ldapProvider) State() string {
	if p.enabled {
		return "ready"
	}
	return "error"
}

func (p *ldapProvider) BeginLogin(ctx context.Context, state, nonce, verifier, redirectURI string) (string, error) {
	return "", errors.New("not supported")
}

func (p *ldapProvider) HandleCallback(ctx context.Context, code, nonce, verifier, redirectURI string) (*model.AuthIdentity, error) {
	return nil, errors.New("not supported")
}

func (p *ldapProvider) Authenticate(ctx context.Context, username, password string) (*model.AuthIdentity, error) {
	if p.filterErr != nil {
		return nil, p.filterErr
	}
	if !p.enabled {
		return nil, errors.New("ldap provider not available")
	}
	if username == "" || password == "" {
		return nil, errors.New("empty credentials")
	}
	filter, err := ldapUserFilterWithUsername(p.cfg.UserFilter, username)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(p.cfg.URL)
	if err != nil {
		return nil, err
	}
	host := u.Hostname()
	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	conn, err := p.dial("ldap", u, tlsCfg)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if p.cfg.BindDN != "" {
		if err := conn.Bind(p.cfg.BindDN, p.cfg.BindPassword); err != nil {
			return nil, fmt.Errorf("ldap service bind failed: %w", err)
		}
	}
	attrs := []string{"dn", "cn", p.cfg.DisplayNameAttr, p.cfg.EmailAttr}
	if attrs[2] == "" {
		attrs[2] = "displayName"
	}
	if attrs[3] == "" {
		attrs[3] = "mail"
	}
	sr, err := conn.Search(ldap.NewSearchRequest(
		p.cfg.BaseDN,
		ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, 5, false,
		filter, attrs, nil,
	))
	if err != nil {
		return nil, fmt.Errorf("ldap search failed: %w", err)
	}
	if len(sr.Entries) != 1 {
		return nil, errors.New("ldap user not found or ambiguous")
	}
	entry := sr.Entries[0]
	userConn, err := p.dial("ldap user", u, tlsCfg)
	if err != nil {
		return nil, err
	}
	defer userConn.Close()
	if err := userConn.Bind(entry.DN, password); err != nil {
		return nil, errors.New("ldap bind failed")
	}
	display := entry.GetAttributeValue(attrs[2])
	if display == "" {
		display = entry.GetAttributeValue("cn")
	}
	email := entry.GetAttributeValue(attrs[3])
	return &model.AuthIdentity{Provider: "ldap", Subject: entry.DN, Email: email, DisplayName: display}, nil
}

// dial opens an LDAP connection according to the configured URL scheme and
// StartTLS option:
//   - ldaps://: TLS is negotiated by DialURL using tlsCfg (certificate verified).
//   - ldap:// with start_tls: connect in plaintext, then upgrade via StartTLS.
//   - ldap:// without start_tls: keep the plaintext connection as configured.
//
// No implicit downgrade or certificate-verification bypass happens here; the
// transport is entirely determined by the explicit configuration.
func (p *ldapProvider) dial(label string, u *url.URL, tlsCfg *tls.Config) (*ldap.Conn, error) {
	conn, err := ldap.DialURL(p.cfg.URL, ldap.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}), ldap.DialWithTLSConfig(tlsCfg))
	if err != nil {
		return nil, fmt.Errorf("%s connect failed: %w", label, err)
	}
	conn.SetTimeout(5 * time.Second)
	if u.Scheme == "ldap" && p.cfg.StartTLS {
		if err := conn.StartTLS(tlsCfg); err != nil {
			conn.Close()
			return nil, fmt.Errorf("%s starttls failed: %w", label, err)
		}
	}
	return conn, nil
}

// ensure strings import used
var _ = strings.TrimSpace
