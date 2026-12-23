package service

import (
	"time"

	"gitage/internal/platform"
	"gitage/internal/store"
)

// RunRetentionCleanup applies the runtime retention policies for deploy tasks
// and audit logs. It is safe to call periodically.
func RunRetentionCleanup(st *store.Store, cfg *platform.Config, log *platform.Logger) {
	if st == nil || cfg == nil {
		return
	}
	if n, err := st.CleanupDeployTasks(cfg.DeployRetentionDays(), cfg.DeployMaxTasks()); err != nil {
		if log != nil {
			log.ForComponent("maintenance").Warn("清理过期部署任务失败",
				"event", "maintenance.retention_failed",
				"target", "deploy_task",
				"error", platform.ErrorString(err),
			)
		}
	} else if n > 0 && log != nil {
		log.ForComponent("maintenance").Info("已清理过期部署任务", "event", "maintenance.retention_done", "target", "deploy_task", "count", n)
	}
	if days := cfg.AuditRetentionDays(); days > 0 {
		cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
		if n, err := st.DeleteAuditLogsBefore(cutoff); err != nil {
			if log != nil {
				log.ForComponent("maintenance").Warn("清理过期审计日志失败",
					"event", "maintenance.retention_failed",
					"target", "audit_log",
					"error", platform.ErrorString(err),
				)
			}
		} else if n > 0 && log != nil {
			log.ForComponent("maintenance").Info("已清理过期审计日志", "event", "maintenance.retention_done", "target", "audit_log", "count", n)
		}
	}
}
