package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
		d.Log.ForComponent(componentDeploy).Warn("更新部署进度失败",
			"event", "deploy.progress_failed",
			"taskId", taskID,
			"stage", stage,
			"error", platform.ErrorString(err),
		)
	}
}

// deployRun carries per-task log/context state through the pipeline.
type deployRun struct {
	d     *DeployService
	task  model.DeployTask
	start time.Time
	stage string
	log   *slog.Logger
}

func (d *DeployService) newDeployRun(task model.DeployTask) *deployRun {
	return &deployRun{
		d:     d,
		task:  task,
		start: time.Now(),
		stage: "queued",
		log: d.Log.ForComponent(componentDeploy).With(
			"taskId", task.ID,
			"repo", task.Owner+"/"+task.Repo,
			"branch", task.Branch,
			"taskEvent", task.Event,
			"deliveryId", task.DeliveryID,
			"attempt", task.Attempt,
		),
	}
}

func (r *deployRun) progress(progress int, stage, detail string) {
	r.stage = stage
	r.d.setProgress(r.task.ID, progress, stage, detail)
	r.log.Info("部署阶段推进",
		"event", "deploy.stage",
		"stage", stage,
		"progress", progress,
		"detail", detail,
		"commit", r.task.CommitAfter,
		"durationMs", time.Since(r.start).Milliseconds(),
	)
}

func (r *deployRun) elapsedMs() int64 { return time.Since(r.start).Milliseconds() }

// Start recovers state and launches the scheduler.
func (d *DeployService) Start() {
	if n, err := d.Store.ResetRunningToQueued(); err != nil && d.Log != nil {
		d.Log.ForComponent(componentDeploy).Error("重置运行中任务失败", "event", "deploy.recover_failed", "error", platform.ErrorString(err))
	} else if n > 0 && d.Log != nil {
		d.Log.ForComponent(componentDeploy).Info("已恢复中断的部署任务", "event", "deploy.recovered", "count", n)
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
				d.Log.ForComponent(componentDeploy).Error("读取部署队列失败", "event", "deploy.queue_failed", "error", platform.ErrorString(err))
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
	return BranchDirPath(filepath.Join(d.stagingRoot(), ".old"), owner, repo, branchKey)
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
				if owner, ok := model.DecodePathSegment(oe.Name()); ok && model.IsValidOwnerPath(owner) {
					if branchKey, _, ok2 := model.NormalizeBranchKey(be.Name()); ok2 {
						target = BranchDirPath(d.Cfg.Paths.ProjectRoot, owner, re.Name(), branchKey)
					}
				}
				if !platform.DirExists(target) {
					_ = os.MkdirAll(filepath.Dir(target), 0o755)
					if err := platform.RenameWithRetry(oldPath, target, 20); err != nil && d.Log != nil {
						d.Log.ForComponent(componentDeploy).Error("恢复中断发布的旧版本失败", "event", "deploy.recover_failed", "target", target, "error", platform.ErrorString(err))
					} else if d.Log != nil {
						d.Log.ForComponent(componentDeploy).Info("已恢复中断发布的旧版本", "event", "deploy.recovered", "target", target)
					}
				} else {
					_ = os.RemoveAll(oldPath)
				}
			}
		}
	}
	_ = os.RemoveAll(oldRoot)
}

func (d *DeployService) failTask(task *model.DeployTask, secret string, err error, stage string, durationMs int64) {
	msg := platform.SanitizeErrorSummary(platform.ErrorString(err, secret), secret)
	if ferr := d.Store.FinishTask(task.ID, model.TaskFailed, msg, ""); ferr != nil && d.Log != nil {
		d.Log.ForComponent(componentDeploy).Error("记录部署失败状态出错",
			"event", "deploy.status_update_failed",
			"taskId", task.ID,
			"error", platform.ErrorString(ferr),
		)
	}
	writeAudit(d.Store, "", "system", "deploy.failed", task.Owner+"/"+task.Repo+"@"+task.Branch, "failure", "", "task="+task.ID+" "+msg)
	d.Log.ForComponent(componentDeploy).Error("部署任务失败",
		"event", "deploy.task.failed",
		"taskId", task.ID,
		"repo", task.Owner+"/"+task.Repo,
		"branch", task.Branch,
		"commit", task.CommitAfter,
		"taskEvent", task.Event,
		"stage", stage,
		"durationMs", durationMs,
		"attempt", task.Attempt,
		"deliveryId", task.DeliveryID,
		"error", msg,
	)
	d.notifyDeployFailure(*task, msg)
}

