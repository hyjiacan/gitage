package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

func giteaSignature(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

type webhookEnv struct {
	cfg     *platform.Config
	st      *store.Store
	ps      *PlatformService
	wh      *WebhookService
	actor   *model.User
	binding *model.RepositoryBinding
	secret   string
	cfgJSON  string
	cfgFiles map[string]string
	srv      *httptest.Server
}

func setupWebhookEnv(t *testing.T, platformName, cfgJSON string) *webhookEnv {
	t.Helper()
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	actor := createTestAdmin(t, st, cfg)
	ps := NewPlatformService(st, cfg, box, testLogger())
	env := &webhookEnv{cfg: cfg, st: st, ps: ps, actor: actor, cfgJSON: cfgJSON}
	env.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if env.cfgFiles != nil && strings.Contains(r.URL.Path, "/contents/") {
			idx := strings.Index(r.URL.Path, "/contents/")
			name := r.URL.Path[idx+len("/contents/"):]
			content, ok := env.cfgFiles[name]
			if !ok {
				w.WriteHeader(404)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString([]byte(content)),
			})
			return
		}
		if strings.Contains(r.URL.Path, "/contents/gitage.config.json") {
			if env.cfgJSON == "" {
				w.WriteHeader(404)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString([]byte(env.cfgJSON)),
			})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/raw/gitage.config.json") || strings.HasSuffix(r.URL.Path, "/raw") || strings.Contains(r.URL.Path, "/repository/files/") {
			_, _ = w.Write([]byte(env.cfgJSON))
			return
		}
		w.WriteHeader(404)
	}))
	t.Cleanup(env.srv.Close)
	cred, err := ps.CreateCredential(actor, "127.0.0.1", CredentialInput{
		Platform: platformName, BaseURL: env.srv.URL, AuthType: "token", Name: "test", Secret: "pat-secret",
	})
	if err != nil {
		t.Fatalf("create credential: %v", err)
	}
	branch := "master"
	if platformName == model.PlatformGitLab {
		branch = "main"
	}
	b, _, err := ps.CreateBinding(actor, "127.0.0.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: branch}, "http://gitage.local")
	if err != nil {
		t.Fatalf("create binding: %v", err)
	}
	stored, _ := st.GetBinding(b.ID)
	secret, err := ps.BindingSecret(stored)
	if err != nil {
		t.Fatalf("binding secret: %v", err)
	}
	env.binding = stored
	env.secret = secret
	env.wh = NewWebhookService(st, ps, cfg, testLogger())
	return env
}

