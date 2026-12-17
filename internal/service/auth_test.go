package service

import (
	"context"
	"testing"
	"time"

	"gitage/internal/model"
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
	_, _ = auth.CreateAdmin("admin", "admin12345", "", "")

	ident := &model.AuthIdentity{Provider: "oidc", Subject: "sub-123", Email: "user@corp.example", DisplayName: "External User"}
	// Empty allowed domains -> no auto-provision.
	if _, err := auth.resolveExternalIdentity("oidc", ident, nil); err == nil {
		t.Fatal("expected forbidden without allowed domains")
	}
	// Disallowed domain.
	if _, err := auth.resolveExternalIdentity("oidc", ident, []string{"other.example"}); err == nil {
		t.Fatal("expected forbidden for disallowed domain")
	}
	// Allowed domain -> auto provision as normal user.
	u, err := auth.resolveExternalIdentity("oidc", ident, []string{"corp.example"})
	if err != nil || u == nil || u.Role != model.RoleUser || u.Email != "user@corp.example" {
		t.Fatalf("auto provision: %+v %v", u, err)
	}
	// Second login reuses same user.
	u2, err := auth.resolveExternalIdentity("oidc", &model.AuthIdentity{Provider: "oidc", Subject: "sub-123", Email: "user@corp.example", DisplayName: "Renamed"}, []string{"corp.example"})
	if err != nil || u2.ID != u.ID {
		t.Fatalf("reuse identity: %+v %v", u2, err)
	}
	// Never auto-link to existing admin by email.
	identAdmin := &model.AuthIdentity{Provider: "oidc", Subject: "sub-admin", Email: "admin@example.com", DisplayName: "admin"}
	uAdmin, err := auth.resolveExternalIdentity("oidc", identAdmin, []string{"example.com"})
	if err != nil {
		t.Fatalf("provision admin-email user: %v", err)
	}
	if uAdmin.Username == "admin" || uAdmin.Role != model.RoleUser {
		t.Fatalf("should not auto-link to existing admin: %+v", uAdmin)
	}
	// Disabled user with existing identity cannot login.
	u.Enabled = false
	_ = st.UpdateUser(u)
	if _, err := auth.resolveExternalIdentity("oidc", &model.AuthIdentity{Provider: "oidc", Subject: "sub-123"}, []string{"corp.example"}); err == nil {
		t.Fatal("disabled external user should be rejected")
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