func (d *DeployService) execute(task model.DeployTask) {
	run := d.newDeployRun(task)
	run.log.Info("开始部署任务",
		"event", "deploy.task.started",
		"commit", task.CommitAfter,
	)
	binding, err := d.Store.GetBinding(task.RepositoryBindingID)
	if err != nil || binding == nil {
		if err != nil {
			run.log.Error("查询仓库绑定失败", "event", "deploy.task.failed", "stage", run.stage, "error", platform.ErrorString(err))
		}
		d.failTask(&task, "", errors.New("repository binding not found"), run.stage, run.elapsedMs())
		return
	}
	if !binding.Enabled {
		d.failTask(&task, "", errors.New("repository binding is disabled"), run.stage, run.elapsedMs())
		return
	}
	cred, err := d.Store.GetCredential(binding.CredentialID)
	if err != nil || cred == nil {
		if err != nil {
			run.log.Error("查询平台凭据失败", "event", "deploy.task.failed", "stage", run.stage, "error", platform.ErrorString(err))
		}
		d.failTask(&task, "", errors.New("platform credential not found"), run.stage, run.elapsedMs())
		return
	}
	if !cred.Enabled {
		d.failTask(&task, "", errors.New("platform credential is disabled"), run.stage, run.elapsedMs())
		return
	}
	secret, err := d.Platform.CredentialPlainSecret(cred)
	if err != nil {
		d.failTask(&task, "", fmt.Errorf("解密凭据失败: %w", err), run.stage, run.elapsedMs())
		return
	}
	gitCred := platform.GitCredentialFor(cred.Platform, cred.AuthType, cred.Username, secret)
	cloneURL := platform.DeriveCloneURL(cred.Platform, cred.BaseURL, binding.Owner, binding.Repo)
	worktree := d.Content.worktreeDir(binding.Owner, binding.Repo, binding.BranchKey)
	ctx, cancel := context.WithTimeout(d.ctx, 20*time.Minute)
	defer cancel()

	run.progress(10, model.DeployStagePreparing, "校验完成，准备部署工作区")
	staging := filepath.Join(d.stagingRoot(), task.ID)
	commit, err := d.buildStaging(ctx, run, binding, cred, gitCred, cloneURL, worktree, staging)
	if err != nil {
		_ = os.RemoveAll(staging)
		d.failTask(&task, secret, err, run.stage, run.elapsedMs())
		return
	}
	run.task.CommitAfter = commit
	target := BranchDirPath(d.Cfg.Paths.ProjectRoot, binding.Owner, binding.Repo, binding.BranchKey)
	full := BranchFullName(binding.Owner, binding.Repo, binding.BranchKey)
	run.progress(75, model.DeployStagePublishing, "正在发布新版本")
	unlock := d.Locks.Lock(full)
	err = d.publish(staging, target, binding.Owner, binding.Repo, binding.BranchKey)
	unlock()
	if err != nil {
		_ = os.RemoveAll(staging)
		d.failTask(&task, secret, err, run.stage, run.elapsedMs())
		return
	}
	d.Content.BumpBranch(binding.Owner, binding.Repo, binding.BranchKey)
	run.progress(95, model.DeployStagePublishing, "发布完成，正在收尾")
	if err := d.Store.FinishTask(task.ID, model.TaskSuccess, "", commit); err != nil && d.Log != nil {
		run.log.Error("记录部署成功状态出错", "event", "deploy.status_update_failed", "commit", commit, "error", platform.ErrorString(err))
	}
	writeAudit(d.Store, "", "system", "deploy.success", binding.Owner+"/"+binding.Repo+"@"+binding.Branch, "success", "", "task="+task.ID+" commit="+commit)
	run.log.Info("部署成功",
		"event", "deploy.task.succeeded",
		"commit", commit,
		"durationMs", run.elapsedMs(),
	)
	if d.Cfg.FileInfo.Mode == model.FileInfoIndexed {
		owner, repo, branchKey := binding.Owner, binding.Repo, binding.BranchKey
		go func() {
			ictx, icancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer icancel()
			if ierr := d.Content.IndexBranch(ictx, owner, repo, branchKey); ierr != nil && d.Log != nil {
				d.Log.ForComponent(componentContent).Warn("更新文件元信息索引失败",
					"event", "content.index_failed",
					"branch", owner+"/"+repo+"/"+branchKey,
					"error", platform.ErrorString(ierr),
				)
			}
		}()
	}
}