func TestWebhookGiteaPushFlow(t *testing.T) {
	env := setupWebhookEnv(t, model.PlatformGitea, `{"type":"markdown","path":"docs"}`)
	payload := map[string]any{
		"ref":    "refs/heads/master",
		"before": "aaa",
		"after":  "bbb",
		"repository": map[string]any{
			"id": 1, "name": "r", "full_name": "o/r", "html_url": "https://git.local/o/r",
			"clone_url": "https://evil.example/o/r.git", "description": "demo",
			"updated_at": "2026-12-17T08:00:00Z",
			"owner":      map[string]any{"login": "o", "username": "o"},
		},
		"pusher":  map[string]any{"login": "dev", "username": "dev"},
		"commits": []any{map[string]any{"id": "bbb", "message": "init", "author": map[string]any{"name": "Dev"}}},
	}
	body, _ := json.Marshal(payload)
	headers := http.Header{}
	headers.Set("X-Gitea-Event", "push")
	headers.Set("X-Gitea-Delivery", "delivery-1")
	headers.Set("X-Gitea-Signature", giteaSignature(body, env.secret))

	res := env.wh.Handle(context.Background(), headers, "", body, "1.2.3.4")
	if res.Status != 200 || res.Code != "OK" {
		t.Fatalf("push hook failed: %+v", res)
	}
	tasks, total, err := env.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	if err != nil || total != 1 || tasks[0].Event != "push" || tasks[0].Ref != "refs/heads/master" || tasks[0].Branch != "master" {
		t.Fatalf("task not enqueued: %+v total=%d err=%v", tasks, total, err)
	}
	if tasks[0].CommitBefore != "aaa" || tasks[0].CommitAfter != "bbb" {
		t.Fatalf("commit fields wrong: %+v", tasks[0])
	}
	var push map[string]any
	if err := json.Unmarshal([]byte(tasks[0].PushJSON), &push); err != nil {
		t.Fatalf("push json invalid: %v", err)
	}
	if push["ref"] != "refs/heads/master" {
		t.Fatalf("push json ref: %v", push["ref"])
	}
	if push["gitage_platform"] != model.PlatformGitea {
		t.Fatalf("push json platform: %v", push["gitage_platform"])
	}
	// Duplicate delivery -> 200 OK message duplicate, no new task.
	res = env.wh.Handle(context.Background(), headers, "", body, "1.2.3.4")
	if res.Status != 200 || !strings.Contains(res.Message, "Duplicate") {
		t.Fatalf("duplicate res: %+v", res)
	}
	_, total, _ = env.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	if total != 1 {
		t.Fatalf("duplicate should not enqueue: total=%d", total)
	}
	// Wrong signature -> 401.
	bad := http.Header{}
	bad.Set("X-Gitea-Event", "push")
	bad.Set("X-Gitea-Delivery", "delivery-2")
	bad.Set("X-Gitea-Signature", strings.Repeat("0", 64))
	if res := env.wh.Handle(context.Background(), bad, "", body, "1.2.3.4"); res.Status != 401 {
		t.Fatalf("bad signature should 401: %+v", res)
	}
	// Missing signature -> 401.
	noSig := http.Header{}
	noSig.Set("X-Gitea-Event", "push")
	if res := env.wh.Handle(context.Background(), noSig, "", body, "1.2.3.4"); res.Status != 401 {
		t.Fatalf("missing signature should 401: %+v", res)
	}
	// Missing event header -> 400.
	if res := env.wh.Handle(context.Background(), http.Header{}, "", body, "1.2.3.4"); res.Status != 400 {
		t.Fatalf("missing event header should 400: %+v", res)
	}
	// Invalid JSON -> 400.
	if res := env.wh.Handle(context.Background(), headers, "", []byte("not-json"), "1.2.3.4"); res.Status != 400 {
		t.Fatalf("invalid json should 400: %+v", res)
	}
	// Unsupported event -> 200 Ignore.
	issues := http.Header{}
	issues.Set("X-Gitea-Event", "issues")
	issues.Set("X-Gitea-Signature", giteaSignature(body, env.secret))
	if res := env.wh.Handle(context.Background(), issues, "", body, "1.2.3.4"); res.Status != 200 || !strings.Contains(res.Message, "Ignore") {
		t.Fatalf("unsupported event: %+v", res)
	}
	// Unknown repo -> 401.
	otherBody, _ := json.Marshal(map[string]any{"ref": "refs/heads/master", "repository": map[string]any{"full_name": "x/y"}})
	otherH := http.Header{}
	otherH.Set("X-Gitea-Event", "push")
	otherH.Set("X-Gitea-Signature", giteaSignature(otherBody, env.secret))
	if res := env.wh.Handle(context.Background(), otherH, "", otherBody, "1.2.3.4"); res.Status != 401 {
		t.Fatalf("unknown repo should 401: %+v", res)
	}
}

