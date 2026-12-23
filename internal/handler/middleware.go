package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/service"
	"gitage/internal/store"
)

const ctxUserKey = "gitage_user"
const ctxSessionKey = "gitage_session"
const ctxSessionRawKey = "gitage_session_raw"
const ctxRequestIDKey = "gitage_request_id"
const ctxLoggerKey = "gitage_request_logger"
const ctxErrorCodeKey = "gitage_error_code"

var inboundRequestIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func (h *Handler) securityHeadersMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Next()
	}
}

// requestIDMiddleware accepts a valid inbound X-Request-Id or generates one,
// echoes it on the response, and attaches a request-scoped logger to the context.
func (h *Handler) requestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := strings.TrimSpace(c.GetHeader("X-Request-Id"))
		if !inboundRequestIDRe.MatchString(id) {
			id = platform.NewID("req")
		}
		c.Set(ctxRequestIDKey, id)
		c.Header("X-Request-Id", id)
		c.Request = c.Request.WithContext(platform.WithRequestID(c.Request.Context(), id))
		var logger *slog.Logger
		if h.Log != nil && h.Log.Logger != nil {
			logger = h.Log.With("requestId", id)
		} else {
			logger = platform.NopLogger().With("requestId", id)
		}
		c.Set(ctxLoggerKey, logger)
		c.Next()
	}
}

// panicRecoveryMiddleware logs panics with request context and stack, then returns a 500 envelope.
func (h *Handler) panicRecoveryMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				stack := platform.TruncateString(string(debug.Stack()), 8192)
				logger := requestLogger(c)
				logger.Error("panic recovered",
					"event", "http.panic",
					"component", "http",
					"method", c.Request.Method,
					"route", c.FullPath(),
					"path", redactedRequestPath(c),
					"userId", currentUserID(c),
					"panic", platform.RedactString(fmt.Sprint(rec)),
					"stack", stack,
				)
				c.Set(ctxErrorCodeKey, model.CodeInternal)
				c.AbortWithStatusJSON(http.StatusInternalServerError, model.ErrorEnvelope{Error: model.NewError(http.StatusInternalServerError, model.CodeInternal, "服务器内部错误")})
			}
		}()
		c.Next()
	}
}

func requestID(c *gin.Context) string {
	if v, ok := c.Get(ctxRequestIDKey); ok {
		if id, ok := v.(string); ok {
			return id
		}
	}
	return ""
}

func requestLogger(c *gin.Context) *slog.Logger {
	if c != nil {
		if v, ok := c.Get(ctxLoggerKey); ok {
			if l, ok := v.(*slog.Logger); ok && l != nil {
				return l
			}
		}
	}
	return platform.NopLogger().With("requestId", requestID(c))
}

func currentUserID(c *gin.Context) string {
	if u := currentUser(c); u != nil {
		return u.ID
	}
	return ""
}

var staticAssetExts = map[string]bool{
	".js": true, ".mjs": true, ".css": true, ".map": true, ".png": true, ".jpg": true, ".jpeg": true,
	".gif": true, ".svg": true, ".ico": true, ".webp": true, ".woff": true, ".woff2": true, ".ttf": true, ".eot": true,
}

func isStaticAssetPath(urlPath string) bool {
	if strings.HasPrefix(urlPath, "/assets/") || strings.HasPrefix(urlPath, "/manage/assets/") || strings.HasPrefix(urlPath, "/static/") {
		return true
	}
	return staticAssetExts[strings.ToLower(path.Ext(urlPath))]
}

func redactedRequestPath(c *gin.Context) string {
	p := c.Request.URL.Path
	if q := platform.RedactQuery(c.Request.URL.RawQuery); q != "" {
		p += "?" + q
	}
	return platform.RedactString(p)
}

