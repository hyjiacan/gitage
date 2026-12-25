package platform

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gitage/internal/model"
)

// ErrFileContentUnavailable reports that the platform API did not return file
// content (e.g. GitHub/Gitea contents API responses with encoding "none" for
// files it cannot inline).
var ErrFileContentUnavailable = errors.New("平台 API 未返回文件内容")

// HostHook is a platform webhook listing entry.
type HostHook struct {
	ID  string
	URL string
}

// HostRepo is a repository visible to a credential.
type HostRepo struct {
	Owner         string
	Repo          string
	FullName      string
	DefaultBranch string
	Description   string
	Private       bool
	WebURL        string
}

// HostBranch is one branch of a repository.
type HostBranch struct {
	Name    string
	Default bool
}

const (
	// hostListPageSize is the requested page size for GitLab/GitHub listings.
	hostListPageSize = 100
	// hostGiteaPageSize matches Gitea/Gogs MAX_RESPONSE_ITEMS default cap (50).
	// Requesting 100 makes servers silently truncate to 50, which previously
	// made pagination stop after page 1 and hide repositories/branches.
	hostGiteaPageSize = 50
	// hostListMaxEntries caps listing pagination at 500 entries total, regardless
	// of the per-platform page size (5 pages for 100-item platforms, 10 for 50).
	hostListMaxEntries = 500
	// hostRepoSearchLimit is the fixed maximum number of repositories returned
	// by repository discovery, with or without a search keyword. Repository
	// listing is a single request per query; no pagination is performed.
	hostRepoSearchLimit = 20
	// hostRepoKeywordMaxLen bounds repository search keywords (in runes).
	hostRepoKeywordMaxLen = 100
	// hostRepoFallbackPageSize is the single page size used when a platform
	// search endpoint is unavailable and repositories are matched client-side.
	hostRepoFallbackPageSize = hostGiteaPageSize
)

func (c *HostClient) listPageSize() int {
	switch c.Platform {
	case model.PlatformGitea, model.PlatformGogs:
		return hostGiteaPageSize
	default:
		return hostListPageSize
	}
}

// HostClient speaks to one Git hosting platform instance using a credential.
type HostClient struct {
	Platform string
	BaseURL  string
	AuthType string
	Username string
	Secret   string
	HTTP     *http.Client
	// APIBase overrides computed API root (tests).
	APIBase string
	// RestrictRedirects restricts redirects to the original origin and blocks
	// loopback/private/link-local targets (used for non-admin credentials).
	RestrictRedirects bool
	// Logger optionally receives redacted platform API failure logs.
	Logger *slog.Logger
	// CredentialID is included in failure logs when set (not a secret).
	CredentialID string
}

// logAttrs enriches platform failure attributes with correlation identifiers
// without overriding attributes supplied by callers.
func (c *HostClient) logAttrs(ctx context.Context, attrs []any) []any {
	if c.CredentialID != "" {
		attrs = append(attrs, "credentialId", c.CredentialID)
	}
	if id := RequestIDFromContext(ctx); id != "" {
		attrs = append(attrs, "requestId", id)
	}
	return attrs
}

// NewHostClient creates a HostClient with a bounded HTTP timeout.
func NewHostClient(platformName, baseURL, authType, username, secret string) *HostClient {
	c := &HostClient{
		Platform: platformName,
		BaseURL:  strings.TrimRight(baseURL, "/"),
		AuthType: authType,
		Username: username,
		Secret:   secret,
	}
	c.HTTP = &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: c.checkRedirect,
	}
	return c
}

// checkRedirect prevents non-admin credentials from following redirects to
// private/internal hosts or across origins, while allowing legitimate
// same-origin platform redirects.
func (c *HostClient) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if !c.RestrictRedirects {
		return nil
	}
	if len(via) > 0 && sameOriginURL(via[0].URL, req.URL) {
		return nil
	}
	if blockedRedirectHost(req.URL.Hostname()) {
		return fmt.Errorf("拒绝重定向到受限地址: %s", req.URL.Hostname())
	}
	if len(via) > 0 {
		return fmt.Errorf("拒绝跨源重定向: %s -> %s", via[0].URL.Host, req.URL.Host)
	}
	return nil
}

