package handler

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/service"
	"gitage/internal/store"
)

func (h *Handler) registerAdminRoutes(g *gin.RouterGroup) {
	g.GET("/users", h.apiAdminUsersList)
	g.POST("/users", h.apiAdminUserCreate)
	g.GET("/users/:id", h.apiAdminUserGet)
	g.PATCH("/users/:id", h.apiAdminUserUpdate)
	g.DELETE("/users/:id", h.apiAdminUserDelete)
	g.POST("/users/:id/reset-password", h.apiAdminUserResetPassword)
	g.POST("/users/:id/toggle", h.apiAdminUserToggle)
	g.POST("/users/:id/approve", h.apiAdminUserApprove)
	g.GET("/users/:id/sessions", h.apiAdminUserSessions)
	g.DELETE("/users/:id/sessions", h.apiAdminUserSessionsRevoke)

	g.GET("/sessions", h.apiAdminSessionsList)
	g.DELETE("/sessions/:id", h.apiAdminSessionRevoke)

	g.GET("/credentials", h.credentialList(true))
	g.POST("/credentials", h.credentialCreate)
	g.PUT("/credentials/:id", h.credentialUpdate)
	g.DELETE("/credentials/:id", h.credentialDelete)
	g.POST("/credentials/:id/test", h.credentialTest)
	g.POST("/credentials/:id/toggle", h.apiAdminCredentialToggle)
	g.GET("/credentials/:id/repos", h.credentialRepos)
	g.GET("/credentials/:id/branches", h.credentialBranches)

	g.GET("/repositories", h.bindingList(true))
	g.POST("/repositories", h.bindingCreate)
	g.GET("/repositories/:id", h.bindingGet(true))
	g.PUT("/repositories/:id", h.bindingUpdate)
	g.DELETE("/repositories/:id", h.bindingDelete)
	g.POST("/repositories/:id/hook", h.bindingRegisterHook)
	g.DELETE("/repositories/:id/hook", h.bindingDeleteHook)
	g.POST("/repositories/:id/deploy", h.bindingDeploy)
	g.GET("/repositories/:id/config", h.bindingConfig(true))
	g.GET("/repositories/:id/visibility", h.bindingVisibilityGet(true))
	g.PUT("/repositories/:id/visibility", h.bindingVisibilityPut(true))
	g.POST("/repositories/:id/transfer", h.apiAdminBindingTransfer)

	g.GET("/deploy-tasks", h.taskList(true))
	g.POST("/deploy-tasks/:id/retry", h.taskRetry(true))

	g.GET("/config", h.apiAdminConfigGet)
	g.PATCH("/config", h.apiAdminConfigPatch)
	g.GET("/audit-logs", h.apiAdminAuditList)
	g.GET("/audit-logs/export", h.apiAdminAuditExport)
	g.GET("/health", h.apiAdminHealth)
	g.GET("/logs/tail", h.apiAdminLogTail)
	g.POST("/cache/rebuild", h.apiAdminCacheRebuild)
}

func (h *Handler) apiAdminUsersList(c *gin.Context) {
	page, pageSize := pageParams(c)
	items, total, err := h.Admin.ListUsersFiltered(strings.TrimSpace(c.Query("q")), strings.TrimSpace(c.Query("status")), strings.TrimSpace(c.Query("trusted")), page, pageSize)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, model.ListResponse{Items: items, Total: total, Page: page, PageSize: pageSize})
}

func (h *Handler) apiAdminUserCreate(c *gin.Context) {
	actor := currentUser(c)
	var in service.UserInput
	if err := bindJSON(c, &in); err != nil {
		respondError(c, err)
		return
	}
	u, err := h.Admin.CreateUser(actor, clientIP(c), in)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, u)
}

