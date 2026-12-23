package service

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

type localRepo struct {
	t    *testing.T
	base string
	bare string
	work string
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Test Author",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test Author",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func newLocalRepo(t *testing.T) *localRepo {
	t.Helper()
	base := t.TempDir()
	bare := filepath.Join(base, "o", "r.git")
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, bare, "init", "--bare")
	work := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, work, "init", "-b", "master")
	gitRun(t, work, "config", "user.name", "Test Author")
	gitRun(t, work, "config", "user.email", "test@example.com")
	gitRun(t, work, "remote", "add", "origin", bare)
	return &localRepo{t: t, base: base, bare: bare, work: work}
}

func (r *localRepo) write(rel, content string) {
	writeFile(r.t, filepath.Join(r.work, filepath.FromSlash(rel)), content)
}

func (r *localRepo) commit(msg string) string {
	r.t.Helper()
	gitRun(r.t, r.work, "add", "-A")
	gitRun(r.t, r.work, "commit", "-m", msg, "--allow-empty")
	return gitRun(r.t, r.work, "rev-parse", "HEAD")
}

func (r *localRepo) push(refspec string) {
	r.t.Helper()
	gitRun(r.t, r.work, "push", "origin", refspec)
}

func (r *localRepo) baseURL() string {
	p := filepath.ToSlash(r.base)
	if strings.HasPrefix(p, "/") {
		return "file://" + p
	}
	return "file:///" + p
}

type deployEnv struct {
	cfg     *platform.Config
	st      *store.Store
	actor   *model.User
	ps      *PlatformService
	content *ContentService
	deploy  *DeployService
	binding *model.RepositoryBinding
	credID  string
	secret  string
}