func (h *Handler) requestLogMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		if h.Log == nil || h.Cfg == nil || !h.Cfg.Log.AccessEnabled() {
			return
		}
		access := h.Log.AccessLog()
		if access == nil {
			return
		}
		status := c.Writer.Status()
		route := c.FullPath()
		urlPath := c.Request.URL.Path
		level := slog.LevelInfo
		switch {
		case status >= 500:
			level = slog.LevelError
		case status >= 400:
			level = slog.LevelWarn
		}
		if (h.Cfg.Log.SkipHealth() && (route == "/healthz" || urlPath == "/healthz")) ||
			(h.Cfg.Log.SkipStatic() && isStaticAssetPath(urlPath)) {
			level = slog.LevelDebug
		}
		bytesOut := c.Writer.Size()
		if bytesOut < 0 {
			bytesOut = 0
		}
		errorCode, _ := c.Get(ctxErrorCodeKey)
		errorCodeStr, _ := errorCode.(string)
		access.Log(c.Request.Context(), level, "http.request",
			"event", "http.request",
			"component", "http",
			"requestId", requestID(c),
			"method", c.Request.Method,
			"route", route,
			"path", redactedRequestPath(c),
			"status", status,
			"latencyMs", time.Since(start).Milliseconds(),
			"bytes", bytesOut,
			"ip", c.ClientIP(),
			"userId", currentUserID(c),
			"userAgent", platform.TruncateString(c.GetHeader("User-Agent"), 200),
			"errorCode", errorCodeStr,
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
			ae := model.NewError(http.StatusServiceUnavailable, model.CodeServiceUnavailable, msg)
			ae.Details = map[string]any{"maintenance": true}
			respondError(c, ae)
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

// respondError writes the standard JSON error envelope and logs the failure with
// request context. Internal causes are redacted and never leaked in the response.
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
	if c != nil {
		c.Set(ctxErrorCodeKey, out.Code)
		logHTTPError(c, err, status, out.Code, out.Message)
	}
	c.AbortWithStatusJSON(status, model.ErrorEnvelope{Error: &out})
}

func logHTTPError(c *gin.Context, err error, status int, code, message string) {
	if c == nil {
		return
	}
	msg := platform.ErrorString(err)
	if msg == "" {
		msg = message
	}
	level := slog.LevelDebug
	switch {
	case status >= 500:
		level = slog.LevelError
	case status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests:
		level = slog.LevelWarn
	case status >= 400:
		level = slog.LevelDebug
	default:
		level = slog.LevelInfo
	}
	attrs := []any{
		"event", "http.error",
		"component", "http",
		"method", c.Request.Method,
		"route", c.FullPath(),
		"path", redactedRequestPath(c),
		"status", status,
		"errorCode", code,
		"userId", currentUserID(c),
		"ip", clientIP(c),
		"error", msg,
	}
	if origin := c.GetHeader("Origin"); origin != "" {
		attrs = append(attrs, "origin", platform.RedactString(origin))
	}
	if ref := c.GetHeader("Referer"); ref != "" {
		attrs = append(attrs, "referer", platform.RedactString(ref))
	}
	requestLogger(c).Log(c.Request.Context(), level, "http.error", attrs...)
}

func respondErrorStatus(c *gin.Context, status int, code, message string) {
	respondError(c, model.NewError(status, code, message))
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

func writeAudit(st *store.Store, actor *model.User, action, target, result, ip, detail string) {
	writeAuditCtx(nil, st, actor, action, target, result, ip, detail)
}

// writeAuditCtx appends req=<requestId> to the audit detail when the request carries one.
func writeAuditCtx(c *gin.Context, st *store.Store, actor *model.User, action, target, result, ip, detail string) {
	var id, name string
	if actor != nil {
		id, name = actor.ID, actor.Username
	}
	if c != nil {
		if reqID := requestID(c); reqID != "" {
			if detail != "" {
				detail += " "
			}
			detail += "req=" + reqID
		}
	}
	st.WriteAudit(id, name, action, target, result, ip, detail)
}

var _ = service.BranchFullName
