package service

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

func TestAdminUserInputValidation(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "Admin", "admin@example.com")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), nil, nil)
	adm := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")

	badCreates := []UserInput{
		{Username: "badmail", Password: "password1", Email: "not-an-email"},
		{Username: "longname", Password: "password1", DisplayName: strings.Repeat("名", 101)},
	}
	for _, in := range badCreates {
		_, err := adm.CreateUser(admin, "1.1.1.1", in)
		if err == nil {
			t.Errorf("CreateUser(%+v) should fail", in)
			continue
		}
		ae := model.AsAPIError(err)
		if ae.HTTPStatus != 400 || ae.Code != model.CodeValidation {
			t.Errorf("CreateUser(%+v) error = %v", in, err)
		}
	}
	u, err := adm.CreateUser(admin, "1.1.1.1", UserInput{Username: "gooduser", Password: "password1", Email: "good@example.com"})
	if err != nil {
		t.Fatalf("create valid user: %v", err)
	}
	badEmail := "bad-email"
	if _, err := adm.UpdateUser(admin, "1.1.1.1", u.ID, UserUpdateInput{Email: &badEmail}); err == nil || model.AsAPIError(err).Code != model.CodeValidation {
		t.Errorf("UpdateUser bad email should be validation error: %v", err)
	}
	longName := strings.Repeat("名", 101)
	if _, err := adm.UpdateUser(admin, "1.1.1.1", u.ID, UserUpdateInput{DisplayName: &longName}); err == nil || model.AsAPIError(err).Code != model.CodeValidation {
		t.Errorf("UpdateUser long displayName should be validation error: %v", err)
	}
	stored, _ := st.GetUser(u.ID)
	if stored.Email != "good@example.com" || stored.DisplayName != "gooduser" {
		t.Fatalf("failed updates mutated user: %+v", stored)
	}
}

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
	// Keep OIDC disabled here so provider discovery does not hit the network;
	// the secret/field masking is still exercised through ConfigView.
	cfg.Auth.OIDC.Enabled = false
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
	proc, ok := h["process"].(platform.ProcessMetrics)
	if !ok {
		t.Fatalf("health process metrics missing: %+v", h)
	}
	if proc.Goroutines <= 0 || proc.HeapAllocBytes == 0 || proc.HeapSysBytes == 0 || proc.SysBytes == 0 || proc.CPUPercent < 0 || proc.RSSBytes < 0 {
		t.Errorf("unexpected process metrics: %+v", proc)
	}
	disk, ok := h["disk"].(platform.DiskMetrics)
	if !ok {
		t.Fatalf("health disk metrics missing: %+v", h)
	}
	if len(disk.Directories) != 4 {
		t.Fatalf("disk directories = %d, want 4: %+v", len(disk.Directories), disk.Directories)
	}
	wantNames := []string{"projects", "repos", "logs", "data"}
	for i, d := range disk.Directories {
		if d.Name != wantNames[i] || d.Path == "" {
			t.Errorf("disk directory[%d] = %+v", i, d)
		}
	}
	if len(disk.Breakdown) != 6 {
		t.Fatalf("disk breakdown = %d, want 6: %+v", len(disk.Breakdown), disk.Breakdown)
	}
	var breakdownSum int64
	for _, d := range disk.Breakdown {
		breakdownSum += d.SizeBytes
	}
	if disk.TotalBytes != breakdownSum {
		t.Errorf("disk totalBytes = %d, want sum of breakdown %d", disk.TotalBytes, breakdownSum)
	}
	if !disk.Filesystem.UsageUnsupported {
		if disk.Filesystem.TotalBytes == 0 {
			t.Errorf("filesystem totalBytes = 0: %+v", disk.Filesystem)
		}
		if disk.Filesystem.UsedBytes > disk.Filesystem.TotalBytes || disk.Filesystem.FreeBytes > disk.Filesystem.TotalBytes {
			t.Errorf("filesystem usage inconsistent: %+v", disk.Filesystem)
		}
		if disk.Filesystem.UsedPercent < 0 || disk.Filesystem.UsedPercent > 100 {
			t.Errorf("filesystem usedPercent out of range: %v", disk.Filesystem.UsedPercent)
		}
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
	other := &model.User{ID: "usr_other", Username: "other", Role: model.RoleUser, Enabled: true, Trusted: true}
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
	if err != nil || secret2 != secret1 || hookUpdates < 1 || hookCreates != 1 {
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

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestAdminConfigViewAuthFields(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	_, _ = auth.CreateAdmin("admin", "admin12345", "", "")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), store.NewCache(64), nil)
	adm := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")

	// Populate auth fields after AuthService construction so OIDC discovery is not attempted.
	cfg.Auth.OIDC.Enabled = true
	cfg.Auth.OIDC.IssuerURL = "https://issuer.example"
	cfg.Auth.OIDC.ClientID = "oidc-client"
	cfg.Auth.OIDC.ClientSecret = "oidc-secret-value"
	cfg.Auth.OIDC.Scopes = []string{"openid", "profile"}
	cfg.Auth.OIDC.AllowedEmailDomains = []string{"corp.example"}
	cfg.Auth.OAuth2.Enabled = true
	cfg.Auth.OAuth2.AuthURL = "https://oauth.example/auth"
	cfg.Auth.OAuth2.TokenURL = "https://oauth.example/token"
	cfg.Auth.OAuth2.UserinfoURL = "https://oauth.example/userinfo"
	cfg.Auth.OAuth2.ClientID = "oauth2-client"
	cfg.Auth.OAuth2.ClientSecret = "oauth2-secret-value"
	cfg.Auth.OAuth2.UsernameField = "preferred_username"
	cfg.Auth.OAuth2.EmailField = "mail"
	cfg.Auth.OAuth2.DisplayNameField = "full_name"
	cfg.Auth.OAuth2.AllowedEmailDomains = []string{"corp.example"}
	cfg.Auth.LDAP.Enabled = true
	cfg.Auth.LDAP.URL = "ldaps://ldap.example.com:636"
	cfg.Auth.LDAP.StartTLS = true
	cfg.Auth.LDAP.BindDN = "cn=svc,dc=example,dc=com"
	cfg.Auth.LDAP.BindPassword = "ldap-secret-value"
	cfg.Auth.LDAP.BaseDN = "dc=example,dc=com"
	cfg.Auth.LDAP.UserFilter = "(uid=%s)"
	cfg.Auth.LDAP.DisplayNameAttr = "cn"
	cfg.Auth.LDAP.EmailAttr = "mail"
	cfg.Auth.LDAP.AllowedEmailDomains = []string{"example.com"}
	falseVal := false
	cfg.Auth.Local.RegistrationEnabled = &falseVal

	raw, err := json.Marshal(adm.ConfigView())
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, secret := range []string{"oidc-secret-value", "oauth2-secret-value", "ldap-secret-value"} {
		if strings.Contains(s, secret) {
			t.Errorf("secret leaked in config view: %s", secret)
		}
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	authMap := decoded["auth"].(map[string]any)
	local := authMap["local"].(map[string]any)
	if local["enabled"] != true || local["registrationEnabled"] != false {
		t.Errorf("auth.local = %+v", local)
	}
	oidc := authMap["oidc"].(map[string]any)
	if oidc["enabled"] != true || oidc["issuerUrl"] != "https://issuer.example" || oidc["clientId"] != "oidc-client" || oidc["clientSecret"] != "***" {
		t.Errorf("auth.oidc = %+v", oidc)
	}
	if scopes, ok := oidc["scopes"].([]any); !ok || len(scopes) != 2 || scopes[0] != "openid" {
		t.Errorf("auth.oidc.scopes = %+v", oidc["scopes"])
	}
	if domains, ok := oidc["allowedEmailDomains"].([]any); !ok || len(domains) != 1 || domains[0] != "corp.example" {
		t.Errorf("auth.oidc.allowedEmailDomains = %+v", oidc["allowedEmailDomains"])
	}
	oauth2 := authMap["oauth2"].(map[string]any)
	if oauth2["usernameField"] != "preferred_username" || oauth2["emailField"] != "mail" || oauth2["displayNameField"] != "full_name" || oauth2["clientSecret"] != "***" {
		t.Errorf("auth.oauth2 = %+v", oauth2)
	}
	if _, ok := oauth2["allowedEmailDomains"].([]any); !ok {
		t.Errorf("auth.oauth2.allowedEmailDomains missing: %+v", oauth2)
	}
	ldap := authMap["ldap"].(map[string]any)
	if ldap["startTls"] != true || ldap["displayNameAttr"] != "cn" || ldap["emailAttr"] != "mail" || ldap["bindPassword"] != "***" {
		t.Errorf("auth.ldap = %+v", ldap)
	}
	if _, ok := ldap["allowedEmailDomains"].([]any); !ok {
		t.Errorf("auth.ldap.allowedEmailDomains missing: %+v", ldap)
	}
	keys, _ := decoded["runtimeEditableKeys"].([]any)
	keySet := map[string]bool{}
	for _, k := range keys {
		if ks, ok := k.(string); ok {
			keySet[ks] = true
		}
	}
	for _, k := range []string{settingAuthLocalRegistration, settingOIDCIssuerURL, settingOAuth2UsernameField, settingLDAPDisplayName, settingLDAPBindPassword} {
		if !keySet[k] {
			t.Errorf("runtimeEditableKeys missing %q", k)
		}
	}
}

func TestAdminRuntimeAuthConfigPatch(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), store.NewCache(64), nil)
	adm := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")

	// Minimal local OIDC discovery endpoint so runtime reload can enable OIDC offline.
	var issuer string
	oidcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                issuer,
			"authorization_endpoint":                issuer + "/auth",
			"token_endpoint":                        issuer + "/token",
			"jwks_uri":                              issuer + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	}))
	defer oidcSrv.Close()
	issuer = oidcSrv.URL

	// Local registration toggle.
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{settingAuthLocalRegistration: false}); err != nil {
		t.Fatalf("toggle registration: %v", err)
	}
	if cfg.LocalRegistrationEnabled() {
		t.Error("registration should be disabled in live config")
	}
	if v, ok, _ := st.GetSetting(settingAuthLocalRegistration); !ok || v != "false" {
		t.Errorf("registration setting = %q %v", v, ok)
	}

	// Validation errors must be VALIDATION_ERROR and leave no partial writes.
	badPatches := []struct {
		name  string
		patch map[string]any
	}{
		{"oidc missing fields", map[string]any{settingOIDCEnabled: true}},
		{"oauth2 missing fields", map[string]any{settingOAuth2Enabled: true}},
		{"ldap missing fields", map[string]any{settingLDAPEnabled: true}},
		{"oauth2 bad url", map[string]any{settingOAuth2AuthURL: "ftp://bad"}},
		{"ldap bad url", map[string]any{settingLDAPURL: "http://bad"}},
		{"bad list type", map[string]any{settingOAuth2AllowedDomains: 123}},
		{"bad bool type", map[string]any{settingOAuth2Enabled: "notabool"}},
	}
	for _, tc := range badPatches {
		err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", tc.patch)
		if err == nil {
			t.Errorf("%s: expected validation error", tc.name)
			continue
		}
		if ae := model.AsAPIError(err); ae.Code != model.CodeValidation {
			t.Errorf("%s: code=%s err=%v", tc.name, ae.Code, err)
		}
	}
	for _, k := range []string{settingOIDCEnabled, settingOAuth2Enabled, settingLDAPEnabled} {
		if _, ok, _ := st.GetSetting(k); ok {
			t.Errorf("failed patch persisted %q", k)
		}
	}

	// OAuth2 full patch (array as comma string).
	oauthPatch := map[string]any{
		settingOAuth2Enabled:        true,
		settingOAuth2AuthURL:        "https://oauth.example.com/auth",
		settingOAuth2TokenURL:       "https://oauth.example.com/token",
		settingOAuth2UserinfoURL:    "https://oauth.example.com/userinfo",
		settingOAuth2ClientID:       "oauth-client",
		settingOAuth2ClientSecret:   "oauth2-secret-123",
		settingOAuth2UsernameField:  "preferred_username",
		settingOAuth2EmailField:     "mail",
		settingOAuth2DisplayName:    "full_name",
		settingOAuth2AllowedDomains: "corp.example, example.org",
	}
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", oauthPatch); err != nil {
		t.Fatalf("enable oauth2: %v", err)
	}
	if !cfg.Auth.OAuth2.Enabled || cfg.Auth.OAuth2.AuthURL != "https://oauth.example.com/auth" || cfg.Auth.OAuth2.ClientSecret != "oauth2-secret-123" {
		t.Errorf("oauth2 not applied: %+v", cfg.Auth.OAuth2)
	}
	if got := strings.Join(cfg.Auth.OAuth2.AllowedEmailDomains, ","); got != "corp.example,example.org" {
		t.Errorf("oauth2 allowed domains = %q", got)
	}
	if !containsString(auth.ProviderNames(), "oauth2") {
		t.Errorf("oauth2 provider not active: %v", auth.ProviderNames())
	}
	storedSecret, ok, _ := st.GetSetting(settingOAuth2ClientSecret)
	if !ok || strings.Contains(storedSecret, "oauth2-secret-123") || !strings.HasPrefix(storedSecret, "v1:") {
		t.Fatalf("oauth2 secret not encrypted at rest: %q", storedSecret)
	}
	if plain, err := box.Decrypt(storedSecret, "setting:"+settingOAuth2ClientSecret, "secret"); err != nil || plain != "oauth2-secret-123" {
		t.Errorf("oauth2 secret decrypt: %q %v", plain, err)
	}
	viewRaw, _ := json.Marshal(adm.ConfigView())
	if strings.Contains(string(viewRaw), "oauth2-secret-123") || !strings.Contains(string(viewRaw), `"clientSecret":"***"`) {
		t.Errorf("config view secret handling wrong: %s", viewRaw)
	}

	// Placeholder and empty secret keep the existing secret.
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{
		settingOAuth2ClientSecret: "***",
		settingOAuth2ClientID:     "oauth-client-2",
	}); err != nil {
		t.Fatalf("placeholder secret patch: %v", err)
	}
	if cfg.Auth.OAuth2.ClientSecret != "oauth2-secret-123" || cfg.Auth.OAuth2.ClientID != "oauth-client-2" {
		t.Errorf("placeholder secret overwrote value: %+v", cfg.Auth.OAuth2)
	}
	if stored, _, _ := st.GetSetting(settingOAuth2ClientSecret); stored != storedSecret {
		t.Error("placeholder secret rewrote settings row")
	}
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{settingOAuth2ClientSecret: ""}); err != nil {
		t.Fatalf("empty secret patch: %v", err)
	}
	if stored, _, _ := st.GetSetting(settingOAuth2ClientSecret); stored != storedSecret {
		t.Error("empty secret rewrote settings row")
	}

	// LDAP full patch.
	ldapPatch := map[string]any{
		settingLDAPEnabled:        true,
		settingLDAPURL:            "ldaps://ldap.example.com:636",
		settingLDAPStartTLS:       false,
		settingLDAPBindDN:         "cn=svc,dc=example,dc=com",
		settingLDAPBindPassword:   "ldap-secret-456",
		settingLDAPBaseDN:         "dc=example,dc=com",
		settingLDAPUserFilter:     "(uid=%s)",
		settingLDAPDisplayName:    "cn",
		settingLDAPEmailAttr:      "mail",
		settingLDAPAllowedDomains: []any{"example.com"},
	}
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", ldapPatch); err != nil {
		t.Fatalf("enable ldap: %v", err)
	}
	if !cfg.Auth.LDAP.Enabled || cfg.Auth.LDAP.URL != "ldaps://ldap.example.com:636" || cfg.Auth.LDAP.BindPassword != "ldap-secret-456" || cfg.Auth.LDAP.DisplayNameAttr != "cn" {
		t.Errorf("ldap not applied: %+v", cfg.Auth.LDAP)
	}
	if !containsString(auth.ProviderNames(), "ldap") {
		t.Errorf("ldap provider not active: %v", auth.ProviderNames())
	}
	ldapStored, _, _ := st.GetSetting(settingLDAPBindPassword)
	if !strings.HasPrefix(ldapStored, "v1:") || strings.Contains(ldapStored, "ldap-secret-456") {
		t.Errorf("ldap bind password not encrypted: %q", ldapStored)
	}

	// OIDC full patch (array values + JSON persisted).
	oidcPatch := map[string]any{
		settingOIDCEnabled:        true,
		settingOIDCIssuerURL:      issuer,
		settingOIDCClientID:       "oidc-client",
		settingOIDCClientSecret:   "oidc-secret-789",
		settingOIDCScopes:         []any{"openid", "profile", "email"},
		settingOIDCAllowedDomains: []any{"corp.example"},
	}
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", oidcPatch); err != nil {
		t.Fatalf("enable oidc: %v", err)
	}
	if !cfg.Auth.OIDC.Enabled || cfg.Auth.OIDC.IssuerURL != issuer || cfg.Auth.OIDC.ClientSecret != "oidc-secret-789" {
		t.Errorf("oidc not applied: %+v", cfg.Auth.OIDC)
	}
	if !containsString(auth.ProviderNames(), "oidc") {
		t.Errorf("oidc provider not active after reload: %v", auth.ProviderNames())
	}
	if v, ok, _ := st.GetSetting(settingOIDCScopes); !ok || v != `["openid","profile","email"]` {
		t.Errorf("oidc scopes setting = %q %v", v, ok)
	}
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{settingOIDCEnabled: false}); err != nil {
		t.Fatalf("disable oidc: %v", err)
	}
	if cfg.Auth.OIDC.Enabled || containsString(auth.ProviderNames(), "oidc") {
		t.Errorf("oidc should be disabled after reload: cfg=%v providers=%v", cfg.Auth.OIDC.Enabled, auth.ProviderNames())
	}

	// LoadRuntimeOverrides without box must not decrypt secrets.
	cfgNoBox := platform.DefaultConfig()
	LoadRuntimeOverrides(st, cfgNoBox)
	if !cfgNoBox.Auth.OAuth2.Enabled || cfgNoBox.Auth.OAuth2.AuthURL != "https://oauth.example.com/auth" || cfgNoBox.Auth.OAuth2.ClientID != "oauth-client-2" || cfgNoBox.Auth.OAuth2.ClientSecret != "" {
		t.Errorf("no-box overrides wrong: %+v", cfgNoBox.Auth.OAuth2)
	}
	if got := strings.Join(cfgNoBox.Auth.OAuth2.AllowedEmailDomains, ","); got != "corp.example,example.org" {
		t.Errorf("no-box oauth2 domains = %q", got)
	}
	if cfgNoBox.Auth.Local.RegistrationEnabled == nil || *cfgNoBox.Auth.Local.RegistrationEnabled {
		t.Error("registration_enabled=false override missing")
	}
	if cfgNoBox.Auth.LDAP.BindPassword != "" {
		t.Error("no-box load must not decrypt secrets")
	}

	// LoadRuntimeOverridesWithBox restores full auth config including decrypted secrets.
	cfgWithBox := platform.DefaultConfig()
	LoadRuntimeOverridesWithBox(st, cfgWithBox, box)
	if cfgWithBox.Auth.OAuth2.ClientSecret != "oauth2-secret-123" || cfgWithBox.Auth.LDAP.BindPassword != "ldap-secret-456" || cfgWithBox.Auth.OIDC.ClientSecret != "oidc-secret-789" {
		t.Errorf("box overrides did not decrypt secrets: oauth2=%q ldap=%q oidc=%q", cfgWithBox.Auth.OAuth2.ClientSecret, cfgWithBox.Auth.LDAP.BindPassword, cfgWithBox.Auth.OIDC.ClientSecret)
	}
	if !cfgWithBox.Auth.LDAP.Enabled || cfgWithBox.Auth.LDAP.DisplayNameAttr != "cn" || cfgWithBox.Auth.LDAP.EmailAttr != "mail" {
		t.Errorf("box ldap overrides wrong: %+v", cfgWithBox.Auth.LDAP)
	}
	if got := strings.Join(cfgWithBox.Auth.OIDC.Scopes, ","); got != "openid,profile,email" {
		t.Errorf("box oidc scopes = %q", got)
	}
	if cfgWithBox.Auth.OIDC.Enabled {
		t.Error("oidc enabled=false override not loaded")
	}
	if cfgWithBox.Auth.OAuth2.UsernameField != "preferred_username" || cfgWithBox.Auth.OAuth2.DisplayNameField != "full_name" {
		t.Errorf("box oauth2 field overrides wrong: %+v", cfgWithBox.Auth.OAuth2)
	}

	// Audit entries only record key names, never values.
	logs, _, _ := st.ListAuditLogs(store.AuditFilter{Action: "config.update", Page: 1, PageSize: 100})
	if len(logs) == 0 {
		t.Fatal("expected config.update audit logs")
	}
	for _, l := range logs {
		for _, secret := range []string{"oauth2-secret-123", "ldap-secret-456", "oidc-secret-789"} {
			if strings.Contains(l.Detail, secret) {
				t.Errorf("audit leaked secret value: %s", l.Detail)
			}
		}
	}
	foundKeys := false
	for _, l := range logs {
		if strings.Contains(l.Detail, settingOAuth2Enabled) {
			foundKeys = true
			break
		}
	}
	if !foundKeys {
		t.Errorf("config.update audit detail missing key names: %+v", logs)
	}
}

