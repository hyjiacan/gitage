package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"gitage/internal/model"
	"gitage/internal/store"
)

func TestAdminUserManagement(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "Admin", "admin@example.com")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), nil, nil)
	_ = content
	adm := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")

	// Create user validation.
	if _, err := adm.CreateUser(admin, "1.1.1.1", UserInput{Username: "u", Password: "password1"}); err == nil {
		t.Error("short username should fail")
	}
	if _, err := adm.CreateUser(admin, "1.1.1.1", UserInput{Username: "user1", Password: "short"}); err == nil {
		t.Error("short password should fail")
	}
	u, err := adm.CreateUser(admin, "1.1.1.1", UserInput{Username: "user1", Password: "password1", DisplayName: "User One", Email: "u1@example.com"})
	if err != nil || u.Role != model.RoleUser || !u.Enabled || u.DisplayName != "User One" {
		t.Fatalf("create user: %+v %v", u, err)
	}
	if _, err := adm.CreateUser(admin, "1.1.1.1", UserInput{Username: "user1", Password: "password1"}); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("duplicate user should 409: %v", err)
	}
	// Login as user and create session.
	_, token, err := auth.LoginLocal(context.Background(), "user1", "password1", "1.1.1.1", "ua")
	if err != nil {
		t.Fatalf("user login: %v", err)
	}
	// Update user fields.
	newName := "User Renamed"
	newEmail := "renamed@example.com"
	updated, err := adm.UpdateUser(admin, "1.1.1.1", u.ID, UserUpdateInput{DisplayName: &newName, Email: &newEmail})
	if err != nil || updated.DisplayName != "User Renamed" || updated.Email != "renamed@example.com" {
		t.Fatalf("update user: %+v %v", updated, err)
	}
	// Promote to admin then attempt self-disable / self-demote safeguards.
	adminRole := model.RoleAdmin
	if _, err := adm.UpdateUser(admin, "1.1.1.1", u.ID, UserUpdateInput{Role: &adminRole}); err != nil {
		t.Fatalf("promote: %v", err)
	}
	// Now two admins; demote user1 back is allowed.
	userRole := model.RoleUser
	if _, err := adm.UpdateUser(admin, "1.1.1.1", u.ID, UserUpdateInput{Role: &userRole}); err != nil {
		t.Fatalf("demote: %v", err)
	}
	// Cannot demote/disable self.
	if _, err := adm.UpdateUser(admin, "1.1.1.1", admin.ID, UserUpdateInput{Role: &userRole}); err == nil {
		t.Error("self demotion should fail")
	}
	falseVal := false
	if _, err := adm.UpdateUser(admin, "1.1.1.1", admin.ID, UserUpdateInput{Enabled: &falseVal}); err == nil {
		t.Error("self disable should fail")
	}
	// Toggle user: disable invalidates sessions.
	if _, err := adm.ToggleUser(admin, "1.1.1.1", u.ID); err != nil {
		t.Fatalf("disable user: %v", err)
	}
	if got, _, _ := auth.ValidateSession(token); got != nil {
		t.Error("disabled user session should be invalidated")
	}
	if _, err := adm.ToggleUser(admin, "1.1.1.1", u.ID); err != nil {
		t.Fatalf("enable user: %v", err)
	}
	// Reset password invalidates sessions and allows login with new password.
	_, token2, err := auth.LoginLocal(context.Background(), "user1", "password1", "1.1.1.1", "ua")
	if err != nil {
		t.Fatalf("relogin: %v", err)
	}
	if err := adm.ResetPassword(admin, "1.1.1.1", u.ID, "short"); err == nil {
		t.Error("short reset password should fail")
	}
	if err := adm.ResetPassword(admin, "1.1.1.1", u.ID, "newpassword2"); err != nil {
		t.Fatalf("reset password: %v", err)
	}
	if got, _, _ := auth.ValidateSession(token2); got != nil {
		t.Error("reset password should invalidate sessions")
	}
	if _, _, err := auth.LoginLocal(context.Background(), "user1", "newpassword2", "1.1.1.1", "ua"); err != nil {
		t.Fatalf("login with reset password: %v", err)
	}
	// Delete safeguards: cannot delete self.
	if err := adm.DeleteUser(admin, "1.1.1.1", admin.ID); err == nil {
		t.Error("self delete should fail")
	}
	// Last admin cannot be disabled/deleted by another admin? Create second admin, delete admin? Simpler: deleting normal user works.
	if err := adm.DeleteUser(admin, "1.1.1.1", u.ID); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	if got, _ := st.GetUser(u.ID); got != nil {
		t.Error("user not deleted")
	}
	// List users.
	users, total, err := adm.ListUsers("admin", 1, 10)
	if err != nil || total != 1 || len(users) != 1 {
		t.Fatalf("list users: %+v total=%d err=%v", users, total, err)
	}
	// Audit log was written.
	logs, total, _ := st.ListAuditLogs(store.AuditFilter{Page: 1, PageSize: 50})
	if total == 0 || len(logs) == 0 {
		t.Error("expected audit logs")
	}
}

