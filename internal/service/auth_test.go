package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"gitage/internal/model"
	"gitage/internal/store"
)

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("secret-password")
	if err != nil {
		t.Fatal(err)
	}
	if hash == "secret-password" || len(hash) < 40 {
		t.Fatalf("unexpected hash: %s", hash)
	}
	if !VerifyPassword(hash, "secret-password") {
		t.Fatal("valid password rejected")
	}
	if VerifyPassword(hash, "wrong-password") {
		t.Fatal("wrong password accepted")
	}
	if VerifyPassword("malformed", "x") {
		t.Fatal("malformed hash should fail")
	}
	hash2, _ := HashPassword("secret-password")
	if hash == hash2 {
		t.Fatal("hashes should be salted")
	}
	if err := ValidatePassword("short"); err == nil {
		t.Fatal("short password should be rejected")
	}
	if err := ValidatePassword("longenough"); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
	if err := ValidateUsername("a"); err == nil {
		t.Fatal("short username rejected")
	}
	if err := ValidateUsername("bad name"); err == nil {
		t.Fatal("username with space rejected")
	}
	if err := ValidateUsername("good.user-1"); err != nil {
		t.Fatalf("valid username rejected: %v", err)
	}
}

func TestEmailAndDisplayNameValidation(t *testing.T) {
	validEmails := []string{"", "user@example.com", "first.last+tag@sub.example.co", "  user@example.com  "}
	for _, email := range validEmails {
		if err := ValidateEmail(email); err != nil {
			t.Errorf("ValidateEmail(%q) = %v, want nil", email, err)
		}
	}
	invalidEmails := []string{
		"plain", "user@", "@example.com", "user@@example.com", "user @example.com",
		"user@example", "user@.com", "user@example..com", "user@-example.com",
		"user@example-.com", ".user@example.com", "user.@example.com", "a..b@example.com",
		"user@example.com\r\nBcc:x@example.com", strings.Repeat("a", 250) + "@example.com",
	}
	for _, email := range invalidEmails {
		err := ValidateEmail(email)
		if err == nil {
			t.Errorf("ValidateEmail(%q) = nil, want error", email)
			continue
		}
		ae := model.AsAPIError(err)
		if ae.HTTPStatus != 400 || ae.Code != model.CodeValidation || ae.Details["field"] != "email" {
			t.Errorf("ValidateEmail(%q) error envelope = %d %s %v", email, ae.HTTPStatus, ae.Code, ae.Details)
		}
	}
	if err := ValidateDisplayName(strings.Repeat("名", 100)); err != nil {
		t.Errorf("100-rune displayName rejected: %v", err)
	}
	if err := ValidateDisplayName(strings.Repeat("名", 101)); err == nil {
		t.Fatal("101-rune displayName should be rejected")
	} else if ae := model.AsAPIError(err); ae.HTTPStatus != 400 || ae.Code != model.CodeValidation || ae.Details["field"] != "displayName" {
		t.Errorf("displayName error envelope wrong: %v", ae)
	}
}

func TestLoginRateLimiter(t *testing.T) {
	l := NewLoginRateLimiter(2, time.Minute)
	key := "k"
	if !l.Allowed(key) {
		t.Fatal("first attempt should be allowed")
	}
	l.Fail(key)
	l.Fail(key)
	if l.Allowed(key) {
		t.Fatal("third attempt should be blocked")
	}
	l.Reset(key)
	if !l.Allowed(key) {
		t.Fatal("reset should allow again")
	}
}