// blockedRedirectHost reports loopback/private/link-local and other
// non-public targets that a restricted redirect must not reach.
func blockedRedirectHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" {
		return true
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsUnspecified() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast()
}

func normalizedOrigin(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return strings.ToLower(u.Scheme) + "://" + net.JoinHostPort(host, port)
}

func sameOriginURL(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return normalizedOrigin(a) == normalizedOrigin(b)
}

func (c *HostClient) apiBase() string {
	if c.APIBase != "" {
		return strings.TrimRight(c.APIBase, "/")
	}
	base := strings.TrimRight(c.BaseURL, "/")
	switch c.Platform {
	case model.PlatformGitea, model.PlatformGogs:
		if strings.HasSuffix(base, "/api/v1") {
			return base
		}
		return base + "/api/v1"
	case model.PlatformGitLab:
		if strings.HasSuffix(base, "/api/v4") {
			return base
		}
		return base + "/api/v4"
	case model.PlatformGitHub:
		return base
	}
	return base
}

func (c *HostClient) authHeaders(req *http.Request) {
	switch c.AuthType {
	case model.AuthBasic:
		req.SetBasicAuth(c.Username, c.Secret)
	default:
		switch c.Platform {
		case model.PlatformGitLab:
			req.Header.Set("PRIVATE-TOKEN", c.Secret)
		case model.PlatformGitea, model.PlatformGogs:
			if c.Username != "" {
				// Some old instances prefer basic auth with username; keep token header as primary.
				req.Header.Set("Authorization", "token "+c.Secret)
			} else {
				req.Header.Set("Authorization", "token "+c.Secret)
			}
		case model.PlatformGitHub:
			req.Header.Set("Authorization", "Bearer "+c.Secret)
		default:
			req.Header.Set("Authorization", "Bearer "+c.Secret)
		}
	}
	req.Header.Set("Accept", "application/json")
}

type hostError struct {
	status int
	body   string
}

func (e *hostError) Error() string {
	return fmt.Sprintf("平台返回 HTTP %d: %s", e.status, e.body)
}

// redactedTransportError exposes a redacted message while keeping the original
// error in the unwrap chain. Its single-line message avoids duplicating the
// underlying error text when callers wrap it again.
type redactedTransportError struct {
	msg string
	err error
}

func (e *redactedTransportError) Error() string { return e.msg }
func (e *redactedTransportError) Unwrap() error { return e.err }

// StatusCode returns the HTTP status carried by a host error (0 if unknown).
func StatusCode(err error) int {
	if he, ok := err.(*hostError); ok {
		return he.status
	}
	return 0
}

func (c *HostClient) do(ctx context.Context, method, path string, body any) ([]byte, int, error) {
	return c.doWithOptions(ctx, method, path, body, false)
}

func (c *HostClient) doWithOptions(ctx context.Context, method, path string, body any, quietNotFound bool) ([]byte, int, error) {
	data, status, _, err := c.doWithHeadersOptions(ctx, method, path, body, quietNotFound)
	return data, status, err
}

func (c *HostClient) doWithHeaders(ctx context.Context, method, path string, body any) ([]byte, int, http.Header, error) {
	return c.doWithHeadersOptions(ctx, method, path, body, false)
}

