package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/service"
	"gitage/internal/store"
)

type bindingHookResponse struct {
	*model.RepositoryBinding
	WebhookSecret string `json:"webhookSecret,omitempty"`
}

func (h *Handler) registerMeRoutes(g *gin.RouterGroup) {
	g.GET("/profile", h.apiMeProfileGet)
	g.PATCH("/profile", h.apiMeProfilePatch)
	g.PUT("/password", h.apiMePassword)
	g.GET("/sessions", h.apiMeSessionsList)
	g.DELETE("/sessions/:id", h.apiMeSessionDelete)
	g.DELETE("/identities/:id", h.apiMeIdentityDelete)

	g.GET("/credentials", h.credentialList(false))
	g.POST("/credentials", h.credentialCreate)
	g.PUT("/credentials/:id", h.credentialUpdate)
	g.DELETE("/credentials/:id", h.credentialDelete)
	g.POST("/credentials/:id/test", h.credentialTest)
	g.GET("/credentials/:id/repos", h.credentialRepos)
	g.GET("/credentials/:id/branches", h.credentialBranches)

	g.GET("/repositories", h.bindingList(false))
	g.POST("/repositories", h.bindingCreate)
	g.GET("/repositories/:id", h.bindingGet(false))
	g.PUT("/repositories/:id", h.bindingUpdate)
	g.DELETE("/repositories/:id", h.bindingDelete)
	g.POST("/repositories/:id/hook", h.bindingRegisterHook)
	g.DELETE("/repositories/:id/hook", h.bindingDeleteHook)
	g.POST("/repositories/:id/deploy", h.bindingDeploy)
	g.GET("/repositories/:id/config", h.bindingConfig(false))
	g.GET("/repositories/:id/visibility", h.bindingVisibilityGet(false))
	g.PUT("/repositories/:id/visibility", h.bindingVisibilityPut(false))

	g.GET("/deploy-tasks", h.taskList(false))
	g.POST("/deploy-tasks/:id/retry", h.taskRetry(false))
}

func (h *Handler) apiMeProfileGet(c *gin.Context) {
	u := currentUser(c)
	if !u.External {
		if ids, err := h.Store.ListIdentitiesByUser(u.ID); err == nil {
			u.Identities = ids
		}
	}
	c.JSON(http.StatusOK, gin.H{"user": u})
}

func (h *Handler) apiMeProfilePatch(c *gin.Context) {
	u := currentUser(c)
	if u.External {
		respondError(c, model.ErrForbidden("当前通过外部身份登录，资料由身份提供方管理，无法在本地修改"))
		return
	}
	var req struct {
		DisplayName *string `json:"displayName"`
		Email       *string `json:"email"`
	}
	if err := bindJSON(c, &req); err != nil {
		respondError(c, err)
		return
	}
	if req.DisplayName != nil {
		display := strings.TrimSpace(*req.DisplayName)
		if err := service.ValidateDisplayName(display); err != nil {
			respondError(c, err)
			return
		}
		u.DisplayName = display
	}
	if req.Email != nil {
		email := strings.TrimSpace(*req.Email)
		if err := service.ValidateEmail(email); err != nil {
			respondError(c, err)
			return
		}
		u.Email = email
	}
	if err := h.Store.UpdateUser(u); err != nil {
		respondError(c, err)
		return
	}
	writeAuditCtx(c, h.Store, u, "profile.update", u.ID, "success", clientIP(c), "")
	c.JSON(http.StatusOK, gin.H{"user": u})
}

func (h *Handler) apiMePassword(c *gin.Context) {
	u := currentUser(c)
	if u.External {
		respondError(c, model.ErrForbidden("当前通过外部身份登录，不支持设置本地密码"))
		return
	}
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := bindJSON(c, &req); err != nil {
		respondError(c, err)
		return
	}
	if err := h.Auth.ChangePassword(u.ID, req.CurrentPassword, req.NewPassword); err != nil {
		respondError(c, err)
		return
	}
	// Invalidate other sessions, keeping the current one.
	if raw, ok := c.Get(ctxSessionRawKey); ok {
		if rawStr, ok := raw.(string); ok {
			_ = h.Store.DeleteSessionsByUser(u.ID, platform.HashSessionID(rawStr))
		}
	}
	writeAuditCtx(c, h.Store, u, "profile.password_change", u.ID, "success", clientIP(c), "")
	c.Status(http.StatusNoContent)
}