func TestWebhookBranchAndConfigRules(t *testing.T) {
	env := setupWebhookEnv(t, model.PlatformGitea, `{"type":"markdown","branch":"master"}`)
	makePush := func(ref string) (http.Header, []byte) {
		body, _ := json.Marshal(map[string]any{
			"ref": ref, "after": "ccc",
			"repository": map[string]any{"full_name": "o/r", "name": "r"},
		})
		h := http.Header{}
		h.Set("X-Gitea-Event", "push")
		h.Set("X-Gitea-Delivery", "d-"+strings.ReplaceAll(ref, "/", "-"))
		h.Set("X-Gitea-Signature", giteaSignature(body, env.secret))
		return h, body
	}
	// Branch not bound -> Ignore.
	h, body := makePush("refs/heads/dev")
	if res := env.wh.Handle(context.Background(), h, "", body, "1.2.3.4"); res.Status != 200 || !strings.Contains(res.Message, "branch") {
		t.Fatalf("unbound branch should ignore: %+v", res)
	}
	// Config branch mismatch: binding branch master, config branch release.
	env.cfgJSON = `{"branch":"release"}`
	h, body = makePush("refs/heads/master")
	if res := env.wh.Handle(context.Background(), h, "", body, "1.2.3.4"); res.Status != 200 || !strings.Contains(res.Message, "config branch mismatch") {
		t.Fatalf("config branch mismatch: %+v", res)
	}
	// Config tag=true ignores push.
	env.cfgJSON = `{"branch":"master","tag":true}`
	h, body = makePush("refs/heads/master")
	if res := env.wh.Handle(context.Background(), h, "", body, "1.2.3.4"); res.Status != 200 || !strings.Contains(res.Message, "requires tag") {
		t.Fatalf("tag config should ignore push: %+v", res)
	}
	// Tag create event accepted when tag=true.
	env.cfgJSON = `{"branch":"master","tag":true}`
	tagBody, _ := json.Marshal(map[string]any{
		"ref": "v1.0.0", "ref_type": "tag", "sha": "tagsha",
		"repository": map[string]any{"full_name": "o/r", "name": "r"},
	})
	th := http.Header{}
	th.Set("X-Gitea-Event", "create")
	th.Set("X-Gitea-Delivery", "tag-1")
	th.Set("X-Gitea-Signature", giteaSignature(tagBody, env.secret))
	if res := env.wh.Handle(context.Background(), th, "", tagBody, "1.2.3.4"); res.Status != 200 || res.Message != "" {
		t.Fatalf("tag create should enqueue: %+v", res)
	}
	tasks, total, _ := env.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	if total != 1 || tasks[0].Event != "tag" || tasks[0].Ref != "refs/tags/v1.0.0" {
		t.Fatalf("tag task wrong: %+v total=%d", tasks, total)
	}
	// Branch create event ignored.
	branchCreate, _ := json.Marshal(map[string]any{"ref": "newbranch", "ref_type": "branch", "repository": map[string]any{"full_name": "o/r"}})
	bh := http.Header{}
	bh.Set("X-Gitea-Event", "create")
	bh.Set("X-Gitea-Signature", giteaSignature(branchCreate, env.secret))
	if res := env.wh.Handle(context.Background(), bh, "", branchCreate, "1.2.3.4"); res.Status != 200 || !strings.Contains(res.Message, "Ignore") {
		t.Fatalf("branch create should ignore: %+v", res)
	}
	// Tag event when tag=false ignored.
	env.cfgJSON = `{"branch":"master","tag":false}`
	th2 := th.Clone()
	th2.Set("X-Gitea-Delivery", "tag-2")
	if res := env.wh.Handle(context.Background(), th2, "", tagBody, "1.2.3.4"); res.Status != 200 || !strings.Contains(res.Message, "not enabled") {
		t.Fatalf("tag disabled should ignore: %+v", res)
	}
	// Disabled binding ignored.
	env.cfgJSON = `{"branch":"master"}`
	env.binding.Enabled = false
	_ = env.st.UpdateBinding(env.binding)
	h, body = makePush("refs/heads/master")
	if res := env.wh.Handle(context.Background(), h, "", body, "1.2.3.4"); res.Status != 200 || !strings.Contains(res.Message, "disabled") {
		t.Fatalf("disabled binding should ignore: %+v", res)
	}
}

func TestWebhookMultiLevelBranchBinding(t *testing.T) {
	env := setupWebhookEnv(t, model.PlatformGitea, `{}`)
	// Create second binding on feature/x branch (same repo, different branch).
	credID := env.binding.CredentialID
	b2, _, err := env.ps.CreateBinding(env.actor, "127.0.0.1", BindingInput{CredentialID: credID, Owner: "o", Repo: "r", Branch: "feature/x"}, "http://gitage.local")
	if err != nil {
		t.Fatalf("create multi-level binding: %v", err)
	}
	if b2.BranchKey != "feature%2Fx" {
		t.Fatalf("branchKey = %s", b2.BranchKey)
	}
	// Empty config branch means binding branch is used.
	env.cfgJSON = `{}`
	stored, _ := env.st.GetBinding(b2.ID)
	sec, _ := env.ps.BindingSecret(stored)
	body, _ := json.Marshal(map[string]any{
		"ref": "refs/heads/feature/x", "after": "sha1",
		"repository": map[string]any{"full_name": "o/r", "name": "r"},
	})
	h := http.Header{}
	h.Set("X-Gitea-Event", "push")
	h.Set("X-Gitea-Delivery", "ml-1")
	h.Set("X-Gitea-Signature", giteaSignature(body, sec))
	res := env.wh.Handle(context.Background(), h, "", body, "1.2.3.4")
	if res.Status != 200 || res.Message != "" {
		t.Fatalf("multi-level branch push failed: %+v", res)
	}
	tasks, total, _ := env.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	if total != 1 || tasks[0].RepositoryBindingID != b2.ID || tasks[0].Branch != "feature/x" || tasks[0].BranchKey != "feature%2Fx" {
		t.Fatalf("multi-level task wrong: %+v", tasks)
	}
}