func TestAdminRuntimeAuthConfigLDAPPlaintextAllowed(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), store.NewCache(64), nil)
	adm := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")

	patch := map[string]any{
		settingLDAPEnabled:      true,
		settingLDAPURL:          "ldap://ldap.example.com:389",
		settingLDAPStartTLS:     false,
		settingLDAPBindDN:       "cn=svc,dc=example,dc=com",
		settingLDAPBindPassword: "ldap-secret-plain",
		settingLDAPBaseDN:       "dc=example,dc=com",
		settingLDAPUserFilter:   "(uid=%s)",
	}
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", patch); err != nil {
		t.Fatalf("ldap:// without start_tls should be accepted: %v", err)
	}
	if !cfg.Auth.LDAP.Enabled || cfg.Auth.LDAP.URL != "ldap://ldap.example.com:389" || cfg.Auth.LDAP.StartTLS {
		t.Fatalf("ldap plaintext config not applied: %+v", cfg.Auth.LDAP)
	}
	if !containsString(auth.ProviderNames(), "ldap") {
		t.Fatalf("ldap provider not active for plaintext ldap://: %v", auth.ProviderNames())
	}
	view := adm.ConfigView()
	warnings, _ := view["warnings"].([]string)
	found := false
	for _, w := range warnings {
		if strings.Contains(w, "ldap://") && strings.Contains(w, "明文") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected non-blocking plaintext warning, got %v", view["warnings"])
	}

	// Enabling StartTLS keeps working and clears the plaintext warning.
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{settingLDAPStartTLS: true}); err != nil {
		t.Fatalf("enable ldap start_tls: %v", err)
	}
	if !cfg.Auth.LDAP.StartTLS {
		t.Fatal("start_tls not applied")
	}
	if warnings, _ := adm.ConfigView()["warnings"].([]string); len(warnings) > 0 {
		for _, w := range warnings {
			if strings.Contains(w, "明文") {
				t.Fatalf("plaintext warning should disappear with start_tls: %v", warnings)
			}
		}
	}
}