// doWithHeadersOptions performs an API request. When quietNotFound is true,
// expected 404 responses (e.g. probing optional config candidates) are not
// logged as platform API failures.
func (c *HostClient) doWithHeadersOptions(ctx context.Context, method, path string, body any, quietNotFound bool) ([]byte, int, http.Header, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.apiBase()+path, reader)
	if err != nil {
		return nil, 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c.authHeaders(req)
	start := time.Now()
	resp, err := c.HTTP.Do(req)
	durationMs := time.Since(start).Milliseconds()
	host := req.URL.Host
	if err != nil {
		redacted := RedactString(err.Error(), c.Secret)
		if c.Logger != nil {
			c.Logger.Warn("平台 API 请求失败", c.logAttrs(ctx, []any{
				"event", "platform.api.failed",
				"method", method,
				"host", host,
				"path", RedactString(path),
				"status", 0,
				"durationMs", durationMs,
				"error", ErrorString(err, c.Secret),
			})...)
		}
		return nil, 0, nil, &redactedTransportError{msg: "请求平台失败: " + redacted, err: err}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		if c.Logger != nil {
			c.Logger.Warn("平台 API 响应读取失败", c.logAttrs(ctx, []any{
				"event", "platform.api.failed",
				"method", method,
				"host", host,
				"path", RedactString(path),
				"status", resp.StatusCode,
				"durationMs", time.Since(start).Milliseconds(),
				"error", ErrorString(err, c.Secret),
			})...)
		}
		return nil, resp.StatusCode, resp.Header, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return data, resp.StatusCode, resp.Header, nil
	}
	msg := strings.TrimSpace(string(data))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	msg = RedactString(msg, c.Secret)
	if c.Logger != nil && !(quietNotFound && resp.StatusCode == http.StatusNotFound) {
		level := slog.LevelWarn
		if resp.StatusCode >= 500 {
			level = slog.LevelError
		}
		c.Logger.Log(ctx, level, "平台 API 返回非成功状态", c.logAttrs(ctx, []any{
			"event", "platform.api.failed",
			"method", method,
			"host", host,
			"path", RedactString(path),
			"status", resp.StatusCode,
			"durationMs", time.Since(start).Milliseconds(),
			"error", RedactString(fmt.Sprintf("HTTP %d: %s", resp.StatusCode, msg), c.Secret),
			"response", msg,
		})...)
	}
	return data, resp.StatusCode, resp.Header, &hostError{status: resp.StatusCode, body: msg}
}

// repoPath returns the platform-specific repository path segment.
func (c *HostClient) repoPath(owner, repo string) string {
	switch c.Platform {
	case model.PlatformGitLab:
		return url.PathEscape(owner + "/" + repo)
	default:
		return url.PathEscape(owner) + "/" + url.PathEscape(repo)
	}
}

// TestConnection verifies the credential against the platform user endpoint.
func (c *HostClient) TestConnection(ctx context.Context) (string, error) {
	data, _, err := c.do(ctx, http.MethodGet, "/user", nil)
	if err != nil {
		return "", err
	}
	var obj map[string]any
	_ = json.Unmarshal(data, &obj)
	for _, k := range []string{"login", "username", "name"} {
		if v, ok := obj[k].(string); ok && v != "" {
			return v, nil
		}
	}
	return "", nil
}

func hookPath(c *HostClient, owner, repo, id string) string {
	base := "/repos/" + c.repoPath(owner, repo) + "/hooks"
	if c.Platform == model.PlatformGitLab {
		base = "/projects/" + c.repoPath(owner, repo) + "/hooks"
	}
	if id != "" {
		return base + "/" + url.PathEscape(id)
	}
	return base
}

// ListHooks returns all hooks for a repository.
func (c *HostClient) ListHooks(ctx context.Context, owner, repo string) ([]HostHook, error) {
	data, _, err := c.do(ctx, http.MethodGet, hookPath(c, owner, repo, ""), nil)
	if err != nil {
		return nil, err
	}
	var raw []map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("解析 Hook 列表失败: %w", err)
	}
	var out []HostHook
	for _, item := range raw {
		id := ""
		switch v := item["id"].(type) {
		case float64:
			id = fmt.Sprintf("%.0f", v)
		case string:
			id = v
		}
		hookURL := ""
		if cfg, ok := item["config"].(map[string]any); ok {
			hookURL, _ = cfg["url"].(string)
		}
		if hookURL == "" {
			hookURL, _ = item["url"].(string)
		}
		out = append(out, HostHook{ID: id, URL: hookURL})
	}
	return out, nil
}

// ---- Repository and branch listing ----

func mapOf(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func mapString(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		switch v := m[k].(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return v
			}
		case float64:
			return fmt.Sprintf("%.0f", v)
		}
	}
	return ""
}

