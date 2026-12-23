package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"gitage/internal/model"
	"gitage/internal/platform"
)

func (h *Handler) registerPublicRoutes(g *gin.RouterGroup) {
	// /meta is the public site config endpoint; it stays available in
	// maintenance mode and for anonymous visitors (frontend reads it to render
	// maintenance/announcement/login hints).
	g.GET("/meta", h.apiMeta)
	// Authenticated user search for authorization pickers.
	g.GET("/users/search", h.authMiddleware(), h.requireAuth(), h.apiUserSearch)
	content := g.Group("", h.authMiddleware(), h.contentGate())
	content.GET("/projects", h.apiListProjects)
	content.GET("/users/:user/projects", h.apiUserProjects)
	content.GET("/projects/:user/:project/:branch", h.apiBranchOverview)
	content.GET("/projects/:user/:project/:branch/tree", h.apiBranchTree)
	content.GET("/projects/:user/:project/:branch/catalog", h.apiBranchCatalog)
	content.GET("/projects/:user/:project/:branch/file", h.apiBranchFile)
	content.GET("/projects/:user/:project/:branch/file-meta", h.apiBranchFileMeta)
	content.GET("/projects/:user/:project/:branch/deploy-status", h.apiBranchDeployStatus)
	content.GET("/projects/:user/:project/:branch/recent-updates", h.apiBranchRecentUpdates)
	content.GET("/projects/:user/:project/:branch/search", h.apiBranchSearch)
}

func (h *Handler) apiMeta(c *gin.Context) {
	mode := h.Cfg.FileInfo.Mode
	providers := h.Auth.ProviderNames()
	site := h.Cfg.SiteSnapshot()
	preview := h.Cfg.PreviewSnapshot()
	allowDownload := h.Cfg.AllowDownload()
	allowAnonymous := h.Cfg.AllowAnonymous()
	userFeatures := h.Cfg.UserFeaturesEnabled()
	policy := h.Cfg.PasswordPolicy()
	c.JSON(http.StatusOK, model.MetaResponse{
		Name:               site.Name,
		Description:        site.Description,
		KKFileViewURL:      preview.KKFileViewURL,
		EnableFileInfo:     mode != model.FileInfoOff,
		FileInfoMode:       mode,
		Timezone:           site.Timezone,
		AllowDownload:      allowDownload,
		AllowAnonymous:     allowAnonymous,
		MaintenanceMode:    site.MaintenanceMode,
		MaintenanceMessage: site.MaintenanceMessage,
		Announcement:       site.Announcement,
		Features: map[string]any{
			"authProviders":        providers,
			"previewOffice":        preview.KKFileViewURL != "",
			"fileInfoModes":        []string{model.FileInfoOff, model.FileInfoLazy, model.FileInfoIndexed},
			"allowDownload":        allowDownload,
			"allowAnonymous":       allowAnonymous,
			"userFeaturesEnabled":  userFeatures,
			"maintenanceMode":      site.MaintenanceMode,
			"registrationApproval": h.Cfg.RegistrationApprovalRequired(),
			"deployAutoDefault":    h.Cfg.DeployAutoEnabledDefault(),
		},
		PasswordPolicy: model.PasswordPolicyResponse{
			MinLength:     policy.MinLength,
			RequireUpper:  policy.RequireUpper,
			RequireLower:  policy.RequireLower,
			RequireDigit:  policy.RequireDigit,
			RequireSymbol: policy.RequireSymbol,
		},
		Version: h.Version,
	})
}

func (h *Handler) apiUserSearch(c *gin.Context) {
	u := currentUser(c)
	opts, err := h.Platform.ListUserOptions(u, strings.TrimSpace(c.Query("q")))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": opts})
}

// decodeBranchParams decodes and normalizes the public route params
// (owner, repo, branch). Owner may be a multi-segment GitLab subgroup.
func decodeBranchParams(c *gin.Context) (owner, repo, branchKey string, ok bool) {
	owner, ok = model.DecodePathSegment(c.Param("user"))
	if !ok || !model.IsValidOwnerPath(owner) {
		return "", "", "", false
	}
	repo, ok = model.DecodePathSegment(c.Param("project"))
	if !ok || !model.IsValidOwnerOrRepo(repo) {
		return "", "", "", false
	}
	branchKey, _, ok = model.NormalizeBranchKey(c.Param("branch"))
	if !ok {
		return "", "", "", false
	}
	return owner, repo, branchKey, true
}

