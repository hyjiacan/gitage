package handler

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"gitage/internal/model"
)

const sessionCookieName = "gitage_session"

func (h *Handler) setSessionCookie(c *gin.Context, raw string) {
	maxAge := int(h.Auth.SessionTTL().Seconds())
	cookie := &http.Cookie{
		Name:     sessionCookieName,
		Value:    raw,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.Cfg.CookieSecureEnabled(),
	}
	http.SetCookie(c.Writer, cookie)
}

func (h *Handler) clearSessionCookie(c *gin.Context) {
	cookie := &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.Cfg.CookieSecureEnabled(),
	}
	http.SetCookie(c.Writer, cookie)
}

func (h *Handler) registerAuthRoutes(g *gin.RouterGroup) {
	g.GET("/auth/providers", h.apiAuthProviders)
	g.POST("/auth/login", h.apiAuthLogin)
	g.POST("/auth/logout", h.apiAuthLogout)
	g.GET("/auth/me", h.authMiddleware(), h.requireAuth(), h.apiAuthMe)
	g.POST("/auth/login/:provider", h.apiAuthLoginProvider)
	g.GET("/auth/login/:provider", h.apiAuthBeginRedirect)
	g.GET("/auth/callback/:provider", h.apiAuthCallback)
}

func (h *Handler) apiAuthProviders(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"providers": h.Auth.ProviderInfo(), "initialized": h.Auth.HasAdmin()})
}

func (h *Handler) apiAuthLogin(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := bindJSON(c, &req); err != nil {
		respondError(c, err)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		respondError(c, model.NewValidation("用户名和密码不能为空", nil))
		return
	}
	u, token, err := h.Auth.LoginLocal(c.Request.Context(), req.Username, req.Password, clientIP(c), c.GetHeader("User-Agent"))
	if err != nil {
		respondError(c, err)
		return
	}
	h.setSessionCookie(c, token)
	c.JSON(http.StatusOK, gin.H{"user": u})
}

func (h *Handler) apiAuthLoginProvider(c *gin.Context) {
	provider := c.Param("provider")
	if provider != "ldap" {
		respondError(c, model.ErrNotFound("该登录方式不支持账密提交"))
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := bindJSON(c, &req); err != nil {
		respondError(c, err)
		return
	}
	u, token, err := h.Auth.LoginLDAP(c.Request.Context(), strings.TrimSpace(req.Username), req.Password, clientIP(c), c.GetHeader("User-Agent"))
	if err != nil {
		respondError(c, err)
		return
	}
	h.setSessionCookie(c, token)
	c.JSON(http.StatusOK, gin.H{"user": u})
}

func (h *Handler) apiAuthBeginRedirect(c *gin.Context) {
	provider := c.Param("provider")
	redirectURI := h.Auth.ExternalRedirectURI(provider)
	authURL, state, err := h.Auth.BeginExternal(provider, redirectURI)
	if err != nil {
		respondError(c, err)
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     "gitage_oauth_state",
		Value:    state,
		Path:     "/",
		MaxAge:   600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.Cfg.CookieSecureEnabled(),
	})
	c.Redirect(http.StatusFound, authURL)
}

func (h *Handler) apiAuthCallback(c *gin.Context) {
	provider := c.Param("provider")
	state := c.Query("state")
	code := c.Query("code")
	cookieState, _ := c.Cookie("gitage_oauth_state")
	if state == "" || cookieState == "" || state != cookieState {
		respondError(c, model.ErrForbidden("登录状态校验失败，请重新登录"))
		return
	}
	if code == "" {
		respondError(c, model.ErrUnauthorized("缺少授权码"))
		return
	}
	_, token, _, err := h.Auth.FinishExternal(provider, state, code, clientIP(c), c.GetHeader("User-Agent"))
	if err != nil {
		respondError(c, err)
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     "gitage_oauth_state",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.Cfg.CookieSecureEnabled(),
	})
	h.setSessionCookie(c, token)
	target := "/manage"
	if r := c.Query("redirect"); r != "" && strings.HasPrefix(r, "/manage") {
		target = r
	}
	c.Redirect(http.StatusFound, target)
}

func (h *Handler) apiAuthLogout(c *gin.Context) {
	raw, _ := c.Cookie(sessionCookieName)
	u, _, _ := h.Auth.ValidateSession(raw)
	var actor *model.User = u
	h.Auth.Logout(raw)
	if actor != nil {
		writeAudit(h.Store, actor, "auth.logout", actor.Username, "success", clientIP(c), "")
	}
	h.clearSessionCookie(c)
	c.Status(http.StatusNoContent)
}

func (h *Handler) apiAuthMe(c *gin.Context) {
	u := currentUser(c)
	if u == nil {
		respondError(c, model.ErrUnauthorized(""))
		return
	}
	if ids, err := h.Store.ListIdentitiesByUser(u.ID); err == nil {
		u.Identities = ids
	}
	c.JSON(http.StatusOK, gin.H{"user": u})
}

var _ = url.Parse
