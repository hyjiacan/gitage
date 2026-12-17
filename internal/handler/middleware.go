package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/service"
)

const ctxUserKey = "gitage_user"
const ctxSessionKey = "gitage_session"
const ctxSessionRawKey = "gitage_session_raw"

func (h *Handler) securityHeadersMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Next()
	}
}

func (h *Handler) requestLogMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		if h.Log == nil {
			return
		}
		path := c.Request.URL.Path
		if q := platform.RedactQuery(c.Request.URL.RawQuery); q != "" {
			path += "?" + q
		}
		userID := ""
		if u := currentUser(c); u != nil {
			userID = u.ID
		}
		h.Log.Info("http",
			"method", c.Request.Method,
			"path", path,
			"status", c.Writer.Status(),
			"latencyMs", time.Since(start).Milliseconds(),
			"ip", c.ClientIP(),
			"userId", userID,
		)
	}
}

// csrfMiddleware enforces Origin/Referer + X-Requested-With for all state-changing /api requests (AD-2).
func (h *Handler) csrfMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		method := c.Request.Method
		if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions {
			c.Next()
			return
		}
		if !strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.Next()
			return
		}
		if c.GetHeader("X-Requested-With") != "XMLHttpRequest" {
			respondError(c, model.ErrForbidden("缺少 CSRF 校验请求头"))
			return
		}
		origin := c.GetHeader("Origin")
		if origin == "" {
			ref := c.GetHeader("Referer")
			if ref != "" {
				if u, err := url.Parse(ref); err == nil {
					origin = u.Scheme + "://" + u.Host
				}
			}
		}
		if origin == "" {
			respondError(c, model.ErrForbidden("缺少 Origin/Referer，无法校验请求来源"))
			return
		}
		expected := h.expectedOrigin(c)
		if normalizeOrigin(origin) != normalizeOrigin(expected) {
			respondError(c, model.ErrForbidden("请求来源校验失败"))
			return
		}
		c.Next()
	}
}

func (h *Handler) expectedOrigin(c *gin.Context) string {
	if h.Cfg.Server.PublicURL != "" {
		return h.Cfg.Server.PublicURL
	}
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if proto := c.GetHeader("X-Forwarded-Proto"); proto == "https" || proto == "http" {
		scheme = proto
	}
	return scheme + "://" + c.Request.Host
}

func normalizeOrigin(o string) string {
	o = strings.TrimSpace(o)
	u, err := url.Parse(o)
	if err != nil || u.Host == "" {
		return strings.ToLower(strings.TrimRight(o, "/"))
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Host)
	if (scheme == "http" && strings.HasSuffix(host, ":80")) || (scheme == "https" && strings.HasSuffix(host, ":443")) {
		host = host[:strings.LastIndex(host, ":")]
	}
	return scheme + "://" + host
}

// authMiddleware resolves the session cookie (if present) and stores the user in context.
func (h *Handler) authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, err := c.Cookie(sessionCookieName)
		if err == nil && raw != "" {
			u, sess, verr := h.Auth.ValidateSession(raw)
			if verr == nil && u != nil {
				c.Set(ctxUserKey, u)
				c.Set(ctxSessionKey, sess)
				c.Set(ctxSessionRawKey, raw)
				// Sliding renewal: refresh cookie max-age.
				h.setSessionCookie(c, raw)
			}
		}
		c.Next()
	}
}

func (h *Handler) requireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if currentUser(c) == nil {
			respondError(c, model.ErrUnauthorized(""))
			return
		}
		c.Next()
	}
}

func (h *Handler) requireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		if u == nil {
			respondError(c, model.ErrUnauthorized(""))
			return
		}
		if u.Role != model.RoleAdmin {
			respondError(c, model.ErrForbidden("需要管理员权限"))
			return
		}
		c.Next()
	}
}

func currentUser(c *gin.Context) *model.User {
	if v, ok := c.Get(ctxUserKey); ok {
		if u, ok := v.(*model.User); ok {
			return u
		}
	}
	return nil
}

func clientIP(c *gin.Context) string {
	ip := c.ClientIP()
	if ip == "" {
		ip = c.Request.RemoteAddr
	}
	return ip
}

// respondError writes the standard JSON error envelope.
func respondError(c *gin.Context, err error) {
	ae := model.AsAPIError(err)
	status := ae.HTTPStatus
	if status == 0 {
		status = http.StatusInternalServerError
	}
	out := *ae
	if out.Code == model.CodeInternal {
		// Never leak internal details.
		out.Details = nil
		out.Message = "服务器内部错误"
	}
	if out.Code == model.CodeServiceUnavailable && out.Message == "" {
		out.Message = "服务暂不可用"
	}
	c.AbortWithStatusJSON(status, model.ErrorEnvelope{Error: &out})
}

func respondErrorStatus(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, model.ErrorEnvelope{Error: model.NewError(status, code, message)})
}

const maxJSONBody = 1 << 20

// bindJSON strictly decodes a JSON body (unknown fields rejected, size-limited).
func bindJSON(c *gin.Context, dst any) error {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxJSONBody+1))
	if err != nil {
		return model.NewValidation("读取请求体失败", nil)
	}
	if len(body) > maxJSONBody {
		return model.NewError(http.StatusRequestEntityTooLarge, model.CodePayloadTooLarge, "请求体过大")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return model.NewValidation("请求体不能为空", nil)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		msg := "请求体格式错误"
		if errors.Is(err, io.EOF) {
			msg = "请求体不能为空"
		} else if strings.Contains(err.Error(), "unknown field") {
			msg = "请求体包含不支持的字段: " + err.Error()
		} else {
			msg = "请求体格式错误: " + err.Error()
		}
		return model.NewValidation(msg, nil)
	}
	// Ensure no trailing tokens.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return model.NewValidation("请求体格式错误", nil)
	}
	return nil
}

func queryInt(c *gin.Context, key string, def int) int {
	v := c.Query(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func pageParams(c *gin.Context) (page, pageSize int) {
	page = queryInt(c, "page", 1)
	pageSize = queryInt(c, "pageSize", 20)
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return
}

func writeAudit(st interface {
	AppendAudit(a *model.AuditLog) error
}, actor *model.User, action, target, result, ip, detail string) {
	var id, name string
	if actor != nil {
		id, name = actor.ID, actor.Username
	}
	_ = st.AppendAudit(&model.AuditLog{ActorUserID: id, ActorUsername: name, Action: action, Target: target, Result: result, IP: ip, Detail: detail})
}

var _ = service.BranchFullName
