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
			log.Warn("清理过期部署任务失败", "error", err)
		}
	} else if n > 0 && log != nil {
		log.Info("已清理过期部署任务", "count", n)
	}
	if days := cfg.AuditRetentionDays(); days > 0 {
		cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
		if n, err := st.DeleteAuditLogsBefore(cutoff); err != nil {
			if log != nil {
				log.Warn("清理过期审计日志失败", "error", err)
			}
		} else if n > 0 && log != nil {
			log.Info("已清理过期审计日志", "count", n)
		}
	}
}