func TestWebhookGitLabAndGitHubAndGogs(t *testing.T) {
	// GitLab Push Hook.
	gl := setupWebhookEnv(t, model.PlatformGitLab, `{}`)
	body, _ := json.Marshal(map[string]any{
		"object_kind":   "push",
		"ref":           "refs/heads/main",
		"before":        "b1",
		"after":         "a1",
		"user_username": "gluser",
		"user_name":     "GL User",
		"user_email":    "gl@example.com",
		"project": map[string]any{
			"id": 5, "name": "r", "path_with_namespace": "o/r", "description": "gitlab repo",
			"web_url": "https://gitlab.local/o/r", "git_http_url": "https://gitlab.local/o/r.git",
			"default_branch": "main", "namespace": map[string]any{"full_path": "o"},
		},
		"commits": []any{map[string]any{
			"id": "a1", "message": "gitlab commit", "timestamp": "2026-12-17T08:00:00Z",
			"author": map[string]any{"name": "GL User", "email": "gl@example.com"},
			"added":  []any{"docs/a.md"}, "modified": []any{}, "removed": []any{},
		}},
	})
	h := http.Header{}
	h.Set("X-Gitlab-Event", "Push Hook")
	h.Set("X-Gitlab-Token", gl.secret)
	h.Set("X-Gitlab-Event-UUID", "gl-delivery-1")
	res := gl.wh.Handle(context.Background(), h, "", body, "1.2.3.4")
	if res.Status != 200 || res.Message != "" {
		t.Fatalf("gitlab hook failed: %+v", res)
	}
	tasks, total, _ := gl.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	if total != 1 || tasks[0].Event != "push" || tasks[0].Branch != "main" {
		t.Fatalf("gitlab task wrong: %+v", tasks)
	}
	var normalize map[string]any
	_ = json.Unmarshal([]byte(tasks[0].PushJSON), &normalize)
	repo := normalize["repository"].(map[string]any)
	if repo["html_url"] != "https://gitlab.local/o/r" || repo["full_name"] != "o/r" {
		t.Fatalf("gitlab normalized repo wrong: %+v", repo)
	}
	if normalize["gitage_platform"] != model.PlatformGitLab {
		t.Fatalf("gitlab normalized platform: %v", normalize["gitage_platform"])
	}
	commits := normalize["commits"].([]any)
	if len(commits) != 1 || commits[0].(map[string]any)["message"] != "gitlab commit" {
		t.Fatalf("gitlab commits normalization wrong: %+v", commits)
	}
	// GitLab Tag Push Hook.
	tagBody, _ := json.Marshal(map[string]any{
		"object_kind": "tag_push", "ref": "refs/tags/v2.0", "before": "000", "after": "t2",
		"user_username": "u", "project": map[string]any{"name": "r", "path_with_namespace": "o/r", "web_url": "https://gitlab.local/o/r"},
	})
	gl.cfgJSON = `{"tag":true}`
	th := http.Header{}
	th.Set("X-Gitlab-Event", "Tag Push Hook")
	th.Set("X-Gitlab-Token", gl.secret)
	th.Set("X-Gitlab-Event-UUID", "gl-tag-1")
	if res := gl.wh.Handle(context.Background(), th, "", tagBody, "1.2.3.4"); res.Status != 200 || res.Message != "" {
		t.Fatalf("gitlab tag hook failed: %+v", res)
	}
	// Wrong token -> 401.
	bad := th.Clone()
	bad.Set("X-Gitlab-Token", "wrong")
	bad.Set("X-Gitlab-Event-UUID", "gl-tag-2")
	if res := gl.wh.Handle(context.Background(), bad, "", tagBody, "1.2.3.4"); res.Status != 401 {
		t.Fatalf("gitlab wrong token should 401: %+v", res)
	}

	// GitHub push with sha256= HMAC.
	gh := setupWebhookEnv(t, model.PlatformGitHub, `{}`)
	ghBody, _ := json.Marshal(map[string]any{
		"ref": "refs/heads/master", "before": "g0", "after": "g1",
		"repository": map[string]any{
			"id": 9, "name": "r", "full_name": "o/r", "html_url": "https://github.com/o/r",
			"clone_url": "https://github.com/o/r.git", "updated_at": "2026-12-17T08:00:00Z",
			"owner": map[string]any{"login": "o"}, "default_branch": "master",
		},
		"pusher":      map[string]any{"name": "ghuser", "email": "gh@example.com"},
		"sender":      map[string]any{"login": "ghuser"},
		"commits":     []any{map[string]any{"id": "g1", "message": "gh commit", "author": map[string]any{"name": "GH", "email": "gh@example.com"}}},
		"head_commit": map[string]any{"id": "g1", "message": "gh commit", "author": map[string]any{"name": "GH", "email": "gh@example.com"}},
	})
	ghH := http.Header{}
	ghH.Set("X-GitHub-Event", "push")
	ghH.Set("X-GitHub-Delivery", "gh-1")
	ghH.Set("X-Hub-Signature-256", "sha256="+giteaSignature(ghBody, gh.secret))
	if res := gh.wh.Handle(context.Background(), ghH, "", ghBody, "1.2.3.4"); res.Status != 200 || res.Message != "" {
		t.Fatalf("github hook failed: %+v", res)
	}
	ghTasks, _, _ := gh.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	var ghNorm map[string]any
	_ = json.Unmarshal([]byte(ghTasks[0].PushJSON), &ghNorm)
	if ghNorm["repository"].(map[string]any)["html_url"] != "https://github.com/o/r" {
		t.Fatalf("github normalization wrong: %+v", ghNorm["repository"])
	}
	if ghNorm["gitage_platform"] != model.PlatformGitHub {
		t.Fatalf("github normalized platform: %v", ghNorm["gitage_platform"])
	}
	// Missing sha256= prefix -> 401.
	ghBad := ghH.Clone()
	ghBad.Set("X-Hub-Signature-256", giteaSignature(ghBody, gh.secret))
	ghBad.Set("X-GitHub-Delivery", "gh-2")
	if res := gh.wh.Handle(context.Background(), ghBad, "", ghBody, "1.2.3.4"); res.Status != 401 {
		t.Fatalf("github bad signature format should 401: %+v", res)
	}
	// GitHub create tag event when tag enabled.
	gh.cfgJSON = `{"tag":true}`
	createBody, _ := json.Marshal(map[string]any{
		"ref": "v3.0", "ref_type": "tag", "sha": "gtag",
		"repository": map[string]any{"name": "r", "full_name": "o/r", "html_url": "https://github.com/o/r"},
		"sender":     map[string]any{"login": "ghuser"},
	})
	ghTagH := http.Header{}
	ghTagH.Set("X-GitHub-Event", "create")
	ghTagH.Set("X-GitHub-Delivery", "gh-tag-1")
	ghTagH.Set("X-Hub-Signature-256", "sha256="+giteaSignature(createBody, gh.secret))
	if res := gh.wh.Handle(context.Background(), ghTagH, "", createBody, "1.2.3.4"); res.Status != 200 || res.Message != "" {
		t.Fatalf("github create tag failed: %+v", res)
	}

	// Gogs query secret.
	gogs := setupWebhookEnv(t, model.PlatformGogs, `{}`)
	gogsBody, _ := json.Marshal(map[string]any{
		"ref": "refs/heads/master", "after": "x1",
		"repository": map[string]any{"name": "r", "full_name": "o/r"},
	})
	q := url.Values{}
	q.Set("secret", gogs.secret)
	gogsH := http.Header{}
	gogsH.Set("X-Gogs-Event", "push")
	gogsH.Set("X-Gogs-Delivery", "gogs-1")
	if res := gogs.wh.Handle(context.Background(), gogsH, q.Encode(), gogsBody, "1.2.3.4"); res.Status != 200 || res.Message != "" {
		t.Fatalf("gogs query secret hook failed: %+v", res)
	}
	gogsTasks, gogsTotal, _ := gogs.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	if gogsTotal != 1 {
		t.Fatalf("gogs tasks total = %d", gogsTotal)
	}
	var gogsNorm map[string]any
	_ = json.Unmarshal([]byte(gogsTasks[0].PushJSON), &gogsNorm)
	if gogsNorm["gitage_platform"] != model.PlatformGogs {
		t.Fatalf("gogs normalized platform: %v", gogsNorm["gitage_platform"])
	}
	// Gogs wrong query secret -> 401.
	q.Set("secret", "bad")
	gogsH.Set("X-Gogs-Delivery", "gogs-2")
	if res := gogs.wh.Handle(context.Background(), gogsH, q.Encode(), gogsBody, "1.2.3.4"); res.Status != 401 {
		t.Fatalf("gogs wrong secret should 401: %+v", res)
	}
}

