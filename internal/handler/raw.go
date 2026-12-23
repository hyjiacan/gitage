package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"gitage/internal/model"
	"gitage/internal/platform"
)

const rawBodyLimit = 5 << 20

func (h *Handler) rawHandle(c *gin.Context) {
	owner, ok := model.DecodePathSegment(c.Param("user"))
	if !ok {
		c.String(http.StatusNotFound, "404 not found")
		return
	}
	repo, ok := model.DecodePathSegment(c.Param("project"))
	if !ok {
		c.String(http.StatusNotFound, "404 not found")
		return
	}
	branchKey, _, ok := model.NormalizeBranchKey(c.Param("branch"))
	if !ok {
		c.String(http.StatusNotFound, "404 not found")
		return
	}
	rawPath, ok := decodeRawRoutePath(c.Param("filepath"))
	if !ok {
		c.String(http.StatusNotFound, "404 not found")
		return
	}
	if err := serviceValidate(owner, repo, branchKey); err != nil {
		c.String(http.StatusNotFound, "404 not found")
		return
	}
	viewer := currentUser(c)
	if !h.Content.BranchAccess(viewer, owner, repo, branchKey) {
		respondError(c, model.ErrForbidden("无权访问该仓库或内容不存在"))
		return
	}
	_, download := c.GetQuery("download")
	if download && !h.Cfg.AllowDownload() {
		respondError(c, model.NewError(http.StatusForbidden, model.CodeForbidden, "文件下载已被管理员禁用"))
		return
	}
	// Deploying window returns 503 (AD-1).
	if st := h.Content.DeployStatus(owner, repo, branchKey); st.State == "running" || st.State == "queued" {
		c.Header("Retry-After", "5")
		c.String(http.StatusServiceUnavailable, "项目正在部署，请稍等片刻")
		return
	}
	unlock := h.Content.ReadLock(owner, repo, branchKey)
	defer unlock()
	res, err := h.Content.ResolveRaw(owner, repo, branchKey, rawPath)
	if err != nil {
		c.String(http.StatusNotFound, "404 not found")
		return
	}
	if res.IsDir {
		// Resolve index.html through SafeJoin as well so a symlinked index file
		// pointing outside the content directory cannot be served.
		if indexFile, err := platform.SafeJoin(res.AbsPath, "index.html"); err == nil && platform.FileExists(indexFile) {
			h.serveRawFile(c, indexFile, "index.html", false)
			return
		}
		target := "/projects/" + model.EncodePathSegment(owner) + "/" + model.EncodePathSegment(repo) + "/" + branchKey + "/"
		query := c.Request.URL.RawQuery
		if res.Rel != "" {
			target += strings.TrimPrefix(uriEncodePath(res.Rel), "/")
		} else {
			// 内容根没有 index.html 时显式进入目录浏览视图（即使存在 index.md 文档首页）
			if vals, err := url.ParseQuery(query); err == nil && vals.Get("view") != "" {
				// Keep original query as-is; view is already specified.
			} else if query != "" {
				query = "view=dir&" + query
			} else {
				query = "view=dir"
			}
		}
		if query != "" {
			target += "?" + query
		}
		c.Redirect(http.StatusFound, target)
		return
	}
	h.serveRawFile(c, res.AbsPath, filepath.Base(res.AbsPath), download)
}

func serviceValidate(owner, repo, branchKey string) error {
	if !model.IsValidOwnerPath(owner) || !model.IsValidOwnerOrRepo(repo) {
		return model.ErrNotFound("")
	}
	return model.ValidateBranchKey(branchKey)
}

const maxRawRoutePathLen = 4096

// decodeRawRoutePath decodes the raw *filepath wildcard once per segment.
func decodeRawRoutePath(raw string) (string, bool) {
	if raw == "" {
		return "/", true
	}
	if len(raw) > maxRawRoutePathLen {
		return "", false
	}
	trimmed := strings.TrimPrefix(raw, "/")
	if trimmed == "" {
		return "/", true
	}
	parts := strings.Split(trimmed, "/")
	for i, part := range parts {
		decoded, ok := model.DecodePathSegment(part)
		if !ok {
			return "", false
		}
		parts[i] = decoded
	}
	return "/" + strings.Join(parts, "/"), true
}

func uriEncodePath(p string) string {
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		parts[i] = url.PathEscape(seg)
	}
	return strings.Join(parts, "/")
}

func (h *Handler) serveRawFile(c *gin.Context, abs, name string, download bool) {
	if download && !h.Cfg.AllowDownload() {
		respondError(c, model.NewError(http.StatusForbidden, model.CodeForbidden, "文件下载已被管理员禁用"))
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		c.String(http.StatusNotFound, "404 not found")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		c.String(http.StatusNotFound, "404 not found")
		return
	}
	ext := platform.ExtOf(name)
	baseMIME := platform.BaseMIME(platform.MIMEOf(ext))
	contentType := baseMIME
	if strings.HasPrefix(baseMIME, "text/") || ext == ".json" || ext == ".js" || ext == ".css" || ext == ".md" || ext == ".markdown" {
		// Detect original encoding for charset parameter (no transcoding).
		head := make([]byte, 4096)
		n, _ := f.Read(head)
		enc, _, _ := platform.DetectEncoding(head[:n])
		if enc == "" {
			enc = "utf-8"
		}
		if enc == "gb18030" {
			enc = "gb18030"
		}
		contentType = baseMIME + "; charset=" + enc
		_, _ = f.Seek(0, 0)
	}
	c.Header("Content-Type", contentType)
	c.Header("X-Content-Type-Options", "nosniff")
	if platform.IsActiveContentMIME(contentType) {
		c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	}
	if download {
		disposition := "attachment; filename*=UTF-8''" + url.PathEscape(name)
		if fallback := asciiFallback(name); fallback != "" {
			disposition = fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", fallback, url.PathEscape(name))
		}
		c.Header("Content-Disposition", disposition)
	}
	etag := makeETag(st)
	c.Header("ETag", etag)
	if inm := c.GetHeader("If-None-Match"); inm != "" && etagMatches(inm, etag) {
		c.Status(http.StatusNotModified)
		return
	}
	// Let net/http handle Range, If-Modified-Since, Content-Length.
	http.ServeContent(c.Writer, c.Request, name, st.ModTime(), f)
}

func makeETag(st os.FileInfo) string {
	// Weak validator based on size + modification time + name.
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", st.Name(), st.Size(), st.ModTime().UnixNano())))
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}

func etagMatches(header, etag string) bool {
	if strings.TrimSpace(header) == "*" {
		return true
	}
	for _, part := range strings.Split(header, ",") {
		p := strings.TrimSpace(part)
		p = strings.TrimPrefix(p, "W/")
		if p == etag {
			return true
		}
	}
	return false
}

func asciiFallback(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 0x20 && r < 0x7f && r != '"' && r != '\\' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

var _ = mime.TypeByExtension
var _ = time.Now