func (h *Handler) apiMeSessionsList(c *gin.Context) {
	u := currentUser(c)
	sessions, err := h.Store.ListSessionsByUser(u.ID)
	if err != nil {
		respondError(c, err)
		return
	}
	currentHash := ""
	if raw, ok := c.Get(ctxSessionRawKey); ok {
		if rawStr, ok := raw.(string); ok {
			currentHash = platform.HashSessionID(rawStr)
		}
	}
	items := make([]map[string]any, 0, len(sessions))
	for _, s := range sessions {
		items = append(items, map[string]any{
			"id":        platform.SessionPublicID(s.IDHash),
			"current":   s.IDHash == currentHash,
			"createdAt": model.TimeToString(s.CreatedAt),
			"expiresAt": model.TimeToString(s.ExpiresAt),
			"userAgent": s.UserAgent,
			"ip":        s.IP,
		})
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) apiMeSessionDelete(c *gin.Context) {
	u := currentUser(c)
	id := c.Param("id")
	sessions, err := h.Store.ListSessionsByUser(u.ID)
	if err != nil {
		respondError(c, err)
		return
	}
	var target *model.Session
	for i := range sessions {
		if platform.SessionPublicID(sessions[i].IDHash) == id {
			target = &sessions[i]
			break
		}
	}
	if target == nil {
		respondError(c, model.ErrNotFound("会话不存在"))
		return
	}
	if err := h.Store.DeleteSession(target.IDHash); err != nil {
		respondError(c, err)
		return
	}
	if raw, ok := c.Get(ctxSessionRawKey); ok {
		if rawStr, ok := raw.(string); ok && platform.HashSessionID(rawStr) == target.IDHash {
			h.clearSessionCookie(c)
		}
	}
	writeAuditCtx(c, h.Store, u, "session.delete", target.IDHash[:12], "success", clientIP(c), "")
	c.Status(http.StatusNoContent)
}

func (h *Handler) apiMeIdentityDelete(c *gin.Context) {
	u := currentUser(c)
	if u.External {
		respondError(c, model.ErrForbidden("当前通过外部身份登录，未绑定本地账号"))
		return
	}
	id := c.Param("id")
	ids, err := h.Store.ListIdentitiesByUser(u.ID)
	if err != nil {
		respondError(c, err)
		return
	}
	for _, ident := range ids {
		if ident.ID == id {
			if err := h.Store.DeleteIdentity(id); err != nil {
				respondError(c, err)
				return
			}
			writeAuditCtx(c, h.Store, u, "identity.delete", id, "success", clientIP(c), "")
			c.Status(http.StatusNoContent)
			return
		}
	}
	respondError(c, model.ErrNotFound("外部身份绑定不存在"))
}

// ---- Shared credential handlers ----

func (h *Handler) credentialList(all bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		items, err := h.Platform.ListCredentials(u, all)
		if err != nil {
			respondError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
	}
}

func (h *Handler) credentialCreate(c *gin.Context) {
	u := currentUser(c)
	var in service.CredentialInput
	if err := bindJSON(c, &in); err != nil {
		respondError(c, err)
		return
	}
	view, err := h.Platform.CreateCredential(u, clientIP(c), in)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, view)
}

func (h *Handler) credentialUpdate(c *gin.Context) {
	u := currentUser(c)
	var in service.CredentialInput
	if err := bindJSON(c, &in); err != nil {
		respondError(c, err)
		return
	}
	view, err := h.Platform.UpdateCredential(u, clientIP(c), c.Param("id"), in)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, view)
}

func (h *Handler) credentialDelete(c *gin.Context) {
	u := currentUser(c)
	if err := h.Platform.DeleteCredential(u, clientIP(c), c.Param("id")); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) credentialTest(c *gin.Context) {
	u := currentUser(c)
	res, err := h.Platform.TestCredential(u, clientIP(c), c.Param("id"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// credentialRepos lists repositories available to a credential (shared by /me and /admin).
func (h *Handler) credentialRepos(c *gin.Context) {
	u := currentUser(c)
	allItems, truncated, err := h.Platform.ListCredentialRepos(u, c.Param("id"))
	if err != nil {
		respondError(c, err)
		return
	}
	items := make([]model.CredentialRepo, 0, len(allItems))
	skipped := make([]model.CredentialRepo, 0)
	warnings := make([]string, 0)
	warnSeen := map[string]bool{}
	for _, item := range allItems {
		if item.Unsupported {
			skipped = append(skipped, item)
			reason := item.SkipReason
			if reason == "" {
				reason = "该仓库暂不支持绑定"
			}
			msg := item.FullName + "：" + reason
			if !warnSeen[msg] {
				warnSeen[msg] = true
				warnings = append(warnings, msg)
			}
			continue
		}
		items = append(items, item)
	}
	c.JSON(http.StatusOK, gin.H{
		"items":     items,
		"total":     len(items),
		"truncated": truncated,
		"skipped":   skipped,
		"warnings":  warnings,
	})
}

// credentialBranches lists branches of a repository available to a credential (shared by /me and /admin).
func (h *Handler) credentialBranches(c *gin.Context) {
	u := currentUser(c)
	items, truncated, err := h.Platform.ListCredentialBranches(u, c.Param("id"), strings.TrimSpace(c.Query("owner")), strings.TrimSpace(c.Query("repo")))
	if err != nil {
		respondError(c, err)
		return
	}
	if items == nil {
		items = []model.CredentialBranch{}
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items), "truncated": truncated})
}

// ---- Shared binding visibility handlers ----

func (h *Handler) bindingVisibilityGet(all bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		view, err := h.Platform.GetBindingVisibility(u, c.Param("id"))
		if err != nil {
			respondError(c, err)
			return
		}
		c.JSON(http.StatusOK, view)
	}
}

