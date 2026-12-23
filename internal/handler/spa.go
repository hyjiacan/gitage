package handler

import (
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/gin-gonic/gin"

	"gitage/internal/model"
	"gitage/internal/platform"
)

// noRoute implements static assets, SPA page routing, and fallbacks (AD-1).
func (h *Handler) noRoute(c *gin.Context) {
	p := c.Request.URL.Path
	// API catch-all returns JSON 404 (includes retired /api/tokens/** and /api/v1/**).
	if p == "/api" || strings.HasPrefix(p, "/api/") {
		respondErrorStatus(c, http.StatusNotFound, model.CodeNotFound, "接口不存在")
		return
	}
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		respondErrorStatus(c, http.StatusNotFound, model.CodeNotFound, "资源不存在")
		return
	}
	// Static assets.
	if strings.HasPrefix(p, "/assets/") {
		h.serveStatic(c, strings.TrimPrefix(p, "/"))
		return
	}
	if p == "/favicon.ico" || p == "/favicon.svg" || p == "/robots.txt" {
		h.serveStatic(c, strings.TrimPrefix(p, "/"))
		return
	}
	// Legacy trailing-slash redirect for legacy project page paths only (/projects/...).
	if (p == "/projects" || strings.HasPrefix(p, "/projects/")) && !strings.HasSuffix(p, "/") {
		last := p[strings.LastIndex(p, "/")+1:]
		if !strings.Contains(last, ".") {
			// Preserve percent-encoding such as %2F in owner/branch segments.
			escaped := c.Request.URL.EscapedPath()
			if !strings.HasSuffix(escaped, "/") {
				escaped += "/"
			}
			target := escaped
			if q := c.Request.URL.RawQuery; q != "" {
				target += "?" + q
			}
			c.Redirect(http.StatusMovedPermanently, target)
			return
		}
	}
	// Choose SPA entry by path.
	entry := "index.html"
	if p == "/manage" || strings.HasPrefix(p, "/manage/") {
		entry = "admin.html"
	}
	if entry == "index.html" && h.Cfg.MaintenanceMode() {
		u := h.requestUser(c)
		if u == nil || u.Role != model.RoleAdmin {
			h.serveMaintenance(c)
			return
		}
	}
	h.serveSPA(c, entry)
}

// serveMaintenance renders the public maintenance page (503) with the
// configured message escaped as HTML text.
func (h *Handler) serveMaintenance(c *gin.Context) {
	msg := strings.TrimSpace(h.Cfg.MaintenanceMessage())
	if msg == "" {
		msg = "站点维护中，请稍后访问"
	}
	siteName := h.Cfg.SiteSnapshot().Name
	if siteName == "" {
		siteName = "Gitage"
	}
	html := "<!doctype html><html lang=\"zh-CN\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><title>" +
		htmlEscape(siteName) + " · 维护中</title><style>body{margin:0;font-family:system-ui,-apple-system,'Segoe UI',sans-serif;background:#fafaf9;color:#18181b;display:flex;min-height:100vh;align-items:center;justify-content:center;padding:24px;box-sizing:border-box}.card{max-width:560px;width:100%;background:#fff;border:1px solid #e4e4e7;border-radius:12px;padding:28px;overflow-wrap:anywhere}h1{margin:0 0 10px;font-size:20px}p{margin:0;line-height:1.7;color:#52525b;white-space:pre-wrap}a{display:inline-block;margin-top:16px;color:#0f766e}</style></head><body><div class=\"card\" role=\"main\"><h1>" +
		htmlEscape(siteName) + " 正在维护</h1><p>" + htmlEscape(msg) + "</p><a href=\"/manage/login\">管理员登录</a></div></body></html>"
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("Retry-After", "60")
	c.String(http.StatusServiceUnavailable, html)
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&#34;", "'", "&#39;")
	return r.Replace(s)
}

func (h *Handler) serveStatic(c *gin.Context, name string) {
	if h.Web == nil {
		c.Status(http.StatusNotFound)
		return
	}
	clean := path.Clean("/" + name)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || strings.HasPrefix(clean, "..") || clean == "index.html" || clean == "admin.html" {
		c.Status(http.StatusNotFound)
		return
	}
	data, err := fs.ReadFile(h.Web, clean)
	if err != nil {
		c.String(http.StatusNotFound, "not found")
		return
	}
	ct := platform.MIMEOf(path.Ext(clean))
	if !strings.Contains(ct, "charset") && (strings.HasPrefix(ct, "text/") || ct == "application/javascript") {
		ct += "; charset=utf-8"
	}
	c.Header("Content-Type", ct)
	if strings.HasPrefix(clean, "assets/") {
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		c.Header("Cache-Control", "public, max-age=3600")
	}
	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return
	}
	c.Data(http.StatusOK, ct, data)
}

func (h *Handler) serveSPA(c *gin.Context, entry string) {
	if h.Web == nil {
		c.String(http.StatusInternalServerError, "frontend assets not available")
		return
	}
	data, err := fs.ReadFile(h.Web, entry)
	if err != nil {
		c.String(http.StatusInternalServerError, "frontend entry %s missing", entry)
		return
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("Referrer-Policy", "same-origin")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Content-Security-Policy", h.cspHeader())
	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", data)
}

func (h *Handler) cspHeader() string {
	frameSrc := "'self' blob:"
	if kk := h.Cfg.PreviewSnapshot().KKFileViewURL; kk != "" {
		if u, err := url.Parse(kk); err == nil && u.Scheme != "" && u.Host != "" {
			frameSrc += " " + u.Scheme + "://" + u.Host
		}
	}
	return "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; frame-src " + frameSrc + "; worker-src 'self' blob:; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
}

func (h *Handler) healthz(c *gin.Context) {
	if err := h.Store.Ping(); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "degraded", "error": "database unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