func setupDeployEnv(t *testing.T, repo *localRepo, branch string, mode string) *deployEnv {
	t.Helper()
	cfg := testConfig(t)
	cfg.FileInfo.Mode = mode
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	actor := createTestAdmin(t, st, cfg)
	ps := NewPlatformService(st, cfg, box, testLogger())
	locks := NewPublishLocks()
	cache := store.NewCache(512)
	git := &platform.GitRunner{Timeout: 2 * time.Minute}
	content := NewContentService(st, cfg, testLogger(), locks, cache, git)
	deploy := NewDeployService(st, cfg, box, testLogger(), git, content, ps, locks)
	cred, err := ps.CreateCredential(actor, "127.0.0.1", CredentialInput{
		Platform: model.PlatformGitea, BaseURL: repo.baseURL(), AuthType: "token", Name: "local", Secret: "test-secret-token",
	})
	if err != nil {
		t.Fatalf("create credential: %v", err)
	}
	b, _, err := ps.CreateBinding(actor, "127.0.0.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: branch}, "http://gitage.local")
	if err != nil {
		t.Fatalf("create binding: %v", err)
	}
	return &deployEnv{cfg: cfg, st: st, actor: actor, ps: ps, content: content, deploy: deploy, binding: b, credID: cred.ID, secret: "test-secret-token"}
}

func makePushPayload(ref, msg string) string {
	obj := map[string]any{
		"ref": ref, "before": "0000000", "after": "1111111",
		"commits":     []any{map[string]any{"id": "1111111", "message": msg}},
		"head_commit": map[string]any{"id": "1111111", "message": msg, "author": map[string]any{"name": "Dev"}},
		"repository": map[string]any{
			"name": "r", "full_name": "o/r", "description": "demo", "html_url": "https://git.local/o/r",
			"updated_at": "2026-12-17T08:00:00Z",
			"owner":      map[string]any{"login": "o"},
		},
		"pusher": map[string]any{"login": "dev", "username": "dev"},
	}
	b, _ := json.Marshal(obj)
	return string(b)
}

func (e *deployEnv) addTask(event, ref, branch, delivery string) *model.DeployTask {
	task := &model.DeployTask{
		ID:                  platform.NewID("task"),
		RepositoryBindingID: e.binding.ID,
		DeliveryID:          delivery,
		Event:               event,
		Ref:                 ref,
		Branch:              branch,
		Status:              model.TaskQueued,
		PushJSON:            makePushPayload(ref, "deploy "+branch),
		PayloadJSON:         "{}",
	}
	if err := e.st.CreateDeployTask(task); err != nil {
		e.tHelp(err)
	}
	return task
}

func (e *deployEnv) tHelp(err error) {
	panic(err)
}

func TestPushDeploySuccessAndCredentialHygiene(t *testing.T) {
	repo := newLocalRepo(t)
	repo.write("gitage.config.json", `{"type":"markdown","path":"docs","ignore":["*.tmp"]}`)
	repo.write("docs/index.md", "# Home v1")
	repo.write("docs/keep.tmp", "should be ignored")
	repo.write("docs/sub/guide.md", "# Guide")
	repo.commit("initial commit")
	repo.push("master")

	env := setupDeployEnv(t, repo, "master", model.FileInfoIndexed)
	task := env.addTask("push", "refs/heads/master", "master", "d-1")
	env.deploy.RunTaskNow(task.ID)
	done, err := env.st.GetDeployTask(task.ID)
	if err != nil || done == nil {
		t.Fatalf("load task: %v", err)
	}
	if done.Status != model.TaskSuccess {
		t.Fatalf("deploy failed: %+v", done)
	}
	if done.CommitAfter == "" || done.FinishedAt.IsZero() {
		t.Errorf("task fields missing: %+v", done)
	}

	target := filepath.Join(env.cfg.Paths.ProjectRoot, "o", "r", "master")
	check := func(rel string, want bool) {
		st, err := os.Stat(filepath.Join(target, filepath.FromSlash(rel)))
		exists := err == nil && !st.IsDir()
		if exists != want {
			t.Errorf("target %s exists=%v want %v", rel, exists, want)
		}
	}
	check("docs/index.md", true)
	check("docs/sub/guide.md", true)
	check("gitage.config.json", true)
	check("gitage.push.json", true)
	check("docs/keep.tmp", false)
	check(".git/config", false)

	content, _ := os.ReadFile(filepath.Join(target, "docs", "index.md"))
	if string(content) != "# Home v1" {
		t.Errorf("deployed content wrong: %q", content)
	}
	var push map[string]any
	data, _ := os.ReadFile(filepath.Join(target, "gitage.push.json"))
	if err := json.Unmarshal(data, &push); err != nil || push["ref"] != "refs/heads/master" {
		t.Errorf("gitage.push.json wrong: %s err=%v", data, err)
	}
	// Git config must not contain credentials.
	worktree := env.content.worktreeDir("o", "r", "master")
	gitConfig, _ := os.ReadFile(filepath.Join(worktree, ".git", "config"))
	if strings.Contains(string(gitConfig), env.secret) || strings.Contains(string(gitConfig), "test-secret-token") {
		t.Fatalf("credential leaked into .git/config: %s", gitConfig)
	}
	if strings.Contains(string(gitConfig), "@") {
		t.Fatalf("userinfo leaked into .git/config remote: %s", gitConfig)
	}

	// Content service serves deployed branch.
	ov, err := env.content.Overview("o", "r", "master")
	if err != nil || ov.PageConfig.ContentRoot != "docs" {
		t.Fatalf("overview after deploy: %+v %v", ov, err)
	}
	file, err := env.content.ReadFile("o", "r", "master", "index.md")
	if err != nil || file.Content != "# Home v1" {
		t.Fatalf("read deployed file: %+v %v", file, err)
	}

	// Second push updates content.
	repo.write("docs/index.md", "# Home v2")
	repo.write("docs/new.md", "# New")
	repo.commit("second commit")
	repo.push("master")
	task2 := env.addTask("push", "refs/heads/master", "master", "d-2")
	env.deploy.RunTaskNow(task2.ID)
	done2, _ := env.st.GetDeployTask(task2.ID)
	if done2.Status != model.TaskSuccess {
		t.Fatalf("second deploy failed: %+v", done2)
	}
	content, _ = os.ReadFile(filepath.Join(target, "docs", "index.md"))
	if string(content) != "# Home v2" {
		t.Errorf("second deploy content wrong: %q", content)
	}
	if !platform.FileExists(filepath.Join(target, "docs", "new.md")) {
		t.Error("new file missing after second deploy")
	}
}

func TestNestedBranchAndTagDeploy(t *testing.T) {
	repo := newLocalRepo(t)
	repo.write("gitage.config.json", `{"type":"markdown","path":"docs"}`)
	repo.write("docs/index.md", "# Master")
	repo.commit("master commit")
	repo.push("master")
	gitRun(t, repo.work, "checkout", "-b", "feature/x")
	repo.write("docs/index.md", "# Feature X")
	repo.commit("feature commit")
	repo.push("feature/x")
	gitRun(t, repo.work, "tag", "v1.0.0")
	repo.push("v1.0.0")
	gitRun(t, repo.work, "checkout", "master")

	// Nested branch deploy.
	env := setupDeployEnv(t, repo, "feature/x", model.FileInfoLazy)
	if env.binding.BranchKey != "feature%2Fx" {
		t.Fatalf("branchKey = %s", env.binding.BranchKey)
	}
	task := env.addTask("push", "refs/heads/feature/x", "feature/x", "nested-1")
	env.deploy.RunTaskNow(task.ID)
	done, _ := env.st.GetDeployTask(task.ID)
	if done.Status != model.TaskSuccess {
		t.Fatalf("nested deploy failed: %+v", done)
	}
	target := filepath.Join(env.cfg.Paths.ProjectRoot, "o", "r", "feature%2Fx")
	data, err := os.ReadFile(filepath.Join(target, "docs", "index.md"))
	if err != nil || string(data) != "# Feature X" {
		t.Fatalf("nested branch content wrong: %q %v", data, err)
	}
	ov, err := env.content.Overview("o", "r", "feature%2Fx")
	if err != nil || ov.Branch != "feature/x" {
		t.Fatalf("overview nested: %+v %v", ov, err)
	}

	// Tag deploy into binding branch directory.
	env2 := setupDeployEnv(t, repo, "master", model.FileInfoLazy)
	tagTask := env2.addTask("tag", "refs/tags/v1.0.0", "master", "tag-1")
	env2.deploy.RunTaskNow(tagTask.ID)
	doneTag, _ := env2.st.GetDeployTask(tagTask.ID)
	if doneTag.Status != model.TaskSuccess {
		t.Fatalf("tag deploy failed: %+v", doneTag)
	}
	target2 := filepath.Join(env2.cfg.Paths.ProjectRoot, "o", "r", "master")
	data, err = os.ReadFile(filepath.Join(target2, "docs", "index.md"))
	if err != nil || string(data) != "# Feature X" {
		t.Fatalf("tag deploy content wrong: %q %v", data, err)
	}
}

func TestFailedDeployKeepsOldVersionAndRetry(t *testing.T) {
	repo := newLocalRepo(t)
	repo.write("gitage.config.json", `{"type":"markdown","path":"docs"}`)
	repo.write("docs/index.md", "# Stable")
	repo.commit("stable commit")
	repo.push("master")
	env := setupDeployEnv(t, repo, "master", model.FileInfoLazy)
	t1 := env.addTask("push", "refs/heads/master", "master", "ok-1")
	env.deploy.RunTaskNow(t1.ID)
	if done, _ := env.st.GetDeployTask(t1.ID); done.Status != model.TaskSuccess {
		t.Fatalf("initial deploy failed: %+v", done)
	}
	target := filepath.Join(env.cfg.Paths.ProjectRoot, "o", "r", "master")

	// Break the remote so fetch fails.
	brokenBare := repo.bare + ".broken"
	if err := os.Rename(repo.bare, brokenBare); err != nil {
		t.Fatalf("rename bare: %v", err)
	}
	t2 := env.addTask("push", "refs/heads/master", "master", "fail-1")
	env.deploy.RunTaskNow(t2.ID)
	failed, _ := env.st.GetDeployTask(t2.ID)
	if failed.Status != model.TaskFailed || failed.Error == "" {
		t.Fatalf("expected failure: %+v", failed)
	}
	if strings.Contains(failed.Error, env.secret) {
		t.Fatalf("secret leaked into error: %s", failed.Error)
	}
	// Old version still served.
	data, _ := os.ReadFile(filepath.Join(target, "docs", "index.md"))
	if string(data) != "# Stable" {
		t.Fatalf("old version lost after failed deploy: %q", data)
	}
	if f, err := env.content.ReadFile("o", "r", "master", "index.md"); err != nil || f.Content != "# Stable" {
		t.Fatalf("content service should serve old version: %+v %v", f, err)
	}

	// Restore remote, retry failed task.
	if err := os.Rename(brokenBare, repo.bare); err != nil {
		t.Fatalf("restore bare: %v", err)
	}
	retried, err := env.deploy.RetryTask(env.actor, "127.0.0.1", t2.ID, env.actor.ID)
	if err != nil || retried.Status != model.TaskQueued || retried.Attempt != 1 {
		t.Fatalf("retry: %+v %v", retried, err)
	}
	env.deploy.RunTaskNow(t2.ID)
	if done, _ := env.st.GetDeployTask(t2.ID); done.Status != model.TaskSuccess {
		t.Fatalf("retry deploy failed: %+v", done)
	}
	// Retrying a success task is rejected.
	if _, err := env.deploy.RetryTask(env.actor, "127.0.0.1", t2.ID, env.actor.ID); err == nil {
		t.Fatal("retry of success task should fail")
	}
}

func TestPublishFailureRestoresTargetAndRecovery(t *testing.T) {
	repo := newLocalRepo(t)
	repo.write("gitage.config.json", `{"type":"markdown","path":"docs"}`)
	repo.write("docs/index.md", "# Original")
	repo.commit("init")
	repo.push("master")
	env := setupDeployEnv(t, repo, "master", model.FileInfoLazy)
	t1 := env.addTask("push", "refs/heads/master", "master", "pub-1")
	env.deploy.RunTaskNow(t1.ID)
	target := filepath.Join(env.cfg.Paths.ProjectRoot, "o", "r", "master")

	// Simulate staging rename failure by using a non-existent staging directory.
	missingStaging := filepath.Join(env.cfg.Paths.ProjectRoot, ".staging", "does-not-exist")
	if err := env.deploy.publish(missingStaging, target, "o", "r", "master"); err == nil {
		t.Fatal("publish with missing staging should fail")
	}
	data, err := os.ReadFile(filepath.Join(target, "docs", "index.md"))
	if err != nil || string(data) != "# Original" {
		t.Fatalf("target not restored after publish failure: %q %v", data, err)
	}

	// Crash recovery: target moved to .old and orphan staging present.
	oldDir := env.deploy.oldDirFor("o", "r", "master")
	if err := os.MkdirAll(filepath.Dir(oldDir), 0o755); err != nil {
		t.Fatal(err)
	}
	// On Windows, rename across dirs works as long as target not opened.
	if err := platform.RenameWithRetry(target, oldDir, 20); err != nil {
		t.Fatalf("move target to old: %v", err)
	}
	orphan := filepath.Join(env.cfg.Paths.ProjectRoot, ".staging", "orphan-task")
	writeFile(t, filepath.Join(orphan, "junk.txt"), "x")
	env.deploy.recoverStaging()
	if !platform.FileExists(filepath.Join(target, "docs", "index.md")) {
		t.Fatal("recoverStaging did not restore target")
	}
	if _, err := os.Stat(orphan); err == nil {
		t.Fatal("orphan staging directory not cleaned")
	}
}

func TestIndexedAndLazyMeta(t *testing.T) {
	repo := newLocalRepo(t)
	repo.write("gitage.config.json", `{"type":"markdown","path":"docs"}`)
	repo.write("docs/index.md", "# Index")
	repo.write("docs/sub/page.md", "# Page")
	repo.write("docs/中文文档.md", "# 中文")
	repo.commit("initial import")
	repo.push("master")
	env := setupDeployEnv(t, repo, "master", model.FileInfoIndexed)
	t1 := env.addTask("push", "refs/heads/master", "master", "idx-1")
	env.deploy.RunTaskNow(t1.ID)
	if done, _ := env.st.GetDeployTask(t1.ID); done.Status != model.TaskSuccess {
		t.Fatalf("deploy failed: %+v", done)
	}
	if err := env.content.IndexBranch(context.Background(), "o", "r", "master"); err != nil {
		t.Fatalf("index branch: %v", err)
	}
	metas, err := env.st.GetFileMetaMap("o", "r", "master", []string{"index.md", "sub/page.md", "中文文档.md"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"index.md", "sub/page.md", "中文文档.md"} {
		if metas[p].User != "Test Author" || metas[p].Date == "" || !strings.Contains(metas[p].Message, "initial import") {
			t.Errorf("initial index meta for %s wrong: %+v", p, metas[p])
		}
	}
	// Tree shows indexed metadata.
	nodes, err := env.content.Tree("o", "r", "master", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		if n.Name == "index.md" && n.Meta.User != "Test Author" {
			t.Errorf("tree meta not populated: %+v", n)
		}
	}
	// Recent updates comes from index.
	recent, err := env.content.RecentUpdates("o", "r", "master", 10)
	if err != nil || len(recent) != 3 {
		t.Fatalf("recent updates: %+v %v", recent, err)
	}

	// Update a file and delete another; incremental index.
	repo.write("docs/index.md", "# Index v2")
	repo.commit("update index")
	if err := os.Remove(filepath.Join(repo.work, "docs", "sub", "page.md")); err != nil {
		t.Fatal(err)
	}
	repo.commit("delete page")
	repo.push("master")
	t2 := env.addTask("push", "refs/heads/master", "master", "idx-2")
	env.deploy.RunTaskNow(t2.ID)
	if done, _ := env.st.GetDeployTask(t2.ID); done.Status != model.TaskSuccess {
		t.Fatalf("deploy 2 failed: %+v", done)
	}
	if err := env.content.IndexBranch(context.Background(), "o", "r", "master"); err != nil {
		t.Fatalf("incremental index: %v", err)
	}
	metas, _ = env.st.GetFileMetaMap("o", "r", "master", []string{"index.md", "sub/page.md"})
	if !strings.Contains(metas["index.md"].Message, "delete page") && !strings.Contains(metas["index.md"].Message, "update index") {
		t.Errorf("incremental meta not updated: %+v", metas["index.md"])
	}
	if metas["index.md"].Message != "delete page" && metas["index.md"].Message != "update index" {
		t.Errorf("unexpected latest message: %+v", metas["index.md"])
	}
	if metas["sub/page.md"].Date != "" {
		t.Errorf("deleted path should be removed from index: %+v", metas["sub/page.md"])
	}
	state, _ := env.st.GetIndexState("o", "r", "master")
	if state == nil || state.LastIndexedCommit == "" {
		t.Errorf("index state missing: %+v", state)
	}

	// Lazy mode file-meta via git log on the worktree.
	env.cfg.FileInfo.Mode = model.FileInfoLazy
	env.content.Cache.Bump("meta:" + BranchFullName("o", "r", "master"))
	items, err := env.content.FileMeta("o", "r", "master", []string{"index.md", "中文文档.md"})
	if err != nil || len(items) != 2 {
		t.Fatalf("lazy file-meta: %+v %v", items, err)
	}
	for _, it := range items {
		if it.Meta.User != "Test Author" || it.Meta.Date == "" || it.Meta.Message == "" {
			t.Errorf("lazy meta for %s wrong: %+v", it.Path, it.Meta)
		}
	}
	// Recent updates fallback uses a single bounded git log when the index is empty.
	if err := env.st.ClearFileMetaForBranch("o", "r", "master"); err != nil {
		t.Fatal(err)
	}
	recent, err = env.content.RecentUpdates("o", "r", "master", 10)
	if err != nil || len(recent) != 2 || recent[0].Path != "index.md" || recent[1].Path != "中文文档.md" {
		t.Fatalf("lazy recent updates fallback wrong: %+v %v", recent, err)
	}
	if recent[0].Meta.User != "Test Author" || recent[0].Meta.Date == "" || recent[0].Meta.Message == "" {
		t.Errorf("lazy recent meta wrong: %+v", recent[0].Meta)
	}
	// While the worktree is busy (deploy/index running), the fallback returns
	// immediately with an empty list instead of blocking the request.
	unlockWorktree := env.content.LockWorktree("o", "r", "master")
	start := time.Now()
	blocked, err := env.content.RecentUpdates("o", "r", "master", 10)
	elapsed := time.Since(start)
	unlockWorktree()
	if err != nil || len(blocked) != 0 {
		t.Fatalf("busy worktree fallback should be empty: %+v %v", blocked, err)
	}
	if elapsed > time.Second {
		t.Errorf("busy worktree fallback blocked for %v", elapsed)
	}
	// Off mode returns empty.
	env.cfg.FileInfo.Mode = model.FileInfoOff
	env.content.Cache.Bump("meta:" + BranchFullName("o", "r", "master"))
	items, _ = env.content.FileMeta("o", "r", "master", []string{"index.md"})
	if len(items) != 1 || items[0].Meta.Date != "" {
		t.Errorf("off meta not empty: %+v", items)
	}
	// Invalid paths rejected.
	if _, err := env.content.FileMeta("o", "r", "master", []string{"../x"}); err == nil {
		t.Error("invalid path should fail")
	}
}

func TestManualDeployAndWorker(t *testing.T) {
	repo := newLocalRepo(t)
	repo.write("gitage.config.json", `{"type":"markdown","path":"docs"}`)
	repo.write("docs/index.md", "# Worker")
	repo.commit("init")
	repo.push("master")
	env := setupDeployEnv(t, repo, "master", model.FileInfoLazy)
	task, err := env.deploy.TriggerManual(env.actor, "127.0.0.1", env.binding)
	if err != nil || task.Event != model.EventManual || task.Status != model.TaskQueued {
		t.Fatalf("manual trigger: %+v %v", task, err)
	}
	if len(task.PushJSON) == 0 || !strings.Contains(task.PushJSON, "refs/heads/master") {
		t.Errorf("manual push json wrong: %s", task.PushJSON)
	}
	// Disabled binding rejected.
	disabled := *env.binding
	disabled.Enabled = false
	if _, err := env.deploy.TriggerManual(env.actor, "127.0.0.1", &disabled); err == nil {
		t.Error("disabled binding manual deploy should fail")
	}

	// Start worker loop and wait for task completion.
	env.deploy.Start()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		done, _ := env.st.GetDeployTask(task.ID)
		if done != nil && (done.Status == model.TaskSuccess || done.Status == model.TaskFailed) {
			if done.Status != model.TaskSuccess {
				t.Fatalf("worker task failed: %+v", done)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			env.deploy.Stop(ctx)
			cancel()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	env.deploy.Stop(ctx)
	cancel()
	t.Fatal("worker did not process task within timeout")
}

func TestSubgroupOwnerDeploy(t *testing.T) {
	base := t.TempDir()
	bare := filepath.Join(base, "group", "sub", "docs.git")
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, bare, "init", "--bare")
	work := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, work, "init", "-b", "master")
	gitRun(t, work, "config", "user.name", "Test Author")
	gitRun(t, work, "config", "user.email", "test@example.com")
	gitRun(t, work, "remote", "add", "origin", bare)
	writeFile(t, filepath.Join(work, "gitage.config.json"), `{"type":"markdown","path":"docs"}`)
	writeFile(t, filepath.Join(work, "docs", "index.md"), "# Master")
	gitRun(t, work, "add", "-A")
	gitRun(t, work, "commit", "-m", "master commit")
	gitRun(t, work, "push", "origin", "master")
	gitRun(t, work, "checkout", "-b", "feature/x")
	writeFile(t, filepath.Join(work, "docs", "index.md"), "# Subgroup Feature")
	gitRun(t, work, "add", "-A")
	gitRun(t, work, "commit", "-m", "feature commit")
	gitRun(t, work, "push", "origin", "feature/x")
	gitRun(t, work, "checkout", "master")

	cfg := testConfig(t)
	cfg.FileInfo.Mode = model.FileInfoLazy
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	actor := createTestAdmin(t, st, cfg)
	ps := NewPlatformService(st, cfg, box, testLogger())
	locks := NewPublishLocks()
	cache := store.NewCache(512)
	git := &platform.GitRunner{Timeout: 2 * time.Minute}
	content := NewContentService(st, cfg, testLogger(), locks, cache, git)
	deploy := NewDeployService(st, cfg, box, testLogger(), git, content, ps, locks)

	p := filepath.ToSlash(base)
	baseURL := "file://" + p
	if !strings.HasPrefix(p, "/") {
		baseURL = "file:///" + p
	}
	cred, err := ps.CreateCredential(actor, "127.0.0.1", CredentialInput{
		Platform: model.PlatformGitea, BaseURL: baseURL, AuthType: "token", Name: "subgroup", Secret: "test-secret-token",
	})
	if err != nil {
		t.Fatalf("create credential: %v", err)
	}
	binding, _, err := ps.CreateBinding(actor, "127.0.0.1", BindingInput{CredentialID: cred.ID, Owner: "group/sub", Repo: "docs", Branch: "feature/x"}, "http://gitage.local")
	if err != nil {
		t.Fatalf("create subgroup binding: %v", err)
	}
	if binding.BranchKey != "feature%2Fx" {
		t.Fatalf("binding branchKey = %q", binding.BranchKey)
	}

	task := &model.DeployTask{
		ID:                  platform.NewID("task"),
		RepositoryBindingID: binding.ID,
		DeliveryID:          "sub-1",
		Event:               model.EventPush,
		Ref:                 "refs/heads/feature/x",
		Branch:              "feature/x",
		Status:              model.TaskQueued,
		PushJSON:            makePushPayload("refs/heads/feature/x", "deploy feature/x"),
		PayloadJSON:         "{}",
	}
	if err := st.CreateDeployTask(task); err != nil {
		t.Fatal(err)
	}
	deploy.RunTaskNow(task.ID)
	done, _ := st.GetDeployTask(task.ID)
	if done == nil || done.Status != model.TaskSuccess {
		t.Fatalf("subgroup deploy failed: %+v", done)
	}
	canonical := filepath.Join(cfg.Paths.ProjectRoot, "group%2Fsub", "docs", "feature%2Fx", "docs", "index.md")
	data, err := os.ReadFile(canonical)
	if err != nil || string(data) != "# Subgroup Feature" {
		t.Fatalf("canonical artifact wrong: %q %v", data, err)
	}
	ov, err := content.Overview("group/sub", "docs", "feature%2Fx")
	if err != nil || ov.BranchKey != "feature%2Fx" {
		t.Fatalf("overview after deploy: %+v %v", ov, err)
	}
	tree, err := content.Tree("group/sub", "docs", "feature%2Fx", "")
	if err != nil || len(tree) != 1 || tree[0].Name != "index.md" {
		t.Fatalf("tree: %+v %v", tree, err)
	}
	f, err := content.ReadFile("group/sub", "docs", "feature%2Fx", "index.md")
	if err != nil || f.Content != "# Subgroup Feature" || f.Path != "index.md" {
		t.Fatalf("read file: %+v %v", f, err)
	}
	raw, err := content.ResolveRaw("group/sub", "docs", "feature%2Fx", "/index.md")
	if err != nil || raw.IsDir {
		t.Fatalf("resolve raw: %+v %v", raw, err)
	}
	res, err := content.SearchFiles("group/sub", "docs", "feature%2Fx", "index", 10)
	if err != nil || res.Total != 1 {
		t.Fatalf("search: %+v %v", res, err)
	}
}