func (h *Handler) bindingVisibilityPut(all bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		var req struct {
			Visibility string    `json:"visibility"`
			UserIDs    *[]string `json:"userIds"`
			Usernames  *[]string `json:"usernames"`
		}
		if err := bindJSON(c, &req); err != nil {
			respondError(c, err)
			return
		}
		var userIDs, usernames []string
		replaceUsers := false
		if req.UserIDs != nil {
			userIDs = *req.UserIDs
			replaceUsers = true
		}
		if req.Usernames != nil {
			usernames = *req.Usernames
			replaceUsers = true
		}
		view, err := h.Platform.SetBindingVisibility(u, clientIP(c), c.Param("id"), req.Visibility, userIDs, usernames, replaceUsers)
		if err != nil {
			respondError(c, err)
			return
		}
		c.JSON(http.StatusOK, view)
	}
}

// ---- Shared binding handlers ----

func (h *Handler) bindingList(all bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		items, err := h.Platform.ListBindings(u, all, strings.TrimSpace(c.Query("owner")), strings.TrimSpace(c.Query("repo")))
		if err != nil {
			respondError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
	}
}

func (h *Handler) bindingCreate(c *gin.Context) {
	u := currentUser(c)
	var in service.BindingInput
	if err := bindJSON(c, &in); err != nil {
		respondError(c, err)
		return
	}
	b, secret, err := h.Platform.CreateBinding(u, clientIP(c), in, "")
	if err != nil {
		respondError(c, err)
		return
	}
	if secret != "" {
		c.JSON(http.StatusCreated, bindingHookResponse{RepositoryBinding: b, WebhookSecret: secret})
		return
	}
	c.JSON(http.StatusCreated, b)
}

func (h *Handler) bindingGet(all bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		b, err := h.Platform.GetBindingForActor(u, c.Param("id"))
		if err != nil {
			respondError(c, err)
			return
		}
		c.JSON(http.StatusOK, b)
	}
}

func (h *Handler) bindingUpdate(c *gin.Context) {
	u := currentUser(c)
	var in service.BindingUpdateInput
	if err := bindJSON(c, &in); err != nil {
		respondError(c, err)
		return
	}
	b, err := h.Platform.UpdateBinding(u, clientIP(c), c.Param("id"), in)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, b)
}

func (h *Handler) bindingDelete(c *gin.Context) {
	u := currentUser(c)
	deleteHook := c.Query("deleteHook") == "true" || c.Query("deleteHook") == "1"
	if err := h.Platform.DeleteBinding(u, clientIP(c), c.Param("id"), deleteHook); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) bindingRegisterHook(c *gin.Context) {
	u := currentUser(c)
	b, secret, err := h.Platform.RegisterHook(u, clientIP(c), c.Param("id"), "")
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, bindingHookResponse{RepositoryBinding: b, WebhookSecret: secret})
}

func (h *Handler) bindingDeleteHook(c *gin.Context) {
	u := currentUser(c)
	b, err := h.Platform.DeleteHook(u, clientIP(c), c.Param("id"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, b)
}

func (h *Handler) bindingDeploy(c *gin.Context) {
	u := currentUser(c)
	b, err := h.Platform.GetBindingForActor(u, c.Param("id"))
	if err != nil {
		respondError(c, err)
		return
	}
	task, err := h.Deploy.TriggerManualCtx(c.Request.Context(), u, clientIP(c), b)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"task": task})
}

func (h *Handler) bindingConfig(all bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		cfg, err := h.Platform.ReadBindingConfig(u, c.Param("id"))
		if err != nil {
			respondError(c, err)
			return
		}
		c.JSON(http.StatusOK, cfg)
	}
}

func (h *Handler) taskList(all bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		page, pageSize := pageParams(c)
		f := store.TaskFilter{
			Status:   strings.TrimSpace(c.Query("status")),
			Owner:    strings.TrimSpace(c.Query("owner")),
			Repo:     strings.TrimSpace(c.Query("repo")),
			Page:     page,
			PageSize: pageSize,
		}
		if !(all && u.Role == model.RoleAdmin) {
			f.OwnerUserID = u.ID
		}
		items, total, err := h.Store.ListDeployTasks(f)
		if err != nil {
			respondError(c, err)
			return
		}
		c.JSON(http.StatusOK, model.ListResponse{Items: items, Total: total, Page: page, PageSize: pageSize})
	}
}

func (h *Handler) taskRetry(all bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		restrict := u.ID
		if all && u.Role == model.RoleAdmin {
			restrict = ""
		}
		task, err := h.Deploy.RetryTaskCtx(c.Request.Context(), u, clientIP(c), c.Param("id"), restrict)
		if err != nil {
			respondError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"task": task})
	}
}
