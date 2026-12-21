package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

// DeployService runs the persistent deploy queue and atomic publish pipeline.
type DeployService struct {
	Store    *store.Store
	Cfg      *platform.Config
	Box      *platform.SecretBox
	Log      *platform.Logger
	Git      *platform.GitRunner
	Content  *ContentService
	Platform *PlatformService
	Locks    *PublishLocks

	notify   chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	loopDone chan struct{}

	mu          sync.Mutex
	activeRepos map[string]int
	running     int

	// NotifyAllowLoopbackForTest relaxes loopback SSRF blocking (tests only).
	NotifyAllowLoopbackForTest bool
	// NotifyRetryBaseDelay overrides the notification retry backoff (tests only).
	NotifyRetryBaseDelay time.Duration
}

func NewDeployService(st *store.Store, cfg *platform.Config, box *platform.SecretBox, log *platform.Logger, git *platform.GitRunner, content *ContentService, ps *PlatformService, locks *PublishLocks) *DeployService {
	ctx, cancel := context.WithCancel(context.Background())
	return &DeployService{
		Store:       st,
		Cfg:         cfg,
		Box:         box,
		Log:         log,
		Git:         git,
		Content:     content,
		Platform:    ps,
		Locks:       locks,
		notify:      make(chan struct{}, 1),
		ctx:         ctx,
		cancel:      cancel,
		activeRepos: map[string]int{},
		loopDone:    make(chan struct{}),
	}
}

// Notify wakes the scheduler.
func (d *DeployService) Notify() {
	select {
	case d.notify <- struct{}{}:
	default:
	}
}

// setProgress records a task progress snapshot; failures are logged and never abort deployment.
func (d *DeployService) setProgress(taskID string, progress int, stage, detail string) {
	if err := d.Store.UpdateTaskProgress(taskID, progress, stage, detail); err != nil && d.Log != nil {
		d.Log.Warn("更新部署进度失败", "task", taskID, "error", err)
	}
}

// Start recovers state and launches the scheduler.
func (d *DeployService) Start() {
	if n, err := d.Store.ResetRunningToQueued(); err != nil && d.Log != nil {
		d.Log.Error("重置运行中任务失败", "error", err)
	} else if n > 0 && d.Log != nil {
		d.Log.Info("已恢复中断的部署任务", "count", n)
	}
	d.recoverStaging()
	go d.loop()
}

// Stop stops the scheduler and waits for in-flight tasks until ctx expires.
func (d *DeployService) Stop(ctx context.Context) {
	d.cancel()
	<-d.loopDone
	done := make(chan struct{})
	go func() {
		d.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (d *DeployService) loop() {
	defer close(d.loopDone)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-d.ctx.Done():
			return
		case <-d.notify:
			d.schedule()
		case <-ticker.C:
			d.schedule()
		}
	}
}

func (d *DeployService) schedule() {
	for {
		if d.ctx.Err() != nil {
			return
		}
		d.mu.Lock()
		running := d.running
		active := make(map[string]int, len(d.activeRepos))
		for k, v := range d.activeRepos {
			active[k] = v
		}
		d.mu.Unlock()
		if running >= d.Cfg.DeployMaxConcurrent() {
			return
		}
		tasks, err := d.Store.ListQueuedTasks()
		if err != nil {
			if d.Log != nil {
				d.Log.Error("读取部署队列失败", "error", err)
			}
			return
		}
		dispatched := false
		for _, t := range tasks {
			if d.ctx.Err() != nil {
				return
			}
			d.mu.Lock()
			if d.running >= d.Cfg.DeployMaxConcurrent() {
				d.mu.Unlock()
				return
			}
			repoKey := t.Owner + "/" + t.Repo
			if d.activeRepos[repoKey] > 0 {
				d.mu.Unlock()
				continue
			}
			d.mu.Unlock()
			claimed, err := d.Store.ClaimTask(t.ID)
			if err != nil || !claimed {
				continue
			}
			d.mu.Lock()
			d.activeRepos[repoKey]++
			d.running++
			d.mu.Unlock()
			dispatched = true
			t := t
			d.wg.Add(1)
			go func() {
				defer d.wg.Done()
				d.execute(t)
				d.mu.Lock()
				d.activeRepos[repoKey]--
				if d.activeRepos[repoKey] <= 0 {
					delete(d.activeRepos, repoKey)
				}
				d.running--
				d.mu.Unlock()
				d.Notify()
			}()
		}
		if !dispatched {
			return
		}
	}
}