func TestAdminRuntimeAuthConfigMasterKey(t *testing.T) {
	cfg := testConfig(t)
	cfg.Security.MasterKey = ""
	st := testStore(t, cfg)
	box, _ := platform.NewSecretBox("")
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), store.NewCache(64), nil)
	adm := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")

	patch := map[string]any{
		settingOAuth2Enabled:      true,
		settingOAuth2AuthURL:      "https://oauth.example/auth",
		settingOAuth2TokenURL:     "https://oauth.example/token",
		settingOAuth2UserinfoURL:  "https://oauth.example/userinfo",
		settingOAuth2ClientID:     "cid",
		settingOAuth2ClientSecret: "needs-encryption",
	}
	err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", patch)
	if err != model.ErrMasterKeyNeeded {
		t.Fatalf("expected ErrMasterKeyNeeded, got %v", err)
	}
	if _, ok, _ := st.GetSetting(settingOAuth2Enabled); ok {
		t.Error("partial settings persisted before master-key failure")
	}
	if cfg.Auth.OAuth2.Enabled {
		t.Error("live config mutated on failed patch")
	}
	// Without a secret, the same config can be saved with a disabled box.
	delete(patch, settingOAuth2ClientSecret)
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", patch); err != nil {
		t.Fatalf("save without secret should work: %v", err)
	}
	if !cfg.Auth.OAuth2.Enabled || !containsString(auth.ProviderNames(), "oauth2") {
		t.Errorf("oauth2 not enabled: %+v providers=%v", cfg.Auth.OAuth2, auth.ProviderNames())
	}
}