func TestLoginLocalAndSessions(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())

	// No admin yet -> 503 ErrNoAdmin.
	if _, _, err := auth.LoginLocal(context.Background(), "admin", "admin12345", "1.1.1.1", "ua"); err != model.ErrNoAdmin {
		t.Fatalf("expected ErrNoAdmin, got %v", err)
	}
	admin, err := auth.CreateAdmin("admin", "admin12345", "", "")
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	if _, err := auth.CreateAdmin("admin", "admin12345", "", ""); err == nil {
		t.Fatal("duplicate admin should fail")
	}
	if !auth.HasAdmin() {
		t.Fatal("HasAdmin should be true")
	}

	u, token, err := auth.LoginLocal(context.Background(), "admin", "admin12345", "1.1.1.1", "test-agent")
	if err != nil || u == nil || u.ID != admin.ID || token == "" {
		t.Fatalf("login failed: %+v %q %v", u, token, err)
	}
	// Wrong password.
	if _, _, err := auth.LoginLocal(context.Background(), "admin", "wrong", "1.1.1.1", "ua"); err == nil {
		t.Fatal("wrong password should fail")
	}
	// Session validation.
	gotUser, sess, err := auth.ValidateSession(token)
	if err != nil || gotUser == nil || gotUser.ID != admin.ID || sess == nil {
		t.Fatalf("validate session: %+v %v", gotUser, err)
	}
	// Session is stored hashed, not raw.
	if raw, _ := st.GetSession(token); raw != nil {
		t.Fatal("raw token must not be stored as id_hash")
	}
	// Logout invalidates.
	auth.Logout(token)
	if u, _, _ := auth.ValidateSession(token); u != nil {
		t.Fatal("session should be invalid after logout")
	}
	auth.Logout(token) // idempotent

	// Disabled user cannot log in.
	admin.Enabled = false
	if err := st.UpdateUser(admin); err != nil {
		t.Fatal(err)
	}
	if _, _, err := auth.LoginLocal(context.Background(), "admin", "admin12345", "1.1.1.1", "ua"); err == nil {
		t.Fatal("disabled admin login should fail")
	}
	admin.Enabled = true
	_ = st.UpdateUser(admin)

	// Rate limit after configured failures.
	cfg.Security.LoginRateLimit = 3
	auth = NewAuthService(st, cfg, box, testLogger())
	for i := 0; i < 3; i++ {
		_, _, _ = auth.LoginLocal(context.Background(), "admin", "bad", "9.9.9.9", "ua")
	}
	if _, _, err := auth.LoginLocal(context.Background(), "admin", "admin12345", "9.9.9.9", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 429 {
		t.Fatalf("expected rate limit 429, got %v", err)
	}
	// Different IP not affected.
	if _, _, err := auth.LoginLocal(context.Background(), "admin", "admin12345", "8.8.8.8", "ua"); err != nil {
		t.Fatalf("other ip should still login: %v", err)
	}
}