func (d *DeployService) stagingRoot() string {
	return filepath.Join(d.Cfg.Paths.ProjectRoot, ".staging")
}

func (d *DeployService) oldDirFor(owner, repo, branchKey string) string {
	return filepath.Join(d.stagingRoot(), ".old", owner, repo, branchKey)
}

// recoverStaging restores interrupted swaps and removes orphan staging directories.
func (d *DeployService) recoverStaging() {
	staging := d.stagingRoot()
	entries, err := os.ReadDir(staging)
	if err != nil {
		return
	}
	oldRoot := filepath.Join(staging, ".old")
	for _, e := range entries {
		name := e.Name()
		if name == ".old" {
			continue
		}
		_ = os.RemoveAll(filepath.Join(staging, name))
	}
	if !platform.DirExists(oldRoot) {
		return
	}
	owners, _ := os.ReadDir(oldRoot)
	for _, oe := range owners {
		if !oe.IsDir() {
			continue
		}
		repos, _ := os.ReadDir(filepath.Join(oldRoot, oe.Name()))
		for _, re := range repos {
			if !re.IsDir() {
				continue
			}
			branches, _ := os.ReadDir(filepath.Join(oldRoot, oe.Name(), re.Name()))
			for _, be := range branches {
				if !be.IsDir() {
					continue
				}
				oldPath := filepath.Join(oldRoot, oe.Name(), re.Name(), be.Name())
				target := filepath.Join(d.Cfg.Paths.ProjectRoot, oe.Name(), re.Name(), be.Name())
				if !platform.DirExists(target) {
					_ = os.MkdirAll(filepath.Dir(target), 0o755)
					if err := platform.RenameWithRetry(oldPath, target, 20); err != nil && d.Log != nil {
						d.Log.Error("恢复中断发布的旧版本失败", "target", target, "error", err)
					} else if d.Log != nil {
						d.Log.Info("已恢复中断发布的旧版本", "target", target)
					}
				} else {
					_ = os.RemoveAll(oldPath)
				}
			}
		}
	}
	_ = os.RemoveAll(oldRoot)
}

func (d *DeployService) failTask(task *model.DeployTask, secret string, err error) {
	msg := platform.SanitizeErrorSummary(err.Error(), secret)
	if ferr := d.Store.FinishTask(task.ID, model.TaskFailed, msg, ""); ferr != nil && d.Log != nil {
		d.Log.Error("记录部署失败状态出错", "task", task.ID, "error", ferr)
	}
	writeAudit(d.Store, "", "system", "deploy.failed", task.Owner+"/"+task.Repo+"@"+task.Branch, "failure", "", "task="+task.ID+" "+msg)
	if d.Log != nil {
		d.Log.Error("部署失败", "task", task.ID, "repo", task.Owner+"/"+task.Repo, "error", msg)
	}
	d.notifyDeployFailure(*task, msg)
}

