package service

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

func newCaptureLogger(t *testing.T) (*platform.Logger, func() string) {
	t.Helper()
	dir := t.TempDir()
	cfg := platform.DefaultConfig().Log
	cfg.Level = "debug"
	cfg.File = true
	cfg.Source = false
	log := platform.InitLoggerWithConfig(dir, cfg)
	t.Cleanup(func() { _ = log.Close() })
	read := func() string {
		data, err := os.ReadFile(filepath.Join(dir, "gitage.log"))
		if err != nil {
			t.Fatalf("read captured log: %v", err)
		}
		return string(data)
	}
	return log, read
}

func assertLogContains(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("log missing %q:\n%s", want, text)
		}
	}
}

func assertLogNotContains(t *testing.T, text string, leaks ...string) {
	t.Helper()
	for _, leak := range leaks {
		if strings.Contains(text, leak) {
			t.Errorf("log leaked %q:\n%s", leak, text)
		}
	}
}

func TestAuthLoggingEvents(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	log, readLog := newCaptureLogger(t)
	auth := NewAuthService(st, cfg, box, log)
	if _, err := auth.CreateAdmin("admin", "admin12345", "管理员", "admin@example.com"); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	// Disabled and pending-approval accounts.
	hash, _ := HashPassword("userpass12345")
	if err := st.CreateUser(&model.User{ID: "usr_disabled", Username: "disabled1", PasswordHash: hash, DisplayName: "D", Role: model.RoleUser, Enabled: false, Trusted: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUser(&model.User{ID: "usr_pending", Username: "pending1", PasswordHash: hash, DisplayName: "P", Role: model.RoleUser, Enabled: false, PendingApproval: true, SelfRegistered: true}); err != nil {
		t.Fatal(err)
	}

	ctxFail := platform.WithRequestID(context.Background(), "req_auth_fail")
	if _, _, err := auth.LoginLocal(ctxFail, "admin", "wrongpass123", "9.9.9.9", "TestUA/1.0"); err == nil {
		t.Fatal("expected login failure")
	}
	ctxOK := platform.WithRequestID(context.Background(), "req_auth_ok")
	u, _, err := auth.LoginLocal(ctxOK, "admin", "admin12345", "9.9.9.9", "TestUA/1.0")
	if err != nil || u == nil {
		t.Fatalf("login ok failed: %v", err)
	}
	ctxDisabled := platform.WithRequestID(context.Background(), "req_auth_disabled")
	if _, _, err := auth.LoginLocal(ctxDisabled, "disabled1", "userpass12345", "9.9.9.8", "UA"); err == nil {
		t.Fatal("expected disabled failure")
	}
	ctxPending := platform.WithRequestID(context.Background(), "req_auth_pending")
	if _, _, err := auth.LoginLocal(ctxPending, "pending1", "userpass12345", "9.9.9.7", "UA"); err == nil {
		t.Fatal("expected pending failure")
	}

	// Force rate limiting for subsequent attempts.
	sec := cfg.SecuritySnapshot()
	sec.LoginRateLimit = 1
	cfg.ApplyRuntimeUpdate(platform.RuntimeConfigUpdate{Security: &sec})
	if _, _, err := auth.LoginLocal(context.Background(), "admin", "badpass1", "8.8.8.8", "UA"); err == nil {
		t.Fatal("expected first failure")
	}
	if _, _, err := auth.LoginLocal(context.Background(), "admin", "badpass2", "8.8.8.8", "UA"); err == nil {
		t.Fatal("expected rate limit rejection")
	}

	text := readLog()
	assertLogContains(t, text,
		"event=auth.login.failure",
		"username=admin",
		"provider=local",
		"reason=invalid_credentials",
		"ip=9.9.9.9",
		"requestId=req_auth_fail",
		"event=auth.login.success",
		"userId="+u.ID,
		"requestId=req_auth_ok",
		"reason=disabled",
		"reason=pending_approval",
		"event=auth.rate_limited",
		"scope=local",
		"limit=1",
		"component=auth",
	)
	assertLogNotContains(t, text, "wrongpass123", "badpass1", "badpass2", "userpass12345", "admin12345")

	// Audit detail for request-linked login carries req=<requestId>.
	logs, _, err := st.ListAuditLogs(store.AuditFilter{Action: "auth.login", Page: 1, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	foundReq := false
	for _, entry := range logs {
		if strings.Contains(entry.Detail, "req=req_auth_fail") {
			foundReq = true
			break
		}
	}
	if !foundReq {
		t.Fatalf("audit detail missing req=<requestId>: %+v", logs)
	}
}

func TestWebhookLoggingEvents(t *testing.T) {
	env := setupWebhookEnv(t, model.PlatformGitea, `{"type":"markdown","path":"docs"}`)
	log, readLog := newCaptureLogger(t)
	env.wh.Log = log
	env.ps.Log = log

	ctx1 := platform.WithRequestID(context.Background(), "req_wh_1")
	if res := env.wh.Handle(ctx1, http.Header{}, "", []byte("{}"), "1.2.3.4"); res.Status != http.StatusBadRequest {
		t.Fatalf("missing header status = %d", res.Status)
	}

	bodyBad := []byte(`secret-body-marker-not-json`)
	hBad := http.Header{}
	hBad.Set("X-Gitea-Event", "push")
	hBad.Set("X-Gitea-Delivery", "d-bad")
	if res := env.wh.Handle(ctx1, hBad, "", bodyBad, "1.2.3.4"); res.Status != http.StatusBadRequest {
		t.Fatalf("invalid payload status = %d", res.Status)
	}

	unknownRepo := []byte(`{"ref":"refs/heads/master","repository":{"full_name":"o/unknown"}}`)
	hUnknown := http.Header{}
	hUnknown.Set("X-Gitea-Event", "push")
	hUnknown.Set("X-Gitea-Delivery", "d-unknown")
	if res := env.wh.Handle(ctx1, hUnknown, "", unknownRepo, "1.2.3.4"); res.Status != http.StatusUnauthorized {
		t.Fatalf("unknown repo status = %d", res.Status)
	}

	payload := map[string]any{
		"ref":    "refs/heads/master",
		"before": "aaa",
		"after":  "bbb",
		"repository": map[string]any{
			"name": "r", "full_name": "o/r", "html_url": "https://git.local/o/r",
			"owner": map[string]any{"login": "o"},
		},
		"commits": []any{map[string]any{"id": "bbb", "message": "unique-payload-marker"}},
	}
	body, _ := json.Marshal(payload)
	hSig := http.Header{}
	hSig.Set("X-Gitea-Event", "push")
	hSig.Set("X-Gitea-Delivery", "d-sig")
	hSig.Set("X-Gitea-Signature", "deadbeefdeadbeef")
	if res := env.wh.Handle(ctx1, hSig, "", body, "1.2.3.4"); res.Status != http.StatusUnauthorized {
		t.Fatalf("bad signature status = %d", res.Status)
	}

	ctx2 := platform.WithRequestID(context.Background(), "req_wh_2")
	hOK := http.Header{}
	hOK.Set("X-Gitea-Event", "push")
	hOK.Set("X-Gitea-Delivery", "delivery-log-1")
	hOK.Set("X-Gitea-Signature", giteaSignature(body, env.secret))
	if res := env.wh.Handle(ctx2, hOK, "", body, "1.2.3.4"); res.Status != http.StatusOK || res.Code != "OK" {
		t.Fatalf("valid webhook failed: %+v", res)
	}
	// Duplicate delivery.
	if res := env.wh.Handle(ctx2, hOK, "", body, "1.2.3.4"); res.Status != http.StatusOK || !strings.Contains(res.Message, "Duplicate") {
		t.Fatalf("duplicate webhook res: %+v", res)
	}

	// Ignored (branch not bound) with a valid signature.
	ignorePayload, _ := json.Marshal(map[string]any{
		"ref": "refs/heads/other", "before": "aaa", "after": "ccc",
		"repository": map[string]any{"name": "r", "full_name": "o/r", "owner": map[string]any{"login": "o"}},
	})
	hIgnore := http.Header{}
	hIgnore.Set("X-Gitea-Event", "push")
	hIgnore.Set("X-Gitea-Delivery", "delivery-ignore-1")
	hIgnore.Set("X-Gitea-Signature", giteaSignature(ignorePayload, env.secret))
	if res := env.wh.Handle(ctx2, hIgnore, "", ignorePayload, "1.2.3.4"); res.Status != http.StatusOK {
		t.Fatalf("ignored webhook status = %d", res.Status)
	}

	text := readLog()
	assertLogContains(t, text,
		"event=webhook.rejected",
		"reason=missing_event_header",
		"reason=invalid_payload",
		"reason=unknown_repo",
		"reason=bad_signature",
		"repo=o/unknown",
		"deliveryId=d-unknown",
		"repo=o/r",
		"platform=gitea",
		"eventName=push",
		"deliveryId=d-sig",
		"requestId=req_wh_1",
		"component=webhook",
		"event=webhook.enqueued",
		"eventName=push",
		"branch=master",
		"commit=bbb",
		"deliveryId=delivery-log-1",
		"requestId=req_wh_2",
		"event=webhook.duplicate",
		"event=webhook.ignored",
		"reason=\"branch not bound\"",
		"deliveryId=delivery-ignore-1",
		"ip=1.2.3.4",
	)
	assertLogNotContains(t, text, "secret-body-marker", "unique-payload-marker", env.secret, "deadbeefdeadbeef")
}

func TestDeployFailureAndManualLogging(t *testing.T) {
	repo := newLocalRepo(t)
	repo.write("docs/index.md", "# Home")
	repo.commit("init")
	repo.push("master")

	env := setupDeployEnv(t, repo, "missing", model.FileInfoLazy)
	log, readLog := newCaptureLogger(t)
	env.deploy.Log = log
	env.deploy.Git.Log = log.ForComponent("git")
	env.ps.Log = log
	env.content.Log = log

	task := env.addTask("push", "refs/heads/missing", "missing", "d-fail-1")
	env.deploy.RunTaskNow(task.ID)

	done, err := env.st.GetDeployTask(task.ID)
	if err != nil || done == nil {
		t.Fatalf("load task: %v", err)
	}
	if done.Status != model.TaskFailed {
		t.Fatalf("expected failed task, got %+v", done)
	}

	text := readLog()
	assertLogContains(t, text,
		"event=deploy.task.started",
		"taskId="+task.ID,
		"repo=o/r",
		"branch=missing",
		"taskEvent=push",
		"deliveryId=d-fail-1",
		"event=deploy.stage",
		"stage=syncing",
		"progress=",
		"event=deploy.task.failed",
		"stage=syncing",
		"durationMs=",
		"attempt=0",
		"component=deploy",
		"event=git.exec",
		"component=git",
		"verb=",
		"args=",
		"dir=",
		"exitCode=",
		"timeout=false",
		"stderr=",
		"level=WARN",
	)
	assertLogNotContains(t, text, "test-secret-token")

	// Manual deploy with requestId context links log + audit detail.
	repo2 := newLocalRepo(t)
	repo2.write("docs/index.md", "# Home")
	repo2.commit("init")
	repo2.push("master")
	env2 := setupDeployEnv(t, repo2, "master", model.FileInfoLazy)
	env2.deploy.Log = log
	ctx := platform.WithRequestID(context.Background(), "req_manual_77")
	manual, err := env2.deploy.TriggerManualCtx(ctx, env2.actor, "5.5.5.5", env2.binding)
	if err != nil {
		t.Fatalf("manual trigger: %v", err)
	}
	text = readLog()
	assertLogContains(t, text,
		"event=deploy.manual",
		"taskId="+manual.ID,
		"repo=o/r",
		"branch=master",
		"actor=admin",
		"ip=5.5.5.5",
		"requestId=req_manual_77",
	)
	audits, _, err := env2.st.ListAuditLogs(store.AuditFilter{Action: "deploy.manual", Page: 1, PageSize: 10})
	if err != nil || len(audits) == 0 {
		t.Fatalf("audit logs: %v %+v", err, audits)
	}
	if !strings.Contains(audits[0].Detail, "task="+manual.ID) || !strings.Contains(audits[0].Detail, "req=req_manual_77") {
		t.Fatalf("manual deploy audit detail missing task/req: %+v", audits[0])
	}

	// Retry log carries requestId and actor context.
	if err := env2.st.FinishTask(manual.ID, model.TaskFailed, "boom", ""); err != nil {
		t.Fatalf("mark failed: %v", err)
	}
	ctxRetry := platform.WithRequestID(context.Background(), "req_retry_88")
	if _, err := env2.deploy.RetryTaskCtx(ctxRetry, env2.actor, "5.5.5.5", manual.ID, ""); err != nil {
		t.Fatalf("retry task: %v", err)
	}
	text = readLog()
	assertLogContains(t, text,
		"event=deploy.retry",
		"taskId="+manual.ID,
		"requestId=req_retry_88",
		"requestId=req_manual_77",
	)
}

func TestAdminRuntimeLogLevelAndConfigView(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	log, _ := newCaptureLogger(t)
	auth := NewAuthService(st, cfg, box, log)
	actor := createTestAdmin(t, st, cfg)
	admin := &AdminService{Store: st, Cfg: cfg, Auth: auth, Box: box, Log: log, Version: "test"}

	if err := admin.UpdateRuntimeConfig(actor, "127.0.0.1", map[string]any{"log.level": "debug"}); err != nil {
		t.Fatalf("update log.level: %v", err)
	}
	if log.LevelName() != "debug" || cfg.LogLevel() != "debug" {
		t.Fatalf("runtime level not applied: logger=%s cfg=%s", log.LevelName(), cfg.LogLevel())
	}
	if v, ok, err := st.GetSetting("log.level"); err != nil || !ok || v != "debug" {
		t.Fatalf("log.level not persisted: %q %v %v", v, ok, err)
	}
	if err := admin.UpdateRuntimeConfig(actor, "127.0.0.1", map[string]any{"log.level": "verbose"}); err == nil {
		t.Fatal("invalid log level accepted")
	}

	view := admin.ConfigView()
	logView, ok := view["log"].(map[string]any)
	if !ok {
		t.Fatalf("ConfigView missing log section: %+v", view)
	}
	if logView["level"] != "debug" || logView["effectiveLevel"] != "debug" {
		t.Fatalf("ConfigView log level wrong: %+v", logView)
	}
	accessView, ok := logView["access"].(map[string]any)
	if !ok || accessView["enabled"] != true || accessView["separateFile"] != true {
		t.Fatalf("ConfigView log access wrong: %+v", logView)
	}
	rotView, ok := logView["rotation"].(map[string]any)
	if !ok || rotView["maxSizeMb"] != 50 || rotView["maxBackups"] != 5 {
		t.Fatalf("ConfigView log rotation wrong: %+v", logView)
	}

	// Startup override: persisted log.level is applied on load.
	cfg2 := platform.DefaultConfig()
	cfg2.Log.Level = "info"
	loadRuntimeOverrides(st, cfg2, nil, nil)
	if cfg2.LogLevel() != "debug" {
		t.Fatalf("persisted log.level not loaded: %s", cfg2.LogLevel())
	}
}