func TestClassifyAndNormalizeHelpers(t *testing.T) {
	if kind, ref, _ := classifyEvent("gitea", "push", map[string]any{"ref": "refs/heads/feature/x"}); kind != "push" || ref != "feature/x" {
		t.Fatalf("classify push nested: %s %s", kind, ref)
	}
	if kind, _, _ := classifyEvent("github", "push", map[string]any{"ref": "refs/tags/v1"}); kind != "" {
		t.Fatalf("tag push should be ignored: %s", kind)
	}
	if kind, ref, _ := classifyEvent("gitlab", "Tag Push Hook", map[string]any{"ref": "refs/tags/v2"}); kind != "tag" || ref != "v2" {
		t.Fatalf("classify gitlab tag: %s %s", kind, ref)
	}
	if _, _, reason := classifyEvent("github", "issues", map[string]any{}); reason == "" {
		t.Fatal("unsupported event should have reason")
	}
	// verifySignature unit checks.
	secret := "s3"
	body := []byte(`{"x":1}`)
	h := http.Header{}
	h.Set("X-Gitea-Signature", giteaSignature(body, secret))
	if !verifySignature("gitea", h, nil, body, secret) || verifySignature("gitea", h, nil, body, "other") {
		t.Fatal("gitea verify mismatch")
	}
	if !verifySignature("github", func() http.Header {
		hh := http.Header{}
		hh.Set("X-Hub-Signature-256", "sha256="+giteaSignature(body, secret))
		return hh
	}(), nil, body, secret) {
		t.Fatal("github verify")
	}
	if !verifySignature("gogs", http.Header{}, url.Values{"secret": {secret}}, body, secret) {
		t.Fatal("gogs verify")
	}

	// normalizePayload records the platform marker and never mutates the source payload.
	giteaSrc := map[string]any{"ref": "refs/heads/master", "gitage_platform": "spoofed"}
	giteaOut := normalizePayload(model.PlatformGitea, "push", giteaSrc, "o", "r", "refs/heads/master", "a", "b", "")
	if giteaOut["gitage_platform"] != model.PlatformGitea {
		t.Fatalf("gitea marker = %v", giteaOut["gitage_platform"])
	}
	if giteaSrc["gitage_platform"] != "spoofed" {
		t.Fatalf("source payload mutated: %v", giteaSrc["gitage_platform"])
	}
	gogsSrc := map[string]any{"ref": "refs/heads/master"}
	gogsOut := normalizePayload(model.PlatformGogs, "push", gogsSrc, "o", "r", "refs/heads/master", "a", "b", "")
	if gogsOut["gitage_platform"] != model.PlatformGogs {
		t.Fatalf("gogs marker = %v", gogsOut["gitage_platform"])
	}
	if _, mutated := gogsSrc["gitage_platform"]; mutated {
		t.Fatalf("gogs source payload mutated: %v", gogsSrc)
	}
}