func (d *DeployService) execute(task model.DeployTask) {
	binding, err := d.Store.GetBinding(task.RepositoryBindingID)
	if err != nil || binding == nil {
		d.failTask(&task, "", errors.New("repository binding not found"))
		return
	}
	if !binding.Enabled {
		d.failTask(&task, "", errors.New("repository binding is disabled"))
		return
	}
	cred, err := d.Store.GetCredential(binding.CredentialID)
	if err != nil || cred == nil {
		d.failTask(&task, "", errors.New("platform credential not found"))
		return
	}
	if !cred.Enabled {
		d.failTask(&task, "", errors.New("platform credential is disabled"))
		return
	}
	secret, err := d.Platform.CredentialPlainSecret(cred)
	if err != nil {
		d.failTask(&task, "", fmt.Errorf("解密凭据失败: %w", err))
		return
	}
	gitCred := platform.GitCredentialFor(cred.Platform, cred.AuthType, cred.Username, secret)
	cloneURL := platform.DeriveCloneURL(cred.Platform, cred.BaseURL, binding.Owner, binding.Repo)
	worktree := d.Content.worktreeDir(binding.Owner, binding.Repo, binding.BranchKey)
	ctx, cancel := context.WithTimeout(d.ctx, 20*time.Minute)
	defer cancel()

	d.setProgress(task.ID, 10, model.DeployStagePreparing, "校验完成，准备部署工作区")
	staging := filepath.Join(d.stagingRoot(), task.ID)
	commit, err := d.buildStaging(ctx, task, binding, cred, gitCred, cloneURL, worktree, staging)
	if err != nil {
		_ = os.RemoveAll(staging)
		d.failTask(&task, secret, err)
		return
	}
	target := filepath.Join(d.Cfg.Paths.ProjectRoot, binding.Owner, binding.Repo, binding.BranchKey)
	full := BranchFullName(binding.Owner, binding.Repo, binding.BranchKey)
	d.setProgress(task.ID, 75, model.DeployStagePublishing, "正在发布新版本")
	unlock := d.Locks.Lock(full)
	err = d.publish(staging, target, binding.Owner, binding.Repo, binding.BranchKey)
	unlock()
	if err != nil {
		_ = os.RemoveAll(staging)
		d.failTask(&task, secret, err)
		return
	}
	d.Content.BumpBranch(binding.Owner, binding.Repo, binding.BranchKey)
	d.setProgress(task.ID, 95, model.DeployStagePublishing, "发布完成，正在收尾")
	if err := d.Store.FinishTask(task.ID, model.TaskSuccess, "", commit); err != nil && d.Log != nil {
		d.Log.Error("记录部署成功状态出错", "task", task.ID, "error", err)
	}
	writeAudit(d.Store, "", "system", "deploy.success", binding.Owner+"/"+binding.Repo+"@"+binding.Branch, "success", "", "task="+task.ID+" commit="+commit)
	if d.Log != nil {
		d.Log.Info("部署成功", "task", task.ID, "repo", binding.Owner+"/"+binding.Repo, "branch", binding.Branch, "commit", commit)
	}
	if d.Cfg.FileInfo.Mode == model.FileInfoIndexed {
		owner, repo, branchKey := binding.Owner, binding.Repo, binding.BranchKey
		go func() {
			ictx, icancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer icancel()
			if ierr := d.Content.IndexBranch(ictx, owner, repo, branchKey); ierr != nil && d.Log != nil {
				d.Log.Warn("更新文件元信息索引失败", "branch", owner+"/"+repo+"/"+branchKey, "error", ierr)
			}
		}()
	}
}

