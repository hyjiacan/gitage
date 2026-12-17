package platform

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gitage/internal/model"
)

// HostHook is a platform webhook listing entry.
type HostHook struct {
	ID  string
	URL string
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
}

// NewHostClient creates a HostClient with a bounded HTTP timeout.
func NewHostClient(platformName, baseURL, authType, username, secret string) *HostClient {
	return &HostClient{
		Platform: platformName,
		BaseURL:  strings.TrimRight(baseURL, "/"),
		AuthType: authType,
		Username: username,
		Secret:   secret,
		HTTP:     &http.Client{Timeout: 20 * time.Second},
	}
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

// StatusCode returns the HTTP status carried by a host error (0 if unknown).
func StatusCode(err error) int {
	if he, ok := err.(*hostError); ok {
		return he.status
	}
	return 0
}

func (c *HostClient) do(ctx context.Context, method, path string, body any) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.apiBase()+path, reader)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c.authHeaders(req)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("请求平台失败: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return data, resp.StatusCode, nil
	}
	msg := strings.TrimSpace(string(data))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	msg = RedactString(msg, c.Secret)
	return data, resp.StatusCode, &hostError{status: resp.StatusCode, body: msg}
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

func (c *HostClient) hookBody(hookURL, secret string, events []string) map[string]any {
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

// CreateHook creates a repository hook and returns its id.
func (c *HostClient) CreateHook(ctx context.Context, owner, repo, hookURL, secret string, events []string) (string, error) {
	data, _, err := c.do(ctx, http.MethodPost, hookPath(c, owner, repo, ""), c.hookBody(hookURL, secret, events))
	if err != nil {
		return "", err
	}
	return parseHookID(data), nil
}

// UpdateHook updates an existing hook.
func (c *HostClient) UpdateHook(ctx context.Context, owner, repo, id, hookURL, secret string, events []string) error {
	method := http.MethodPatch
	if c.Platform == model.PlatformGitLab {
		method = http.MethodPut
	}
	_, status, err := c.do(ctx, method, hookPath(c, owner, repo, id), c.hookBody(hookURL, secret, events))
	if err != nil && c.Platform == model.PlatformGogs && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) {
		// Older Gogs has no update endpoint: delete and recreate.
		_ = c.DeleteHook(ctx, owner, repo, id)
		_, err2 := c.CreateHook(ctx, owner, repo, hookURL, secret, events)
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
	filePath = strings.TrimPrefix(filePath, "/")
	switch c.Platform {
	case model.PlatformGogs:
		p := "/repos/" + c.repoPath(owner, repo) + "/raw/" + escapePathSegments(filePath) + "?ref=" + url.QueryEscape(ref)
		data, _, err := c.do(ctx, http.MethodGet, p, nil)
		return data, err
	case model.PlatformGitLab:
		p := "/projects/" + c.repoPath(owner, repo) + "/repository/files/" + url.PathEscape(filePath) + "/raw?ref=" + url.QueryEscape(ref)
		data, _, err := c.do(ctx, http.MethodGet, p, nil)
		return data, err
	default: // gitea, github: JSON contents API
		p := "/repos/" + c.repoPath(owner, repo) + "/contents/" + escapePathSegments(filePath) + "?ref=" + url.QueryEscape(ref)
		data, _, err := c.do(ctx, http.MethodGet, p, nil)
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
		return []byte(obj.Content), nil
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