func TestChangePassword(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")
	if err := auth.ChangePassword(admin.ID, "wrong", "newpassword1"); err == nil {
		t.Fatal("wrong current password should fail")
	}
	if err := auth.ChangePassword(admin.ID, "admin12345", "short"); err == nil {
		t.Fatal("short new password should fail")
	}
	if err := auth.ChangePassword(admin.ID, "admin12345", "newpassword1"); err != nil {
		t.Fatalf("change password: %v", err)
	}
	if _, _, err := auth.LoginLocal(context.Background(), "admin", "admin12345", "1.1.1.1", "ua"); err == nil {
		t.Fatal("old password should no longer work")
	}
	if _, _, err := auth.LoginLocal(context.Background(), "admin", "newpassword1", "1.1.1.1", "ua"); err != nil {
		t.Fatalf("new password login failed: %v", err)
	}
	// Non-existent user.
	if err := auth.ChangePassword("usr_missing", "x", "newpassword1"); err == nil || model.AsAPIError(err).HTTPStatus != 404 {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestExternalIdentityResolution(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")

	ident := &model.AuthIdentity{Provider: "oidc", Subject: "sub-123", Email: "user@corp.example", DisplayName: "External User"}
	// Empty allowed domains means unrestricted: ephemeral user, no local row.
	u, err := auth.resolveExternalIdentity("oidc", ident, nil)
	if err != nil || u == nil {
		t.Fatalf("resolve without domain restriction: %+v %v", u, err)
	}
	if !u.External || u.Provider != "oidc" || u.Role != model.RoleUser || u.Trusted || u.Email != "user@corp.example" {
		t.Fatalf("ephemeral user fields wrong: %+v", u)
	}
	if !strings.HasPrefix(u.Username, "oidc:") {
		t.Fatalf("ephemeral username should identify provider: %q", u.Username)
	}
	if u.ID == admin.ID || u.Username == admin.Username {
		t.Fatalf("external identity must not reuse local admin: %+v", u)
	}
	// Disallowed domain is rejected when an allowlist is configured.
	if _, err := auth.resolveExternalIdentity("oidc", ident, []string{"other.example"}); err == nil {
		t.Fatal("expected forbidden for disallowed domain")
	}
	// Allowed domain yields the same deterministic ephemeral identity.
	u2, err := auth.resolveExternalIdentity("oidc", &model.AuthIdentity{Provider: "oidc", Subject: "sub-123", Email: "user@corp.example", DisplayName: "Renamed"}, []string{"corp.example"})
	if err != nil || u2.ID != u.ID {
		t.Fatalf("stable external identity: %+v %v", u2, err)
	}
	// No local user or identity rows were provisioned.
	if n, err := st.CountUsers(); err != nil || n != 1 {
		t.Fatalf("external login must not create local users: count=%d err=%v", n, err)
	}
	if stored, err := st.GetIdentityBySubject("oidc", "sub-123"); err != nil || stored != nil {
		t.Fatalf("external login must not create auth_identity rows: %+v err=%v", stored, err)
	}
	// Never auto-link to an existing admin by email.
	identAdmin := &model.AuthIdentity{Provider: "oidc", Subject: "sub-admin", Email: "admin@example.com", DisplayName: "admin"}
	uAdmin, err := auth.resolveExternalIdentity("oidc", identAdmin, []string{"example.com"})
	if err != nil {
		t.Fatalf("resolve admin-email identity: %v", err)
	}
	if !uAdmin.External || uAdmin.ID == admin.ID || uAdmin.Username == "admin" || uAdmin.Role != model.RoleUser || uAdmin.Trusted {
		t.Fatalf("should not auto-link to existing admin: %+v", uAdmin)
	}
}

func TestExternalIdentityLinkedLocalAccountCompat(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	_, _ = auth.CreateAdmin("admin", "admin12345", "", "")
	local := &model.User{ID: "usr_linked", Username: "linkeduser", DisplayName: "Linked", Email: "old@corp.example", Role: model.RoleUser, Enabled: true, Trusted: true}
	if err := st.CreateUser(local); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateIdentity(&model.AuthIdentity{UserID: local.ID, Provider: "oidc", Subject: "sub-linked", Email: "old@corp.example", DisplayName: "Linked"}); err != nil {
		t.Fatal(err)
	}
	u, err := auth.resolveExternalIdentity("oidc", &model.AuthIdentity{Provider: "oidc", Subject: "sub-linked", Email: "new@corp.example", DisplayName: "Renamed"}, nil)
	if err != nil {
		t.Fatalf("linked identity: %v", err)
	}
	if u.External || u.ID != local.ID || u.Username != "linkeduser" || u.Role != model.RoleUser || !u.Trusted {
		t.Fatalf("linked identity should keep local account: %+v", u)
	}
	// Identity attributes still refresh for linked accounts.
	stored, err := st.GetIdentityBySubject("oidc", "sub-linked")
	if err != nil || stored == nil || stored.Email != "new@corp.example" || stored.DisplayName != "Renamed" {
		t.Fatalf("refreshed identity attributes not persisted: %+v err=%v", stored, err)
	}
	// Disabled linked account cannot login.
	local.Enabled = false
	_ = st.UpdateUser(local)
	if _, err := auth.resolveExternalIdentity("oidc", &model.AuthIdentity{Provider: "oidc", Subject: "sub-linked"}, nil); err == nil {
		t.Fatal("disabled linked user should be rejected")
	}
}

type stubExternalProvider struct {
	ident *model.AuthIdentity
}

func (p *stubExternalProvider) Name() string                   { return "oidc" }
func (p *stubExternalProvider) Kind() string                   { return "oidc" }
func (p *stubExternalProvider) Enabled() bool                  { return true }
func (p *stubExternalProvider) BeginLogin(ctx context.Context, state, nonce, verifier, redirectURI string) (string, error) {
	return "https://idp.example/auth", nil
}
func (p *stubExternalProvider) HandleCallback(ctx context.Context, code, nonce, verifier, redirectURI string) (*model.AuthIdentity, error) {
	return p.ident, nil
}
func (p *stubExternalProvider) Authenticate(ctx context.Context, username, password string) (*model.AuthIdentity, error) {
	return nil, model.ErrUnauthorized("not supported")
}

func TestFinishExternalCreatesSessionWithoutLocalUser(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")
	auth.Providers["oidc"] = &stubExternalProvider{ident: &model.AuthIdentity{
		Provider: "oidc", Subject: "ext-sub-42", Email: "alice@corp.example", DisplayName: "Alice External",
	}}
	auth.pending["st-1"] = pendingLogin{provider: "oidc", expires: time.Now().Add(5 * time.Minute)}

	u, token, _, err := auth.FinishExternal("oidc", "st-1", "code-1", "198.51.100.7", "test-agent")
	if err != nil {
		t.Fatalf("FinishExternal: %v", err)
	}
	if !u.External || u.Provider != "oidc" || u.Role != model.RoleUser || u.Trusted || u.DisplayName != "Alice External" {
		t.Fatalf("unexpected external user: %+v", u)
	}
	if token == "" {
		t.Fatal("expected session token")
	}
	// No local user or identity rows created.
	if n, _ := st.CountUsers(); n != 1 {
		t.Fatalf("expected only the admin user, got %d", n)
	}
	if stored, _ := st.GetIdentityBySubject("oidc", "ext-sub-42"); stored != nil {
		t.Fatalf("unexpected auth_identity row: %+v", stored)
	}
	// Session persists minimal identity info and validates without a local user.
	sess, err := st.GetSession(hashForTest(token))
	if err != nil || sess == nil {
		t.Fatalf("session missing: %+v err=%v", sess, err)
	}
	if sess.ExternalProvider != "oidc" || sess.ExternalSubject != "ext-sub-42" || sess.ExternalUsername != u.Username || sess.ExternalDisplayName != "Alice External" {
		t.Fatalf("session external fields wrong: %+v", sess)
	}
	vu, vsess, err := auth.ValidateSession(token)
	if err != nil || vu == nil || vsess == nil {
		t.Fatalf("ValidateSession: %+v %+v %v", vu, vsess, err)
	}
	if !vu.External || vu.ID != u.ID || vu.Username != u.Username || vu.Role != model.RoleUser || vu.Trusted {
		t.Fatalf("validated external user wrong: %+v", vu)
	}
	if vu.ID == admin.ID {
		t.Fatal("external user must not map to admin")
	}
	// Audit log records the external actor with provider + subject detail.
	logs, _, err := st.ListAuditLogs(store.AuditFilter{Action: "auth.login", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range logs {
		if l.ActorUserID == u.ID && l.ActorUsername == u.Username && l.Result == "success" && strings.Contains(l.Detail, "provider=oidc") && strings.Contains(l.Detail, "subject=ext-sub-42") {
			found = true
		}
	}
	if !found {
		t.Fatalf("external login audit missing: %+v", logs)
	}
}

func TestSessionSlidingRenewal(t *testing.T) {
	cfg := testConfig(t)
	cfg.Security.SessionTTLHours = 1
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	_, _ = auth.CreateAdmin("admin", "admin12345", "", "")
	_, token, err := auth.LoginLocal(context.Background(), "admin", "admin12345", "1.1.1.1", "ua")
	if err != nil {
		t.Fatal(err)
	}
	hash := hashForTest(token)
	sess, _ := st.GetSession(hash)
	origExpiry := sess.ExpiresAt
	// Force expiry near (< TTL/2 remains).
	newExp := time.Now().UTC().Add(10 * time.Minute)
	_ = st.TouchSession(hash, newExp)
	u, renewed, err := auth.ValidateSession(token)
	if err != nil || u == nil || renewed == nil {
		t.Fatalf("validate: %v", err)
	}
	if !renewed.ExpiresAt.After(newExp.Add(30*time.Minute)) || renewed.ExpiresAt.Equal(origExpiry) {
		t.Fatalf("session not slid: %v", renewed.ExpiresAt)
	}
}

func TestSetupInitialAdminAndRegistration(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())

	if !auth.SetupRequired() || auth.Initialized() || auth.HasAdmin() {
		t.Fatalf("fresh state wrong: setupRequired=%v initialized=%v hasAdmin=%v", auth.SetupRequired(), auth.Initialized(), auth.HasAdmin())
	}
	// Registration is rejected before the system is initialized.
	if _, _, err := auth.RegisterLocal("alice", "password1", "", "", "1.1.1.1", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Fatalf("register before setup should 403: %v", err)
	}
	// Setup input validation does not initialize the system.
	if _, _, err := auth.SetupInitialAdmin("a", "rootpass1", "", "", "127.0.0.1", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Errorf("short setup username should 400: %v", err)
	}
	if _, _, err := auth.SetupInitialAdmin("root", "short", "", "", "127.0.0.1", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Errorf("short setup password should 400: %v", err)
	}
	if _, _, err := auth.SetupInitialAdmin("root", "rootpass1", "", "not-an-email", "127.0.0.1", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Errorf("bad setup email should 400: %v", err)
	}
	if !auth.SetupRequired() {
		t.Fatal("failed setup validation must not initialize")
	}

	admin, token, err := auth.SetupInitialAdmin("root", "rootpass1", "Root", "root@example.com", "127.0.0.1", "ua")
	if err != nil || admin == nil || admin.Role != model.RoleAdmin || !admin.Enabled || admin.Email != "root@example.com" || token == "" {
		t.Fatalf("setup initial admin: %+v %q %v", admin, token, err)
	}
	if auth.SetupRequired() || !auth.Initialized() || !auth.HasAdmin() {
		t.Fatalf("initialized state wrong: setupRequired=%v initialized=%v hasAdmin=%v", auth.SetupRequired(), auth.Initialized(), auth.HasAdmin())
	}
	if u, sess, err := auth.ValidateSession(token); err != nil || u == nil || u.ID != admin.ID || sess == nil {
		t.Fatalf("setup session invalid: %+v %v", u, err)
	}

	// Once any user exists the setup endpoint is permanently closed.
	if _, _, err := auth.SetupInitialAdmin("root2", "rootpass2", "", "", "1.1.1.1", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Fatalf("second setup should 403: %v", err)
	}
	if n, _ := st.CountUsers(); n != 1 {
		t.Fatalf("users after rejected setup = %d, want 1", n)
	}

	// Self-registration is opt-in: disabled by default until enabled.
	trueVal := true
	falseVal := false
	if auth.RegistrationEnabled() {
		t.Fatal("self-registration should be disabled by default")
	}
	cfg.Auth.Local.RegistrationEnabled = &trueVal
	// Disable approval for the backward-compatible immediate-use registration flow.
	cfg.Auth.Local.RegistrationApproval = &falseVal
	// Self-registration works after setup and logs the user in as role=user.
	user, userToken, err := auth.RegisterLocal("alice", "alicepass1", "Alice", "alice@example.com", "2.2.2.2", "ua")
	if err != nil || user == nil || user.Role != model.RoleUser || !user.Enabled || user.DisplayName != "Alice" || userToken == "" {
		t.Fatalf("register: %+v %q %v", user, userToken, err)
	}
	if !user.SelfRegistered {
		t.Fatal("self-registered user should be flagged SelfRegistered")
	}
	if got, _, err := auth.ValidateSession(userToken); err != nil || got == nil || got.ID != user.ID {
		t.Fatalf("register session invalid: %+v %v", got, err)
	}
	if _, _, err := auth.RegisterLocal("alice", "alicepass2", "", "", "2.2.2.2", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("duplicate register should 409: %v", err)
	}
	if _, _, err := auth.RegisterLocal("bob", "short", "", "", "2.2.2.2", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Errorf("short register password should 400: %v", err)
	}
	if _, _, err := auth.RegisterLocal("bob", "bobpass12", "", "not-an-email", "2.2.2.2", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Errorf("bad register email should 400: %v", err)
	}

	// Registration disabled -> 403.
	cfg.Auth.Local.RegistrationEnabled = &falseVal
	if _, _, err := auth.RegisterLocal("bob", "bobpass12", "", "", "2.2.2.2", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Errorf("registration disabled should 403: %v", err)
	}
	cfg.Auth.Local.RegistrationEnabled = &trueVal
	// Local login disabled -> 403.
	cfg.Auth.Local.Enabled = &falseVal
	if _, _, err := auth.RegisterLocal("bob", "bobpass12", "", "", "2.2.2.2", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Errorf("local auth disabled should 403: %v", err)
	}
	cfg.Auth.Local.Enabled = &trueVal
	// Registration still works with local login disabled state restored.
	if _, _, err := auth.RegisterLocal("bob", "bobpass12", "", "bob@example.com", "2.2.2.2", "ua"); err != nil {
		t.Fatalf("register after re-enable: %v", err)
	}

	logs, _, _ := st.ListAuditLogs(store.AuditFilter{Page: 1, PageSize: 100})
	actions := map[string]bool{}
	for _, l := range logs {
		actions[l.Action] = true
	}
	if !actions["user.init_admin"] || !actions["auth.register"] {
		t.Errorf("audit actions missing: %+v", actions)
	}
}

func TestSetupInitialAdminConcurrent(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())

	const n = 6
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// Distinct loopback IPs avoid the per-IP setup rate limiter while still
			// exercising the concurrent last/initial-admin guard.
			ip := fmt.Sprintf("127.0.0.%d", i+1)
			_, _, err := auth.SetupInitialAdmin(fmt.Sprintf("root%d", i), "rootpass1", "", "", ip, "ua")
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	success, forbidden := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case model.AsAPIError(err).HTTPStatus == 403:
			forbidden++
		default:
			t.Errorf("unexpected setup error: %v", err)
		}
	}
	if success != 1 || forbidden != n-1 {
		t.Fatalf("concurrent setup results: success=%d forbidden=%d", success, forbidden)
	}
	if users, _ := st.CountUsers(); users != 1 {
		t.Errorf("users after concurrent setup = %d, want 1", users)
	}
	if admins, _ := st.CountAdmins(); admins != 1 {
		t.Errorf("admins after concurrent setup = %d, want 1", admins)
	}
}