func mapBool(m map[string]any, key string) (bool, bool) {
	if m == nil {
		return false, false
	}
	v, ok := m[key].(bool)
	return v, ok
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// NormalizeRepoSearchQuery trims a repository search keyword and bounds its
// length. An empty result means "list the first page without a keyword".
func NormalizeRepoSearchQuery(q string) string {
	q = strings.TrimSpace(q)
	if q == "" {
		return ""
	}
	runes := []rune(q)
	if len(runes) > hostRepoKeywordMaxLen {
		q = strings.TrimSpace(string(runes[:hostRepoKeywordMaxLen]))
	}
	return q
}

func gitLabReposSearchPath(keyword string) string {
	path := fmt.Sprintf("/projects?membership=true&simple=true&per_page=%d&page=1", hostRepoSearchLimit)
	if keyword != "" {
		path += "&search=" + url.QueryEscape(keyword)
	}
	return path
}

func gitLabReposFallbackPath(keyword string) string {
	if keyword == "" {
		return "/projects"
	}
	return "/projects?search=" + url.QueryEscape(keyword)
}

func gitHubReposListPath() string {
	return fmt.Sprintf("/user/repos?per_page=%d&page=1&affiliation=owner,collaborator,organization_member&sort=updated", hostRepoSearchLimit)
}

func gitHubReposSearchPath(keyword string) string {
	return fmt.Sprintf("/search/repositories?q=%s&per_page=%d&page=1", url.QueryEscape(keyword), hostRepoSearchLimit)
}

func gitHubReposFallbackPath() string {
	return fmt.Sprintf("/user/repos?per_page=%d&page=1&affiliation=owner,collaborator,organization_member&sort=updated", hostListPageSize)
}

func giteaReposListPath(limit int) string {
	return fmt.Sprintf("/user/repos?limit=%d&page=1", limit)
}

func giteaReposSearchPath(keyword string) string {
	return fmt.Sprintf("/repos/search?q=%s&limit=%d&page=1", url.QueryEscape(keyword), hostRepoSearchLimit)
}

func (c *HostClient) branchesListPath(owner, repo string, page int) string {
	pageSize := c.listPageSize()
	switch c.Platform {
	case model.PlatformGitLab:
		return fmt.Sprintf("/projects/%s/repository/branches?per_page=%d&page=%d", c.repoPath(owner, repo), pageSize, page)
	case model.PlatformGitHub:
		return fmt.Sprintf("/repos/%s/branches?per_page=%d&page=%d", c.repoPath(owner, repo), pageSize, page)
	default: // gitea, gogs
		return fmt.Sprintf("/repos/%s/branches?limit=%d&page=%d", c.repoPath(owner, repo), pageSize, page)
	}
}

func parseTotalCountHeader(h http.Header) (int, bool) {
	for _, key := range []string{"X-Total-Count", "X-Total"} {
		if v := strings.TrimSpace(h.Get(key)); v != "" {
			var n int
			if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 0 {
				return n, true
			}
		}
	}
	return 0, false
}

func linkHeaderHasNext(h http.Header) (hasNext, present bool) {
	links := h.Values("Link")
	if len(links) == 0 {
		return false, false
	}
	joined := strings.ToLower(strings.Join(links, ","))
	return strings.Contains(joined, `rel="next"`) || strings.Contains(joined, "rel='next'"), true
}

func nextPageHeaderHasNext(h http.Header) (hasNext, present bool) {
	vals := h.Values("X-Next-Page")
	if len(vals) == 0 {
		return false, false
	}
	v := strings.TrimSpace(vals[0])
	if v == "" {
		return false, true
	}
	var n int
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil {
		return false, false
	}
	return n > 0, true
}

func fetchHostPages[T any](ctx context.Context, c *HostClient, pageSize int, pathForPage func(page int) string, parse func([]map[string]any) []T) ([]T, bool, error) {
	items := make([]T, 0)
	maxPages := (hostListMaxEntries + pageSize - 1) / pageSize
	if maxPages < 1 {
		maxPages = 1
	}
	for page := 1; page <= maxPages; page++ {
		data, _, header, err := c.doWithHeaders(ctx, http.MethodGet, pathForPage(page), nil)
		if err != nil {
			return nil, false, err
		}
		var raw []map[string]any
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, false, fmt.Errorf("解析平台列表响应失败: %w", err)
		}
		items = append(items, parse(raw)...)
		if len(raw) == 0 {
			return items, false, nil
		}
		hasNext := false
		if next, present := linkHeaderHasNext(header); present {
			hasNext = next
		} else if next, present := nextPageHeaderHasNext(header); present {
			hasNext = next
		} else if total, ok := parseTotalCountHeader(header); ok {
			hasNext = page*pageSize < total
		} else {
			hasNext = len(raw) >= pageSize
		}
		if !hasNext {
			return items, false, nil
		}
	}
	// Reached the page cap with more pages indicated: report truncation.
	return items, true, nil
}

