package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"gitage/internal/model"
)

// ErrDuplicateDelivery is returned when a webhook delivery was already recorded.
var ErrDuplicateDelivery = errors.New("duplicate delivery")

const taskCols = `t.id, t.repository_binding_id, t.delivery_id, t.event, t.ref, t.branch, t.commit_before, t.commit_after, t.status, t.error, t.attempt, t.progress, t.progress_stage, t.progress_detail, t.payload_json, t.push_json, t.created_at, t.started_at, t.finished_at, COALESCE(b.owner,''), COALESCE(b.repo,''), COALESCE(b.branch_key,'')`

func scanTask(scanner interface{ Scan(...any) error }) (*model.DeployTask, error) {
	var t model.DeployTask
	var created, started, finished string
	err := scanner.Scan(&t.ID, &t.RepositoryBindingID, &t.DeliveryID, &t.Event, &t.Ref, &t.Branch, &t.CommitBefore, &t.CommitAfter, &t.Status, &t.Error, &t.Attempt, &t.Progress, &t.ProgressStage, &t.ProgressDetail, &t.PayloadJSON, &t.PushJSON, &created, &started, &finished, &t.Owner, &t.Repo, &t.BranchKey)
	if err != nil {
		return nil, err
	}
	t.CreatedAt = parseTimeStr(created)
	t.StartedAt = parseTimeStr(started)
	t.FinishedAt = parseTimeStr(finished)
	return &t, nil
}

const taskSelect = `SELECT ` + taskCols + ` FROM deploy_task t JOIN repository_binding b ON b.id = t.repository_binding_id`