func TestProviderInfo(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	info := auth.ProviderInfo()
	if len(info) != 1 || info[0]["name"] != "local" {
		t.Fatalf("unexpected provider info: %+v", info)
	}
	// LDAP disabled -> LoginLDAP not available (after admin exists).
	_, _ = auth.CreateAdmin("admin", "admin12345", "", "")
	if _, _, err := auth.LoginLDAP(context.Background(), "u", "p", "1.1.1.1", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 404 {
		t.Fatalf("expected 404 for disabled ldap, got %v", err)
	}
}

func TestRegisterRateLimit(t *testing.T) {
	cfg := testConfig(t)
	cfg.Auth.Local.RegistrationEnabled = boolPtr(true)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	if _, err := auth.CreateAdmin("admin", "admin12345", "", ""); err != nil {
		t.Fatal(err)
	}
	// The argon2-cost registration endpoint has a low per-IP limit (default 5).
	for i := 0; i < 5; i++ {
		// Validation failures still count as attempts to protect argon2 CPU/memory.
		_, _, err := auth.RegisterLocal(fmt.Sprintf("spam%d", i), "short", "", "", "203.0.113.9", "ua")
		if err == nil {
			t.Fatalf("attempt %d unexpectedly succeeded", i)
		}
		if status := model.AsAPIError(err).HTTPStatus; status != 400 {
			t.Fatalf("attempt %d status = %d, want 400: %v", i, status, err)
		}
	}
	if _, _, err := auth.RegisterLocal("validuser", "validpass1", "", "", "203.0.113.9", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 429 {
		t.Fatalf("6th register attempt should be rate limited (429), got %v", err)
	}
	// Another IP is unaffected.
	if _, _, err := auth.RegisterLocal("validuser", "validpass1", "", "", "203.0.113.10", "ua"); err != nil {
		t.Fatalf("other IP should still register: %v", err)
	}
}

func TestSetupRemoteRequiresTokenAndRateLimit(t *testing.T) {
	cfg := testConfig(t)
	cfg.Security.SetupToken = "configured-setup-token"
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	token := auth.SetupToken()
	if token != cfg.Security.SetupToken {
		t.Fatal("expected setup token from config")
	}
	remoteIP := "198.51.100.7"
	if _, _, err := auth.SetupInitialAdminWithToken("root", "rootpass1", "", "", remoteIP, "ua", ""); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Fatalf("remote setup without token should 403: %v", err)
	}
	if _, _, err := auth.SetupInitialAdminWithToken("root", "rootpass1", "", "", remoteIP, "ua", "wrong-token"); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Fatalf("remote setup with wrong token should 403: %v", err)
	}
	// 3 attempts above did not initialize the system.
	if !auth.SetupRequired() {
		t.Fatal("failed remote setup must not initialize")
	}
	// Correct token succeeds (and loopback is allowed without token in other tests).
	u, sess, err := auth.SetupInitialAdminWithToken("root", "rootpass1", "Root", "", remoteIP, "ua", token)
	if err != nil || u == nil || u.Role != model.RoleAdmin || sess == "" {
		t.Fatalf("remote setup with valid token failed: %+v %q %v", u, sess, err)
	}
	// Setup limiter caps attempts per IP.
	cfg2 := testConfig(t)
	cfg2.Security.SetupToken = "configured-setup-token"
	st2 := testStore(t, cfg2)
	auth2 := NewAuthService(st2, cfg2, box, testLogger())
	for i := 0; i < 5; i++ {
		_, _, _ = auth2.SetupInitialAdminWithToken("root", "short", "", "", "198.51.100.8", "ua", "nope")
	}
	if _, _, err := auth2.SetupInitialAdminWithToken("root", "rootpass1", "", "", "198.51.100.8", "ua", auth2.SetupToken()); err == nil || model.AsAPIError(err).HTTPStatus != 429 {
		t.Fatalf("setup rate limit should return 429, got %v", err)
	}
}

