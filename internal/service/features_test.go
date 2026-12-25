package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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

func testCache() *store.Cache { return store.NewCache(256) }

func TestRegistrationApprovalAndTrustedFlags(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	admin := createTestAdmin(t, st, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	cfg.Auth.Local.RegistrationEnabled = boolPtr(true)
	// Default: approval required -> pending, disabled, no session.
	u, token, err := auth.RegisterLocal("alice", "alicepass1", "Alice", "", "2.2.2.2", "ua")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if token != "" || u.Enabled || !u.PendingApproval || !u.SelfRegistered || u.Trusted {
		t.Fatalf("pending account wrong: %+v token=%q", u, token)
	}
	if _, _, err := auth.LoginLocal(context.Background(), "alice", "alicepass1", "2.2.2.2", "ua"); err == nil || model.AsAPIError(err).HTTPStatus != 403 || !strings.Contains(model.AsAPIError(err).Message, "审批") {
		t.Fatalf("pending login should 403 with approval hint: %v", err)
	}
	adm := NewAdminService(st, auth, cfg, nil, nil, box, testLogger(), "test")
	if _, err := adm.ApproveUser(admin, "1.1.1.1", u.ID); err != nil {
		t.Fatalf("approve: %v", err)
	}
	appr, _ := st.GetUser(u.ID)
	if !appr.Enabled || appr.PendingApproval || appr.Trusted {
		t.Fatalf("approved account wrong: %+v", appr)
	}
	if _, _, err := auth.LoginLocal(context.Background(), "alice", "alicepass1", "2.2.2.2", "ua"); err != nil {
		t.Fatalf("approved login failed: %v", err)
	}
	// Status filter finds pending accounts.
	cfg.Auth.Local.RegistrationApproval = boolPtr(false)
	u2, tok2, err := auth.RegisterLocal("bob", "bobpass12", "Bob", "", "2.2.2.2", "ua")
	if err != nil || tok2 == "" || !u2.Enabled || u2.PendingApproval {
		t.Fatalf("registration without approval should be immediately usable: %+v token=%q err=%v", u2, tok2, err)
	}
	// Admin-created users are trusted by default.
	created, err := adm.CreateUser(admin, "1.1.1.1", UserInput{Username: "carol", Password: "carolpass1", Role: model.RoleUser})
	if err != nil || !created.Trusted {
		t.Fatalf("admin created user should be trusted: %+v %v", created, err)
	}
	// Trusted flag can be toggled without changing role; untrusted user is blocked from platform features.
	if _, err := adm.UpdateUser(admin, "1.1.1.1", created.ID, UserUpdateInput{Trusted: boolPtr(false)}); err != nil {
		t.Fatalf("update trusted: %v", err)
	}
	created, _ = st.GetUser(created.ID)
	ps := NewPlatformService(st, cfg, box, testLogger())
	if _, err := ps.CreateCredential(created, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "c", Secret: "s"}); err == nil || model.AsAPIError(err).HTTPStatus != 403 || !strings.Contains(model.AsAPIError(err).Message, "可信") {
		t.Fatalf("untrusted user should be 403: %v", err)
	}
	created.Trusted = true
	if _, err := ps.CreateCredential(created, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "c", Secret: "s"}); err != nil {
		t.Fatalf("trusted user should create credential: %v", err)
	}
	// Master switch disables platform features for non-admins (including trusted).
	cfg.Platform.UserFeaturesEnabled = boolPtr(false)
	if _, err := ps.CreateCredential(created, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "c2", Secret: "s"}); err == nil || model.AsAPIError(err).HTTPStatus != 403 || !strings.Contains(model.AsAPIError(err).Message, "关闭") {
		t.Fatalf("platform feature switch off should 403: %v", err)
	}
	if _, err := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "admin", Secret: "s"}); err != nil {
		t.Fatalf("admin should bypass feature switch: %v", err)
	}
	// Auditor cannot use platform features.
	auditor := &model.User{ID: "usr_aud", Username: "aud", Role: model.RoleAuditor, Enabled: true}
	if err := st.CreateUser(auditor); err != nil {
		t.Fatal(err)
	}
	cfg.Platform.UserFeaturesEnabled = boolPtr(true)
	if _, err := ps.CreateCredential(auditor, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "aud", Secret: "s"}); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Fatalf("auditor platform write should 403: %v", err)
	}
}

