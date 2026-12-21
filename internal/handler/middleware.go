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
		if !h.originAcceptable(c, origin) {
			respondError(c, model.ErrForbidden("请求来源校验失败"))
			return
		}
		c.Next()
	}
}

func (h *Handler) expectedOrigin(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if proto := c.GetHeader("X-Forwarded-Proto"); proto == "https" || proto == "http" {
		scheme = proto
	}
	return scheme + "://" + c.Request.Host
}

// originAcceptable accepts either the origin derived from the actual request
// (Host/TLS) or the configured public URL, so deployments reachable via both
// LAN IP and localhost/proxy keep CSRF checks working.
func (h *Handler) originAcceptable(c *gin.Context, origin string) bool {
	o := normalizeOrigin(origin)
	reqO := normalizeOrigin(h.expectedOrigin(c))
	if o == reqO {
		return true
	}
	pubO := ""
	if pub := h.Cfg.PublicURL(); pub != "" {
		pubO = normalizeOrigin(pub)
		if o == pubO {
			return true
		}
	}
	// Loopback host aliases (localhost / 127.0.0.1 / [::1]) are interchangeable on the same scheme+port.
	if loopbackOriginEquivalent(o, reqO) || (pubO != "" && loopbackOriginEquivalent(o, pubO)) {
		return true
	}
	// When the service is reachable on the public URL's scheme+port, also accept a loopback
	// Origin from a local browser (e.g. public_url=http://172.16.3.50:1997 and
	// Origin: http://localhost:1997 targeting the same port).
	if pubO != "" && isLoopbackOrigin(o) && sameSchemePort(o, pubO) && sameSchemePort(reqO, pubO) {
		return true
	}
	return false
}

type originParts struct {
	scheme   string
	host     string
	port     string
	loopback bool
}

func parseOriginParts(o string) (originParts, bool) {
	u, err := url.Parse(strings.TrimSpace(o))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return originParts{}, false
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return originParts{
		scheme:   scheme,
		host:     host,
		port:     port,
		loopback: host == "localhost" || host == "127.0.0.1" || host == "::1",
	}, true
}

func loopbackOriginEquivalent(a, b string) bool {
	pa, oka := parseOriginParts(a)
	pb, okb := parseOriginParts(b)
	if !oka || !okb || !pa.loopback || !pb.loopback {
		return false
	}
	return pa.scheme == pb.scheme && pa.port == pb.port
}

func isLoopbackOrigin(o string) bool {
	p, ok := parseOriginParts(o)
	return ok && p.loopback
}

func sameSchemePort(a, b string) bool {
	pa, oka := parseOriginParts(a)
	pb, okb := parseOriginParts(b)
	if !oka || !okb {
		return false
	}
	return pa.scheme == pb.scheme && pa.port == pb.port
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
		if u.Role != model.RoleAdmin && u.Role != model.RoleAuditor {
			respondError(c, model.ErrForbidden("需要管理员权限"))
			return
		}
		c.Next()
	}
}

// requireAdminWrite blocks non-GET admin operations for the read-only auditor role.
func (h *Handler) requireAdminWrite() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		if u == nil {
			respondError(c, model.ErrUnauthorized(""))
			return
		}
		if u.Role == model.RoleAuditor {
			switch c.Request.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
			default:
				respondError(c, model.ErrForbidden("只读审计员无权执行写操作"))
				return
			}
		}
		c.Next()
	}
}

// contentGate enforces maintenance mode and the content.allow_anonymous switch
// for public content APIs. Must run after authMiddleware.
func (h *Handler) contentGate() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		isAdmin := u != nil && u.Role == model.RoleAdmin
		if h.Cfg.MaintenanceMode() && !isAdmin {
			msg := strings.TrimSpace(h.Cfg.MaintenanceMessage())
			if msg == "" {
				msg = "站点维护中，请稍后访问"
			}
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"error": map[string]any{
					"code":    model.CodeServiceUnavailable,
					"message": msg,
					"details": map[string]any{"maintenance": true},
				},
			})
			return
		}
		if !h.Cfg.AllowAnonymous() && u == nil {
			respondError(c, model.ErrUnauthorized("站点已关闭匿名访问，请先登录后访问内容"))
			return
		}
		c.Next()
	}
}

// isAdminRequest reports whether the request carries a valid admin session cookie.
func (h *Handler) requestUser(c *gin.Context) *model.User {
	raw, err := c.Cookie(sessionCookieName)
	if err != nil || raw == "" || h.Auth == nil {
		return nil
	}
	u, _, verr := h.Auth.ValidateSession(raw)
	if verr != nil {
		return nil
	}
	return u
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
		// Never leak internal details; explicit user-facing messages (e.g. upstream
		// platform failures already redacted by services) are preserved.
		out.Details = nil
		if strings.TrimSpace(out.Message) == "" {
			out.Message = "服务器内部错误"
		}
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
