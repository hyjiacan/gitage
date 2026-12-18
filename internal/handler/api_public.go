package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"gitage/internal/model"
)

func (h *Handler) registerPublicRoutes(g *gin.RouterGroup) {
	g.GET("/meta", h.apiMeta)
	g.GET("/projects", h.apiListProjects)
	g.GET("/users/:user/projects", h.apiUserProjects)
	g.GET("/projects/:user/:project/:branch", h.apiBranchOverview)
	g.GET("/projects/:user/:project/:branch/tree", h.apiBranchTree)
	g.GET("/projects/:user/:project/:branch/catalog", h.apiBranchCatalog)
	g.GET("/projects/:user/:project/:branch/file", h.apiBranchFile)
	g.GET("/projects/:user/:project/:branch/file-meta", h.apiBranchFileMeta)
	g.GET("/projects/:user/:project/:branch/deploy-status", h.apiBranchDeployStatus)
	g.GET("/projects/:user/:project/:branch/recent-updates", h.apiBranchRecentUpdates)
	g.GET("/projects/:user/:project/:branch/search", h.apiBranchSearch)
}

func (h *Handler) apiMeta(c *gin.Context) {
	mode := h.Cfg.FileInfo.Mode
	providers := h.Auth.ProviderNames()
	site := h.Cfg.SiteSnapshot()
	preview := h.Cfg.PreviewSnapshot()
	c.JSON(http.StatusOK, model.MetaResponse{
		Name:           site.Name,
		Description:    site.Description,
		KKFileViewURL:  preview.KKFileViewURL,
		EnableFileInfo: mode != model.FileInfoOff,
		FileInfoMode:   mode,
		Features: map[string]any{
			"authProviders": providers,
			"previewOffice": preview.KKFileViewURL != "",
			"fileInfoModes": []string{model.FileInfoOff, model.FileInfoLazy, model.FileInfoIndexed},
		},
		Version: h.Version,
	})
}

func (h *Handler) apiListProjects(c *gin.Context) {
	page, pageSize := pageParams(c)
	user := strings.TrimSpace(c.Query("user"))
	sortBy := c.DefaultQuery("sort", "updatedAt")
	items, total, err := h.Content.ListProjects(user, sortBy, page, pageSize)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, model.ListResponse{Items: items, Total: total, Page: page, PageSize: pageSize})
}

func (h *Handler) apiUserProjects(c *gin.Context) {
	page, pageSize := pageParams(c)
	user := c.Param("user")
	if !model.IsValidOwnerOrRepo(user) {
		respondError(c, model.ErrNotFound("用户不存在"))
		return
	}
	items, total, err := h.Content.UserProjects(user, page, pageSize)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, model.ListResponse{Items: items, Total: total, Page: page, PageSize: pageSize})
}

func (h *Handler) apiBranchOverview(c *gin.Context) {
	ov, err := h.Content.Overview(c.Param("user"), c.Param("project"), c.Param("branch"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, ov)
}

func (h *Handler) apiBranchTree(c *gin.Context) {
	nodes, err := h.Content.Tree(c.Param("user"), c.Param("project"), c.Param("branch"), c.Query("path"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"path": strings.TrimPrefix(strings.TrimSpace(c.Query("path")), "/"), "items": nodes})
}

func (h *Handler) apiBranchCatalog(c *gin.Context) {
	nodes, err := h.Content.Catalog(c.Param("user"), c.Param("project"), c.Param("branch"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": nodes})
}

func (h *Handler) apiBranchFile(c *gin.Context) {
	p := c.Query("path")
	if strings.TrimSpace(p) == "" {
		respondError(c, model.ValidationField("path", "path 参数不能为空"))
		return
	}
	resp, err := h.Content.ReadFile(c.Param("user"), c.Param("project"), c.Param("branch"), p)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) apiBranchFileMeta(c *gin.Context) {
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
	items, err := h.Content.FileMeta(c.Param("user"), c.Param("project"), c.Param("branch"), paths)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) apiBranchDeployStatus(c *gin.Context) {
	owner, repo, branchKey := c.Param("user"), c.Param("project"), c.Param("branch")
	if err := serviceValidate(owner, repo, branchKey); err != nil {
		respondError(c, model.ErrNotFound("项目分支不存在"))
		return
	}
	st := h.Content.DeployStatus(owner, repo, branchKey)
	c.JSON(http.StatusOK, st)
}

func (h *Handler) apiBranchRecentUpdates(c *gin.Context) {
	limit := 50
	if v := c.Query("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	items, err := h.Content.RecentUpdates(c.Param("user"), c.Param("project"), c.Param("branch"), limit)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) apiBranchSearch(c *gin.Context) {
	limit := 50
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			if n > 200 {
				n = 200
			}
			limit = n
		}
	}
	res, err := h.Content.SearchFiles(c.Param("user"), c.Param("project"), c.Param("branch"), c.Query("q"), limit)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