func TestPasswordPolicyAndQuotas(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	admin := createTestAdmin(t, st, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	adm := NewAdminService(st, auth, cfg, nil, nil, box, testLogger(), "test")
	cfg.Auth.Local.PasswordMinLength = 12
	cfg.Auth.Local.PasswordRequireUpper = true
	cfg.Auth.Local.PasswordRequireDigit = true
	cfg.Auth.Local.PasswordRequireSymbol = true
	if _, err := adm.CreateUser(admin, "1.1.1.1", UserInput{Username: "weak", Password: "password12345", Role: model.RoleUser}); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Fatalf("weak password should 400: %v", err)
	}
	if _, err := adm.CreateUser(admin, "1.1.1.1", UserInput{Username: "short", Password: "Aa1!short", Role: model.RoleUser}); err == nil || !strings.Contains(model.AsAPIError(err).Message, "12") {
		t.Fatalf("short password should mention min length: %v", err)
	}
	okUser, err := adm.CreateUser(admin, "1.1.1.1", UserInput{Username: "strong", Password: "StrongPass1!x", Role: model.RoleUser})
	if err != nil {
		t.Fatalf("strong password should pass: %v", err)
	}
	if err := adm.ResetPassword(admin, "1.1.1.1", okUser.ID, "weakpassword"); err == nil {
		t.Fatal("reset with weak password should fail")
	}
	// Quotas: per-user credential/binding limits, 0 = unlimited, admins exempt.
	cfg.Auth.Local.UserMaxCredentials = 1
	cfg.Auth.Local.UserMaxBindings = 1
	cfg.Hook.AutoSync = boolPtr(false)
	ps := NewPlatformService(st, cfg, box, testLogger())
	if _, err := ps.CreateCredential(okUser, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "c1", Secret: "s"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.CreateCredential(okUser, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "c2", Secret: "s"}); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Fatalf("credential quota should 409: %v", err)
	}
	if _, err := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "a1", Secret: "s"}); err != nil {
		t.Fatalf("admin should be exempt from quota: %v", err)
	}
	if _, err := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "a2", Secret: "s"}); err != nil {
		t.Fatalf("admin should be exempt from quota (2): %v", err)
	}
	creds, _ := ps.ListCredentials(okUser, false)
	if len(creds) != 1 {
		t.Fatalf("expected 1 credential: %+v", creds)
	}
	if _, _, err := ps.CreateBinding(okUser, "1.1.1.1", BindingInput{CredentialID: creds[0].ID, Owner: "o", Repo: "r", Branch: "master"}, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ps.CreateBinding(okUser, "1.1.1.1", BindingInput{CredentialID: creds[0].ID, Owner: "o", Repo: "r2", Branch: "master"}, ""); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Fatalf("binding quota should 409: %v", err)
	}
}