func TestSetupRemoteWithoutConfiguredTokenAllowed(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	if auth.SetupToken() != "" {
		t.Fatal("default setup token should be empty")
	}
	u, sess, err := auth.SetupInitialAdminWithToken("root", "rootpass1", "Root", "", "198.51.100.9", "ua", "")
	if err != nil || u == nil || u.Role != model.RoleAdmin || sess == "" {
		t.Fatalf("remote setup without configured token should succeed: %+v %q %v", u, sess, err)
	}
}

func TestExternalIdentityRefreshPersisted(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	_, _ = auth.CreateAdmin("admin", "admin12345", "", "")

	local := &model.User{ID: "usr_refresh", Username: "refreshuser", DisplayName: "Original", Email: "user@corp.example", Role: model.RoleUser, Enabled: true, Trusted: false}
	if err := st.CreateUser(local); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateIdentity(&model.AuthIdentity{UserID: local.ID, Provider: "oidc", Subject: "sub-refresh", Email: "user@corp.example", DisplayName: "Original"}); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.resolveExternalIdentity("oidc", &model.AuthIdentity{Provider: "oidc", Subject: "sub-refresh", Email: "new@corp.example", DisplayName: "Renamed"}, []string{"corp.example"}); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	stored, err := st.GetIdentityBySubject("oidc", "sub-refresh")
	if err != nil || stored == nil {
		t.Fatalf("load identity: %+v err=%v", stored, err)
	}
	if stored.Email != "new@corp.example" || stored.DisplayName != "Renamed" {
		t.Fatalf("refreshed identity attributes not persisted: %+v", stored)
	}
}