func TestLastAdminProtection(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), store.NewCache(64), nil)
	adm := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")
	otherActor := &model.User{ID: "usr_other", Username: "other", Role: model.RoleUser, Enabled: true, Trusted: true}

	// Self-deletion is always 409.
	if err := adm.DeleteUser(admin, "1.1.1.1", admin.ID); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("self delete should 409: %v", err)
	}
	// The sole admin cannot be deleted even by a non-admin service caller.
	if err := adm.DeleteUser(otherActor, "1.1.1.1", admin.ID); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("last admin delete should 409: %v", err)
	}
	if u, _ := st.GetUser(admin.ID); u == nil {
		t.Fatal("admin was deleted despite last-admin guard")
	}
	// Self toggle/disable/demotion is 409.
	falseVal := false
	userRole := model.RoleUser
	if _, err := adm.ToggleUser(admin, "1.1.1.1", admin.ID); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("self toggle should 409: %v", err)
	}
	if _, err := adm.UpdateUser(admin, "1.1.1.1", admin.ID, UserUpdateInput{Role: &userRole}); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("self demote should 409: %v", err)
	}
	if _, err := adm.UpdateUser(admin, "1.1.1.1", admin.ID, UserUpdateInput{Enabled: &falseVal}); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("self disable should 409: %v", err)
	}

	// With two admins, deleting the other admin is allowed.
	admin2, err := adm.CreateUser(admin, "1.1.1.1", UserInput{Username: "admin2", Password: "admin2pass", Role: model.RoleAdmin})
	if err != nil {
		t.Fatalf("create admin2: %v", err)
	}
	if err := adm.DeleteUser(admin, "1.1.1.1", admin2.ID); err != nil {
		t.Fatalf("delete second admin: %v", err)
	}
	if err := adm.DeleteUser(otherActor, "1.1.1.1", admin.ID); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("sole admin must be protected again: %v", err)
	}

	// Disabling a second admin is allowed while two enabled admins exist.
	admin3, err := adm.CreateUser(admin, "1.1.1.1", UserInput{Username: "admin3", Password: "admin3pass", Role: model.RoleAdmin})
	if err != nil {
		t.Fatalf("create admin3: %v", err)
	}
	if _, err := adm.ToggleUser(admin, "1.1.1.1", admin3.ID); err != nil {
		t.Fatalf("disable second admin: %v", err)
	}
	// The remaining enabled admin is still protected.
	if _, err := adm.ToggleUser(admin, "1.1.1.1", admin.ID); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("disable last enabled admin should 409: %v", err)
	}
	if _, err := adm.UpdateUser(admin, "1.1.1.1", admin.ID, UserUpdateInput{Enabled: &falseVal}); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("update-disable last enabled admin should 409: %v", err)
	}
	// Delete the disabled admin (not the only admin), then only one admin remains.
	if err := adm.DeleteUser(admin, "1.1.1.1", admin3.ID); err != nil {
		t.Fatalf("delete disabled admin: %v", err)
	}
	if err := adm.DeleteUser(otherActor, "1.1.1.1", admin.ID); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Errorf("last admin delete should 409 after cleanup: %v", err)
	}
	if n, _ := st.CountAdmins(); n != 1 {
		t.Errorf("admin count = %d, want 1", n)
	}
}

