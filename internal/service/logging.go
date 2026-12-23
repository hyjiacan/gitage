package service

import (
	"context"

	"gitage/internal/platform"
	"gitage/internal/store"
)

// Component names used for the component log field.
const (
	componentAuth        = "auth"
	componentWebhook     = "webhook"
	componentDeploy      = "deploy"
	componentContent     = "content"
	componentPlatform    = "platform"
	componentGit         = "git"
	componentMaintenance = "maintenance"
)

// reqIDFromContext returns the requestId carried by ctx ("" when absent).
func reqIDFromContext(ctx context.Context) string {
	return platform.RequestIDFromContext(ctx)
}

// writeAuditCtx appends req=<requestId> to the audit detail when ctx carries one.
func writeAuditCtx(ctx context.Context, st *store.Store, actorID, actorName, action, target, result, ip, detail string) {
	if st == nil {
		return
	}
	if reqID := reqIDFromContext(ctx); reqID != "" {
		if detail != "" {
			detail += " "
		}
		detail += "req=" + reqID
	}
	st.WriteAudit(actorID, actorName, action, target, result, ip, detail)
}