func (h *Handler) apiAdminUserGet(c *gin.Context) {
	u, err := h.Admin.GetUser(c.Param("id"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *Handler) apiAdminUserUpdate(c *gin.Context) {
	actor := currentUser(c)
	var in service.UserUpdateInput
	if err := bindJSON(c, &in); err != nil {
		respondError(c, err)
		return
	}
	u, err := h.Admin.UpdateUser(actor, clientIP(c), c.Param("id"), in)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *Handler) apiAdminUserDelete(c *gin.Context) {
	actor := currentUser(c)
	if err := h.Admin.DeleteUser(actor, clientIP(c), c.Param("id")); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) apiAdminUserResetPassword(c *gin.Context) {
	actor := currentUser(c)
	var req struct {
		NewPassword string `json:"newPassword"`
	}
	if err := bindJSON(c, &req); err != nil {
		respondError(c, err)
		return
	}
	if err := h.Admin.ResetPassword(actor, clientIP(c), c.Param("id"), req.NewPassword); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) apiAdminUserToggle(c *gin.Context) {
	actor := currentUser(c)
	u, err := h.Admin.ToggleUser(actor, clientIP(c), c.Param("id"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *Handler) apiAdminUserApprove(c *gin.Context) {
	actor := currentUser(c)
	u, err := h.Admin.ApproveUser(actor, clientIP(c), c.Param("id"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *Handler) apiAdminSessionsList(c *gin.Context) {
	currentHash := ""
	if raw, ok := c.Get(ctxSessionRawKey); ok {
		if s, ok := raw.(string); ok {
			currentHash = platform.SessionPublicID(platform.HashSessionID(s))
		}
	}
	items, err := h.Admin.ListSessions(strings.TrimSpace(c.Query("userId")), currentHash)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func (h *Handler) apiAdminUserSessions(c *gin.Context) {
	currentHash := ""
	if raw, ok := c.Get(ctxSessionRawKey); ok {
		if s, ok := raw.(string); ok {
			currentHash = platform.SessionPublicID(platform.HashSessionID(s))
		}
	}
	items, err := h.Admin.ListSessions(c.Param("id"), currentHash)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func (h *Handler) apiAdminSessionRevoke(c *gin.Context) {
	if err := h.Admin.RevokeSession(currentUser(c), clientIP(c), c.Param("id")); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) apiAdminUserSessionsRevoke(c *gin.Context) {
	n, err := h.Admin.RevokeUserSessions(currentUser(c), clientIP(c), c.Param("id"), "")
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"revoked": n})
}

func (h *Handler) apiAdminCredentialToggle(c *gin.Context) {
	actor := currentUser(c)
	// Load the current binding/credential state via a small body or toggle.
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	_ = c.ShouldBindJSON(&req)
	enabled := false
	if req.Enabled != nil {
		enabled = *req.Enabled
	} else {
		// Toggle based on current state.
		items, err := h.Platform.ListCredentials(actor, true)
		if err != nil {
			respondError(c, err)
			return
		}
		for _, it := range items {
			if it.ID == c.Param("id") {
				enabled = !it.Enabled
				break
			}
		}
	}
	view, err := h.Platform.SetCredentialEnabled(actor, clientIP(c), c.Param("id"), enabled)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, view)
}

func (h *Handler) apiAdminBindingTransfer(c *gin.Context) {
	actor := currentUser(c)
	var req struct {
		UserID   string `json:"userId"`
		Username string `json:"username"`
	}
	if err := bindJSON(c, &req); err != nil {
		respondError(c, err)
		return
	}
	b, err := h.Platform.TransferBinding(actor, clientIP(c), c.Param("id"), req.UserID, req.Username)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, b)
}

func (h *Handler) apiAdminConfigGet(c *gin.Context) {
	c.JSON(http.StatusOK, h.Admin.ConfigView())
}

func (h *Handler) apiAdminConfigPatch(c *gin.Context) {
	actor := currentUser(c)
	var patch map[string]any
	if err := bindJSON(c, &patch); err != nil {
		respondError(c, err)
		return
	}
	if err := h.Admin.UpdateRuntimeConfig(actor, clientIP(c), patch); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, h.Admin.ConfigView())
}

func (h *Handler) auditFilter(c *gin.Context) (store.AuditFilter, error) {
	page, pageSize := pageParams(c)
	f := store.AuditFilter{
		Action:   strings.TrimSpace(c.Query("action")),
		Actor:    strings.TrimSpace(c.Query("actor")),
		Result:   strings.TrimSpace(c.Query("result")),
		Page:     page,
		PageSize: pageSize,
	}
	if raw := strings.TrimSpace(c.Query("from")); raw != "" {
		t, err := parseAuditTime(raw)
		if err != nil {
			return f, model.NewValidation("开始时间格式无效", map[string]any{"field": "from"})
		}
		f.From = t
	}
	if raw := strings.TrimSpace(c.Query("to")); raw != "" {
		t, err := parseAuditTime(raw)
		if err != nil {
			return f, model.NewValidation("结束时间格式无效", map[string]any{"field": "to"})
		}
		f.To = t
	}
	return f, nil
}

func parseAuditTime(raw string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, nil
		}
	}
	return time.Time{}, strconv.ErrSyntax
}

func (h *Handler) apiAdminAuditList(c *gin.Context) {
	f, ferr := h.auditFilter(c)
	if ferr != nil {
		respondError(c, ferr)
		return
	}
	items, total, err := h.Store.ListAuditLogs(f)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, model.ListResponse{Items: items, Total: total, Page: f.Page, PageSize: f.PageSize})
}