func TestAdminConfigAndHealth(t *testing.T) {
	cfg := testConfig(t)
	cfg.Auth.OIDC.Enabled = true
	cfg.Auth.OIDC.IssuerURL = "https://issuer.example"
	cfg.Auth.OIDC.ClientID = "client-id"
	cfg.Auth.OIDC.ClientSecret = "super-oidc-secret"
	cfg.Auth.LDAP.BindPassword = "ldap-bind-secret"
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), store.NewCache(64), nil)
	adm := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "1.2.3")

	view := adm.ConfigView()
	data, _ := json.Marshal(view)
	s := string(data)
	for _, secret := range []string{"super-oidc-secret", "ldap-bind-secret", cfg.Security.MasterKey} {
		if strings.Contains(s, secret) {
			t.Errorf("secret leaked in config view: %s", secret)
		}
	}
	if !strings.Contains(s, `"masterKeyConfigured":true`) {
		t.Errorf("master key status missing: %s", s)
	}
	if !strings.Contains(s, `"clientSecret":"***"`) {
		t.Errorf("auth secret mask missing: %s", s)
	}

	// Runtime config update.
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{"site.name": "New Name", "site.description": "New Desc"}); err != nil {
		t.Fatalf("update runtime config: %v", err)
	}
	if cfg.Site.Name != "New Name" || cfg.Site.Description != "New Desc" {
		t.Errorf("runtime config not applied: %+v", cfg.Site)
	}
	if v, ok, _ := st.GetSetting("site.name"); !ok || v != "New Name" {
		t.Errorf("setting not persisted: %q %v", v, ok)
	}
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{"server.port": 1234}); err == nil {
		t.Error("non-editable key should fail")
	}
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{"site.name": ""}); err == nil {
		t.Error("empty site name should fail")
	}
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{"preview.kkfileview_url": "ftp://kk"}); err == nil {
		t.Error("invalid kkfileview url should fail")
	}
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{"preview.kkfileview_url": "http://kk.local:8012/"}); err != nil {
		t.Fatalf("set kkfileview: %v", err)
	}
	if cfg.Preview.KKFileViewURL != "http://kk.local:8012" {
		t.Errorf("kk url not normalized: %q", cfg.Preview.KKFileViewURL)
	}

	// Health.
	h := adm.Health()
	if h["status"] != "ok" {
		t.Errorf("health status: %+v", h)
	}
	db := h["database"].(map[string]any)
	if db["ok"] != true {
		t.Errorf("db health: %+v", db)
	}

	// Rebuild caches.
	res, err := adm.RebuildCaches(context.Background(), admin, "1.1.1.1")
	if err != nil || res["ok"] != true {
		t.Fatalf("rebuild: %+v %v", res, err)
	}
}

func TestLoadRuntimeOverrides(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	_ = st.SetSetting("site.name", "Override Name")
	_ = st.SetSetting("preview.kkfileview_url", "http://kk2.local")
	LoadRuntimeOverrides(st, cfg)
	if cfg.Site.Name != "Override Name" || cfg.Preview.KKFileViewURL != "http://kk2.local" {
		t.Errorf("overrides not applied: %+v", cfg.Site)
	}
}