// buildStaging syncs the branch worktree and copies it into the staging directory.
// The branch worktree lock is held only for this phase so concurrent metadata
// indexing/lazy git log lookups never race with checkout/clean.
func (d *DeployService) buildStaging(ctx context.Context, run *deployRun, binding *model.RepositoryBinding, cred *model.PlatformCredential, gitCred *platform.GitCredential, cloneURL, worktree, staging string) (string, error) {
	task := run.task
	unlock := d.Content.LockWorktree(binding.Owner, binding.Repo, binding.BranchKey)
	defer unlock()
	run.progress(20, model.DeployStageSyncing, "正在同步远程仓库代码")
	if err := d.syncWorktree(ctx, run, worktree, cloneURL, binding.Branch, gitCred); err != nil {
		return "", err
	}
	run.progress(45, model.DeployStageBuilding, "正在读取内容配置")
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
	cfg := d.Cfg.DefaultBranchConfig()
	if parsed, fileName, found, cerr := ReadBranchConfigDir(worktree); cerr != nil {
		if d.Log != nil {
			d.Log.ForComponent(componentContent).Warn("分支内容配置解析失败，部署使用默认配置模板",
				"event", "deploy.config_parse_failed",
				"branch", binding.Owner+"/"+binding.Repo+"/"+binding.BranchKey,
				"file", fileName,
				"error", platform.ErrorString(cerr),
			)
		}
	} else if found {
		cfg = parsed
	}
	if err := os.RemoveAll(staging); err != nil {
		return "", err
	}
	run.progress(55, model.DeployStageBuilding, "正在构建发布副本")
	if _, err := platform.CopyTreeWithIgnore(worktree, staging, cfg.Ignore); err != nil {
		_ = os.RemoveAll(staging)
		return "", fmt.Errorf("构建发布副本失败: %w", err)
	}
	run.progress(70, model.DeployStageBuilding, "发布副本构建完成")
	return commit, nil
}

func (d *DeployService) syncWorktree(ctx context.Context, run *deployRun, worktree, cloneURL, branch string, cred *platform.GitCredential) error {
	hasGit := platform.DirExists(filepath.Join(worktree, ".git"))
	if !hasGit {
		if err := os.MkdirAll(filepath.Dir(worktree), 0o755); err != nil {
			return err
		}
		if platform.DirExists(worktree) {
			_ = os.RemoveAll(worktree)
		}
		run.progress(24, model.DeployStageSyncing, "正在克隆远程仓库")
		if _, err := d.Git.Run(ctx, filepath.Dir(worktree), cred, "clone", "--branch", branch, "--single-branch", "--no-tags", cloneURL, worktree); err != nil {
			return err
		}
	} else {
		if _, err := d.Git.Run(ctx, worktree, cred, "remote", "set-url", "origin", cloneURL); err != nil {
			return err
		}
	}
	if run.task.Event == model.EventTag {
		tag := strings.TrimPrefix(run.task.Ref, "refs/tags/")
		if tag == "" {
			return errors.New("标签引用为空")
		}
		run.progress(30, model.DeployStageSyncing, "正在拉取标签 "+tag)
		if _, err := d.Git.Run(ctx, worktree, cred, "fetch", "--prune", "origin", "+refs/tags/"+tag+":refs/tags/"+tag); err != nil {
			return err
		}
		run.progress(36, model.DeployStageSyncing, "正在检出标签 "+tag)
		if _, err := d.Git.Run(ctx, worktree, cred, "checkout", "-f", "--detach", "refs/tags/"+tag); err != nil {
			return err
		}
		if _, err := d.Git.Run(ctx, worktree, cred, "reset", "--hard", "refs/tags/"+tag); err != nil {
			return err
		}
		run.progress(42, model.DeployStageSyncing, "正在清理工作区")
		_, err := d.Git.Run(ctx, worktree, cred, "clean", "-fdx")
		return err
	}
	run.progress(30, model.DeployStageSyncing, "正在拉取分支 "+branch)
	if _, err := d.Git.Run(ctx, worktree, cred, "fetch", "--prune", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch); err != nil {
		return err
	}
	run.progress(36, model.DeployStageSyncing, "正在检出分支 "+branch)
	if _, err := d.Git.Run(ctx, worktree, cred, "checkout", "-f", "-B", branch, "refs/remotes/origin/"+branch); err != nil {
		return err
	}
	if _, err := d.Git.Run(ctx, worktree, cred, "reset", "--hard", "refs/remotes/origin/"+branch); err != nil {
		return err
	}
	run.progress(42, model.DeployStageSyncing, "正在清理工作区")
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
			d.Log.ForComponent(componentDeploy).Warn("清理旧版本目录失败", "event", "deploy.cleanup_failed", "path", oldDir, "error", platform.ErrorString(rmErr))
		}
	}
	return nil
}