func (h *Handler) apiAdminAuditExport(c *gin.Context) {
	f, ferr := h.auditFilter(c)
	if ferr != nil {
		respondError(c, ferr)
		return
	}
	const exportLimit = 10000
	f.Limit = exportLimit
	items, matched, err := h.Store.ListAuditLogs(f)
	if err != nil {
		respondError(c, err)
		return
	}
	if items == nil {
		items = []model.AuditLog{}
	}
	writeAuditCtx(c, h.Store, currentUser(c), "audit.export", "audit_log", "success", clientIP(c), "count="+strconv.Itoa(len(items)))
	c.JSON(http.StatusOK, gin.H{
		"items":        items,
		"total":        len(items),
		"matchedTotal": matched,
		"limit":        exportLimit,
		"truncated":    matched > len(items),
	})
}

func (h *Handler) apiAdminHealth(c *gin.Context) {
	c.JSON(http.StatusOK, h.Admin.Health())
}

func (h *Handler) apiAdminLogTail(c *gin.Context) {
	u := currentUser(c)
	if u == nil || u.Role != model.RoleAdmin {
		respondError(c, model.ErrForbidden("仅管理员可查看服务端日志"))
		return
	}
	which := strings.ToLower(strings.TrimSpace(c.DefaultQuery("file", "main")))
	switch which {
	case "main", "gitage":
		which = "main"
	case "access":
	default:
		respondError(c, model.NewValidation("file 仅支持 main 或 access", map[string]any{"field": "file"}))
		return
	}
	maxLines := queryInt(c, "lines", 200)
	if maxLines < 1 {
		maxLines = 1
	}
	if maxLines > 1000 {
		maxLines = 1000
	}
	name := "gitage.log"
	if which == "access" {
		name = "access.log"
	}
	logDir := filepath.Clean(h.Cfg.Paths.LogDir)
	full := filepath.Clean(filepath.Join(logDir, name))
	if logDir == "" || !strings.HasPrefix(full, logDir+string(os.PathSeparator)) {
		respondError(c, model.NewValidation("日志文件路径非法", nil))
		return
	}
	lines, exists, truncated, err := tailLogFile(full, maxLines)
	if err != nil {
		respondError(c, model.ErrInternal(err))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"file":      which,
		"path":      full,
		"exists":    exists,
		"lines":     lines,
		"lineCount": len(lines),
		"maxLines":  maxLines,
		"truncated": truncated,
	})
}

// tailLogFile reads at most the last 2 MiB of a server log file and returns up
// to maxLines trailing lines (defensively redacted).
func tailLogFile(path string, maxLines int) (lines []string, exists bool, truncated bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{}, false, false, nil
		}
		return nil, false, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, true, false, err
	}
	const maxBytes = 2 << 20
	size := info.Size()
	start := int64(0)
	if size > maxBytes {
		start = size - maxBytes
		truncated = true
	}
	if start > 0 {
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return nil, true, false, err
		}
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, true, truncated, err
	}
	text := string(data)
	if start > 0 {
		if idx := strings.IndexByte(text, '\n'); idx >= 0 {
			text = text[idx+1:]
		} else {
			text = ""
		}
	}
	text = strings.TrimRight(text, "\r\n")
	if text == "" {
		return []string{}, true, truncated, nil
	}
	lines = strings.Split(text, "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
		truncated = true
	}
	for i := range lines {
		lines[i] = platform.RedactString(strings.TrimRight(lines[i], "\r"))
	}
	return lines, true, truncated, nil
}

func (h *Handler) apiAdminCacheRebuild(c *gin.Context) {
	actor := currentUser(c)
	res, err := h.Admin.RebuildCaches(c.Request.Context(), actor, clientIP(c))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
