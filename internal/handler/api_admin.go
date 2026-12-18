package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"gitage/internal/model"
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

	g.GET("/credentials", h.credentialList(true))
	g.POST("/credentials", h.credentialCreate)
	g.PUT("/credentials/:id", h.credentialUpdate)
	g.DELETE("/credentials/:id", h.credentialDelete)
	g.POST("/credentials/:id/test", h.credentialTest)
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

	g.GET("/deploy-tasks", h.taskList(true))
	g.POST("/deploy-tasks/:id/retry", h.taskRetry(true))

	g.GET("/config", h.apiAdminConfigGet)
	g.PATCH("/config", h.apiAdminConfigPatch)
	g.GET("/audit-logs", h.apiAdminAuditList)
	g.GET("/audit-logs/export", h.apiAdminAuditExport)
	g.GET("/health", h.apiAdminHealth)
	g.POST("/cache/rebuild", h.apiAdminCacheRebuild)
}

func (h *Handler) apiAdminUsersList(c *gin.Context) {
	page, pageSize := pageParams(c)
	items, total, err := h.Admin.ListUsers(strings.TrimSpace(c.Query("q")), page, pageSize)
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

func (h *Handler) auditFilter(c *gin.Context) store.AuditFilter {
	page, pageSize := pageParams(c)
	return store.AuditFilter{
		Action:   strings.TrimSpace(c.Query("action")),
		Actor:    strings.TrimSpace(c.Query("actor")),
		Result:   strings.TrimSpace(c.Query("result")),
		Page:     page,
		PageSize: pageSize,
	}
}

func (h *Handler) apiAdminAuditList(c *gin.Context) {
	f := h.auditFilter(c)
	items, total, err := h.Store.ListAuditLogs(f)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, model.ListResponse{Items: items, Total: total, Page: f.Page, PageSize: f.PageSize})
}

func (h *Handler) apiAdminAuditExport(c *gin.Context) {
	f := h.auditFilter(c)
	f.Limit = 10000
	items, _, err := h.Store.ListAuditLogs(f)
	if err != nil {
		respondError(c, err)
		return
	}
	if items == nil {
		items = []model.AuditLog{}
	}
	writeAudit(h.Store, currentUser(c), "audit.export", "audit_log", "success", clientIP(c), "count="+strconv.Itoa(len(items)))
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func (h *Handler) apiAdminHealth(c *gin.Context) {
	c.JSON(http.StatusOK, h.Admin.Health())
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
