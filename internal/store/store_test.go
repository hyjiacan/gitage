package store

import (
	"path/filepath"
	"testing"
	"time"

	"gitage/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestUserAndIdentityCRUD(t *testing.T) {
	st := newTestStore(t)
	u := &model.User{ID: "usr_1", Username: "Alice", PasswordHash: "hash", DisplayName: "Alice", Role: model.RoleAdmin, Enabled: true}
	if err := st.CreateUser(u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	// Case-insensitive unique username.
	dup := &model.User{ID: "usr_2", Username: "alice", Role: model.RoleUser, Enabled: true}
	if err := st.CreateUser(dup); err == nil {
		t.Fatal("expected duplicate username error")
	}
	got, err := st.GetUserByUsername("ALICE")
	if err != nil || got == nil || got.ID != "usr_1" {
		t.Fatalf("get user: %+v %v", got, err)
	}
	if n, err := st.CountEnabledAdmins(); err != nil || n != 1 {
		t.Fatalf("count admins: %d %v", n, err)
	}
	u.DisplayName = "Alice A"
	u.Enabled = false
	if err := st.UpdateUser(u); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.CountEnabledAdmins(); n != 0 {
		t.Fatalf("disabled admin counted: %d", n)
	}
	u.Enabled = true
	_ = st.UpdateUser(u)
	u2 := &model.User{ID: "usr_2b", Username: "bob", DisplayName: "Bob", Role: model.RoleUser, Enabled: true}
	_ = st.CreateUser(u2)
	users, total, err := st.ListUsers("bob", 0, 10)
	if err != nil || total != 1 || len(users) != 1 || users[0].Username != "bob" {
		t.Fatalf("list users: %+v total=%d err=%v", users, total, err)
	}
	idents, _ := st.ListIdentitiesByUser(u.ID)
	if len(idents) != 0 {
		t.Fatal("expected no identities")
	}
	ident := &model.AuthIdentity{ID: "idn_1", UserID: u.ID, Provider: "oidc", Subject: "sub-1", Email: "a@x.com"}
	if err := st.CreateIdentity(ident); err != nil {
		t.Fatalf("create identity: %v", err)
	}
	found, err := st.GetIdentityBySubject("oidc", "sub-1")
	if err != nil || found == nil || found.UserID != u.ID {
		t.Fatalf("get identity: %+v %v", found, err)
	}
	users, _, _ = st.ListUsers("", 0, 10)
	for _, usr := range users {
		if usr.ID == u.ID && len(usr.Identities) != 1 {
			t.Fatalf("identities not joined: %+v", usr)
		}
	}
	if err := st.DeleteUser(u.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.GetUser(u.ID); got != nil {
		t.Fatal("user should be deleted")
	}
	if found, _ := st.GetIdentityBySubject("oidc", "sub-1"); found != nil {
		t.Fatal("identity should cascade delete")
	}
}

func TestListUsersBatchIdentities(t *testing.T) {
	st := newTestStore(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	users := []*model.User{
		{ID: "usr_a", Username: "alpha", Role: model.RoleUser, Enabled: true, CreatedAt: base},
		{ID: "usr_b", Username: "bravo", Role: model.RoleUser, Enabled: true, CreatedAt: base.Add(time.Minute)},
		{ID: "usr_c", Username: "charlie", Role: model.RoleUser, Enabled: true, CreatedAt: base.Add(2 * time.Minute)},
	}
	for _, u := range users {
		if err := st.CreateUser(u); err != nil {
			t.Fatalf("create user: %v", err)
		}
	}
	for _, id := range []*model.AuthIdentity{
		{ID: "idn_a2", UserID: "usr_a", Provider: "oidc", Subject: "a2", CreatedAt: base.Add(2 * time.Hour)},
		{ID: "idn_a1", UserID: "usr_a", Provider: "ldap", Subject: "a1", CreatedAt: base.Add(time.Hour)},
		{ID: "idn_c1", UserID: "usr_c", Provider: "oidc", Subject: "c1", CreatedAt: base.Add(3 * time.Hour)},
	} {
		if err := st.CreateIdentity(id); err != nil {
			t.Fatalf("create identity: %v", err)
		}
	}
	got, total, err := st.ListUsers("", 0, 10)
	if err != nil || total != 3 || len(got) != 3 {
		t.Fatalf("list users: total=%d len=%d err=%v", total, len(got), err)
	}
	if len(got[0].Identities) != 2 || got[0].Identities[0].ID != "idn_a1" || got[0].Identities[1].ID != "idn_a2" {
		t.Fatalf("usr_a identities/order wrong: %+v", got[0].Identities)
	}
	if len(got[1].Identities) != 0 {
		t.Fatalf("usr_b identities should be empty: %+v", got[1].Identities)
	}
	if len(got[2].Identities) != 1 || got[2].Identities[0].ID != "idn_c1" {
		t.Fatalf("usr_c identities wrong: %+v", got[2].Identities)
	}
	// Page containing only one user still joins that user's identities.
	page, total, err := st.ListUsers("", 1, 1)
	if err != nil || total != 3 || len(page) != 1 || page[0].ID != "usr_b" || len(page[0].Identities) != 0 {
		t.Fatalf("paged list users: %+v total=%d err=%v", page, total, err)
	}
	page, _, err = st.ListUsers("", 2, 1)
	if err != nil || len(page) != 1 || page[0].ID != "usr_c" || len(page[0].Identities) != 1 {
		t.Fatalf("paged list users 2: %+v err=%v", page, err)
	}
}

func TestSessions(t *testing.T) {
	st := newTestStore(t)
	u := &model.User{ID: "usr_1", Username: "admin", Role: model.RoleAdmin, Enabled: true}
	_ = st.CreateUser(u)
	sess := &model.Session{IDHash: "hash1", UserID: u.ID, ExpiresAt: time.Now().Add(time.Hour), UserAgent: "ua", IP: "127.0.0.1"}
	if err := st.CreateSession(sess); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetSession("hash1")
	if err != nil || got == nil || got.UserID != u.ID {
		t.Fatalf("get session: %+v %v", got, err)
	}
	if err := st.TouchSession("hash1", time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	list, _ := st.ListSessionsByUser(u.ID)
	if len(list) != 1 {
		t.Fatalf("list sessions: %d", len(list))
	}
	// Expired session cleanup.
	_ = st.CreateSession(&model.Session{IDHash: "hash2", UserID: u.ID, ExpiresAt: time.Now().Add(-time.Hour)})
	if err := st.DeleteExpiredSessions(); err != nil {
		t.Fatal(err)
	}
	if s, _ := st.GetSession("hash2"); s != nil {
		t.Fatal("expired session not deleted")
	}
	_ = st.CreateSession(&model.Session{IDHash: "hash3", UserID: u.ID, ExpiresAt: time.Now().Add(time.Hour)})
	_ = st.DeleteSessionsByUser(u.ID, "hash1")
	if s, _ := st.GetSession("hash1"); s == nil {
		t.Fatal("kept session should remain")
	}
	if s, _ := st.GetSession("hash3"); s != nil {
		t.Fatal("other session should be deleted")
	}
	// Variable-width RFC3339Nano expiry values: a second-precision timestamp in
	// the current second sorts lexicographically after a fractional now string
	// ("...:SSZ" > "...:SS.xxxZ"), but it is already expired.
	sec := time.Now().UTC().Truncate(time.Second)
	for !time.Now().UTC().After(sec) {
		time.Sleep(time.Microsecond)
	}
	if _, err := st.DB.Exec(`INSERT INTO session (id_hash, user_id, expires_at, created_at, user_agent, ip) VALUES (?,?,?,?,?,?)`,
		"hash_sec", u.ID, sec.Format(time.RFC3339), timeStr(sec), "", ""); err != nil {
		t.Fatalf("insert variable-width session: %v", err)
	}
	_ = st.CreateSession(&model.Session{IDHash: "hash_future", UserID: u.ID, ExpiresAt: time.Now().Add(time.Hour)})
	list, err = st.ListSessionsByUser(u.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, sess := range list {
		if sess.IDHash == "hash_sec" {
			t.Fatalf("expired second-precision session listed as active: %+v", list)
		}
	}
	foundFuture := false
	for _, sess := range list {
		if sess.IDHash == "hash_future" {
			foundFuture = true
		}
	}
	if !foundFuture {
		t.Fatalf("future session missing: %+v", list)
	}
	if err := st.DeleteExpiredSessions(); err != nil {
		t.Fatal(err)
	}
	if s, _ := st.GetSession("hash_sec"); s != nil {
		t.Fatal("expired second-precision session not deleted")
	}
	if s, _ := st.GetSession("hash_future"); s == nil {
		t.Fatal("future session should remain")
	}
}

func TestCredentialsAndBindings(t *testing.T) {
	st := newTestStore(t)
	u := &model.User{ID: "usr_1", Username: "admin", Role: model.RoleAdmin, Enabled: true}
	_ = st.CreateUser(u)
	c := &model.PlatformCredential{ID: "cred_1", Platform: "gitea", BaseURL: "https://git.x", AuthType: "token", SecretEnc: "v1:x:y:z", Name: "prod", OwnerUserID: u.ID}
	if err := st.CreateCredential(c); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateCredential(&model.PlatformCredential{ID: "cred_2", Platform: "gitea", BaseURL: "https://git.x", AuthType: "token", SecretEnc: "enc", Name: "prod"}); err == nil {
		t.Fatal("expected unique credential conflict")
	}
	got, err := st.GetCredential("cred_1")
	if err != nil || got == nil || got.SecretEnc != "v1:x:y:z" || got.OwnerUserID != u.ID {
		t.Fatalf("get credential: %+v %v", got, err)
	}
	views, err := st.ListCredentials(u.ID)
	if err != nil || len(views) != 1 || views[0].OwnerName != "admin" {
		t.Fatalf("list credentials: %+v %v", views, err)
	}
	secret, platformName, base, authType, username, err := st.CredentialSecret("cred_1")
	if err != nil || secret != "v1:x:y:z" || platformName != "gitea" || base != "https://git.x" || authType != "token" || username != "" {
		t.Fatalf("credential secret: %s %s %s %s %s %v", secret, platformName, base, authType, username, err)
	}
	b := &model.RepositoryBinding{ID: "bind_1", CredentialID: "cred_1", Owner: "o", Repo: "r", Branch: "feature/x", BranchKey: "feature%2Fx", Enabled: true, OwnerUserID: u.ID}
	if err := st.CreateBinding(b); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateBinding(&model.RepositoryBinding{ID: "bind_2", CredentialID: "cred_1", Owner: "o", Repo: "r", Branch: "feature/x", BranchKey: "feature%2Fx", Enabled: true}); err == nil {
		t.Fatal("expected binding unique conflict")
	}
	// Different branch on same repo is allowed.
	if err := st.CreateBinding(&model.RepositoryBinding{ID: "bind_3", CredentialID: "cred_1", Owner: "o", Repo: "r", Branch: "master", BranchKey: "master", Enabled: true, OwnerUserID: u.ID}); err != nil {
		t.Fatalf("multi-branch binding should be allowed: %v", err)
	}
	gotB, err := st.GetBinding("bind_1")
	if err != nil || gotB == nil || gotB.CredentialName != "prod" || gotB.Platform != "gitea" || gotB.BranchKey != "feature%2Fx" {
		t.Fatalf("get binding: %+v %v", gotB, err)
	}
	byRepo, _ := st.ListBindingsByRepo("o", "r")
	if len(byRepo) != 2 {
		t.Fatalf("list bindings by repo: %d", len(byRepo))
	}
	// Cannot delete credential in use.
	if err := st.DeleteCredential("cred_1"); err == nil {
		t.Fatal("credential in use should not be deletable")
	}
	_ = st.DeleteBinding("bind_1")
	_ = st.DeleteBinding("bind_3")
	if err := st.DeleteCredential("cred_1"); err != nil {
		t.Fatalf("delete credential: %v", err)
	}
}

func TestDeployTasks(t *testing.T) {
	st := newTestStore(t)
	_ = st.CreateUser(&model.User{ID: "u1", Username: "owner", Role: model.RoleUser, Enabled: true})
	_ = st.CreateCredential(&model.PlatformCredential{ID: "cred_1", Platform: "gitea", BaseURL: "https://git.x", AuthType: "token", SecretEnc: "enc", Name: "p"})
	_ = st.CreateBinding(&model.RepositoryBinding{ID: "bind_1", CredentialID: "cred_1", Owner: "o", Repo: "r", Branch: "master", BranchKey: "master", Enabled: true, OwnerUserID: "u1"})
	t1 := &model.DeployTask{ID: "task_1", RepositoryBindingID: "bind_1", DeliveryID: "d1", Event: "push", Ref: "refs/heads/master", Branch: "master", Status: model.TaskQueued, PushJSON: `{"ref":"refs/heads/master"}`}
	if err := st.CreateDeployTask(t1); err != nil {
		t.Fatal(err)
	}
	// Duplicate delivery.
	dup := &model.DeployTask{ID: "task_dup", RepositoryBindingID: "bind_1", DeliveryID: "d1", Status: model.TaskQueued}
	if err := st.CreateDeployTask(dup); err != ErrDuplicateDelivery {
		t.Fatalf("expected duplicate delivery error, got %v", err)
	}
	// Same delivery id across different bindings is allowed (unique per binding).
	_ = st.CreateBinding(&model.RepositoryBinding{ID: "bind_2", CredentialID: "cred_1", Owner: "o", Repo: "r", Branch: "dev", BranchKey: "dev", Enabled: true})
	if err := st.CreateDeployTask(&model.DeployTask{ID: "task_other", RepositoryBindingID: "bind_2", DeliveryID: "d1", Status: model.TaskQueued}); err != nil {
		t.Fatalf("different binding duplicate: %v", err)
	}
	// Empty delivery ids do not collide.
	if err := st.CreateDeployTask(&model.DeployTask{ID: "task_m1", RepositoryBindingID: "bind_1", Event: "manual", Status: model.TaskQueued}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateDeployTask(&model.DeployTask{ID: "task_m2", RepositoryBindingID: "bind_1", Event: "manual", Status: model.TaskQueued}); err != nil {
		t.Fatalf("manual tasks without delivery should be allowed: %v", err)
	}
	// Active task + claim.
	active, err := st.GetActiveTask("o", "r", "master")
	if err != nil || active == nil {
		t.Fatalf("active task: %+v %v", active, err)
	}
	ok, err := st.ClaimTask("task_1")
	if err != nil || !ok {
		t.Fatalf("claim failed: %v %v", ok, err)
	}
	claimed, _ := st.GetDeployTask("task_1")
	if claimed.Progress != 5 || claimed.ProgressStage != model.DeployStagePreparing {
		t.Fatalf("claim should set initial progress: %+v", claimed)
	}
	if ok2, _ := st.ClaimTask("task_1"); ok2 {
		t.Fatal("double claim should fail")
	}
	if err := st.UpdateTaskProgress("task_1", 65, model.DeployStageBuilding, "构建发布副本"); err != nil {
		t.Fatalf("update progress: %v", err)
	}
	progressed, _ := st.GetDeployTask("task_1")
	if progressed.Progress != 65 || progressed.ProgressStage != model.DeployStageBuilding || progressed.ProgressDetail != "构建发布副本" {
		t.Fatalf("updated progress: %+v", progressed)
	}
	// Running reset.
	if n, err := st.ResetRunningToQueued(); err != nil || n != 1 {
		t.Fatalf("reset running: %d %v", n, err)
	}
	reset, _ := st.GetDeployTask("task_1")
	if reset.Progress != 0 || reset.ProgressStage != model.DeployStageQueued {
		t.Fatalf("reset should clear progress: %+v", reset)
	}
	// Finish failed then retry.
	_, _ = st.ClaimTask("task_1")
	if err := st.FinishTask("task_1", model.TaskFailed, "boom", "abc123"); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetDeployTask("task_1")
	if got.Status != model.TaskFailed || got.Error != "boom" || got.CommitAfter != "abc123" || got.FinishedAt.IsZero() {
		t.Fatalf("finished task: %+v", got)
	}
	if ok, err := st.RetryTask("task_1"); err != nil || !ok {
		t.Fatalf("retry failed: %v %v", ok, err)
	}
	got, _ = st.GetDeployTask("task_1")
	if got.Status != model.TaskQueued || got.Attempt != 1 || got.Error != "" {
		t.Fatalf("retried task: %+v", got)
	}
	if ok, _ := st.RetryTask("task_1"); ok {
		t.Fatal("retry of queued task should fail")
	}
	// Success finishes at 100% and clamps progress values.
	if ok, err := st.ClaimTask("task_m1"); err != nil || !ok {
		t.Fatalf("claim task_m1: %v %v", ok, err)
	}
	if err := st.UpdateTaskProgress("task_m1", 150, model.DeployStagePublishing, "发布"); err != nil {
		t.Fatal(err)
	}
	m1, _ := st.GetDeployTask("task_m1")
	if m1.Progress != 100 {
		t.Fatalf("progress should clamp to 100, got %d", m1.Progress)
	}
	if err := st.FinishTask("task_m1", model.TaskSuccess, "", "def456"); err != nil {
		t.Fatal(err)
	}
	m1, _ = st.GetDeployTask("task_m1")
	if m1.Progress != 100 || m1.ProgressStage != model.DeployStageDone || m1.ProgressDetail != "部署完成" {
		t.Fatalf("finished success progress: %+v", m1)
	}
	// List filter with pagination.
	items, total, err := st.ListDeployTasks(TaskFilter{OwnerUserID: "u1", Page: 1, PageSize: 2})
	if err != nil || total != 3 || len(items) != 2 {
		t.Fatalf("list tasks: total=%d len=%d err=%v", total, len(items), err)
	}
	items, total, _ = st.ListDeployTasks(TaskFilter{Status: model.TaskRunning})
	if total != 0 || len(items) != 0 {
		t.Fatalf("running tasks filter: %d", total)
	}
	// Delete binding cascades tasks.
	_ = st.DeleteBinding("bind_1")
	if t2, _ := st.GetDeployTask("task_1"); t2 != nil {
		t.Fatal("tasks should cascade on binding delete")
	}
}

func TestAuditSettingsFileMeta(t *testing.T) {
	st := newTestStore(t)
	_ = st.AppendAudit(&model.AuditLog{ActorUsername: "admin", Action: "user.create", Target: "u1", Result: "success", IP: "1.2.3.4"})
	_ = st.AppendAudit(&model.AuditLog{ActorUsername: "bob", Action: "auth.login", Target: "bob", Result: "failure", IP: "1.2.3.5"})
	items, total, err := st.ListAuditLogs(AuditFilter{Action: "auth.login"})
	if err != nil || total != 1 || len(items) != 1 || items[0].ActorUsername != "bob" {
		t.Fatalf("audit filter: %+v total=%d err=%v", items, total, err)
	}
	items, total, _ = st.ListAuditLogs(AuditFilter{Actor: "adm"})
	if total != 1 || items[0].Action != "user.create" {
		t.Fatalf("audit actor filter: %+v", items)
	}
	items, _, _ = st.ListAuditLogs(AuditFilter{Result: "failure"})
	if len(items) != 1 || items[0].Action != "auth.login" {
		t.Fatalf("audit result filter: %+v", items)
	}

	if _, ok, _ := st.GetSetting("site.name"); ok {
		t.Fatal("setting should not exist")
	}
	if err := st.SetSetting("site.name", "G"); err != nil {
		t.Fatal(err)
	}
	_ = st.SetSetting("site.name", "G2")
	if v, ok, _ := st.GetSetting("site.name"); !ok || v != "G2" {
		t.Fatalf("setting value: %q %v", v, ok)
	}
	all, _ := st.ListSettings()
	if all["site.name"] != "G2" {
		t.Fatalf("list settings: %+v", all)
	}

	records := []FileMetaRecord{
		{Path: "a.md", CommitHash: "c1", Author: "alice", Date: "2026-12-17T08:00:00Z", Message: "initial"},
		{Path: "b.md", CommitHash: "c2", Author: "bob", Date: "2026-12-16T08:00:00Z", Message: "second"},
	}
	if err := st.UpsertFileMeta("o", "r", "master", records); err != nil {
		t.Fatal(err)
	}
	// Upsert updates existing.
	_ = st.UpsertFileMeta("o", "r", "master", []FileMetaRecord{{Path: "a.md", CommitHash: "c3", Author: "carol", Date: "2026-12-18T08:00:00Z", Message: "update"}})
	metas, err := st.GetFileMetaMap("o", "r", "master", []string{"a.md", "b.md", "missing.md"})
	if err != nil || metas["a.md"].Message != "update" || metas["b.md"].User != "bob" || metas["missing.md"].Date != "" {
		t.Fatalf("file meta map: %+v %v", metas, err)
	}
	recent, err := st.ListRecentFileMeta("o", "r", "master", 1)
	if err != nil || len(recent) != 1 || recent[0].Path != "a.md" {
		t.Fatalf("recent meta: %+v %v", recent, err)
	}
	if n, _ := st.CountFileMeta("o", "r", "master"); n != 2 {
		t.Fatalf("count meta: %d", n)
	}
	if err := st.DeleteFileMetaPaths("o", "r", "master", []string{"b.md"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.CountFileMeta("o", "r", "master"); n != 1 {
		t.Fatalf("count after delete: %d", n)
	}
	st0, _ := st.GetIndexState("o", "r", "master")
	if st0 != nil {
		t.Fatal("index state should not exist")
	}
	if err := st.SetIndexState(IndexState{Owner: "o", Repo: "r", BranchKey: "master", LastIndexedCommit: "head1", Status: "ready"}); err != nil {
		t.Fatal(err)
	}
	st0, err = st.GetIndexState("o", "r", "master")
	if err != nil || st0 == nil || st0.LastIndexedCommit != "head1" {
		t.Fatalf("index state: %+v %v", st0, err)
	}
	if err := st.ClearFileMetaForBranch("o", "r", "master"); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.CountFileMeta("o", "r", "master"); n != 0 {
		t.Fatalf("meta not cleared: %d", n)
	}
	if s, _ := st.GetIndexState("o", "r", "master"); s != nil {
		t.Fatal("state not cleared")
	}
}

func TestCacheGenerationAndLRU(t *testing.T) {
	c := NewCache(2)
	cacheKey := func(k string) string { return k }
	c.Set("k1", 1, "g")
	c.Set("k2", 2, "g")
	if v, ok := c.Get("k1"); !ok || v.(int) != 1 {
		t.Fatalf("get k1: %v %v", v, ok)
	}
	// k2 is the LRU entry now; adding k3 evicts k2.
	c.Set("k3", 3, "g")
	if _, ok := c.Get("k2"); ok {
		t.Fatal("k2 should be evicted")
	}
	if c.Len() != 2 {
		t.Fatalf("cache len = %d", c.Len())
	}
	// Generation bump invalidates entries bound to it.
	c.Bump("g")
	if _, ok := c.Get("k1"); ok {
		t.Fatal("entry should be invalid after bump")
	}
	c.Set("k4", 4, "g")
	if v, ok := c.Get("k4"); !ok || v.(int) != 4 {
		t.Fatal("new entry after bump not stored")
	}
	// Other generations unaffected.
	c.Set("x1", "a", "other")
	c.Bump("g")
	if v, ok := c.Get("x1"); !ok || v.(string) != "a" {
		t.Fatal("other generation entry should survive")
	}
	// Explicit generation.
	c.SetExplicit("e1", "v", "head", 5)
	if _, ok := c.GetExplicit("e1", "head", 4); ok {
		t.Fatal("explicit gen mismatch should miss")
	}
	if v, ok := c.GetExplicit("e1", "head", 5); !ok || v.(string) != "v" {
		t.Fatal("explicit gen match should hit")
	}
	_ = cacheKey
	c.Delete("k4")
	if c.Len() == 3 {
		t.Fatal("delete did not remove")
	}
}
