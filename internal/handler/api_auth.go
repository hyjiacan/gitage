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
	g.POST("/auth/register", h.apiAuthRegister)
	g.POST("/auth/logout", h.apiAuthLogout)
	g.GET("/auth/me", h.authMiddleware(), h.requireAuth(), h.apiAuthMe)
	g.POST("/auth/login/:provider", h.apiAuthLoginProvider)
	g.GET("/auth/login/:provider", h.apiAuthBeginRedirect)
	g.GET("/auth/callback/:provider", h.apiAuthCallback)
	g.GET("/setup/status", h.apiSetupStatus)
	g.POST("/setup/init", h.apiSetupInit)
}

func (h *Handler) passwordPolicyResponse() model.PasswordPolicyResponse {
	policy := h.Cfg.PasswordPolicy()
	return model.PasswordPolicyResponse{
		MinLength:     policy.MinLength,
		RequireUpper:  policy.RequireUpper,
		RequireLower:  policy.RequireLower,
		RequireDigit:  policy.RequireDigit,
		RequireSymbol: policy.RequireSymbol,
	}
}

func (h *Handler) apiAuthProviders(c *gin.Context) {
	initialized, setupRequired := h.Auth.SetupState()
	c.JSON(http.StatusOK, gin.H{
		"providers":           h.Auth.ProviderInfo(),
		"providerStatuses":    h.Auth.ProviderStatuses(),
		"initialized":         initialized,
		"setupRequired":       setupRequired,
		"registrationEnabled": h.Auth.RegistrationEnabled(),
		"setupTokenRequired":  h.Auth.SetupToken() != "",
		"passwordPolicy":      h.passwordPolicyResponse(),
	})
}

func (h *Handler) apiSetupStatus(c *gin.Context) {
	initialized, setupRequired := h.Auth.SetupState()
	c.JSON(http.StatusOK, gin.H{
		"initialized":         initialized,
		"setupRequired":       setupRequired,
		"registrationEnabled": h.Auth.RegistrationEnabled(),
		"setupTokenRequired":  h.Auth.SetupToken() != "",
		"passwordPolicy":      h.passwordPolicyResponse(),
		"siteName":            h.Cfg.SiteSnapshot().Name,
	})
}

func (h *Handler) apiSetupInit(c *gin.Context) {
	if !h.Auth.SetupRequired() {
		respondError(c, model.NewError(http.StatusForbidden, model.CodeForbidden, "系统已完成初始化，初始化页面与接口已关闭"))
		return
	}
	var req struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		SetupToken  string `json:"setupToken"`
		Token       string `json:"token"`
	}
	if err := bindJSON(c, &req); err != nil {
		respondError(c, err)
		return
	}
	setupToken := strings.TrimSpace(req.SetupToken)
	if setupToken == "" {
		setupToken = strings.TrimSpace(req.Token)
	}
	if setupToken == "" {
		setupToken = strings.TrimSpace(c.GetHeader("X-Setup-Token"))
	}
	u, token, err := h.Auth.SetupInitialAdminWithToken(req.Username, req.Password, req.DisplayName, req.Email, clientIP(c), c.GetHeader("User-Agent"), setupToken)
	if err != nil {
		respondError(c, err)
		return
	}
	h.setSessionCookie(c, token)
	c.JSON(http.StatusCreated, gin.H{"user": u})
}

func (h *Handler) apiAuthRegister(c *gin.Context) {
	var req struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
	}
	if err := bindJSON(c, &req); err != nil {
		respondError(c, err)
		return
	}
	u, token, err := h.Auth.RegisterLocal(req.Username, req.Password, req.DisplayName, req.Email, clientIP(c), c.GetHeader("User-Agent"))
	if err != nil {
		respondError(c, err)
		return
	}
	if token == "" && u != nil && u.PendingApproval {
		// Registration approval required: account created, no session issued.
		c.JSON(http.StatusCreated, gin.H{"user": u, "pendingApproval": true})
		return
	}
	h.setSessionCookie(c, token)
	c.JSON(http.StatusCreated, gin.H{"user": u, "pendingApproval": false})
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
		msg := "外部登录启动失败，请检查登录配置或稍后重试"
		if apiErr := model.AsAPIError(err); apiErr != nil && apiErr.Message != "" {
			msg = apiErr.Message
		}
		h.oauthErrorRedirect(c, msg)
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

func (h *Handler) clearOAuthStateCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     "gitage_oauth_state",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.Cfg.CookieSecureEnabled(),
	})
}

func (h *Handler) oauthErrorRedirect(c *gin.Context, message string) {
	h.clearOAuthStateCookie(c)
	msg := strings.TrimSpace(message)
	if msg == "" {
		msg = "外部登录失败，请重试"
	}
	c.Redirect(http.StatusFound, "/manage/login?error="+url.QueryEscape(msg))
}

func (h *Handler) apiAuthCallback(c *gin.Context) {
	provider := c.Param("provider")
	state := c.Query("state")
	code := c.Query("code")
	cookieState, _ := c.Cookie("gitage_oauth_state")
	if state == "" || cookieState == "" || state != cookieState {
		h.oauthErrorRedirect(c, "登录状态校验失败，请重新登录")
		return
	}
	if code == "" {
		h.oauthErrorRedirect(c, "缺少授权码，请重新登录")
		return
	}
	_, token, _, err := h.Auth.FinishExternal(provider, state, code, clientIP(c), c.GetHeader("User-Agent"))
	if err != nil {
		msg := "外部登录失败，请重试"
		if apiErr := model.AsAPIError(err); apiErr != nil && apiErr.Message != "" {
			msg = apiErr.Message
		}
		h.oauthErrorRedirect(c, msg)
		return
	}
	h.clearOAuthStateCookie(c)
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
		writeAuditCtx(c, h.Store, actor, "auth.logout", actor.Username, "success", clientIP(c), "")
		if h.Log != nil {
			h.Log.With("component", "auth").Info("用户已登出",
				"event", "auth.logout.success",
				"userId", actor.ID,
				"username", actor.Username,
				"ip", clientIP(c),
				"requestId", requestID(c),
			)
		}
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
	if !u.External {
		if ids, err := h.Store.ListIdentitiesByUser(u.ID); err == nil {
			u.Identities = ids
		}
	}
	c.JSON(http.StatusOK, gin.H{"user": u})
}

var _ = url.Parse