func TestVisibilityEnforcementAndGovernance(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	admin := createTestAdmin(t, st, cfg)
	owner := &model.User{ID: "usr_owner", Username: "owner", Role: model.RoleUser, Enabled: true, Trusted: true}
	allowed := &model.User{ID: "usr_allowed", Username: "allowed", Role: model.RoleUser, Enabled: true, Trusted: true}
	other := &model.User{ID: "usr_other", Username: "other", Role: model.RoleUser, Enabled: true, Trusted: true}
	for _, u := range []*model.User{owner, allowed, other} {
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
	}
	cfg.Hook.AutoSync = boolPtr(false)
	ps := NewPlatformService(st, cfg, box, testLogger())
	cred, err := ps.CreateCredential(owner, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "c", Secret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := ps.CreateBinding(owner, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "alice", Repo: "docs", Branch: "master", Visibility: "restricted"}, "")
	if err != nil {
		t.Fatalf("create binding: %v", err)
	}
	if b.Visibility != model.VisibilityRestricted {
		t.Fatalf("visibility = %q", b.Visibility)
	}
	// Default visibility applied when omitted.
	cfg.Content.DefaultVisibility = model.VisibilityLoggedIn
	bDefault, _, err := ps.CreateBinding(owner, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r2", Branch: "master"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if bDefault.Visibility != model.VisibilityLoggedIn {
		t.Fatalf("default visibility not applied: %q", bDefault.Visibility)
	}
	// Unknown users rejected.
	if _, err := ps.SetBindingVisibility(owner, "1.1.1.1", b.ID, "restricted", []string{"usr_missing"}, nil, true); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Fatalf("unknown user id should 400: %v", err)
	}
	if _, err := ps.SetBindingVisibility(owner, "1.1.1.1", b.ID, "restricted", nil, []string{"ghost"}, true); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Fatalf("unknown username should 400: %v", err)
	}
	// Non-owner non-admin cannot modify.
	if _, err := ps.SetBindingVisibility(other, "1.1.1.1", b.ID, "public", nil, nil, false); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Fatalf("non-owner should get 403: %v", err)
	}
	view, err := ps.SetBindingVisibility(owner, "1.1.1.1", b.ID, "restricted", []string{allowed.ID}, []string{"other"}, true)
	if err != nil {
		t.Fatalf("set visibility: %v", err)
	}
	if view.Visibility != "restricted" || len(view.Users) != 2 {
		t.Fatalf("visibility view wrong: %+v", view)
	}

	// Deployed content fixture.
	branchDir := filepath.Join(cfg.Paths.ProjectRoot, "alice", "docs", "master")
	writeFile(t, filepath.Join(branchDir, "gitage.push.json"), pushJSON("2026-12-17T08:00:00Z", "d"))
	writeFile(t, filepath.Join(branchDir, "docs", "index.md"), "# hello")
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), testCache(), &platform.GitRunner{})

	if content.BranchAccess(nil, "alice", "docs", "master") {
		t.Fatal("anonymous must not access restricted branch")
	}
	if content.BranchAccess(owner, "alice", "docs", "master") != true || content.BranchAccess(allowed, "alice", "docs", "master") != true || content.BranchAccess(other, "alice", "docs", "master") != true {
		t.Fatal("owner/allowed users should access restricted branch")
	}
	if !content.BranchAccess(admin, "alice", "docs", "master") {
		t.Fatal("admin should access restricted branch")
	}
	// Remove other from allowed list: now only owner/allowed/admin.
	if _, err := ps.SetBindingVisibility(owner, "1.1.1.1", b.ID, "restricted", []string{allowed.ID}, nil, true); err != nil {
		t.Fatal(err)
	}
	if content.BranchAccess(other, "alice", "docs", "master") {
		t.Fatal("removed user must not access restricted branch")
	}
	items, total, err := content.ListProjectsFor(other, "", "updatedAt", 1, 10)
	if err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("restricted branch leaked in listing: %+v total=%d err=%v", items, total, err)
	}
	items, total, _ = content.ListProjectsFor(allowed, "", "updatedAt", 1, 10)
	if total != 1 || len(items) != 1 {
		t.Fatalf("allowed user listing missing branch: total=%d", total)
	}
	// admin_only: only admin sees.
	vis := "admin_only"
	if _, err := ps.UpdateBinding(owner, "1.1.1.1", b.ID, BindingUpdateInput{Visibility: &vis}); err != nil {
		t.Fatal(err)
	}
	if content.BranchAccess(allowed, "alice", "docs", "master") || content.BranchAccess(owner, "alice", "docs", "master") {
		t.Fatal("admin_only must hide from owner/allowed")
	}
	if !content.BranchAccess(admin, "alice", "docs", "master") {
		t.Fatal("admin should see admin_only branch")
	}
	// logged_in: any logged-in viewer, not anonymous.
	vis = "logged_in"
	if _, err := ps.UpdateBinding(owner, "1.1.1.1", b.ID, BindingUpdateInput{Visibility: &vis}); err != nil {
		t.Fatal(err)
	}
	if content.BranchAccess(nil, "alice", "docs", "master") || !content.BranchAccess(other, "alice", "docs", "master") {
		t.Fatal("logged_in visibility wrong")
	}
	// Transfer binding ownership (admin only).
	if _, err := ps.TransferBinding(owner, "1.1.1.1", b.ID, other.ID, ""); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Fatalf("non-admin transfer should 403: %v", err)
	}
	transferred, err := ps.TransferBinding(admin, "1.1.1.1", b.ID, "", "other")
	if err != nil || transferred.OwnerUserID != other.ID {
		t.Fatalf("transfer failed: %+v %v", transferred, err)
	}
	if _, err := ps.TransferBinding(admin, "1.1.1.1", b.ID, "", "no-such-user"); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Fatalf("transfer to missing user should 400: %v", err)
	}
}

