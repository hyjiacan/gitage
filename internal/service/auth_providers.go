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
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-ldap/ldap/v3"
	"golang.org/x/oauth2"

	"gitage/internal/model"
	"gitage/internal/platform"
)

// ---- OIDC ----

type oidcProvider struct {
	cfg       platform.OIDCConfig
	provider  *oidc.Provider
	verifier  *oidc.IDTokenVerifier
	enabled   bool
	initError error
}

func newOIDCProvider(cfg *platform.Config, log *platform.Logger) *oidcProvider {
	p := &oidcProvider{cfg: cfg.Auth.OIDC}
	if p.cfg.IssuerURL == "" || p.cfg.ClientID == "" {
		return p
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(ctx, p.cfg.IssuerURL)
	if err != nil {
		p.initError = err
		if log != nil {
			log.Warn("OIDC provider 初始化失败，已禁用", "error", err)
		}
		return p
	}
	p.provider = provider
	p.verifier = provider.Verifier(&oidc.Config{ClientID: p.cfg.ClientID})
	p.enabled = true
	return p
}

func (p *oidcProvider) Name() string  { return "oidc" }
func (p *oidcProvider) Kind() string  { return "oidc" }
func (p *oidcProvider) Enabled() bool { return p.enabled }

func (p *oidcProvider) oauthConfig(redirectURI string) *oauth2.Config {
	scopes := p.cfg.Scopes
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email"}
	}
	return &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		Endpoint:     p.provider.Endpoint(),
		RedirectURL:  redirectURI,
		Scopes:       scopes,
	}
}

func (p *oidcProvider) BeginLogin(ctx context.Context, state, nonce, verifier, redirectURI string) (string, error) {
	if !p.enabled {
		return "", errors.New("oidc provider not available")
	}
	cfg := p.oauthConfig(redirectURI)
	return cfg.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), nil
}

func (p *oidcProvider) HandleCallback(ctx context.Context, code, nonce, verifier, redirectURI string) (*model.AuthIdentity, error) {
	if !p.enabled {
		return nil, errors.New("oidc provider not available")
	}
	cfg := p.oauthConfig(redirectURI)
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: 15 * time.Second})
	token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("oidc token exchange failed: %w", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return nil, errors.New("missing id_token")
	}
	idToken, err := p.verifier.Verify(ctx, rawIDToken)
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

func newOAuth2Provider(cfg *platform.Config) *oauth2Provider {
	c := cfg.Auth.OAuth2
	enabled := c.AuthURL != "" && c.TokenURL != "" && c.UserinfoURL != "" && c.ClientID != ""
	return &oauth2Provider{cfg: c, enabled: enabled}
}

func (p *oauth2Provider) Name() string  { return "oauth2" }
func (p *oauth2Provider) Kind() string  { return "oauth2" }
func (p *oauth2Provider) Enabled() bool { return p.enabled }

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

type ldapProvider struct {
	cfg     platform.LDAPConfig
	enabled bool
}

func newLDAPProvider(cfg *platform.Config) *ldapProvider {
	c := cfg.Auth.LDAP
	u, err := url.Parse(c.URL)
	ok := err == nil && c.URL != "" && c.BaseDN != "" && c.UserFilter != "" && (u.Scheme == "ldaps" || (u.Scheme == "ldap" && c.StartTLS))
	return &ldapProvider{cfg: c, enabled: ok}
}

func (p *ldapProvider) Name() string  { return "ldap" }
func (p *ldapProvider) Kind() string  { return "ldap" }
func (p *ldapProvider) Enabled() bool { return p.enabled }

func (p *ldapProvider) BeginLogin(ctx context.Context, state, nonce, verifier, redirectURI string) (string, error) {
	return "", errors.New("not supported")
}

func (p *ldapProvider) HandleCallback(ctx context.Context, code, nonce, verifier, redirectURI string) (*model.AuthIdentity, error) {
	return nil, errors.New("not supported")
}

func (p *ldapProvider) Authenticate(ctx context.Context, username, password string) (*model.AuthIdentity, error) {
	if !p.enabled {
		return nil, errors.New("ldap provider not available")
	}
	if username == "" || password == "" {
		return nil, errors.New("empty credentials")
	}
	u, err := url.Parse(p.cfg.URL)
	if err != nil {
		return nil, err
	}
	host := u.Hostname()
	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	conn, err := ldap.DialURL(p.cfg.URL, ldap.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}), ldap.DialWithTLSConfig(tlsCfg))
	if err != nil {
		return nil, fmt.Errorf("ldap connect failed: %w", err)
	}
	defer conn.Close()
	conn.SetTimeout(5 * time.Second)
	if u.Scheme == "ldap" {
		if !p.cfg.StartTLS {
			return nil, errors.New("ldap requires ldaps:// or start_tls")
		}
		if err := conn.StartTLS(tlsCfg); err != nil {
			return nil, fmt.Errorf("ldap starttls failed: %w", err)
		}
	}
	if p.cfg.BindDN != "" {
		if err := conn.Bind(p.cfg.BindDN, p.cfg.BindPassword); err != nil {
			return nil, fmt.Errorf("ldap service bind failed: %w", err)
		}
	}
	filter := fmt.Sprintf(p.cfg.UserFilter, ldap.EscapeFilter(username))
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
	userConn, err := ldap.DialURL(p.cfg.URL, ldap.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}), ldap.DialWithTLSConfig(tlsCfg))
	if err != nil {
		return nil, fmt.Errorf("ldap user connect failed: %w", err)
	}
	defer userConn.Close()
	userConn.SetTimeout(5 * time.Second)
	if u.Scheme == "ldap" {
		if err := userConn.StartTLS(tlsCfg); err != nil {
			return nil, fmt.Errorf("ldap user starttls failed: %w", err)
		}
	}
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

// ensure strings import used
var _ = strings.TrimSpace
