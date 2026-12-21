// Package handler contains Gin HTTP routing, middleware, and request handlers.
package handler

import (
	"io/fs"
	"net/http"

	"github.com/gin-gonic/gin"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/service"
	"gitage/internal/store"
)

// Handler wires HTTP routes to services.
type Handler struct {
	Cfg      *platform.Config
	Store    *store.Store
	Auth     *service.AuthService
	Platform *service.PlatformService
	Content  *service.ContentService
	Deploy   *service.DeployService
	Admin    *service.AdminService
	Webhook  *service.WebhookService
	Log      *platform.Logger
	Web      fs.FS
	Version  string
}

// New builds a Handler. webFS must contain index.html and admin.html at its root.
func New(cfg *platform.Config, st *store.Store, auth *service.AuthService, ps *service.PlatformService, content *service.ContentService, deploy *service.DeployService, admin *service.AdminService, webhook *service.WebhookService, log *platform.Logger, webFS fs.FS, version string) *Handler {
	return &Handler{
		Cfg:      cfg,
		Store:    st,
		Auth:     auth,
		Platform: ps,
		Content:  content,
		Deploy:   deploy,
		Admin:    admin,
		Webhook:  webhook,
		Log:      log,
		Web:      webFS,
		Version:  version,
	}
}

// Router builds the Gin engine with fixed route precedence (AD-1).
func (h *Handler) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.RedirectTrailingSlash = false
	r.RemoveExtraSlash = false
	r.HandleMethodNotAllowed = false
	_ = r.SetTrustedProxies(nil)

	r.Use(gin.CustomRecovery(func(c *gin.Context, rec any) {
		if h.Log != nil {
			h.Log.Error("panic recovered", "path", c.Request.URL.Path, "panic", rec)
		}
		c.AbortWithStatusJSON(http.StatusInternalServerError, model.ErrorEnvelope{Error: model.NewError(http.StatusInternalServerError, model.CodeInternal, "服务器内部错误")})
	}))
	r.Use(h.securityHeadersMiddleware())
	r.Use(h.requestLogMiddleware())
	r.Use(h.csrfMiddleware())

	r.GET("/healthz", h.healthz)
	r.Any("/hook/", h.webhookHandle)
	// Legacy /hook without trailing slash should not silently fall into SPA.
	r.Any("/hook", func(c *gin.Context) {
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
			c.Redirect(http.StatusMovedPermanently, "/hook/")
			return
		}
		// Preserve method and body for non-GET callers (webhooks always POST).
		c.Redirect(http.StatusPermanentRedirect, "/hook/")
	})

	// Raw file endpoint (registered with and without catch-all).
	r.GET("/raw/:user/:project/:branch/*filepath", h.authMiddleware(), h.contentGate(), h.rawHandle)
	r.HEAD("/raw/:user/:project/:branch/*filepath", h.authMiddleware(), h.contentGate(), h.rawHandle)
	r.GET("/raw/:user/:project/:branch", h.authMiddleware(), h.contentGate(), h.rawHandle)
	r.HEAD("/raw/:user/:project/:branch", h.authMiddleware(), h.contentGate(), h.rawHandle)
	r.GET("/raw", func(c *gin.Context) { c.String(http.StatusNotFound, "404 not found") })
	r.HEAD("/raw", func(c *gin.Context) { c.String(http.StatusNotFound, "404 not found") })

	v1 := r.Group("/api/v1")
	h.registerPublicRoutes(v1)
	h.registerAuthRoutes(v1)
	me := v1.Group("/me", h.authMiddleware(), h.requireAuth())
	h.registerMeRoutes(me)
	admin := v1.Group("/admin", h.authMiddleware(), h.requireAuth(), h.requireAdmin(), h.requireAdminWrite())
	h.registerAdminRoutes(admin)

	r.NoRoute(h.noRoute)
	return r
}