func hostRepoOwnerRepo(platformName string, item map[string]any) (owner, repo string) {
	if platformName == model.PlatformGitLab {
		pathWithNS := firstNonEmptyString(mapString(item, "path_with_namespace"), mapString(item, "full_name"))
		if pathWithNS != "" {
			if idx := strings.LastIndex(pathWithNS, "/"); idx > 0 {
				return pathWithNS[:idx], pathWithNS[idx+1:]
			}
		}
		ns := mapOf(item["namespace"])
		owner = mapString(ns, "full_path", "path", "name")
		repo = mapString(item, "path", "name")
		return owner, repo
	}
	full := mapString(item, "full_name")
	if full != "" {
		if idx := strings.Index(full, "/"); idx > 0 {
			return full[:idx], full[idx+1:]
		}
	}
	owner = mapString(mapOf(item["owner"]), "login", "username", "name")
	repo = mapString(item, "name", "path")
	return owner, repo
}

func parseHostRepos(platformName string, raw []map[string]any) []HostRepo {
	out := make([]HostRepo, 0, len(raw))
	for _, item := range raw {
		owner, repo := hostRepoOwnerRepo(platformName, item)
		if owner == "" || repo == "" {
			continue
		}
		if !model.IsValidOwnerPath(owner) || !model.IsValidOwnerOrRepo(repo) {
			continue
		}
		priv, hasPriv := mapBool(item, "private")
		if !hasPriv {
			if vis := strings.ToLower(mapString(item, "visibility")); vis != "" {
				priv = vis != "public"
			} else if pub, ok := mapBool(item, "public"); ok {
				priv = !pub
			}
		}
		webURL := firstNonEmptyString(mapString(item, "html_url"), mapString(item, "web_url"))
		out = append(out, HostRepo{
			Owner:         owner,
			Repo:          repo,
			FullName:      owner + "/" + repo,
			DefaultBranch: mapString(item, "default_branch"),
			Description:   mapString(item, "description"),
			Private:       priv,
			WebURL:        strings.TrimRight(webURL, "/"),
		})
	}
	return out
}

func parseHostBranches(raw []map[string]any) []HostBranch {
	out := make([]HostBranch, 0, len(raw))
	for _, item := range raw {
		name := mapString(item, "name")
		if name == "" {
			continue
		}
		def, _ := mapBool(item, "default")
		out = append(out, HostBranch{Name: name, Default: def})
	}
	return out
}

// ListRepos searches repositories visible to the credential. Results are
// limited to a single page of at most hostRepoSearchLimit entries: keyword is
// trimmed and bounded, an empty keyword returns the first page, and a
// non-empty keyword uses the platform search endpoint (or a filtered fallback).
// The bool result reports that more matches may exist beyond the returned page.
func (c *HostClient) ListRepos(ctx context.Context, keyword string) ([]HostRepo, bool, error) {
	keyword = NormalizeRepoSearchQuery(keyword)
	switch c.Platform {
	case model.PlatformGitLab:
		repos, truncated, err := c.listReposPage(ctx, gitLabReposSearchPath(keyword))
		if err == nil {
			return repos, truncated, nil
		}
		if ctx.Err() != nil {
			return nil, false, err
		}
		if c.Logger != nil {
			c.Logger.Warn("GitLab 仓库列表查询回退", c.logAttrs(ctx, []any{
				"event", "platform.list_repos.fallback",
				"from", "membership",
				"to", "minimal",
				"error", ErrorString(err, c.Secret),
			})...)
		}
		// Some GitLab instances/proxies time out on expensive filter combos
		// (membership/simple/per_page). Retry once with the bare endpoint,
		// keeping the search keyword when one was supplied.
		return c.listReposPage(ctx, gitLabReposFallbackPath(keyword))
	case model.PlatformGitHub:
		if keyword == "" {
			return c.listReposPage(ctx, gitHubReposListPath())
		}
		repos, truncated, err := c.listReposPage(ctx, gitHubReposSearchPath(keyword))
		if err == nil {
			return repos, truncated, nil
		}
		if ctx.Err() != nil {
			return nil, false, err
		}
		c.logRepoFallback(ctx, "github", "search", "filtered_list", err)
		return c.listReposFilteredFallback(ctx, gitHubReposFallbackPath(), keyword, hostListPageSize)
	default: // gitea, gogs
		if keyword == "" {
			return c.listReposPage(ctx, giteaReposListPath(hostRepoSearchLimit))
		}
		repos, truncated, err := c.listReposPage(ctx, giteaReposSearchPath(keyword))
		if err == nil {
			return repos, truncated, nil
		}
		if ctx.Err() != nil {
			return nil, false, err
		}
		c.logRepoFallback(ctx, c.Platform, "search", "filtered_list", err)
		return c.listReposFilteredFallback(ctx, giteaReposListPath(hostRepoFallbackPageSize), keyword, hostRepoFallbackPageSize)
	}
}