func TestWebhookMissingConfigDoesNotForceMasterBranch(t *testing.T) {
	// GitLab binding uses branch "main"; platform API and disk both have no config.
	env := setupWebhookEnv(t, model.PlatformGitLab, "")
	body, _ := json.Marshal(map[string]any{
		"object_kind": "push",
		"ref":         "refs/heads/main",
		"before":      "b1",
		"after":       "a1",
		"project": map[string]any{
			"id": 7, "name": "r", "path_with_namespace": "o/r",
			"web_url": "https://gitlab.local/o/r", "default_branch": "main",
			"namespace": map[string]any{"full_path": "o"},
		},
	})
	h := http.Header{}
	h.Set("X-Gitlab-Event", "Push Hook")
	h.Set("X-Gitlab-Token", env.secret)
	h.Set("X-Gitlab-Event-UUID", "no-config-1")
	res := env.wh.Handle(context.Background(), h, "", body, "1.2.3.4")
	if res.Status != 200 || res.Message != "" {
		t.Fatalf("push without gitage.config.json should enqueue for binding branch main: %+v", res)
	}
	tasks, total, err := env.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	if err != nil || total != 1 || tasks[0].Branch != "main" {
		t.Fatalf("task not enqueued on binding branch: %+v total=%d err=%v", tasks, total, err)
	}
}