func TestPlatformCredentialAndBindingService(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	actor := createTestAdmin(t, st, cfg)
	// create second normal user for ownership tests
	other := &model.User{ID: "usr_other", Username: "other", Role: model.RoleUser, Enabled: true}
	if err := st.CreateUser(other); err != nil {
		t.Fatal(err)
	}
	ps := NewPlatformService(st, cfg, box, testLogger())

	// Validation failures.
	if _, err := ps.CreateCredential(actor, "1.1.1.1", CredentialInput{Platform: "svn", BaseURL: "https://x", Name: "n", Secret: "s"}); err == nil {
		t.Error("invalid platform should fail")
	}
	if _, err := ps.CreateCredential(actor, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://x", Name: "n"}); err == nil {
		t.Error("missing secret should fail")
	}
	if _, err := ps.CreateCredential(actor, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://x", Name: "n", Secret: "s", AuthType: "basic"}); err == nil {
		t.Error("basic without username should fail")
	}

	// Fake platform server implementing hook endpoints + user + config file.
	var mu sync.Mutex
	hookID := "1"
	hookURLStored := ""
	hookSecretStored := ""
	hookCreates := 0
	hookUpdates := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/api/v1/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "alice"})
		case r.Method == "GET" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			if hookURLStored == "" {
				_ = json.NewEncoder(w).Encode([]any{})
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": hookID, "config": map[string]any{"url": hookURLStored}}})
		case r.Method == "POST" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			cfgMap := body["config"].(map[string]any)
			hookURLStored = cfgMap["url"].(string)
			hookSecretStored = cfgMap["secret"].(string)
			hookCreates++
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1})
		case r.Method == "PATCH" && r.URL.Path == "/api/v1/repos/o/r/hooks/1":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			cfgMap := body["config"].(map[string]any)
			hookURLStored = cfgMap["url"].(string)
			hookSecretStored = cfgMap["secret"].(string)
			hookUpdates++
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1})
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/v1/repos/o/r/hooks/"):
			hookURLStored = ""
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	cred, err := ps.CreateCredential(actor, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: srv.URL, AuthType: "token", Name: "fake", Secret: "pat-secret-1234"})
	if err != nil {
		t.Fatalf("create credential: %v", err)
	}
	if !strings.HasPrefix(cred.SecretMasked, "••••") || cred.SecretLast4 != "1234" || strings.Contains(cred.SecretMasked, "pat-secret") {
		t.Errorf("credential masking wrong: %+v", cred)
	}
	// DB holds encrypted envelope, not plaintext.
	stored, _ := st.GetCredential(cred.ID)
	if !strings.HasPrefix(stored.SecretEnc, "v1:") || strings.Contains(stored.SecretEnc, "pat-secret-1234") {
		t.Errorf("credential not encrypted at rest: %s", stored.SecretEnc)
	}
	// Test connection.
	res, err := ps.TestCredential(actor, "1.1.1.1", cred.ID)
	if err != nil || res["ok"] != true || res["username"] != "alice" {
		t.Fatalf("test credential: %+v %v", res, err)
	}
	// Ownership: other user cannot see/update/delete/test.
	if _, err := ps.UpdateCredential(other, "1.1.1.1", cred.ID, CredentialInput{Name: "hack"}); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Errorf("other user update should 403: %v", err)
	}
	if _, err := ps.TestCredential(other, "1.1.1.1", cred.ID); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Errorf("other user test should 403: %v", err)
	}
	otherViews, _ := ps.ListCredentials(other, false)
	if len(otherViews) != 0 {
		t.Errorf("other user should see no credentials: %+v", otherViews)
	}
	adminViews, _ := ps.ListCredentials(actor, true)
	if len(adminViews) != 1 {
		t.Errorf("admin should see all credentials: %+v", adminViews)
	}
	// Update with empty secret keeps existing secret.
	updated, err := ps.UpdateCredential(actor, "1.1.1.1", cred.ID, CredentialInput{Name: "fake-renamed", BaseURL: srv.URL, Username: "", Secret: ""})
	if err != nil || updated.Name != "fake-renamed" || updated.SecretLast4 != "1234" {
		t.Fatalf("update credential: %+v %v", updated, err)
	}
	// Update with new secret.
	updated, err = ps.UpdateCredential(actor, "1.1.1.1", cred.ID, CredentialInput{Secret: "new-secret-9999"})
	if err != nil || updated.SecretLast4 != "9999" {
		t.Fatalf("update secret: %+v %v", updated, err)
	}
	// Duplicate name conflict.
	if _, err := ps.CreateCredential(actor, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: srv.URL, Name: "fake-renamed", Secret: "x"}); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("duplicate credential should 409: %v", err)
	}

	// Binding validation.
	if _, _, err := ps.CreateBinding(actor, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "bad owner", Repo: "r", Branch: "master"}, ""); err == nil {
		t.Error("invalid owner should fail")
	}
	if _, _, err := ps.CreateBinding(actor, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "../bad"}, ""); err == nil {
		t.Error("invalid branch should fail")
	}
	if _, _, err := ps.CreateBinding(other, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "master"}, ""); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Errorf("other user should not bind using actor credential: %v", err)
	}
	b, _, err := ps.CreateBinding(actor, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "master"}, "")
	if err != nil {
		t.Fatalf("create binding: %v", err)
	}
	if b.BranchKey != "master" || !b.Enabled || b.OwnerUserID != actor.ID {
		t.Errorf("binding fields: %+v", b)
	}
	if _, _, err := ps.CreateBinding(actor, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "master"}, ""); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("duplicate binding should 409: %v", err)
	}
	// Delete credential in use -> conflict.
	if err := ps.DeleteCredential(actor, "1.1.1.1", cred.ID); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("credential in use should 409: %v", err)
	}
	// RegisterHook: creates once, second call updates idempotently with same secret.
	b1, secret1, err := ps.RegisterHook(actor, "1.1.1.1", b.ID, "")
	if err != nil {
		t.Fatalf("register hook: %v", err)
	}
	if secret1 == "" || b1.WebhookID != "1" || b1.HookURL != "http://test.local/hook/" {
		t.Fatalf("hook fields: %+v secret=%q", b1, secret1)
	}
	if hookCreates != 1 || hookURLStored != "http://test.local/hook/" || hookSecretStored != secret1 {
		t.Fatalf("platform hook state: creates=%d url=%q secretMatch=%v", hookCreates, hookURLStored, hookSecretStored == secret1)
	}
	b2, secret2, err := ps.RegisterHook(actor, "1.1.1.1", b.ID, "")
	if err != nil || secret2 != secret1 || hookUpdates != 1 || hookCreates != 1 {
		t.Fatalf("second register should update: updates=%d creates=%d secretSame=%v err=%v", hookUpdates, hookCreates, secret2 == secret1, err)
	}
	_ = b2
	// Missing public URL -> 412.
	cfgNoURL := *cfg
	cfgNoURL.Server.PublicURL = ""
	psNoURL := NewPlatformService(st, &cfgNoURL, box, testLogger())
	if _, _, err := psNoURL.RegisterHook(actor, "1.1.1.1", b.ID, ""); err == nil || model.AsAPIError(err).HTTPStatus != 412 {
		t.Errorf("missing public url should 412: %v", err)
	}
	// Read config: default (nothing deployed/available) works without error.
	cfgRes, err := ps.ReadBindingConfig(actor, b.ID)
	if err != nil {
		t.Fatalf("read binding config: %v", err)
	}
	if cfgRes["source"] != "default" {
		t.Errorf("expected default source, got %v", cfgRes["source"])
	}
	// Deployed config on disk takes priority.
	writeFile(t, cfg.Paths.ProjectRoot+"/o/r/master/gitage.config.json", `{"type":"markdown","path":"docs"}`)
	cfgRes, _ = ps.ReadBindingConfig(actor, b.ID)
	if cfgRes["source"] != "deployed" {
		t.Errorf("expected deployed source, got %v", cfgRes["source"])
	}
	raw := cfgRes["raw"].(string)
	if !strings.Contains(raw, "markdown") {
		t.Errorf("config raw missing: %q", raw)
	}
	// Delete hook clears metadata on platform and db.
	afterDelete, err := ps.DeleteHook(actor, "1.1.1.1", b.ID)
	if err != nil || afterDelete.WebhookID != "" || hookURLStored != "" {
		t.Fatalf("delete hook: %+v %v stored=%q", afterDelete, err, hookURLStored)
	}
	// Unlink binding then credential deletion works.
	if err := ps.DeleteBinding(actor, "1.1.1.1", b.ID, false); err != nil {
		t.Fatalf("delete binding: %v", err)
	}
	if err := ps.DeleteCredential(actor, "1.1.1.1", cred.ID); err != nil {
		t.Fatalf("delete credential: %v", err)
	}
}

func TestServiceMasterKeyFailClosed(t *testing.T) {
	cfg := testConfig(t)
	cfg.Security.MasterKey = ""
	st := testStore(t, cfg)
	actor := createTestAdmin(t, st, cfg)
	box := testBox(t, cfg)
	ps := NewPlatformService(st, cfg, box, testLogger())
	if _, err := ps.CreateCredential(actor, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://x", Name: "n", Secret: "s"}); err != model.ErrMasterKeyNeeded {
		t.Fatalf("expected ErrMasterKeyNeeded, got %v", err)
	}
}