func (c *HostClient) logRepoFallback(ctx context.Context, platformName, from, to string, err error) {
	if c.Logger == nil {
		return
	}
	c.Logger.Warn("平台仓库搜索回退", c.logAttrs(ctx, []any{
		"event", "platform.list_repos.fallback",
		"platform", platformName,
		"from", from,
		"to", to,
		"error", ErrorString(err, c.Secret),
	})...)
}

// parseRepoListPayload accepts the payload shapes returned by repository list
// and search endpoints: a bare JSON array, GitHub's {"items": [...],
// "total_count": N}, or Gitea/Gogs' {"ok": true, "data": [...]}.
func parseRepoListPayload(data []byte) ([]map[string]any, int, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, 0, fmt.Errorf("解析平台列表响应失败: 空响应")
	}
	if trimmed[0] == '[' {
		var raw []map[string]any
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return nil, 0, fmt.Errorf("解析平台列表响应失败: %w", err)
		}
		return raw, 0, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, 0, fmt.Errorf("解析平台列表响应失败: %w", err)
	}
	if okRaw, ok := obj["ok"]; ok {
		var okVal bool
		if err := json.Unmarshal(okRaw, &okVal); err == nil && !okVal {
			msg := ""
			for _, key := range []string{"message", "error"} {
				if raw, ok := obj[key]; ok && msg == "" {
					_ = json.Unmarshal(raw, &msg)
				}
			}
			if msg == "" {
				msg = "平台返回 ok=false"
			}
			return nil, 0, fmt.Errorf("平台搜索失败: %s", msg)
		}
	}
	for _, key := range []string{"items", "data"} {
		rawMsg, ok := obj[key]
		if !ok {
			continue
		}
		var raw []map[string]any
		if err := json.Unmarshal(rawMsg, &raw); err != nil {
			return nil, 0, fmt.Errorf("解析平台列表响应失败: %w", err)
		}
		total := 0
		for _, totalKey := range []string{"total_count", "total"} {
			if tv, ok := obj[totalKey]; ok {
				if err := json.Unmarshal(tv, &total); err == nil {
					break
				}
			}
		}
		return raw, total, nil
	}
	return nil, 0, fmt.Errorf("解析平台列表响应失败: 未包含仓库列表")
}

// listReposPage performs exactly one platform request and maps the response to
// at most hostRepoSearchLimit repositories.
func (c *HostClient) listReposPage(ctx context.Context, path string) ([]HostRepo, bool, error) {
	data, _, header, err := c.doWithHeaders(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, false, err
	}
	raw, total, err := parseRepoListPayload(data)
	if err != nil {
		return nil, false, err
	}
	repos := parseHostRepos(c.Platform, raw)
	truncated := len(raw) >= hostRepoSearchLimit || total > len(raw)
	if next, present := nextPageHeaderHasNext(header); present && next {
		truncated = true
	}
	if next, present := linkHeaderHasNext(header); present && next {
		truncated = true
	}
	if totalCount, ok := parseTotalCountHeader(header); ok && totalCount > len(raw) {
		truncated = true
	}
	if len(repos) > hostRepoSearchLimit {
		repos = repos[:hostRepoSearchLimit]
		truncated = true
	}
	return repos, truncated, nil
}