func TestWebhookGitLabNestedSubgroup(t *testing.T) {
	env := setupWebhookEnv(t, model.PlatformGitLab, `{}`)
	// Bind a nested subgroup repository using the same credential.
	sub, _, err := env.ps.CreateBinding(env.actor, "127.0.0.1", BindingInput{
		CredentialID: env.binding.CredentialID, Owner: "group/sub", Repo: "docs", Branch: "main",
	}, "http://gitage.local")
	if err != nil {
		t.Fatalf("create subgroup binding: %v", err)
	}
	if sub.BranchKey != "main" {
		t.Fatalf("branchKey = %q", sub.BranchKey)
	}
	stored, _ := env.st.GetBinding(sub.ID)
	sec, err := env.ps.BindingSecret(stored)
	if err != nil {
		t.Fatalf("binding secret: %v", err)
	}
	body, _ := json.Marshal(map[string]any{
		"object_kind":   "push",
		"ref":           "refs/heads/main",
		"before":        "b1",
		"after":         "a1",
		"user_username": "gluser",
		"project": map[string]any{
			"id": 7, "name": "docs", "path_with_namespace": "group/sub/docs",
			"web_url":        "https://gitlab.local/group/sub/docs",
			"git_http_url":   "https://gitlab.local/group/sub/docs.git",
			"default_branch": "main",
			"namespace":      map[string]any{"full_path": "group/sub"},
		},
	})
	h := http.Header{}
	h.Set("X-Gitlab-Event", "Push Hook")
	h.Set("X-Gitlab-Event-UUID", "sub-delivery-1")
	h.Set("X-Gitlab-Token", sec)
	res := env.wh.Handle(context.Background(), h, "", body, "1.2.3.4")
	if res.Status != 200 || res.Message != "" {
		t.Fatalf("subgroup webhook failed: %+v", res)
	}
	tasks, total, err := env.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	if err != nil || total != 1 {
		t.Fatalf("tasks total=%d err=%v", total, err)
	}
	if tasks[0].Owner != "group/sub" || tasks[0].Repo != "docs" || tasks[0].BranchKey != "main" || tasks[0].RepositoryBindingID != sub.ID {
		t.Fatalf("subgroup task wrong: %+v", tasks[0])
	}
}

func TestVerifySignatureGiteaKnownVector(t *testing.T) {
	// RFC 4231 Test Case 2: HMAC-SHA256("Jefe", "what do ya want for nothing?").
	body := []byte("what do ya want for nothing?")
	want := "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843"
	if got := hmacHex(body, "Jefe"); got != want {
		t.Fatalf("hmacHex = %s, want %s", got, want)
	}
	h := http.Header{}
	h.Set("X-Gitea-Signature", want)
	if !verifySignature(model.PlatformGitea, h, nil, body, "Jefe") {
		t.Fatal("gitea verify should accept RFC 4231 bare lowercase hex HMAC-SHA256")
	}
	h.Set("X-Gitea-Signature", strings.ToUpper(want))
	if !verifySignature(model.PlatformGitea, h, nil, body, "Jefe") {
		t.Fatal("gitea verify should accept uppercase hex signature")
	}
	// A different secret (stale hook secret / wrong binding secret) must fail.
	if verifySignature(model.PlatformGitea, h, nil, body, "other-secret") {
		t.Fatal("gitea verify must reject signature computed with another secret")
	}
}