// CreateDeployTask inserts a queued task; returns ErrDuplicateDelivery on duplicate delivery id.
func (s *Store) CreateDeployTask(t *model.DeployTask) error {
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	if t.Status == "" {
		t.Status = model.TaskQueued
	}
	if t.ProgressStage == "" {
		t.ProgressStage = model.DeployStageQueued
	}
	if t.ProgressDetail == "" && t.Status == model.TaskQueued {
		t.ProgressDetail = "等待执行"
	}
	_, err := s.DB.Exec(`INSERT INTO deploy_task (id, repository_binding_id, delivery_id, event, ref, branch, commit_before, commit_after, status, error, attempt, progress, progress_stage, progress_detail, payload_json, push_json, created_at, started_at, finished_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.RepositoryBindingID, t.DeliveryID, t.Event, t.Ref, t.Branch, t.CommitBefore, t.CommitAfter, t.Status, t.Error, t.Attempt, t.Progress, t.ProgressStage, t.ProgressDetail, t.PayloadJSON, t.PushJSON, timeStr(t.CreatedAt), timeStr(t.StartedAt), timeStr(t.FinishedAt))
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "unique constraint failed: deploy_task.repository_binding_id, deploy_task.delivery_id") ||
			(strings.Contains(msg, "unique constraint") && strings.Contains(msg, "delivery_id")) {
			return ErrDuplicateDelivery
		}
		return err
	}
	return nil
}

// GetDeployTask loads one task with binding joins.
func (s *Store) GetDeployTask(id string) (*model.DeployTask, error) {
	row := s.DB.QueryRow(taskSelect+` WHERE t.id = ?`, id)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return t, err
}

// ClaimTask atomically moves a queued task to running. Returns false if it was not queued.
func (s *Store) ClaimTask(id string) (bool, error) {
	res, err := s.DB.Exec(`UPDATE deploy_task SET status = 'running', started_at = ?, progress = 5, progress_stage = ?, progress_detail = ? WHERE id = ? AND status = 'queued'`,
		nowStr(), model.DeployStagePreparing, "任务已领取，开始部署", id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// UpdateTaskProgress updates a task's percentage, current stage and detail text.
func (s *Store) UpdateTaskProgress(id string, progress int, stage, detail string) error {
	if progress < 0 {
		progress = 0
	}
	if progress > 100 {
		progress = 100
	}
	_, err := s.DB.Exec(`UPDATE deploy_task SET progress = ?, progress_stage = ?, progress_detail = ? WHERE id = ?`, progress, stage, detail, id)
	return err
}

// FinishTask records a terminal task status.
func (s *Store) FinishTask(id, status, errMsg, commitAfter string) error {
	_, err := s.DB.Exec(`UPDATE deploy_task SET status = ?, error = ?,
		commit_after = CASE WHEN ? <> '' THEN ? ELSE commit_after END,
		progress = CASE WHEN ? = 'success' THEN 100 ELSE progress END,
		progress_stage = CASE WHEN ? = 'success' THEN ? WHEN ? = 'failed' THEN ? ELSE progress_stage END,
		progress_detail = CASE WHEN ? = 'success' THEN ? ELSE progress_detail END,
		finished_at = ? WHERE id = ?`,
		status, errMsg, commitAfter, commitAfter,
		status, status, model.DeployStageDone, status, model.DeployStageFailed, status, "部署完成",
		nowStr(), id)
	return err
}

// RetryTask moves a failed task back to queued and increments attempt.
func (s *Store) RetryTask(id string) (bool, error) {
	res, err := s.DB.Exec(`UPDATE deploy_task SET status = 'queued', error = '', started_at = '', finished_at = '', attempt = attempt + 1, progress = 0, progress_stage = ?, progress_detail = ? WHERE id = ? AND status = 'failed'`,
		model.DeployStageQueued, "等待重新执行", id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ResetRunningToQueued resets interrupted tasks on startup.
func (s *Store) ResetRunningToQueued() (int64, error) {
	res, err := s.DB.Exec(`UPDATE deploy_task SET status = 'queued', started_at = '', progress = 0, progress_stage = ?, progress_detail = ? WHERE status = 'running'`,
		model.DeployStageQueued, "服务重启，任务重新排队")
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListQueuedTasks returns queued tasks ordered FIFO, including payload/push JSON.
func (s *Store) ListQueuedTasks() ([]model.DeployTask, error) {
	rows, err := s.DB.Query(taskSelect + ` WHERE t.status = 'queued' ORDER BY t.created_at ASC, t.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.DeployTask
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// GetActiveTask returns the oldest queued/running task for owner/repo/branchKey.
func (s *Store) GetActiveTask(owner, repo, branchKey string) (*model.DeployTask, error) {
	row := s.DB.QueryRow(taskSelect+` WHERE b.owner = ? AND b.repo = ? AND b.branch_key = ? AND t.status IN ('queued','running') ORDER BY CASE t.status WHEN 'running' THEN 0 ELSE 1 END, t.created_at ASC LIMIT 1`, owner, repo, branchKey)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return t, err
}

// TaskFilter filters task listings.
type TaskFilter struct {
	OwnerUserID string // restrict to bindings owned by this user ("" = all)
	Status      string
	Owner       string
	Repo        string
	BranchKey   string
	Page        int
	PageSize    int
}

// ListDeployTasks lists tasks with pagination.
func (s *Store) ListDeployTasks(f TaskFilter) ([]model.DeployTask, int, error) {
	where := ` WHERE 1=1`
	args := []any{}
	if f.OwnerUserID != "" {
		where += ` AND b.owner_user_id = ?`
		args = append(args, f.OwnerUserID)
	}
	if f.Status != "" {
		where += ` AND t.status = ?`
		args = append(args, f.Status)
	}
	if f.Owner != "" {
		where += ` AND b.owner = ?`
		args = append(args, f.Owner)
	}
	if f.Repo != "" {
		where += ` AND b.repo = ?`
		args = append(args, f.Repo)
	}
	if f.BranchKey != "" {
		where += ` AND b.branch_key = ?`
		args = append(args, f.BranchKey)
	}
	var total int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM deploy_task t JOIN repository_binding b ON b.id = t.repository_binding_id`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize <= 0 {
		f.PageSize = 20
	}
	qargs := append(append([]any{}, args...), f.PageSize, (f.Page-1)*f.PageSize)
	rows, err := s.DB.Query(taskSelect+where+` ORDER BY t.created_at DESC LIMIT ? OFFSET ?`, qargs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []model.DeployTask
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *t)
	}
	return out, total, rows.Err()
}

// CleanupDeployTasks removes terminal (success/failed) tasks older than
// retentionDays and trims the total number of terminal tasks to maxKeep.
// Queued/running tasks are never deleted. Zero values disable the check.
func (s *Store) CleanupDeployTasks(retentionDays, maxKeep int) (int64, error) {
	var total int64
	if retentionDays > 0 {
		cutoff := time.Now().UTC().Add(-time.Duration(retentionDays) * 24 * time.Hour)
		res, err := s.DB.Exec(`DELETE FROM deploy_task WHERE status IN ('success','failed') AND unixepoch(COALESCE(NULLIF(finished_at,''), created_at), 'subsec') < unixepoch(?, 'subsec')`, timeStr(cutoff))
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			total += n
		}
	}
	if maxKeep > 0 {
		res, err := s.DB.Exec(`DELETE FROM deploy_task WHERE status IN ('success','failed') AND id NOT IN (
			SELECT id FROM deploy_task WHERE status IN ('success','failed')
			ORDER BY unixepoch(COALESCE(NULLIF(finished_at,''), created_at), 'subsec') DESC, id DESC LIMIT ?)`, maxKeep)
		if err != nil {
			return total, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			total += n
		}
	}
	return total, nil
}