func TestCredentialToggleBlocksDeployAndHooks(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	admin := createTestAdmin(t, st, cfg)
	cfg.Hook.AutoSync = boolPtr(false)
	ps := NewPlatformService(st, cfg, box, testLogger())
	cred, _ := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "c", Secret: "s"})
	b, _, err := ps.CreateBinding(admin, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "master"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps.SetCredentialEnabled(admin, "1.1.1.1", cred.ID, false); err != nil {
		t.Fatal(err)
	}
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), testCache(), &platform.GitRunner{})
	d := NewDeployService(st, cfg, box, testLogger(), &platform.GitRunner{}, content, ps, NewPublishLocks())
	if _, err := d.TriggerManual(admin, "1.1.1.1", b); err == nil || model.AsAPIError(err).HTTPStatus != 409 {
		t.Fatalf("manual deploy with disabled credential should 409: %v", err)
	}
	// Webhook ignores bindings whose credential is disabled.
	ws := NewWebhookService(st, ps, cfg, testLogger())
	ws.Deploy = d
	payload := `{"ref":"refs/heads/master","repository":{"full_name":"o/r","name":"r","owner":{"login":"o","username":"o"}},"commits":[{"id":"abc"}]}`
	secret, _ := ps.BindingSecret(b)
	h := http.Header{}
	h.Set("X-Gitea-Event", "push")
	h.Set("X-Gitea-Delivery", "del-1")
	h.Set("X-Gitea-Signature", hmacHex([]byte(payload), secret))
	res := ws.Handle(context.Background(), h, "", []byte(payload), "1.1.1.1")
	if res.Status != 200 || !strings.Contains(res.Message, "credential disabled") {
		t.Fatalf("webhook with disabled credential should be ignored: %+v", res)
	}
	// Re-enable credential, disable binding -> ignore as disabled binding.
	_, _ = ps.SetCredentialEnabled(admin, "1.1.1.1", cred.ID, true)
	disabled := false
	if _, err := ps.UpdateBinding(admin, "1.1.1.1", b.ID, BindingUpdateInput{Enabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	h2 := http.Header{}
	h2.Set("X-Gitea-Event", "push")
	h2.Set("X-Gitea-Delivery", "del-2")
	h2.Set("X-Gitea-Signature", hmacHex([]byte(payload), secret))
	if res := ws.Handle(context.Background(), h2, "", []byte(payload), "1.1.1.1"); res.Status != 200 || !strings.Contains(res.Message, "binding disabled") {
		t.Fatalf("webhook for disabled binding should be ignored: %+v", res)
	}
	// AutoDeploy disabled also ignores webhook events.
	if _, err := ps.UpdateBinding(admin, "1.1.1.1", b.ID, BindingUpdateInput{Enabled: boolPtr(true), AutoDeploy: boolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	h3 := http.Header{}
	h3.Set("X-Gitea-Event", "push")
	h3.Set("X-Gitea-Delivery", "del-3")
	h3.Set("X-Gitea-Signature", hmacHex([]byte(payload), secret))
	if res := ws.Handle(context.Background(), h3, "", []byte(payload), "1.1.1.1"); res.Status != 200 || !strings.Contains(res.Message, "auto deploy disabled") {
		t.Fatalf("webhook for auto-deploy-disabled binding should be ignored: %+v", res)
	}
	// New bindings follow the runtime default autoDeploy policy.
	cfg.Deploy.AutoEnabledDefault = boolPtr(false)
	b2, _, err := ps.CreateBinding(admin, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r3", Branch: "master"}, "")
	if err != nil || b2.AutoDeploy {
		t.Fatalf("new binding should follow auto enabled default false: %+v %v", b2, err)
	}
}

func TestRecentUpdatesFiltersHiddenEntries(t *testing.T) {
	f := setupContentFixture(t)
	branchDir := filepath.Join(f.cfg.Paths.ProjectRoot, "alice", "docs", "master")
	outside := filepath.Join(t.TempDir(), "secret.md")
	writeFile(t, outside, "secret")
	_ = os.Symlink(outside, filepath.Join(branchDir, "docs", "link.md"))
	records := []store.FileMetaRecord{
		{Path: ".hidden.md", Date: "2026-12-20T10:00:00Z"},
		{Path: ".assets/style.css", Date: "2026-12-20T09:00:00Z"},
		{Path: "gitage.config.json", Date: "2026-12-20T08:00:00Z"},
		{Path: "gitage.push.json", Date: "2026-12-20T07:00:00Z"},
		{Path: "../outside.md", Date: "2026-12-20T06:00:00Z"},
		{Path: "sub/.hidden.md", Date: "2026-12-20T05:00:00Z"},
		{Path: "link.md", Date: "2026-12-20T04:00:00Z"},
		{Path: "guide.md", Date: "2026-12-19T10:00:00Z"},
		{Path: "deleted.md", Date: "2026-12-19T09:00:00Z"},
	}
	if err := f.st.UpsertFileMeta("alice", "docs", "master", records); err != nil {
		t.Fatal(err)
	}
	items, err := f.content.RecentUpdates("alice", "docs", "master", 50)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, it := range items {
		seen[it.Path] = true
	}
	if !seen["guide.md"] {
		t.Fatalf("visible file missing: %+v", items)
	}
	for _, bad := range []string{".hidden.md", ".assets/style.css", "gitage.config.json", "gitage.push.json", "../outside.md", "sub/.hidden.md", "link.md", "deleted.md"} {
		if seen[bad] {
			t.Errorf("recent updates leaked hidden/unsafe entry %q: %+v", bad, items)
		}
	}
	// Limit is applied after filtering.
	one, err := f.content.RecentUpdates("alice", "docs", "master", 1)
	if err != nil || len(one) != 1 || one[0].Path != "guide.md" {
		t.Fatalf("limit-after-filter wrong: %+v %v", one, err)
	}
}

func TestDefaultContentConfigTemplate(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), testCache(), &platform.GitRunner{})
	branchDir := filepath.Join(cfg.Paths.ProjectRoot, "o", "r", "master")
	writeFile(t, filepath.Join(branchDir, "gitage.push.json"), pushJSON("2026-12-17T08:00:00Z", "d"))
	writeFile(t, filepath.Join(branchDir, "site", "index.html"), "<h1>x</h1>")
	cfg.Content.DefaultPath = "site"
	cfg.Content.DefaultIndex = "index.html"
	ov, err := content.Overview("o", "r", "master")
	if err != nil {
		t.Fatal(err)
	}
	if ov.PageConfig.ContentRoot != "site" || ov.PageConfig.Index != "index.html" || !ov.PageConfig.HasIndex {
		t.Fatalf("default template not applied: %+v", ov.PageConfig)
	}
}

func TestIndexBranchFallbackUsesDefaultTemplatePath(t *testing.T) {
	repo := newLocalRepo(t)
	repo.write("site/index.md", "# Site")
	repo.write("site/guide.md", "# Guide")
	repo.commit("site pages")
	repo.push("master")

	env := setupDeployEnv(t, repo, "master", model.FileInfoIndexed)
	env.cfg.Content.DefaultPath = "site"
	task := env.addTask("push", "refs/heads/master", "master", "idx-default")
	env.deploy.RunTaskNow(task.ID)
	if done, _ := env.st.GetDeployTask(task.ID); done == nil || done.Status != model.TaskSuccess {
		t.Fatalf("deploy failed: %+v", done)
	}

	// Force loadBranch to fail at index time so IndexBranch uses the worktree
	// config fallback (missing) -> runtime default template path ("site").
	if err := os.Remove(filepath.Join(env.cfg.Paths.ProjectRoot, "o", "r", "master", "gitage.push.json")); err != nil {
		t.Fatal(err)
	}
	if err := env.st.ClearFileMetaForBranch("o", "r", "master"); err != nil {
		t.Fatal(err)
	}
	if err := env.content.IndexBranch(context.Background(), "o", "r", "master"); err != nil {
		t.Fatalf("index branch with default template fallback: %v", err)
	}
	metas, err := env.st.GetFileMetaMap("o", "r", "master", []string{"index.md", "guide.md"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"index.md", "guide.md"} {
		if metas[p].User != "Test Author" {
			t.Errorf("fallback index meta for %s missing/wrong: %+v", p, metas[p])
		}
	}
}

func TestDeployFailureNotification(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	var hits int32
	var got DeployFailureNotification
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		_ = json.NewDecoder(r.Body).Decode(&got)
		mu.Unlock()
		n := atomic.AddInt32(&hits, 1)
		if n == 1 {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	// SSRF validation rejects loopback unless explicitly allowed.
	if err := ValidateDeployNotifyURL(srv.URL); err == nil {
		t.Fatal("loopback notify URL should be rejected by SSRF policy")
	}
	if err := ValidateDeployNotifyURL("ftp://x"); err == nil {
		t.Fatal("non-http notify URL should be rejected")
	}
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), testCache(), &platform.GitRunner{})
	ps := NewPlatformService(st, cfg, box, testLogger())
	d := NewDeployService(st, cfg, box, testLogger(), &platform.GitRunner{}, content, ps, NewPublishLocks())
	d.NotifyAllowLoopbackForTest = true
	d.NotifyRetryBaseDelay = 5 * time.Millisecond
	cfg.Notify.DeployFailureWebhookURL = srv.URL
	task := model.DeployTask{ID: "task_notify", Owner: "o", Repo: "r", Branch: "master", Status: model.TaskQueued}
	d.notifyDeployFailure(task, "boom secret-token")
	deadline := time.Now().Add(3 * time.Second)
	for atomic.LoadInt32(&hits) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if atomic.LoadInt32(&hits) < 2 {
		t.Fatalf("expected retry after 500, hits=%d", atomic.LoadInt32(&hits))
	}
	if got.Event != "deploy.failed" || got.TaskID != "task_notify" || got.Owner != "o" || got.Repo != "r" || got.Branch != "master" || !strings.Contains(got.Error, "boom") {
		t.Fatalf("notification payload wrong: %+v", got)
	}
}

func TestHookAutoSync(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	admin := createTestAdmin(t, st, cfg)
	var mu sync.Mutex
	hookURLStored := ""
	hookCreates, hookDeletes := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/hooks"):
			if hookURLStored == "" {
				_ = json.NewEncoder(w).Encode([]any{})
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "7", "config": map[string]any{"url": hookURLStored}}})
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/hooks"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			hookURLStored = body["config"].(map[string]any)["url"].(string)
			hookCreates++
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "7"})
		case r.Method == "PATCH" && strings.Contains(r.URL.Path, "/hooks/"):
			hookURLStored = cfg.PublicURL() + "/hook/"
			w.WriteHeader(200)
		case r.Method == "DELETE" && strings.Contains(r.URL.Path, "/hooks/"):
			hookURLStored = ""
			hookDeletes++
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	cfg.Hook.AutoSync = boolPtr(false)
	ps := NewPlatformService(st, cfg, box, testLogger())
	cred, err := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: model.PlatformGitea, BaseURL: srv.URL, Name: "c", Secret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := ps.CreateBinding(admin, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "master"}, "")
	if err != nil {
		t.Fatal(err)
	}
	// Auto-sync disabled -> SyncAllHooks is a no-op.
	if summary := ps.SyncAllHooks(context.Background(), admin, "1.1.1.1"); !summary.Disabled || hookCreates != 0 {
		t.Fatalf("auto sync disabled should skip: %+v", summary)
	}
	cfg.Hook.AutoSync = boolPtr(true)
	summary := ps.SyncAllHooks(context.Background(), admin, "1.1.1.1")
	if summary.Synced != 1 || summary.Failed != 0 || hookCreates != 1 {
		t.Fatalf("sync all hooks failed: %+v creates=%d", summary, hookCreates)
	}
	// Idempotent: second run updates instead of creating.
	summary = ps.SyncAllHooks(context.Background(), admin, "1.1.1.1")
	if summary.Synced != 1 || summary.Failed != 0 || hookCreates != 1 {
		t.Fatalf("second sync should be idempotent: %+v creates=%d", summary, hookCreates)
	}
	// Disable binding -> hook removed and metadata cleared. Pause auto-sync
	// goroutines so this assertion is deterministic.
	cfg.Hook.AutoSync = boolPtr(false)
	disabled := false
	if _, err := ps.UpdateBinding(admin, "1.1.1.1", b.ID, BindingUpdateInput{Enabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	cfg.Hook.AutoSync = boolPtr(true)
	summary = ps.SyncAllHooks(context.Background(), admin, "1.1.1.1")
	if summary.Deleted != 1 || hookDeletes != 1 {
		t.Fatalf("disabled binding hook should be deleted: %+v deletes=%d", summary, hookDeletes)
	}
	after, _ := st.GetBinding(b.ID)
	if after.WebhookID != "" || after.HookURL != "" {
		t.Fatalf("hook metadata not cleared: %+v", after)
	}
}

func TestAdminSessionsAndRetentionCleanup(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	admin := createTestAdmin(t, st, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	adm := NewAdminService(st, auth, cfg, nil, nil, box, testLogger(), "test")
	user := &model.User{ID: "usr_sess", Username: "sess", Role: model.RoleUser, Enabled: true, Trusted: true}
	if err := st.CreateUser(user); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		raw := "raw-session-token-" + string(rune('a'+i))
		if err := st.CreateSession(&model.Session{IDHash: platform.HashSessionID(raw), UserID: user.ID, ExpiresAt: time.Now().UTC().Add(time.Hour), CreatedAt: time.Now().UTC(), IP: "2.2.2.2", UserAgent: "ua"}); err != nil {
			t.Fatal(err)
		}
	}
	sessions, err := adm.ListSessions(user.ID, "")
	if err != nil || len(sessions) != 2 {
		t.Fatalf("list sessions: %+v %v", sessions, err)
	}
	if sessions[0].Username != "sess" || sessions[0].ID == "" {
		t.Fatalf("session view wrong: %+v", sessions[0])
	}
	if err := adm.RevokeSession(admin, "1.1.1.1", sessions[0].ID); err != nil {
		t.Fatalf("revoke session: %v", err)
	}
	sessions, _ = adm.ListSessions(user.ID, "")
	if len(sessions) != 1 {
		t.Fatalf("session not revoked: %+v", sessions)
	}
	n, err := adm.RevokeUserSessions(admin, "1.1.1.1", user.ID, "")
	if err != nil || n != 1 {
		t.Fatalf("revoke all: n=%d err=%v", n, err)
	}
	// Retention cleanup: audit rows older than retention removed, recent kept.
	old := time.Now().UTC().Add(-200 * 24 * time.Hour)
	for i := 0; i < 3; i++ {
		_ = st.AppendAudit(&model.AuditLog{Action: "test.audit", Target: "x", CreatedAt: old.Add(time.Duration(i) * time.Minute)})
	}
	_ = st.AppendAudit(&model.AuditLog{Action: "test.audit", Target: "recent"})
	cfg.Audit.RetentionDays = 180
	RunRetentionCleanup(st, cfg, testLogger())
	_, total, _ := st.ListAuditLogs(store.AuditFilter{Action: "test.audit", Page: 1, PageSize: 100})
	// The revoke/revoke_user audits above happened "now"; older test.audit rows should be gone.
	var recentCount int
	logs, _, _ := st.ListAuditLogs(store.AuditFilter{Action: "test.audit", Page: 1, PageSize: 100})
	for _, l := range logs {
		if l.Target == "recent" {
			recentCount++
		}
		if l.Target == "x" {
			t.Errorf("old audit row should be cleaned: %+v", l)
		}
	}
	if total != 1 || recentCount != 1 {
		t.Fatalf("audit retention wrong: total=%d recent=%d", total, recentCount)
	}
	// Deploy task retention: terminal tasks older than cutoff removed, queued kept.
	cfg.Hook.AutoSync = boolPtr(false)
	ps := NewPlatformService(st, cfg, box, testLogger())
	cred, _ := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: "gitea", BaseURL: "https://git.example.com", Name: "r", Secret: "s"})
	b, _, err := ps.CreateBinding(admin, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "master"}, "")
	if err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().UTC().Add(-200 * 24 * time.Hour).Format(time.RFC3339Nano)
	for _, id := range []string{"task_old_1", "task_old_2", "task_new"} {
		if err := st.CreateDeployTask(&model.DeployTask{ID: id, RepositoryBindingID: b.ID, Status: model.TaskQueued, CreatedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"task_old_1", "task_old_2"} {
		if err := st.FinishTask(id, model.TaskSuccess, "", "abc"); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB.Exec(`UPDATE deploy_task SET finished_at = ?, created_at = ? WHERE id = ?`, oldTime, oldTime, id); err != nil {
			t.Fatal(err)
		}
	}
	cfg.Deploy.RetentionDays = 90
	cfg.Deploy.MaxTasks = 1000
	RunRetentionCleanup(st, cfg, testLogger())
	_, taskTotal, _ := st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 100})
	if taskTotal != 1 {
		t.Fatalf("deploy retention expected 1 remaining task, got %d", taskTotal)
	}
}