func TestAdminDiskBreakdown(t *testing.T) {
	cfg := testConfig(t)
	writeFile(t, filepath.Join(cfg.Paths.ProjectRoot, "a.txt"), strings.Repeat("a", 100))
	writeFile(t, filepath.Join(cfg.Paths.ProjectRoot, ".staging", "s.tmp"), strings.Repeat("s", 40))
	writeFile(t, filepath.Join(cfg.Paths.CheckoutRoot, "c.bin"), strings.Repeat("c", 30))
	writeFile(t, filepath.Join(cfg.Paths.LogDir, "gitage.log"), strings.Repeat("l", 20))
	writeFile(t, cfg.Database.Path, strings.Repeat("d", 10))
	writeFile(t, cfg.Database.Path+"-wal", strings.Repeat("w", 5))
	writeFile(t, cfg.Database.Path+"-shm", strings.Repeat("m", 3))
	writeFile(t, filepath.Join(cfg.Paths.DataDir, "other.dat"), strings.Repeat("o", 7))

	adm := &AdminService{Cfg: cfg}
	disk := adm.diskMetrics()
	want := []struct {
		key       string
		name      string
		size      int64
		exists    bool
		cacheable bool
	}{
		{"project_content", "项目内容", 100, true, false},
		{"staging", "发布暂存", 40, true, true},
		{"checkout_cache", "仓库检出缓存", 30, true, true},
		{"logs", "日志", 20, true, false},
		{"database", "数据库", 18, true, false},
		{"data", "其他数据", 7, true, false},
	}
	if len(disk.Breakdown) != len(want) {
		t.Fatalf("breakdown len = %d, want %d: %+v", len(disk.Breakdown), len(want), disk.Breakdown)
	}
	var sum int64
	for i, w := range want {
		got := disk.Breakdown[i]
		if got.Key != w.key || got.Name != w.name || got.Path == "" {
			t.Errorf("breakdown[%d] = %+v, want key=%s name=%s", i, got, w.key, w.name)
		}
		if got.SizeBytes != w.size || got.Exists != w.exists || got.Cacheable != w.cacheable {
			t.Errorf("breakdown[%s] = %+v, want size=%d exists=%v cacheable=%v", w.key, got, w.size, w.exists, w.cacheable)
		}
		sum += got.SizeBytes
	}
	if disk.TotalBytes != 215 || disk.TotalBytes != sum {
		t.Errorf("totalBytes = %d, want 215 (sum %d)", disk.TotalBytes, sum)
	}
	// Legacy directories are preserved (projects includes .staging).
	if len(disk.Directories) != 4 {
		t.Fatalf("directories len = %d, want 4", len(disk.Directories))
	}
	for _, d := range disk.Directories {
		if d.Name == "projects" && (d.SizeBytes != 140 || !d.Exists) {
			t.Errorf("directories projects = %+v, want size 140 exists true", d)
		}
	}

	// Missing staging + missing database + database outside data_dir.
	cfgOutside := testConfig(t)
	// Remove the empty staging assumption by not creating it; place the DB outside data_dir.
	dbDir := filepath.Join(filepath.Dir(cfgOutside.Paths.DataDir), "db-extra")
	outsideDB := filepath.Join(dbDir, "gitage.db")
	cfgOutside.Database.Path = outsideDB
	writeFile(t, outsideDB, strings.Repeat("b", 10))
	writeFile(t, outsideDB+"-wal", strings.Repeat("w", 4))
	writeFile(t, filepath.Join(cfgOutside.Paths.DataDir, "payload.dat"), strings.Repeat("p", 9))
	admOut := &AdminService{Cfg: cfgOutside}
	dOut := admOut.diskMetrics()
	byKey := map[string]platform.DiskDirMetrics{}
	for _, d := range dOut.Breakdown {
		byKey[d.Key] = d
	}
	if got := byKey["staging"]; got.Exists || got.SizeBytes != 0 {
		t.Errorf("missing staging = %+v, want size 0 exists false", got)
	}
	if got := byKey["database"]; !got.Exists || got.SizeBytes != 14 || got.Path != outsideDB {
		t.Errorf("external database = %+v, want size 14 exists true", got)
	}
	// DB lives outside data_dir, so the complete data_dir is counted as other data.
	if got := byKey["data"]; !got.Exists || got.SizeBytes != 9 {
		t.Errorf("data with external db = %+v, want size 9 exists true", got)
	}

	// Nested managed roots are excluded from their parent (no double counting).
	cfgNested := testConfig(t)
	nestedCheckout := filepath.Join(cfgNested.Paths.ProjectRoot, "nested-repos")
	cfgNested.Paths.CheckoutRoot = nestedCheckout
	writeFile(t, filepath.Join(cfgNested.Paths.ProjectRoot, "app.txt"), strings.Repeat("a", 100))
	writeFile(t, filepath.Join(nestedCheckout, "repo.bin"), strings.Repeat("r", 25))
	admNested := &AdminService{Cfg: cfgNested}
	dNested := admNested.diskMetrics()
	nestedByKey := map[string]platform.DiskDirMetrics{}
	for _, d := range dNested.Breakdown {
		nestedByKey[d.Key] = d
	}
	if got := nestedByKey["project_content"]; got.SizeBytes != 100 {
		t.Errorf("nested project_content = %+v, want 100", got)
	}
	if got := nestedByKey["checkout_cache"]; got.SizeBytes != 25 {
		t.Errorf("nested checkout_cache = %+v, want 25", got)
	}
	if dNested.TotalBytes != 125 {
		t.Errorf("nested totalBytes = %d, want 125", dNested.TotalBytes)
	}

	// Empty/missing paths are safe and report zero.
	cfgEmpty := platform.DefaultConfig()
	cfgEmpty.Paths = platform.PathsConfig{}
	cfgEmpty.Database.Path = ""
	admEmpty := &AdminService{Cfg: cfgEmpty}
	dEmpty := admEmpty.diskMetrics()
	if len(dEmpty.Breakdown) != 6 || dEmpty.TotalBytes != 0 {
		t.Fatalf("empty config breakdown = %+v total=%d", dEmpty.Breakdown, dEmpty.TotalBytes)
	}
	for _, d := range dEmpty.Breakdown {
		if d.Exists || d.SizeBytes != 0 || d.Path != "" {
			t.Errorf("empty config dimension = %+v", d)
		}
	}

	// Equal roots: the first dimension owns the size so totalBytes is not doubled.
	cfgEqual := testConfig(t)
	cfgEqual.Paths.LogDir = cfgEqual.Paths.DataDir
	writeFile(t, filepath.Join(cfgEqual.Paths.DataDir, "shared.dat"), strings.Repeat("x", 12))
	admEqual := &AdminService{Cfg: cfgEqual}
	dEqual := admEqual.diskMetrics()
	equalByKey := map[string]platform.DiskDirMetrics{}
	for _, d := range dEqual.Breakdown {
		equalByKey[d.Key] = d
	}
	if got := equalByKey["logs"]; got.SizeBytes != 12 {
		t.Errorf("equal root logs = %+v, want 12", got)
	}
	if got := equalByKey["data"]; got.SizeBytes != 0 || !got.Exists {
		t.Errorf("equal root data = %+v, want size 0 exists true", got)
	}
	if dEqual.TotalBytes != 12 {
		t.Errorf("equal root totalBytes = %d, want 12", dEqual.TotalBytes)
	}
}