// buildStaging syncs the branch worktree and copies it into the staging directory.
// The branch worktree lock is held only for this phase so concurrent metadata
// indexing/lazy git log lookups never race with checkout/clean.
func (d *DeployService) buildStaging(ctx context.Context, task model.DeployTask, binding *model.RepositoryBinding, cred *model.PlatformCredential, gitCred *platform.GitCredential, cloneURL, worktree, staging string) (string, error) {
	unlock := d.Content.LockWorktree(binding.Owner, binding.Repo, binding.BranchKey)
	defer unlock()
	d.setProgress(task.ID, 20, model.DeployStageSyncing, "正在同步远程仓库代码")
	if err := d.syncWorktree(ctx, worktree, cloneURL, binding.Branch, task, gitCred); err != nil {
		return "", err
	}
	d.setProgress(task.ID, 45, model.DeployStageBuilding, "正在读取内容配置")
	headOut, err := d.Git.Run(ctx, worktree, gitCred, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	commit := strings.TrimSpace(headOut)
	pushJSON := task.PushJSON
	if strings.TrimSpace(pushJSON) == "" {
		pushJSON = "{}"
	}
	// Always stamp the bound credential's real platform so source/edit links stay
	// correct even for manual deploys and retried legacy tasks.
	pushJSON = withPushPlatform(pushJSON, cred.Platform)
	if err := platform.WriteFileAtomic(filepath.Join(worktree, "gitage.push.json"), []byte(pushJSON), 0o644); err != nil {
		return "", fmt.Errorf("写入 gitage.push.json 失败: %w", err)
	}
	var cfg model.BranchConfig
	if raw, err := os.ReadFile(filepath.Join(worktree, "gitage.config.json")); err == nil {
		if parsed, perr := ParseBranchConfig(raw); perr == nil {
			cfg = parsed
		} else {
			cfg = d.Cfg.DefaultBranchConfig()
		}
	} else {
		cfg = d.Cfg.DefaultBranchConfig()
	}
	if err := os.RemoveAll(staging); err != nil {
		return "", err
	}
	d.setProgress(task.ID, 55, model.DeployStageBuilding, "正在构建发布副本")
	if _, err := platform.CopyTreeWithIgnore(worktree, staging, cfg.Ignore); err != nil {
		_ = os.RemoveAll(staging)
		return "", fmt.Errorf("构建发布副本失败: %w", err)
	}
	d.setProgress(task.ID, 70, model.DeployStageBuilding, "发布副本构建完成")
	return commit, nil
}

func (d *DeployService) syncWorktree(ctx context.Context, worktree, cloneURL, branch string, task model.DeployTask, cred *platform.GitCredential) error {
	hasGit := platform.DirExists(filepath.Join(worktree, ".git"))
	if !hasGit {
		if err := os.MkdirAll(filepath.Dir(worktree), 0o755); err != nil {
			return err
		}
		if platform.DirExists(worktree) {
			_ = os.RemoveAll(worktree)
		}
		d.setProgress(task.ID, 24, model.DeployStageSyncing, "正在克隆远程仓库")
		if _, err := d.Git.Run(ctx, filepath.Dir(worktree), cred, "clone", "--branch", branch, "--single-branch", "--no-tags", cloneURL, worktree); err != nil {
			return err
		}
	} else {
		if _, err := d.Git.Run(ctx, worktree, cred, "remote", "set-url", "origin", cloneURL); err != nil {
			return err
		}
	}
	if task.Event == model.EventTag {
		tag := strings.TrimPrefix(task.Ref, "refs/tags/")
		if tag == "" {
			return errors.New("标签引用为空")
		}
		d.setProgress(task.ID, 30, model.DeployStageSyncing, "正在拉取标签 "+tag)
		if _, err := d.Git.Run(ctx, worktree, cred, "fetch", "--prune", "origin", "+refs/tags/"+tag+":refs/tags/"+tag); err != nil {
			return err
		}
		d.setProgress(task.ID, 36, model.DeployStageSyncing, "正在检出标签 "+tag)
		if _, err := d.Git.Run(ctx, worktree, cred, "checkout", "-f", "--detach", "refs/tags/"+tag); err != nil {
			return err
		}
		if _, err := d.Git.Run(ctx, worktree, cred, "reset", "--hard", "refs/tags/"+tag); err != nil {
			return err
		}
		d.setProgress(task.ID, 42, model.DeployStageSyncing, "正在清理工作区")
		_, err := d.Git.Run(ctx, worktree, cred, "clean", "-fdx")
		return err
	}
	d.setProgress(task.ID, 30, model.DeployStageSyncing, "正在拉取分支 "+branch)
	if _, err := d.Git.Run(ctx, worktree, cred, "fetch", "--prune", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch); err != nil {
		return err
	}
	d.setProgress(task.ID, 36, model.DeployStageSyncing, "正在检出分支 "+branch)
	if _, err := d.Git.Run(ctx, worktree, cred, "checkout", "-f", "-B", branch, "refs/remotes/origin/"+branch); err != nil {
		return err
	}
	if _, err := d.Git.Run(ctx, worktree, cred, "reset", "--hard", "refs/remotes/origin/"+branch); err != nil {
		return err
	}
	d.setProgress(task.ID, 42, model.DeployStageSyncing, "正在清理工作区")
	_, err := d.Git.Run(ctx, worktree, cred, "clean", "-fdx")
	return err
}

// publish swaps staging into target atomically under the write lock.
func (d *DeployService) publish(staging, target, owner, repo, branchKey string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	targetExists := platform.DirExists(target)
	oldDir := d.oldDirFor(owner, repo, branchKey)
	_ = os.RemoveAll(oldDir)
	if targetExists {
		if err := os.MkdirAll(filepath.Dir(oldDir), 0o755); err != nil {
			return err
		}
		if err := platform.RenameWithRetry(target, oldDir, 20); err != nil {
			return fmt.Errorf("备份当前版本失败: %w", err)
		}
	}
	if err := platform.RenameWithRetry(staging, target, 20); err != nil {
		if targetExists {
			_ = platform.RenameWithRetry(oldDir, target, 20)
		}
		return fmt.Errorf("发布新版本失败: %w", err)
	}
	if targetExists {
		if rmErr := os.RemoveAll(oldDir); rmErr != nil && d.Log != nil {
			d.Log.Warn("清理旧版本目录失败", "path", oldDir, "error", rmErr)
		}
	}
	return nil
}

// TriggerManual creates a manual deploy task for a binding.
func (d *DeployService) TriggerManual(actor *model.User, ip string, b *model.RepositoryBinding) (*model.DeployTask, error) {
	if err := CheckPlatformAccess(d.Cfg, actor); err != nil {
		return nil, err
	}
	if !b.Enabled {
		return nil, model.ErrConflict("仓库绑定已禁用")
	}
	if cred, err := d.Store.GetCredential(b.CredentialID); err != nil {
		return nil, err
	} else if cred != nil && !cred.Enabled {
		return nil, model.ErrConflict("平台凭据已被管理员禁用，无法部署")
	}
	var push map[string]any
	pushPath := filepath.Join(d.Cfg.Paths.ProjectRoot, b.Owner, b.Repo, b.BranchKey, "gitage.push.json")
	if data, err := os.ReadFile(pushPath); err == nil {
		_ = json.Unmarshal(data, &push)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	repoObj := mapField(push, "repository")
	if repoObj == nil {
		repoObj = map[string]any{}
	}
	if _, ok := repoObj["name"]; !ok {
		repoObj["name"] = b.Repo
	}
	if _, ok := repoObj["full_name"]; !ok {
		repoObj["full_name"] = b.Owner + "/" + b.Repo
	}
	if _, ok := repoObj["owner"]; !ok {
		repoObj["owner"] = map[string]any{"login": b.Owner, "username": b.Owner}
	}
	repoObj["pushed_at"] = now
	repoObj["updated_at"] = now
	if push == nil {
		push = map[string]any{}
	}
	push["ref"] = "refs/heads/" + b.Branch
	if _, ok := push["commits"]; !ok {
		push["commits"] = []any{}
	}
	if _, ok := push["before"]; !ok {
		push["before"] = ""
	}
	if _, ok := push["after"]; !ok {
		push["after"] = ""
	}
	push["repository"] = repoObj
	platformName := ""
	if b.CredentialID != "" {
		if cred, err := d.Store.GetCredential(b.CredentialID); err == nil && cred != nil {
			platformName = cred.Platform
		}
	}
	if !model.ValidPlatform(platformName) {
		platformName = b.Platform
	}
	if model.ValidPlatform(platformName) {
		push["gitage_platform"] = platformName
	}
	if _, ok := push["pusher"]; !ok {
		push["pusher"] = map[string]any{"login": actor.Username, "username": actor.Username, "full_name": actor.DisplayName}
	}
	if _, ok := push["sender"]; !ok {
		push["sender"] = push["pusher"]
	}
	pushJSON, _ := json.Marshal(push)
	task := &model.DeployTask{
		ID:                  platform.NewID("task"),
		RepositoryBindingID: b.ID,
		Event:               model.EventManual,
		Ref:                 "refs/heads/" + b.Branch,
		Branch:              b.Branch,
		Status:              model.TaskQueued,
		PayloadJSON:         "{}",
		PushJSON:            string(pushJSON),
	}
	if err := d.Store.CreateDeployTask(task); err != nil {
		return nil, err
	}
	writeAudit(d.Store, actor.ID, actor.Username, "deploy.manual", b.Owner+"/"+b.Repo+"@"+b.Branch, "success", ip, "task="+task.ID)
	d.Notify()
	// Reload joined fields for response.
	if full, err := d.Store.GetDeployTask(task.ID); err == nil && full != nil {
		return full, nil
	}
	return task, nil
}

// RetryTask retries a failed task; restrictOwnerID limits to a user's own bindings (admin passes "").
func (d *DeployService) RetryTask(actor *model.User, ip, taskID, restrictOwnerID string) (*model.DeployTask, error) {
	if err := CheckPlatformAccess(d.Cfg, actor); err != nil {
		return nil, err
	}
	task, err := d.Store.GetDeployTask(taskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, model.ErrNotFound("部署任务不存在")
	}
	b, err := d.Store.GetBinding(task.RepositoryBindingID)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, model.ErrNotFound("仓库绑定不存在")
	}
	if restrictOwnerID != "" && b.OwnerUserID != restrictOwnerID && actor.Role != model.RoleAdmin {
		return nil, model.ErrForbidden("无权操作该部署任务")
	}
	if task.Status != model.TaskFailed {
		return nil, model.ErrConflict("只有失败的任务可以重试")
	}
	ok, err := d.Store.RetryTask(taskID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, model.ErrConflict("任务状态已变化，无法重试")
	}
	writeAudit(d.Store, actor.ID, actor.Username, "deploy.retry", task.Owner+"/"+task.Repo+"@"+task.Branch, "success", ip, "task="+task.ID)
	d.Notify()
	if full, err := d.Store.GetDeployTask(taskID); err == nil && full != nil {
		return full, nil
	}
	return task, nil
}

// RunTaskNow is a test helper that executes a single queued task synchronously (used by tests).
func (d *DeployService) RunTaskNow(taskID string) {
	task, err := d.Store.GetDeployTask(taskID)
	if err != nil || task == nil {
		return
	}
	if ok, _ := d.Store.ClaimTask(taskID); !ok {
		return
	}
	d.execute(*task)
}

// withPushPlatform stamps gitage_platform onto a push payload using the bound
// credential's platform. It leaves already-stamped payloads untouched.
func withPushPlatform(raw, platformName string) string {
	if !model.ValidPlatform(platformName) {
		return raw
	}
	var obj map[string]any
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &obj); err != nil {
			obj = nil
		}
	}
	if obj == nil {
		obj = map[string]any{}
	}
	if existing, ok := obj["gitage_platform"].(string); ok && strings.EqualFold(strings.TrimSpace(existing), platformName) {
		return raw
	}
	obj["gitage_platform"] = platformName
	b, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return string(b)
}