// listReposFilteredFallback uses a single unfiltered listing page and matches
// the keyword locally when the platform search endpoint is unavailable. It
// never returns non-matching repositories.
func (c *HostClient) listReposFilteredFallback(ctx context.Context, path, keyword string, pageSize int) ([]HostRepo, bool, error) {
	data, _, _, err := c.doWithHeaders(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, false, err
	}
	raw, total, err := parseRepoListPayload(data)
	if err != nil {
		return nil, false, err
	}
	matches := make([]HostRepo, 0, hostRepoSearchLimit)
	for _, r := range parseHostRepos(c.Platform, raw) {
		if hostRepoMatchesKeyword(r, keyword) {
			matches = append(matches, r)
		}
	}
	truncated := len(matches) >= hostRepoSearchLimit || len(raw) >= pageSize || total > len(raw)
	if len(matches) > hostRepoSearchLimit {
		matches = matches[:hostRepoSearchLimit]
		truncated = true
	}
	return matches, truncated, nil
}

func hostRepoMatchesKeyword(r HostRepo, keyword string) bool {
	q := strings.ToLower(NormalizeRepoSearchQuery(keyword))
	if q == "" {
		return true
	}
	for _, field := range []string{r.FullName, r.Owner, r.Repo, r.Description} {
		if strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	return false
}

// defaultBranch fetches the repository's default branch as a best-effort fallback.
func (c *HostClient) defaultBranch(ctx context.Context, owner, repo string) string {
	path := "/repos/" + c.repoPath(owner, repo)
	if c.Platform == model.PlatformGitLab {
		path = "/projects/" + c.repoPath(owner, repo)
	}
	data, _, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		return ""
	}
	return mapString(obj, "default_branch")
}

// ListBranches lists branches of a repository (bounded pagination).
// The bool result reports that the page cap was reached and the list was truncated.
func (c *HostClient) ListBranches(ctx context.Context, owner, repo string) ([]HostBranch, bool, error) {
	branches, truncated, err := fetchHostPages(ctx, c, c.listPageSize(), func(page int) string {
		return c.branchesListPath(owner, repo, page)
	}, parseHostBranches)
	if err != nil {
		return nil, false, err
	}
	hasDefault := false
	for _, b := range branches {
		if b.Default {
			hasDefault = true
			break
		}
	}
	if !hasDefault && len(branches) > 0 {
		if def := c.defaultBranch(ctx, owner, repo); def != "" {
			for i := range branches {
				if branches[i].Name == def {
					branches[i].Default = true
					break
				}
			}
		}
	}
	return branches, truncated, nil
}

func (c *HostClient) hookBody(hookURL, secret, hookName string, events []string) map[string]any {
	if len(events) == 0 {
		events = []string{"push", "create"}
	}
	switch c.Platform {
	case model.PlatformGitLab:
		return map[string]any{
			"url":                     hookURL,
			"token":                   secret,
			"push_events":             true,
			"tag_push_events":         true,
			"enable_ssl_verification": true,
		}
	case model.PlatformGitHub:
		return map[string]any{
			"name":   "web",
			"active": true,
			"events": events,
			"config": map[string]any{
				"url":          hookURL,
				"content_type": "json",
				"secret":       secret,
				"insecure_ssl": "0",
			},
		}
	default: // gitea, gogs
		return map[string]any{
			"type":   c.Platform,
			"name":   hookName,
			"active": true,
			"events": events,
			"config": map[string]any{
				"url":          hookURL,
				"content_type": "json",
				"secret":       secret,
			},
		}
	}
}

func parseHookID(data []byte) string {
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		return ""
	}
	switch v := obj["id"].(type) {
	case float64:
		return fmt.Sprintf("%.0f", v)
	case string:
		return v
	}
	return ""
}

// CreateHook creates a repository hook and returns its id. hookName is sent as
// the hook name for Gitea/Gogs and ignored by GitLab/GitHub (GitHub keeps the
// fixed "web" name and GitLab has no name field).
func (c *HostClient) CreateHook(ctx context.Context, owner, repo, hookURL, secret, hookName string, events []string) (string, error) {
	data, _, err := c.do(ctx, http.MethodPost, hookPath(c, owner, repo, ""), c.hookBody(hookURL, secret, hookName, events))
	if err != nil {
		return "", err
	}
	return parseHookID(data), nil
}