func TestAdminHealthDiskCache(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	_, _ = auth.CreateAdmin("admin", "admin12345", "", "")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), store.NewCache(64), nil)
	adm := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")

	writeFile(t, filepath.Join(cfg.Paths.ProjectRoot, "seed.bin"), "12345")
	disk1 := adm.Health()["disk"].(platform.DiskMetrics)
	var size1 int64
	for _, d := range disk1.Directories {
		if d.Name == "projects" {
			size1 = d.SizeBytes
		}
	}
	writeFile(t, filepath.Join(cfg.Paths.ProjectRoot, "later.bin"), "0123456789")
	disk2 := adm.Health()["disk"].(platform.DiskMetrics)
	var size2 int64
	for _, d := range disk2.Directories {
		if d.Name == "projects" {
			size2 = d.SizeBytes
		}
	}
	if size2 != size1 {
		t.Errorf("disk cache not used: first=%d second=%d", size1, size2)
	}
	adm2 := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")
	disk3 := adm2.Health()["disk"].(platform.DiskMetrics)
	var size3 int64
	for _, d := range disk3.Directories {
		if d.Name == "projects" {
			size3 = d.SizeBytes
		}
	}
	if size3 != size1+10 {
		t.Errorf("fresh disk size = %d, want %d", size3, size1+10)
	}
}

func TestLastAdminProtectionConcurrent(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	adminA, err := auth.CreateAdmin("adminA", "adminApass1", "", "")
	if err != nil {
		t.Fatal(err)
	}
	adminB, err := auth.CreateAdmin("adminB", "adminBpass1", "", "")
	if err != nil {
		t.Fatal(err)
	}
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), store.NewCache(64), nil)
	// Use two AdminService instances to exercise the DB-level conditional guard
	// as well as the in-process mutex.
	admA := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")
	admB := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")

	// Concurrent mutual deletion: exactly one admin remains.
	start := make(chan struct{})
	errs := make(chan error, 2)
	go func() {
		<-start
		errs <- admA.DeleteUser(adminA, "1.1.1.1", adminB.ID)
	}()
	go func() {
		<-start
		errs <- admB.DeleteUser(adminB, "1.1.1.1", adminA.ID)
	}()
	close(start)
	success, conflict := 0, 0
	for i := 0; i < 2; i++ {
		err := <-errs
		switch {
		case err == nil:
			success++
		case model.AsAPIError(err).HTTPStatus == 409:
			conflict++
		default:
			t.Fatalf("unexpected concurrent delete error: %v", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("concurrent mutual delete: success=%d conflict=%d", success, conflict)
	}
	if n, _ := st.CountAdmins(); n != 1 {
		t.Fatalf("admins after concurrent delete = %d, want 1", n)
	}

	// Recreate two enabled admins for concurrent mutual disable.
	adminA, err = auth.CreateAdmin("adminA2", "adminApass1", "", "")
	if err != nil {
		t.Fatal(err)
	}
	adminB, err = auth.CreateAdmin("adminB2", "adminBpass1", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := st.CountEnabledAdmins(); n != 3 {
		// Existing admin from first scenario might be one of these; ensure at least two enabled admins.
		if n < 2 {
			t.Fatalf("enabled admins = %d, want >= 2", n)
		}
	}
	// Use fresh admins that are not the survivors? Simpler: disable all other
	// enabled admins first, then create exactly two.
	if admins, _, err := admA.ListUsers("", 1, 100); err == nil {
		for _, u := range admins {
			if u.Role == model.RoleAdmin && u.Enabled && u.ID != adminA.ID && u.ID != adminB.ID {
				_, _ = admA.UpdateUser(adminA, "1.1.1.1", u.ID, UserUpdateInput{Enabled: boolPtr(false)})
			}
		}
	}
	if n, _ := st.CountEnabledAdmins(); n != 2 {
		t.Fatalf("enabled admins before disable race = %d, want 2", n)
	}
	start = make(chan struct{})
	errs = make(chan error, 2)
	go func() {
		<-start
		_, err := admA.ToggleUser(adminA, "1.1.1.1", adminB.ID)
		errs <- err
	}()
	go func() {
		<-start
		_, err := admB.ToggleUser(adminB, "1.1.1.1", adminA.ID)
		errs <- err
	}()
	close(start)
	success, conflict = 0, 0
	for i := 0; i < 2; i++ {
		err := <-errs
		switch {
		case err == nil:
			success++
		case model.AsAPIError(err).HTTPStatus == 409:
			conflict++
		default:
			t.Fatalf("unexpected concurrent toggle error: %v", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("concurrent mutual disable: success=%d conflict=%d", success, conflict)
	}
	if n, _ := st.CountEnabledAdmins(); n != 1 {
		t.Fatalf("enabled admins after concurrent disable = %d, want 1", n)
	}
}

func TestAdminRuntimeConfigConcurrentPatch(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), store.NewCache(64), nil)
	admA := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")
	admB := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")

	patches := []map[string]any{
		{settingOAuth2ClientID: "client-concurrent"},
		{settingOAuth2UsernameField: "login-concurrent"},
		{settingOAuth2EmailField: "mail-concurrent"},
		{settingOAuth2DisplayName: "name-concurrent"},
		{settingSiteName: "Concurrent Site"},
		{settingSiteDescription: "Concurrent Description"},
	}
	start := make(chan struct{})
	errs := make(chan error, len(patches)+4)
	var wg sync.WaitGroup
	for i, patch := range patches {
		wg.Add(1)
		adm := admA
		if i%2 == 1 {
			adm = admB
		}
		go func(adm *AdminService, p map[string]any) {
			defer wg.Done()
			<-start
			errs <- adm.UpdateRuntimeConfig(admin, "1.1.1.1", p)
		}(adm, patch)
	}
	// Concurrent readers should observe consistent snapshots without racing.
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_ = admA.ConfigView()
			_ = auth.RegistrationEnabled()
			_ = cfg.AuthSnapshot()
			_ = cfg.SiteSnapshot()
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent runtime config update: %v", err)
		}
	}
	authCfg := cfg.AuthSnapshot()
	if authCfg.OAuth2.ClientID != "client-concurrent" || authCfg.OAuth2.UsernameField != "login-concurrent" ||
		authCfg.OAuth2.EmailField != "mail-concurrent" || authCfg.OAuth2.DisplayNameField != "name-concurrent" {
		t.Fatalf("concurrent auth patches lost updates: %+v", authCfg.OAuth2)
	}
	site := cfg.SiteSnapshot()
	if site.Name != "Concurrent Site" || site.Description != "Concurrent Description" {
		t.Fatalf("concurrent site patches lost updates: %+v", site)
	}
	for _, key := range []string{settingOAuth2ClientID, settingOAuth2UsernameField, settingOAuth2EmailField, settingOAuth2DisplayName, settingSiteName, settingSiteDescription} {
		if v, ok, _ := st.GetSetting(key); !ok || v == "" {
			t.Errorf("setting %q not persisted: %q %v", key, v, ok)
		}
	}
}