// TriggerManual creates a manual deploy task for a binding.
func (d *DeployService) TriggerManual(actor *model.User, ip string, b *model.RepositoryBinding) (*model.DeployTask, error) {
	return d.TriggerManualCtx(context.Background(), actor, ip, b)
}

// TriggerManualCtx creates a manual deploy task and links logs/audit to the initiating request.
func (d *DeployService) TriggerManualCtx(ctx context.Context, actor *model.User, ip string, b *model.RepositoryBinding) (*model.DeployTask, error) {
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
	pushPath := filepath.Join(BranchDirPath(d.Cfg.Paths.ProjectRoot, b.Owner, b.Repo, b.BranchKey), "gitage.push.json")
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
	writeAuditCtx(ctx, d.Store, actor.ID, actor.Username, "deploy.manual", b.Owner+"/"+b.Repo+"@"+b.Branch, "success", ip, "task="+task.ID)
	d.Log.ForComponent(componentDeploy).Info("已创建手动部署任务",
		"event", "deploy.manual",
		"taskId", task.ID,
		"repo", b.Owner+"/"+b.Repo,
		"branch", b.Branch,
		"actorId", actor.ID,
		"actor", actor.Username,
		"ip", ip,
		"requestId", reqIDFromContext(ctx),
	)
	d.Notify()
	// Reload joined fields for response.
	if full, err := d.Store.GetDeployTask(task.ID); err == nil && full != nil {
		return full, nil
	}
	return task, nil
}

// RetryTask retries a failed task; restrictOwnerID limits to a user's own bindings (admin passes "").
func (d *DeployService) RetryTask(actor *model.User, ip, taskID, restrictOwnerID string) (*model.DeployTask, error) {
	return d.RetryTaskCtx(context.Background(), actor, ip, taskID, restrictOwnerID)
}

// RetryTaskCtx retries a failed task and links logs/audit to the initiating request.
func (d *DeployService) RetryTaskCtx(ctx context.Context, actor *model.User, ip, taskID, restrictOwnerID string) (*model.DeployTask, error) {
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
	writeAuditCtx(ctx, d.Store, actor.ID, actor.Username, "deploy.retry", task.Owner+"/"+task.Repo+"@"+task.Branch, "success", ip, "task="+task.ID)
	d.Log.ForComponent(componentDeploy).Info("已重试部署任务",
		"event", "deploy.retry",
		"taskId", task.ID,
		"repo", task.Owner+"/"+task.Repo,
		"branch", task.Branch,
		"commit", task.CommitAfter,
		"actorId", actor.ID,
		"actor", actor.Username,
		"ip", ip,
		"requestId", reqIDFromContext(ctx),
	)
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