// UpdateHook updates an existing hook. See CreateHook for hookName handling.
func (c *HostClient) UpdateHook(ctx context.Context, owner, repo, id, hookURL, secret, hookName string, events []string) error {
	method := http.MethodPatch
	if c.Platform == model.PlatformGitLab {
		method = http.MethodPut
	}
	_, status, err := c.do(ctx, method, hookPath(c, owner, repo, id), c.hookBody(hookURL, secret, hookName, events))
	if err != nil && c.Platform == model.PlatformGogs && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) {
		// Older Gogs has no update endpoint: delete and recreate.
		_ = c.DeleteHook(ctx, owner, repo, id)
		_, err2 := c.CreateHook(ctx, owner, repo, hookURL, secret, hookName, events)
		return err2
	}
	return err
}

// DeleteHook deletes a hook; 404 is treated as success.
func (c *HostClient) DeleteHook(ctx context.Context, owner, repo, id string) error {
	_, status, err := c.do(ctx, http.MethodDelete, hookPath(c, owner, repo, id), nil)
	if err != nil && status == http.StatusNotFound {
		return nil
	}
	return err
}

// GetFile fetches a file's raw content at ref from the repository.
func (c *HostClient) GetFile(ctx context.Context, owner, repo, ref, filePath string) ([]byte, error) {
	return c.getFile(ctx, owner, repo, ref, filePath, false)
}

// GetFileQuiet is like GetFile but suppresses warning logs for expected 404
// responses when probing optional file candidates.
func (c *HostClient) GetFileQuiet(ctx context.Context, owner, repo, ref, filePath string) ([]byte, error) {
	return c.getFile(ctx, owner, repo, ref, filePath, true)
}

func (c *HostClient) getFile(ctx context.Context, owner, repo, ref, filePath string, quietNotFound bool) ([]byte, error) {
	filePath = strings.TrimPrefix(filePath, "/")
	switch c.Platform {
	case model.PlatformGogs:
		p := "/repos/" + c.repoPath(owner, repo) + "/raw/" + escapePathSegments(filePath) + "?ref=" + url.QueryEscape(ref)
		data, _, err := c.doWithOptions(ctx, http.MethodGet, p, nil, quietNotFound)
		return data, err
	case model.PlatformGitLab:
		p := "/projects/" + c.repoPath(owner, repo) + "/repository/files/" + url.PathEscape(filePath) + "/raw?ref=" + url.QueryEscape(ref)
		data, _, err := c.doWithOptions(ctx, http.MethodGet, p, nil, quietNotFound)
		return data, err
	default: // gitea, github: JSON contents API
		p := "/repos/" + c.repoPath(owner, repo) + "/contents/" + escapePathSegments(filePath) + "?ref=" + url.QueryEscape(ref)
		data, _, err := c.doWithOptions(ctx, http.MethodGet, p, nil, quietNotFound)
		if err != nil {
			return nil, err
		}
		var obj struct {
			Content  string `json:"content"`
			Encoding string `json:"encoding"`
		}
		if err := json.Unmarshal(data, &obj); err != nil {
			return nil, fmt.Errorf("解析文件内容失败: %w", err)
		}
		if obj.Encoding == "base64" || obj.Encoding == "" {
			clean := strings.ReplaceAll(obj.Content, "\n", "")
			clean = strings.ReplaceAll(clean, "\r", "")
			decoded, err := base64.StdEncoding.DecodeString(clean)
			if err != nil {
				return nil, fmt.Errorf("解码文件内容失败: %w", err)
			}
			return decoded, nil
		}
		return nil, fmt.Errorf("%w (encoding=%s)", ErrFileContentUnavailable, obj.Encoding)
	}
}

func escapePathSegments(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// NormalizeHookURL removes query/fragment and trailing slashes for hook matching.
func NormalizeHookURL(u string) string {
	u = strings.TrimSpace(u)
	if parsed, err := url.Parse(u); err == nil && parsed.Host != "" {
		parsed.RawQuery = ""
		parsed.Fragment = ""
		parsed.Path = strings.TrimRight(parsed.Path, "/")
		return parsed.String()
	}
	return strings.TrimRight(u, "/")
}