func TestSecretDecryptFailureLoggedAndExposed(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	env, err := encryptSettingSecret(box, settingOAuth2ClientSecret, "real-oauth-secret")
	if err != nil {
		t.Fatal(err)
	}
	_ = st.SetSetting(settingOAuth2ClientSecret, env)

	cfgWrong := platform.DefaultConfig()
	cfgWrong.ConfigDir = cfg.ConfigDir
	cfgWrong.Paths = cfg.Paths
	cfgWrong.Database = cfg.Database
	cfgWrong.Security = cfg.Security
	cfgWrong.Security.MasterKey = "different-wrong-master-key"
	cfgWrong.Auth = platform.AuthConfig{
		Local: platform.LocalAuthConfig{Enabled: boolPtr(true), RegistrationEnabled: boolPtr(false)},
		OAuth2: platform.OAuth2Config{
			Enabled: true, AuthURL: "https://oauth.example/auth", TokenURL: "https://oauth.example/token",
			UserinfoURL: "https://oauth.example/userinfo", ClientID: "cid",
		},
	}
	if err := cfgWrong.NormalizeAndValidate(); err != nil {
		t.Fatal(err)
	}
	wrongBox := testBox(t, cfgWrong)
	var logBuf bytes.Buffer
	logger := &platform.Logger{Logger: slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))}
	LoadRuntimeOverridesWithBoxAndLog(st, cfgWrong, wrongBox, logger)

	if cfgWrong.Auth.OAuth2.ClientSecret != "" {
		t.Fatalf("decrypt failure should clear live secret, got %q", cfgWrong.Auth.OAuth2.ClientSecret)
	}
	if cfgWrong.Auth.SecretLoadErrors[settingOAuth2ClientSecret] == "" {
		t.Fatalf("decrypt failure not recorded in SecretLoadErrors: %+v", cfgWrong.Auth.SecretLoadErrors)
	}
	logText := logBuf.String()
	if !strings.Contains(logText, settingOAuth2ClientSecret) || !strings.Contains(logText, "解密失败") {
		t.Fatalf("expected explicit decrypt failure warning in log, got %q", logText)
	}
	if strings.Contains(logText, env) || strings.Contains(logText, "real-oauth-secret") {
		t.Fatalf("log leaked ciphertext/plaintext secret: %q", logText)
	}

	auth := NewAuthService(st, cfgWrong, wrongBox, logger)
	if containsString(auth.ProviderNames(), "oauth2") {
		t.Fatalf("provider with undecryptable secret must be unavailable: %v", auth.ProviderNames())
	}
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")
	content := NewContentService(st, cfgWrong, logger, NewPublishLocks(), store.NewCache(64), nil)
	adm := NewAdminService(st, auth, cfgWrong, content, nil, wrongBox, logger, "test")
	viewRaw, _ := json.Marshal(adm.ConfigView())
	if strings.Contains(string(viewRaw), "real-oauth-secret") || strings.Contains(string(viewRaw), env) {
		t.Fatalf("config view leaked secret: %s", viewRaw)
	}
	var view map[string]any
	_ = json.Unmarshal(viewRaw, &view)
	oauth2 := view["auth"].(map[string]any)["oauth2"].(map[string]any)
	if oauth2["clientSecretState"] != "decrypt_failed" || oauth2["ready"] != false || oauth2["status"] != "error" {
		t.Fatalf("config view missing decrypt failure state: %+v", oauth2)
	}
	if oauth2["error"] == "" || oauth2["error"] == nil {
		t.Fatalf("config view missing provider error: %+v", oauth2)
	}
	warnings, _ := view["warnings"].([]any)
	if len(warnings) == 0 {
		t.Fatalf("expected config warnings for decrypt failure: %+v", view["warnings"])
	}
	_ = admin
}