// requireBranchAccess answers 403 when the viewer may not see the branch content.
// Must run after the maintenance/anonymous contentGate.
func (h *Handler) requireBranchAccess(c *gin.Context) (string, string, string, bool) {
	owner, repo, branchKey, ok := decodeBranchParams(c)
	if !ok {
		respondError(c, model.ErrNotFound("项目分支不存在"))
		return "", "", "", false
	}
	if !h.Content.BranchAccess(currentUser(c), owner, repo, branchKey) {
		respondError(c, model.ErrForbidden("无权访问该仓库或内容不存在"))
		return owner, repo, branchKey, false
	}
	return owner, repo, branchKey, true
}

func (h *Handler) apiListProjects(c *gin.Context) {
	page, pageSize := pageParams(c)
	user := strings.TrimSpace(c.Query("user"))
	sortBy := c.DefaultQuery("sort", "updatedAt")
	items, total, err := h.Content.ListProjectsFor(currentUser(c), user, sortBy, page, pageSize)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, model.ListResponse{Items: items, Total: total, Page: page, PageSize: pageSize})
}

func (h *Handler) apiUserProjects(c *gin.Context) {
	page, pageSize := pageParams(c)
	user, ok := model.DecodePathSegment(c.Param("user"))
	if !ok || !model.IsValidOwnerPath(user) {
		respondError(c, model.ErrNotFound("用户不存在"))
		return
	}
	items, total, err := h.Content.UserProjectsFor(currentUser(c), user, page, pageSize)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, model.ListResponse{Items: items, Total: total, Page: page, PageSize: pageSize})
}

func (h *Handler) apiBranchOverview(c *gin.Context) {
	owner, repo, branchKey, ok := h.requireBranchAccess(c)
	if !ok {
		return
	}
	ov, err := h.Content.Overview(owner, repo, branchKey)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, ov)
}

func (h *Handler) apiBranchTree(c *gin.Context) {
	owner, repo, branchKey, ok := h.requireBranchAccess(c)
	if !ok {
		return
	}
	nodes, err := h.Content.Tree(owner, repo, branchKey, c.Query("path"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"path": strings.TrimPrefix(strings.TrimSpace(c.Query("path")), "/"), "items": nodes})
}

func (h *Handler) apiBranchCatalog(c *gin.Context) {
	owner, repo, branchKey, ok := h.requireBranchAccess(c)
	if !ok {
		return
	}
	nodes, err := h.Content.Catalog(owner, repo, branchKey)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": nodes})
}

func (h *Handler) apiBranchFile(c *gin.Context) {
	owner, repo, branchKey, ok := h.requireBranchAccess(c)
	if !ok {
		return
	}
	p := c.Query("path")
	if strings.TrimSpace(p) == "" {
		respondError(c, model.ValidationField("path", "path 参数不能为空"))
		return
	}
	resp, err := h.Content.ReadFile(owner, repo, branchKey, p)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) apiBranchFileMeta(c *gin.Context) {
	owner, repo, branchKey, ok := h.requireBranchAccess(c)
	if !ok {
		return
	}
	var paths []string
	for _, v := range c.QueryArray("paths") {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				paths = append(paths, part)
			}
		}
	}
	if len(paths) == 0 {
		respondError(c, model.ValidationField("paths", "paths 参数不能为空"))
		return
	}
	items, err := h.Content.FileMeta(owner, repo, branchKey, paths)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) apiBranchDeployStatus(c *gin.Context) {
	owner, repo, branchKey, ok := h.requireBranchAccess(c)
	if !ok {
		return
	}
	if err := serviceValidate(owner, repo, branchKey); err != nil {
		respondError(c, model.ErrNotFound("项目分支不存在"))
		return
	}
	st := h.Content.DeployStatus(owner, repo, branchKey)
	c.JSON(http.StatusOK, st)
}

func (h *Handler) apiBranchRecentUpdates(c *gin.Context) {
	owner, repo, branchKey, ok := h.requireBranchAccess(c)
	if !ok {
		return
	}
	limit := 50
	if v := c.Query("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	items, err := h.Content.RecentUpdates(owner, repo, branchKey, limit)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) apiBranchSearch(c *gin.Context) {
	owner, repo, branchKey, ok := h.requireBranchAccess(c)
	if !ok {
		return
	}
	limit := 50
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			if n > 200 {
				n = 200
			}
			limit = n
		}
	}
	res, err := h.Content.SearchFiles(owner, repo, branchKey, c.Query("q"), limit)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

var _ = platform.ExtOf