func TestWebhookVerifySignatureToggle(t *testing.T) {
	env := setupWebhookEnv(t, model.PlatformGitea, `{"type":"markdown","path":"docs"}`)
	log, readLog := newCaptureLogger(t)
	env.wh.Log = log

	payload := map[string]any{
		"ref":    "refs/heads/master",
		"before": "aaa",
		"after":  "bbb",
		"repository": map[string]any{
			"name": "r", "full_name": "o/r", "owner": map[string]any{"login": "o"},
		},
	}
	body, _ := json.Marshal(payload)

	// Default (verification enabled): valid signature passes; bad/missing signatures are rejected.
	okH := http.Header{}
	okH.Set("X-Gitea-Event", "push")
	okH.Set("X-Gitea-Delivery", "toggle-ok")
	okH.Set("X-Gitea-Signature", giteaSignature(body, env.secret))
	if res := env.wh.Handle(context.Background(), okH, "", body, "1.2.3.4"); res.Status != 200 || res.Code != "OK" {
		t.Fatalf("valid signature should pass with verification on: %+v", res)
	}
	badH := http.Header{}
	badH.Set("X-Gitea-Event", "push")
	badH.Set("X-Gitea-Delivery", "toggle-bad")
	badH.Set("X-Gitea-Signature", strings.Repeat("0", 64))
	if res := env.wh.Handle(context.Background(), badH, "", body, "1.2.3.4"); res.Status != 401 {
		t.Fatalf("bad signature should be rejected with verification on: %+v", res)
	}
	noSigH := http.Header{}
	noSigH.Set("X-Gitea-Event", "push")
	noSigH.Set("X-Gitea-Delivery", "toggle-nosig")
	if res := env.wh.Handle(context.Background(), noSigH, "", body, "1.2.3.4"); res.Status != 401 {
		t.Fatalf("missing signature should be rejected with verification on: %+v", res)
	}

	// Missing binding secret: rejected while verification is enabled (unchanged behavior).
	emptySecret := *env.binding
	emptySecret.WebhookSecretEnc = ""
	if err := env.st.UpdateBinding(&emptySecret); err != nil {
		t.Fatalf("clear binding secret: %v", err)
	}
	if res := env.wh.Handle(context.Background(), badH, "", body, "1.2.3.4"); res.Status != 401 {
		t.Fatalf("empty secret should be rejected with verification on: %+v", res)
	}

	// Explicitly disable verification: requests with missing/bad signatures or no secret
	// are accepted and each skip emits a WARN with correlation fields.
	hookCfg := env.cfg.HookSnapshot()
	off := false
	hookCfg.VerifySignature = &off
	env.cfg.ApplyRuntimeUpdate(platform.RuntimeConfigUpdate{Hook: &hookCfg})

	ctxOff := platform.WithRequestID(context.Background(), "req_toggle_off")
	offH := http.Header{}
	offH.Set("X-Gitea-Event", "push")
	offH.Set("X-Gitea-Delivery", "toggle-off-missing-sig")
	if res := env.wh.Handle(ctxOff, offH, "", body, "1.2.3.4"); res.Status != 200 || res.Code != "OK" {
		t.Fatalf("missing signature should pass with verification off: %+v", res)
	}
	offBad := badH.Clone()
	offBad.Set("X-Gitea-Delivery", "toggle-off-bad-sig")
	if res := env.wh.Handle(ctxOff, offBad, "", body, "1.2.3.4"); res.Status != 200 || res.Code != "OK" {
		t.Fatalf("bad signature should pass with verification off: %+v", res)
	}
	offNoSecret := noSigH.Clone()
	offNoSecret.Set("X-Gitea-Delivery", "toggle-off-no-secret")
	if res := env.wh.Handle(ctxOff, offNoSecret, "", body, "1.2.3.4"); res.Status != 200 || res.Code != "OK" {
		t.Fatalf("request without binding secret should pass with verification off: %+v", res)
	}
	tasks, total, err := env.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	if err != nil || total != 4 {
		t.Fatalf("tasks total=%d err=%v tasks=%+v", total, err, tasks)
	}
	foundOff := false
	for _, task := range tasks {
		if task.DeliveryID == "toggle-off-missing-sig" {
			foundOff = true
			break
		}
	}
	if !foundOff {
		t.Fatalf("off-mode task not enqueued: %+v", tasks)
	}

	text := readLog()
	assertLogContains(t, text,
		"level=WARN",
		"验签已关闭",
		"event=webhook.signature_skipped",
		"platform=gitea",
		"repo=o/r",
		"eventName=push",
		"deliveryId=toggle-off-missing-sig",
		"requestId=req_toggle_off",
		"ip=1.2.3.4",
		"component=webhook",
	)
	assertLogNotContains(t, text, env.secret)
}

func TestExtractRepoNestedNamespaceFullName(t *testing.T) {
	owner, repo := extractRepo(map[string]any{
		"repository": map[string]any{"full_name": "group/sub/docs"},
	})
	if owner != "group/sub" || repo != "docs" {
		t.Fatalf("full_name nested owner/repo = %q/%q", owner, repo)
	}
	owner, repo = extractRepo(map[string]any{
		"project": map[string]any{"path_with_namespace": "group/sub/docs"},
	})
	if owner != "group/sub" || repo != "docs" {
		t.Fatalf("path_with_namespace nested owner/repo = %q/%q", owner, repo)
	}
}