func TestRuntimeConfigNewKeysValidationAndPersistence(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	admin := createTestAdmin(t, st, cfg)
	auth := NewAuthService(st, cfg, box, testLogger())
	content := NewContentService(st, cfg, testLogger(), NewPublishLocks(), testCache(), &platform.GitRunner{})
	ps := NewPlatformService(st, cfg, box, testLogger())
	deploy := NewDeployService(st, cfg, box, testLogger(), &platform.GitRunner{}, content, ps, NewPublishLocks())
	adm := NewAdminService(st, auth, cfg, content, deploy, box, testLogger(), "test")
	adm.PlatformSvc = ps

	bad := []map[string]any{
		{"content.default_visibility": "nope"},
		{"deploy.max_concurrent": 99},
		{"deploy.max_concurrent": 0},
		{"security.session_ttl_hours": 0},
		{"security.login_rate_limit": 5000},
		{"auth.local.password_min_length": 4},
		{"auth.local.password_min_length": 100},
		{"auth.local.user_max_credentials": -1},
		{"audit.retention_days": -1},
		{"site.timezone": "Not/AZone"},
		{"server.public_url": "ftp://x"},
		{"notify.deploy_failure_webhook_url": "http://127.0.0.1:9/hook"},
		{"content.default_path": "../escape"},
		{"content.default_ignore": []string{"../bad"}},
		{"content.default_type": "unknown-type"},
	}
	for _, patch := range bad {
		if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", patch); err == nil {
			t.Errorf("invalid patch should fail: %+v", patch)
		}
	}
	if err := adm.UpdateRuntimeConfig(admin, "1.1.1.1", map[string]any{
		"content.allow_download":            true,
		"content.allow_anonymous":           false,
		"content.default_visibility":        "logged_in",
		"content.default_path":              "site",
		"content.default_ignore":            []string{"*.tmp", "secret"},
		"deploy.max_concurrent":             5,
		"deploy.auto_enabled_default":       false,
		"deploy.retention_days":             30,
		"deploy.max_tasks":                  500,
		"hook.auto_sync":                    false,
		"hook.verify_signature":             false,
		"notify.deploy_failure_webhook_url": "https://hooks.example.com/deploy",
		"platform.user_features_enabled":    false,
		"security.session_ttl_hours":        24,
		"security.login_rate_limit":         7,
		"auth.local.registration_approval":  false,
		"auth.local.password_min_length":    10,
		"auth.local.password_require_upper": true,
		"auth.local.user_max_credentials":   3,
		"auth.local.user_max_bindings":      4,
		"site.maintenance_mode":             true,
		"site.maintenance_message":          "维护中",
		"site.announcement":                 "公告内容",
		"site.timezone":                     "Asia/Shanghai",
		"server.public_url":                 "https://g.example.com/",
		"audit.retention_days":              60,
	}); err != nil {
		t.Fatalf("valid patch failed: %v", err)
	}
	if !cfg.AllowDownload() || cfg.AllowAnonymous() || cfg.DefaultVisibility() != "logged_in" || cfg.DeployMaxConcurrent() != 5 || cfg.DeployAutoEnabledDefault() || cfg.DeployRetentionDays() != 30 || cfg.DeployMaxTasks() != 500 || cfg.HookAutoSync() || cfg.HookVerifySignature() || cfg.UserFeaturesEnabled() || cfg.SessionTTLHours() != 24 || cfg.LoginRateLimitValue() != 7 || cfg.RegistrationApprovalRequired() || cfg.PasswordPolicy().MinLength != 10 || !cfg.PasswordPolicy().RequireUpper || cfg.UserMaxCredentials() != 3 || cfg.UserMaxBindings() != 4 || !cfg.MaintenanceMode() || cfg.MaintenanceMessage() != "维护中" || cfg.Announcement() != "公告内容" || cfg.SiteTimezone() != "Asia/Shanghai" || cfg.PublicURL() != "https://g.example.com" || cfg.AuditRetentionDays() != 60 || cfg.DeployFailureWebhookURL() != "https://hooks.example.com/deploy" {
		t.Fatalf("runtime config not applied: %+v", cfg.RuntimeSnapshot())
	}
	if cfg.DefaultBranchConfig().Path != "site" || len(cfg.DefaultBranchConfig().Ignore) != 2 {
		t.Fatalf("default branch config template wrong: %+v", cfg.DefaultBranchConfig())
	}
	// New config instance loads persisted overrides from SQLite.
	cfg2 := testConfig(t)
	LoadRuntimeOverridesWithBox(st, cfg2, box)
	if !cfg2.AllowDownload() || cfg2.DefaultVisibility() != "logged_in" || cfg2.DeployMaxConcurrent() != 5 || !cfg2.MaintenanceMode() || cfg2.SiteTimezone() != "Asia/Shanghai" || cfg2.SessionTTLHours() != 24 || cfg2.HookVerifySignature() {
		t.Fatalf("persisted overrides not reloaded: %+v", cfg2.RuntimeSnapshot())
	}
	// Config view exposes the new values.
	view := adm.ConfigView()
	if view["content"].(map[string]any)["allowDownload"] != true || view["server"].(map[string]any)["publicUrl"] != "https://g.example.com" || view["hook"].(map[string]any)["verifySignature"] != false {
		t.Fatalf("config view missing new fields: %+v", view)
	}
}