func TestAdminOIDCAsyncInitFailureAndRetry(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), store.NewCache(64), nil)
	adm := NewAdminService(st, auth, cfg, content, nil, box, testLogger(), "test")

	oldRetry := oidcRetryInterval
	oidcRetryInterval = 40 * time.Millisecond
	defer func() { oidcRetryInterval = oldRetry }()

	var issuer string
	var failing atomic.Bool
	failing.Store(true)
	firstBlocked := make(chan struct{})
	releaseFirst := make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			close(firstBlocked)
			<-releaseFirst
		}
		if failing.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("idp unavailable"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                issuer,
			"authorization_endpoint":                issuer + "/auth",
			"token_endpoint":                        issuer + "/token",
			"jwks_uri":                              issuer + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	}))
	defer srv.Close()
	issuer = srv.URL

	patch := map[string]any{
		settingOIDCEnabled:      true,
		settingOIDCIssuerURL:    issuer,
		settingOIDCClientID:     "oidc-client",
		settingOIDCClientSecret: "oidc-secret",
	}
	start := time.Now()
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", patch); err != nil {
		t.Fatalf("enable OIDC: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 800*time.Millisecond {
		t.Fatalf("UpdateRuntimeConfig blocked on OIDC discovery: %v", elapsed)
	}
	select {
	case <-firstBlocked:
	case <-time.After(2 * time.Second):
		t.Fatal("background OIDC discovery did not start")
	}
	close(releaseFirst)

	// Wait for the first discovery attempt (503) to surface as an error status.
	var view map[string]any
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		raw, _ := json.Marshal(adm.ConfigView())
		_ = json.Unmarshal(raw, &view)
		oidc := view["auth"].(map[string]any)["oidc"].(map[string]any)
		if oidc["status"] == "error" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	oidc := view["auth"].(map[string]any)["oidc"].(map[string]any)
	if oidc["status"] != "error" || oidc["ready"] != false || oidc["error"] == "" || oidc["error"] == nil {
		t.Fatalf("OIDC failure status not surfaced: %+v", oidc)
	}
	if containsString(auth.ProviderNames(), "oidc") {
		t.Fatalf("failed OIDC provider should not be exposed as enabled: %v", auth.ProviderNames())
	}
	if warnings, _ := view["warnings"].([]any); len(warnings) == 0 {
		t.Fatalf("expected OIDC failure warning: %+v", view["warnings"])
	}

	// The IdP recovers; background retry should bring the provider ready.
	failing.Store(false)
	deadline = time.Now().Add(3 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		raw, _ := json.Marshal(adm.ConfigView())
		_ = json.Unmarshal(raw, &view)
		oidc = view["auth"].(map[string]any)["oidc"].(map[string]any)
		if oidc["status"] == "ready" && oidc["ready"] == true {
			ready = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !ready {
		t.Fatalf("OIDC did not recover after retry: %+v", oidc)
	}
	if !containsString(auth.ProviderNames(), "oidc") {
		t.Fatalf("recovered OIDC provider should be enabled: %v", auth.ProviderNames())
	}
	// Disabling stops the background retry loop and removes the provider.
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{settingOIDCEnabled: false}); err != nil {
		t.Fatalf("disable OIDC: %v", err)
	}
	if containsString(auth.ProviderNames(), "oidc") {
		t.Fatalf("OIDC still enabled after disable: %v", auth.ProviderNames())
	}
}

func TestPlatformAccessRestrictionsAndNestedNamespace(t *testing.T) {
	cfg := testConfig(t)
	cfg.Auth.Local.RegistrationEnabled = boolPtr(true)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	admin, _ := auth.CreateAdmin("admin", "admin12345", "", "")
	selfUser, _, err := auth.RegisterLocal("selfuser", "selfpass1", "", "", "127.0.0.1", "ua")
	if err != nil || !selfUser.SelfRegistered {
		t.Fatalf("register self user: %+v %v", selfUser, err)
	}
	ps := NewPlatformService(st, cfg, box, testLogger())

	// Self-registered accounts cannot create credentials or bindings.
	if _, err := ps.CreateCredential(selfUser, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "n", Secret: "s"}); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Fatalf("self-registered credential create should 403: %v", err)
	}
	cred, err := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: "gitlab", BaseURL: "https://gitlab.example.com", Name: "gl", Secret: "s"})
	if err != nil {
		t.Fatalf("admin create credential: %v", err)
	}
	if _, _, err := ps.CreateBinding(selfUser, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "main"}, ""); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Fatalf("self-registered binding create should 403: %v", err)
	}

	// URL policy: file:// and file://host are admin-only/local-only; non-admin
	// credentials reject loopback/link-local hosts but allow LAN Git hosts.
	if _, err := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "file://server/share/repo", Name: "unc", Secret: "s"}); err == nil {
		t.Fatal("admin file://host/share should be rejected")
	}
	if _, err := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "file:///tmp/local-repo", Name: "local", Secret: "s"}); err != nil {
		t.Fatalf("admin local file:/// should be allowed: %v", err)
	}
	normal := &model.User{ID: "usr_normal", Username: "normal", Role: model.RoleUser, Enabled: true, Trusted: true}
	if err := st.CreateUser(normal); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.CreateCredential(normal, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "file:///tmp/local-repo", Name: "n", Secret: "s"}); err == nil {
		t.Fatal("non-admin file:// should be rejected")
	}
	if _, err := ps.CreateCredential(normal, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "http://127.0.0.1:1998", Name: "n", Secret: "s"}); err == nil {
		t.Fatal("non-admin loopback baseUrl should be rejected")
	}
	if _, err := ps.CreateCredential(normal, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "http://192.168.10.5:3000", Name: "lan", Secret: "s"}); err != nil {
		t.Fatalf("non-admin LAN baseUrl should still be allowed: %v", err)
	}

	// Nested GitLab namespaces (subgroups) are supported end-to-end.
	var branchRequestPath string
	glSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		branchRequestPath = r.URL.EscapedPath()
		switch r.URL.EscapedPath() {
		case "/api/v4/projects/group%2Fsub%2Fdocs/repository/branches":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"name": "main", "default": true}, {"name": "dev"}})
		case "/api/v4/projects/group%2Fsub%2Fdocs":
			_ = json.NewEncoder(w).Encode(map[string]any{"default_branch": "main"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer glSrv.Close()
	nestedCred, err := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: "gitlab", BaseURL: glSrv.URL, Name: "gl-nested", Secret: "s"})
	if err != nil {
		t.Fatalf("create nested gitlab credential: %v", err)
	}
	branches, _, err := ps.ListCredentialBranches(admin, nestedCred.ID, "group/sub", "docs")
	if err != nil || len(branches) != 2 || branches[0].Name != "main" {
		t.Fatalf("nested owner branch listing should succeed: %+v %v", branches, err)
	}
	if branchRequestPath != "/api/v4/projects/group%2Fsub%2Fdocs/repository/branches" {
		t.Fatalf("GitLab project path encoding = %q", branchRequestPath)
	}
	binding, _, err := ps.CreateBinding(admin, "1.1.1.1", BindingInput{CredentialID: nestedCred.ID, Owner: "group/sub", Repo: "docs", Branch: "feature/x"}, "")
	if err != nil {
		t.Fatalf("nested owner binding should succeed: %v", err)
	}
	if binding.Owner != "group/sub" || binding.BranchKey != "feature%2Fx" {
		t.Fatalf("nested binding fields wrong: %+v", binding)
	}
}
