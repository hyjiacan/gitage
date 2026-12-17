package handler

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/service"
	"gitage/internal/store"
)

type testApp struct {
	t       *testing.T
	cfg     *platform.Config
	st      *store.Store
	box     *platform.SecretBox
	auth    *service.AuthService
	ps      *service.PlatformService
	content *service.ContentService
	deploy  *service.DeployService
	handler *Handler
	ts      *httptest.Server
	admin   *model.User
	client  *http.Client
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	dir := t.TempDir()
	cfg := platform.DefaultConfig()
	cfg.ConfigDir = dir
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = 1997
	cfg.Server.PublicURL = "http://placeholder.local"
	cfg.Paths.ProjectRoot = filepath.Join(dir, "projects")
	cfg.Paths.CheckoutRoot = filepath.Join(dir, "repos")
	cfg.Paths.LogDir = filepath.Join(dir, "logs")
	cfg.Paths.DataDir = filepath.Join(dir, "data")
	cfg.Database.Path = filepath.Join(dir, "data", "gitage.db")
	cfg.Security.MasterKey = "handler-test-master-key"
	falseVal := false
	cfg.Security.CookieSecure = &falseVal
	cfg.FileInfo.Mode = model.FileInfoLazy
	if err := cfg.NormalizeAndValidate(); err != nil {
		t.Fatal(err)
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	box, _ := platform.NewSecretBox(cfg.Security.MasterKey)
	log := platform.NopLogger()
	git := &platform.GitRunner{Timeout: 2 * time.Minute}
	cache := store.NewCache(512)
	locks := service.NewPublishLocks()
	auth := service.NewAuthService(st, cfg, box, log)
	ps := service.NewPlatformService(st, cfg, box, log)
	content := service.NewContentService(st, cfg, log, locks, cache, git)
	deploy := service.NewDeployService(st, cfg, box, log, git, content, ps, locks)
	webhook := service.NewWebhookService(st, ps, cfg, log)
	webhook.Deploy = deploy
	webhook.Content = content
	adminSvc := service.NewAdminService(st, auth, cfg, content, deploy, box, log, "test")
	webFS := fstest.MapFS{
		"index.html":     {Data: []byte("<!doctype html><html><body>PUBLIC-ENTRY</body></html>")},
		"admin.html":     {Data: []byte("<!doctype html><html><body>ADMIN-ENTRY</body></html>")},
		"assets/app.js":  {Data: []byte("console.log('app')")},
		"assets/app.css": {Data: []byte("body{color:#111}")},
	}
	h := New(cfg, st, auth, ps, content, deploy, adminSvc, webhook, log, webFS, "test")
	router := h.Router()
	ts := httptest.NewServer(router)
	cfg.Server.PublicURL = ts.URL
	jar, _ := cookiejar.New(nil)
	app := &testApp{
		t: t, cfg: cfg, st: st, box: box, auth: auth, ps: ps, content: content, deploy: deploy,
		handler: h, ts: ts,
		client: &http.Client{Jar: jar, Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }},
	}
	admin, err := auth.CreateAdmin("admin", "admin12345", "管理员", "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	app.admin = admin
	t.Cleanup(func() {
		ts.Close()
		_ = st.Close()
	})
	return app
}

type reqOpts struct {
	method      string
	path        string
	body        any
	rawBody     []byte
	headers     map[string]string
	noCSRF      bool
	noOrigin    bool
	origin      string
	client      *http.Client
	cookie      string
	contentType string
}

type testResp struct {
	Status int
	Header http.Header
	Body   []byte
}

func (r testResp) String() string { return string(r.Body) }

func (r testResp) JSON(t *testing.T) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(r.Body, &out); err != nil {
		t.Fatalf("response not JSON: %v body=%s", err, r.Body)
	}
	return out
}

func (a *testApp) do(opts reqOpts) testResp {
	a.t.Helper()
	method := opts.method
	if method == "" {
		method = http.MethodGet
	}
	var reader io.Reader
	if opts.rawBody != nil {
		reader = bytes.NewReader(opts.rawBody)
	} else if opts.body != nil {
		switch v := opts.body.(type) {
		case string:
			reader = strings.NewReader(v)
		default:
			b, _ := json.Marshal(v)
			reader = bytes.NewReader(b)
		}
	}
	req, err := http.NewRequest(method, a.ts.URL+opts.path, reader)
	if err != nil {
		a.t.Fatalf("new request: %v", err)
	}
	if opts.body != nil || opts.rawBody != nil {
		ct := "application/json"
		if opts.contentType != "" {
			ct = opts.contentType
		}
		req.Header.Set("Content-Type", ct)
	}
	if method != http.MethodGet && method != http.MethodHead && strings.HasPrefix(opts.path, "/api/") && !opts.noCSRF {
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		if !opts.noOrigin {
			origin := opts.origin
			if origin == "" {
				origin = a.ts.URL
			}
			req.Header.Set("Origin", origin)
		}
	}
	for k, v := range opts.headers {
		req.Header.Set(k, v)
	}
	if opts.cookie != "" {
		req.Header.Set("Cookie", opts.cookie)
	}
	client := opts.client
	if client == nil {
		client = a.client
	}
	resp, err := client.Do(req)
	if err != nil {
		a.t.Fatalf("request %s %s failed: %v", method, opts.path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return testResp{Status: resp.StatusCode, Header: resp.Header.Clone(), Body: data}
}

func (a *testApp) login(username, password string) testResp {
	return a.do(reqOpts{method: "POST", path: "/api/v1/auth/login", body: map[string]any{"username": username, "password": password}})
}

func (a *testApp) newJarClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
}

func loginWith(t *testing.T, client *http.Client, baseURL, username, password string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"username": username, "password": password})
	req, _ := http.NewRequest("POST", baseURL+"/api/v1/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Origin", baseURL)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("login request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("login failed: %d %s", resp.StatusCode, b)
	}
}

func TestRoutingSPAAndSecurityHeaders(t *testing.T) {
	app := newTestApp(t)
	// healthz
	r := app.do(reqOpts{path: "/healthz"})
	if r.Status != 200 || !strings.Contains(r.String(), `"status":"ok"`) {
		t.Fatalf("healthz: %d %s", r.Status, r.Body)
	}
	if r.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("nosniff missing")
	}
	// API unknown -> JSON 404.
	r = app.do(reqOpts{path: "/api/v1/does-not-exist"})
	if r.Status != 404 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("api 404: %d %s %s", r.Status, r.Header.Get("Content-Type"), r.Body)
	}
	if env := r.JSON(t); env["error"].(map[string]any)["code"] != "NOT_FOUND" {
		t.Errorf("api 404 envelope: %s", r.Body)
	}
	// Legacy /api/tokens retired -> JSON 404.
	r = app.do(reqOpts{path: "/api/tokens/"})
	if r.Status != 404 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("legacy tokens: %d %s", r.Status, r.Header.Get("Content-Type"))
	}
	r = app.do(reqOpts{method: "POST", path: "/api/tokens/", body: map[string]any{}})
	if r.Status != 404 {
		t.Fatalf("legacy tokens POST: %d", r.Status)
	}
	// SPA public entry + headers.
	r = app.do(reqOpts{path: "/"})
	if r.Status != 200 || !strings.Contains(r.String(), "PUBLIC-ENTRY") {
		t.Fatalf("index: %d %s", r.Status, r.Body)
	}
	csp := r.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") || !strings.Contains(csp, "script-src 'self'") {
		t.Errorf("CSP wrong: %s", csp)
	}
	if r.Header.Get("Referrer-Policy") != "same-origin" || r.Header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("headers missing: %v", r.Header)
	}
	if len(r.Header.Values("Set-Cookie")) != 0 {
		t.Error("unexpected Set-Cookie on public page")
	}
	// Known public /about -> index directly (not a legacy /projects path).
	r = app.do(reqOpts{path: "/about"})
	if r.Status != 200 || !strings.Contains(r.String(), "PUBLIC-ENTRY") {
		t.Fatalf("about: %d loc=%q", r.Status, r.Header.Get("Location"))
	}
	// Admin entry.
	r = app.do(reqOpts{path: "/manage/"})
	if r.Status != 200 || !strings.Contains(r.String(), "ADMIN-ENTRY") {
		t.Fatalf("manage: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/manage/system/users"})
	if r.Status != 200 || !strings.Contains(r.String(), "ADMIN-ENTRY") {
		t.Fatalf("manage deep: %d", r.Status)
	}
	// Trailing slash 301 preserving query.
	r = app.do(reqOpts{path: "/projects?user=a"})
	if r.Status != 301 || r.Header.Get("Location") != "/projects/?user=a" {
		t.Fatalf("projects 301: %d loc=%q", r.Status, r.Header.Get("Location"))
	}
	r = app.do(reqOpts{path: "/projects/alice"})
	if r.Status != 301 || r.Header.Get("Location") != "/projects/alice/" {
		t.Fatalf("user 301: %d loc=%q", r.Status, r.Header.Get("Location"))
	}
	r = app.do(reqOpts{path: "/manage"})
	if r.Status != 200 || !strings.Contains(r.String(), "ADMIN-ENTRY") {
		t.Fatalf("manage direct: %d loc=%q", r.Status, r.Header.Get("Location"))
	}
	r = app.do(reqOpts{path: "/projects/alice/docs/master/guide.md"})
	if r.Status != 200 || !strings.Contains(r.String(), "PUBLIC-ENTRY") {
		t.Fatalf("file page should not 301: %d loc=%q", r.Status, r.Header.Get("Location"))
	}
	// Unknown path -> SPA fallback (public entry).
	r = app.do(reqOpts{path: "/unknown"})
	if r.Status != 200 || !strings.Contains(r.String(), "PUBLIC-ENTRY") {
		t.Fatalf("spa fallback: %d", r.Status)
	}
	r = app.do(reqOpts{path: "/unknown/"})
	if r.Status != 200 || !strings.Contains(r.String(), "PUBLIC-ENTRY") {
		t.Fatalf("spa fallback slash: %d", r.Status)
	}
	// Assets.
	r = app.do(reqOpts{path: "/assets/app.js"})
	if r.Status != 200 || !strings.Contains(r.Header.Get("Cache-Control"), "immutable") || !strings.Contains(r.String(), "console.log") {
		t.Fatalf("asset js: %d %v", r.Status, r.Header)
	}
	r = app.do(reqOpts{path: "/assets/missing.js"})
	if r.Status != 404 {
		t.Fatalf("missing asset: %d", r.Status)
	}
	// Hook method not allowed.
	r = app.do(reqOpts{path: "/hook/"})
	if r.Status != 405 || !strings.Contains(r.String(), "FAIL") {
		t.Fatalf("hook GET: %d %s", r.Status, r.Body)
	}
	// Raw nonexistent -> 404 text.
	r = app.do(reqOpts{path: "/raw/o/r/master/index.md"})
	if r.Status != 404 {
		t.Fatalf("raw missing: %d %s", r.Status, r.Body)
	}
	// /raw missing trailing slash path root also matched.
	r = app.do(reqOpts{path: "/raw/o/r/master"})
	if r.Status != 404 {
		t.Fatalf("raw root missing: %d", r.Status)
	}
}

func TestAuthCSRFAndRoles(t *testing.T) {
	app := newTestApp(t)
	// Delete admin to test no-admin state.
	if err := app.st.DeleteUser(app.admin.ID); err != nil {
		t.Fatal(err)
	}
	r := app.do(reqOpts{method: "POST", path: "/api/v1/auth/login", body: map[string]any{"username": "admin", "password": "admin12345"}})
	if r.Status != 503 {
		t.Fatalf("no admin login should 503: %d %s", r.Status, r.Body)
	}
	if code := r.JSON(t)["error"].(map[string]any)["code"]; code != "SERVICE_UNAVAILABLE" {
		t.Errorf("code = %v", code)
	}
	r = app.do(reqOpts{path: "/api/v1/auth/providers"})
	if r.Status != 200 || !strings.Contains(r.String(), `"initialized":false`) {
		t.Fatalf("providers uninitialized: %d %s", r.Status, r.Body)
	}
	// Recreate admin.
	admin, err := app.auth.CreateAdmin("admin", "admin12345", "管理员", "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	app.admin = admin

	// CSRF: missing header.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/auth/login", body: map[string]any{"username": "admin", "password": "admin12345"}, noCSRF: true})
	if r.Status != 403 {
		t.Fatalf("missing CSRF header should 403: %d %s", r.Status, r.Body)
	}
	// CSRF: missing Origin/Referer.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/auth/login", body: map[string]any{"username": "admin", "password": "admin12345"}, noOrigin: true})
	if r.Status != 403 {
		t.Fatalf("missing origin should 403: %d", r.Status)
	}
	// CSRF: wrong origin.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/auth/login", body: map[string]any{"username": "admin", "password": "admin12345"}, origin: "http://evil.example"})
	if r.Status != 403 {
		t.Fatalf("wrong origin should 403: %d", r.Status)
	}
	// CSRF: Referer accepted when Origin absent.
	req, _ := http.NewRequest("POST", app.ts.URL+"/api/v1/auth/login", strings.NewReader(`{"username":"admin","password":"bad"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Referer", app.ts.URL+"/manage/login")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("referer CSRF should pass and reach auth (401): %d", resp.StatusCode)
	}
	// Unknown field rejected.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/auth/login", body: map[string]any{"username": "admin", "password": "admin12345", "extra": 1}})
	if r.Status != 400 {
		t.Fatalf("unknown field should 400: %d %s", r.Status, r.Body)
	}
	// Successful login sets cookie attributes.
	r = app.login("admin", "admin12345")
	if r.Status != 200 {
		t.Fatalf("login failed: %d %s", r.Status, r.Body)
	}
	cookies := r.Header.Values("Set-Cookie")
	if len(cookies) == 0 || !strings.Contains(cookies[0], "gitage_session=") || !strings.Contains(cookies[0], "HttpOnly") || !strings.Contains(cookies[0], "SameSite=Lax") || !strings.Contains(cookies[0], "Path=/") {
		t.Fatalf("cookie attributes wrong: %v", cookies)
	}
	if strings.Contains(cookies[0], "Secure") {
		t.Errorf("cookie should not be Secure when cookie_secure=false: %s", cookies[0])
	}
	// Auth/me works with cookie jar client (login via app.client uses shared jar).
	adminClient := app.client
	// Fresh client without cookie -> 401.
	anon := app.newJarClient()
	r = app.do(reqOpts{path: "/api/v1/auth/me", client: anon})
	if r.Status != 401 || r.JSON(t)["error"].(map[string]any)["code"] != "UNAUTHORIZED" {
		t.Fatalf("anon me: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/me/profile", client: anon})
	if r.Status != 401 {
		t.Fatalf("anon me/profile: %d", r.Status)
	}
	r = app.do(reqOpts{path: "/api/v1/auth/me", client: adminClient})
	if r.Status != 200 || !strings.Contains(r.String(), `"role":"admin"`) {
		t.Fatalf("me admin: %d %s", r.Status, r.Body)
	}
	// Create normal user via admin API.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/admin/users", body: map[string]any{"username": "normal", "password": "password1", "displayName": "Normal", "role": "user"}})
	if r.Status != 201 {
		t.Fatalf("create user: %d %s", r.Status, r.Body)
	}
	// Normal user login.
	userClient := app.newJarClient()
	loginWith(t, userClient, app.ts.URL, "normal", "password1")
	// Normal user hitting admin endpoint -> 403.
	r = app.do(reqOpts{path: "/api/v1/admin/users", client: userClient})
	if r.Status != 403 || r.JSON(t)["error"].(map[string]any)["code"] != "FORBIDDEN" {
		t.Fatalf("normal user admin: %d %s", r.Status, r.Body)
	}
	// Normal user /me works.
	r = app.do(reqOpts{path: "/api/v1/me/credentials", client: userClient})
	if r.Status != 200 {
		t.Fatalf("normal user me: %d %s", r.Status, r.Body)
	}
	// Normal user cannot create users via admin route.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/admin/users", body: map[string]any{"username": "x2", "password": "password1"}, client: userClient})
	if r.Status != 403 {
		t.Fatalf("normal user create user: %d", r.Status)
	}
	// Logout requires CSRF and clears session.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/auth/logout", client: userClient, noCSRF: true})
	if r.Status != 403 {
		t.Fatalf("logout without CSRF should 403: %d", r.Status)
	}
	r = app.do(reqOpts{method: "POST", path: "/api/v1/auth/logout", client: userClient})
	if r.Status != 204 {
		t.Fatalf("logout: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/auth/me", client: userClient})
	if r.Status != 401 {
		t.Fatalf("me after logout: %d", r.Status)
	}
	// Anonymous logout is idempotent 204.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/auth/logout", client: anon})
	if r.Status != 204 {
		t.Fatalf("anon logout: %d", r.Status)
	}
	// Audit logs contain login/logout/create actions.
	logs, total, _ := app.st.ListAuditLogs(store.AuditFilter{Page: 1, PageSize: 100})
	if total < 3 {
		t.Fatalf("expected audit logs, got %d", total)
	}
	actions := map[string]bool{}
	for _, l := range logs {
		actions[l.Action] = true
	}
	if !actions["auth.login"] || !actions["auth.logout"] || !actions["user.create"] {
		t.Errorf("audit actions missing: %+v", actions)
	}
}

type fakePlatform struct {
	mu         sync.Mutex
	server     *httptest.Server
	hookID     string
	hookURL    string
	hookSec    string
	creates    int
	deletes    int
	updates    int
	lastEvents []any
}

func newFakePlatform(t *testing.T) *fakePlatform {
	fp := &fakePlatform{}
	fp.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fp.mu.Lock()
		defer fp.mu.Unlock()
		switch {
		case r.URL.Path == "/api/v1/user":
			if r.Header.Get("Authorization") != "token pat-123456" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "hookuser"})
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/hooks"):
			if fp.hookURL == "" {
				_ = json.NewEncoder(w).Encode([]any{})
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 42, "config": map[string]any{"url": fp.hookURL}}})
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/hooks"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			cfgMap := body["config"].(map[string]any)
			fp.hookID = "42"
			fp.hookURL = cfgMap["url"].(string)
			fp.hookSec = cfgMap["secret"].(string)
			fp.creates++
			fp.lastEvents = body["events"].([]any)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 42})
		case r.Method == "PATCH" && strings.HasSuffix(r.URL.Path, "/hooks/42"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			cfgMap := body["config"].(map[string]any)
			fp.hookURL = cfgMap["url"].(string)
			fp.hookSec = cfgMap["secret"].(string)
			fp.updates++
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 42})
		case r.Method == "DELETE" && strings.HasSuffix(r.URL.Path, "/hooks/42"):
			fp.hookURL = ""
			fp.deletes++
			w.WriteHeader(204)
		case r.URL.Path == "/api/v1/repos/o/r/contents/gitage.config.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(`{"type":"markdown","path":"docs"}`))})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(fp.server.Close)
	return fp
}

func TestCredentialsBindingsHooksAPI(t *testing.T) {
	app := newTestApp(t)
	fp := newFakePlatform(t)
	// login admin via app.client jar
	r := app.login("admin", "admin12345")
	if r.Status != 200 {
		t.Fatalf("login: %d %s", r.Status, r.Body)
	}
	// Create credential.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/me/credentials", body: map[string]any{
		"platform": "gitea", "baseUrl": fp.server.URL, "authType": "token", "name": "fake", "secret": "pat-123456",
	}})
	if r.Status != 201 {
		t.Fatalf("create credential: %d %s", r.Status, r.Body)
	}
	cred := r.JSON(t)
	credID := cred["id"].(string)
	if !strings.HasPrefix(cred["secretMasked"].(string), "••••") || cred["secretMasked"].(string) == "pat-123456" {
		t.Errorf("credential not masked: %v", cred)
	}
	if _, leaked := cred["secret"]; leaked {
		t.Error("plaintext secret returned")
	}
	// DB encrypted.
	stored, _ := app.st.GetCredential(credID)
	if !strings.HasPrefix(stored.SecretEnc, "v1:") {
		t.Errorf("not encrypted: %s", stored.SecretEnc)
	}
	// List & test.
	r = app.do(reqOpts{path: "/api/v1/me/credentials"})
	if r.Status != 200 || !strings.Contains(r.String(), `"total":1`) {
		t.Fatalf("list credentials: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{method: "POST", path: "/api/v1/me/credentials/" + credID + "/test"})
	if r.Status != 200 || !strings.Contains(r.String(), `"ok":true`) || !strings.Contains(r.String(), `"username":"hookuser"`) {
		t.Fatalf("test credential: %d %s", r.Status, r.Body)
	}
	// Update credential (name only).
	r = app.do(reqOpts{method: "PUT", path: "/api/v1/me/credentials/" + credID, body: map[string]any{"name": "fake2"}})
	if r.Status != 200 || !strings.Contains(r.String(), `"name":"fake2"`) {
		t.Fatalf("update credential: %d %s", r.Status, r.Body)
	}
	// Create binding with registerHook.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/me/repositories", body: map[string]any{
		"credentialId": credID, "owner": "o", "repo": "r", "branch": "master", "registerHook": true,
	}})
	if r.Status != 201 {
		t.Fatalf("create binding: %d %s", r.Status, r.Body)
	}
	bind := r.JSON(t)
	bindID := bind["id"].(string)
	secret := bind["webhookSecret"].(string)
	if secret == "" || bind["webhookId"] != "42" || bind["hookUrl"] != app.ts.URL+"/hook/" || bind["owner"] != "o" || bind["branchKey"] != "master" {
		t.Fatalf("binding hook result wrong: %v", bind)
	}
	fp.mu.Lock()
	if fp.creates != 1 || fp.hookURL != app.ts.URL+"/hook/" || fp.hookSec != secret {
		t.Errorf("platform hook state: creates=%d url=%q secMatch=%v", fp.creates, fp.hookURL, fp.hookSec == secret)
	}
	fp.mu.Unlock()
	// Register hook again -> idempotent update, same secret.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/me/repositories/" + bindID + "/hook"})
	if r.Status != 200 {
		t.Fatalf("re-register hook: %d %s", r.Status, r.Body)
	}
	if r.JSON(t)["webhookSecret"].(string) != secret {
		t.Error("secret changed on idempotent register")
	}
	fp.mu.Lock()
	if fp.creates != 1 || fp.updates != 1 {
		t.Errorf("expected 1 create + 1 update, got creates=%d updates=%d", fp.creates, fp.updates)
	}
	fp.mu.Unlock()
	// Config read-only view.
	r = app.do(reqOpts{path: "/api/v1/me/repositories/" + bindID + "/config"})
	if r.Status != 200 || !strings.Contains(r.String(), `"source":"platform"`) {
		t.Fatalf("binding config: %d %s", r.Status, r.Body)
	}
	// Manual deploy creates task.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/me/repositories/" + bindID + "/deploy"})
	if r.Status != 202 || !strings.Contains(r.String(), `"event":"manual"`) {
		t.Fatalf("manual deploy: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/me/deploy-tasks"})
	if r.Status != 200 || !strings.Contains(r.String(), `"total":1`) {
		t.Fatalf("tasks list: %d %s", r.Status, r.Body)
	}
	// Other user cannot see admin's credential/binding/tasks.
	otherClient := app.newJarClient()
	r = app.do(reqOpts{method: "POST", path: "/api/v1/admin/users", body: map[string]any{"username": "other", "password": "password1"}, client: app.client})
	if r.Status != 201 {
		t.Fatalf("create other: %d %s", r.Status, r.Body)
	}
	loginWith(t, otherClient, app.ts.URL, "other", "password1")
	r = app.do(reqOpts{path: "/api/v1/me/credentials", client: otherClient})
	if r.Status != 200 || !strings.Contains(r.String(), `"items":[]`) {
		t.Fatalf("other credentials should be empty: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/me/repositories/" + bindID + "/config", client: otherClient})
	if r.Status != 403 {
		t.Fatalf("other binding config should 403: %d", r.Status)
	}
	r = app.do(reqOpts{method: "POST", path: "/api/v1/me/credentials/" + credID + "/test", client: otherClient})
	if r.Status != 403 {
		t.Fatalf("other test credential should 403: %d", r.Status)
	}
	// Delete hook.
	r = app.do(reqOpts{method: "DELETE", path: "/api/v1/me/repositories/" + bindID + "/hook"})
	if r.Status != 200 || r.JSON(t)["webhookId"].(string) != "" {
		t.Fatalf("delete hook: %d %s", r.Status, r.Body)
	}
	fp.mu.Lock()
	if fp.deletes != 1 {
		t.Errorf("expected delete hook call, got %d", fp.deletes)
	}
	fp.mu.Unlock()
	// Delete binding with deleteHook (hook already removed; no error).
	r = app.do(reqOpts{method: "DELETE", path: "/api/v1/me/repositories/" + bindID + "?deleteHook=true"})
	if r.Status != 204 {
		t.Fatalf("delete binding: %d %s", r.Status, r.Body)
	}
	// Deleting credential in other user context fails 404 (not owned, invisible).
	r = app.do(reqOpts{method: "DELETE", path: "/api/v1/me/credentials/" + credID, client: otherClient})
	if r.Status != 403 && r.Status != 404 {
		t.Fatalf("other delete credential: %d", r.Status)
	}
	// Owner can delete credential now unbound.
	r = app.do(reqOpts{method: "DELETE", path: "/api/v1/me/credentials/" + credID})
	if r.Status != 204 {
		t.Fatalf("delete credential: %d %s", r.Status, r.Body)
	}
}

func gitRunT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Test Author",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test Author",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestWebhookDeployAndRawEndToEnd(t *testing.T) {
	// Local git repo mirror served via file:// URL.
	base := t.TempDir()
	bare := filepath.Join(base, "o", "r.git")
	_ = os.MkdirAll(bare, 0o755)
	gitRunT(t, bare, "init", "--bare")
	work := filepath.Join(t.TempDir(), "work")
	_ = os.MkdirAll(work, 0o755)
	gitRunT(t, work, "init", "-b", "master")
	gitRunT(t, work, "config", "user.name", "Test Author")
	gitRunT(t, work, "config", "user.email", "test@example.com")
	gitRunT(t, work, "remote", "add", "origin", bare)
	write := func(rel, content string) {
		p := filepath.Join(work, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("gitage.config.json", `{"type":"markdown","path":"docs","ignore":["*.tmp"]}`)
	write("readme.md", "# Root Readme")
	write("docs/index.md", "# Hello\n\nWelcome to **docs**.")
	write("docs/sub/page.md", "# Sub Page")
	write("docs/page.html", "<html><body><script>alert(1)</script></body></html>")
	write("docs/img.png", "\x89PNG\r\n\x1a\nfakeimage")
	write("docs/ignored.tmp", "tmp")
	gitRunT(t, work, "add", "-A")
	gitRunT(t, work, "commit", "-m", "initial doc")
	gitRunT(t, work, "push", "origin", "master")
	baseSlash := filepath.ToSlash(base)
	baseURL := "file:///" + baseSlash
	if strings.HasPrefix(baseSlash, "/") {
		baseURL = "file://" + baseSlash
	}

	app := newTestApp(t)
	if r := app.login("admin", "admin12345"); r.Status != 200 {
		t.Fatalf("login: %d", r.Status)
	}
	// Create credential + binding through API.
	r := app.do(reqOpts{method: "POST", path: "/api/v1/me/credentials", body: map[string]any{
		"platform": "gitea", "baseUrl": baseURL, "authType": "token", "name": "local-repo", "secret": "clone-secret-value",
	}})
	if r.Status != 201 {
		t.Fatalf("create cred: %d %s", r.Status, r.Body)
	}
	credID := r.JSON(t)["id"].(string)
	r = app.do(reqOpts{method: "POST", path: "/api/v1/me/repositories", body: map[string]any{
		"credentialId": credID, "owner": "o", "repo": "r", "branch": "master",
	}})
	if r.Status != 201 {
		t.Fatalf("create binding: %d %s", r.Status, r.Body)
	}
	bindID := r.JSON(t)["id"].(string)
	binding, _ := app.st.GetBinding(bindID)
	secret, err := app.ps.BindingSecret(binding)
	if err != nil || secret == "" {
		t.Fatalf("binding secret: %v", err)
	}

	// Send signed Gitea webhook.
	payload := map[string]any{
		"ref": "refs/heads/master", "before": "0000000", "after": "1111111",
		"commits":     []any{map[string]any{"id": "1111111", "message": "initial doc"}},
		"head_commit": map[string]any{"id": "1111111", "message": "initial doc", "author": map[string]any{"name": "Dev"}},
		"repository": map[string]any{
			"name": "r", "full_name": "o/r", "description": "E2E repo", "html_url": "https://git.local/o/r",
			"updated_at": "2026-12-17T08:00:00Z", "owner": map[string]any{"login": "o"},
		},
		"pusher": map[string]any{"login": "dev", "username": "dev"},
	}
	body, _ := json.Marshal(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))
	r = app.do(reqOpts{method: "POST", path: "/hook/", rawBody: body, noCSRF: true, headers: map[string]string{
		"X-Gitea-Event": "push", "X-Gitea-Delivery": "e2e-1", "X-Gitea-Signature": sig,
	}})
	if r.Status != 200 || !strings.Contains(r.String(), `"code":"OK"`) {
		t.Fatalf("webhook: %d %s", r.Status, r.Body)
	}
	// Wrong signature does not enqueue.
	badBody := bytes.Replace(body, []byte(`"dev"`), []byte(`"hacker"`), 1)
	r = app.do(reqOpts{method: "POST", path: "/hook/", rawBody: badBody, noCSRF: true, headers: map[string]string{
		"X-Gitea-Event": "push", "X-Gitea-Delivery": "e2e-bad", "X-Gitea-Signature": sig,
	}})
	if r.Status != 401 {
		t.Fatalf("bad signature: %d %s", r.Status, r.Body)
	}
	_, total, _ := app.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	if total != 1 {
		t.Fatalf("expected 1 task, got %d", total)
	}

	// Run worker to process queue.
	app.deploy.Start()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.deploy.Stop(ctx)
	}()
	var task *model.DeployTask
	tasks, _, _ := app.st.ListDeployTasks(store.TaskFilter{Page: 1, PageSize: 10})
	if len(tasks) == 0 {
		t.Fatal("no task")
	}
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := app.st.GetDeployTask(tasks[0].ID)
		if cur != nil && (cur.Status == model.TaskSuccess || cur.Status == model.TaskFailed) {
			task = cur
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if task == nil || task.Status != model.TaskSuccess {
		t.Fatalf("deploy did not succeed: %+v", task)
	}

	// Raw file: exact bytes, ETag, charset, nosniff.
	r = app.do(reqOpts{path: "/raw/o/r/master/index.md"})
	if r.Status != 200 || r.String() != "# Hello\n\nWelcome to **docs**." {
		t.Fatalf("raw file: %d %q", r.Status, r.String())
	}
	if !strings.Contains(r.Header.Get("Content-Type"), "text/markdown") || !strings.Contains(r.Header.Get("Content-Type"), "charset=utf-8") {
		t.Errorf("raw content type: %s", r.Header.Get("Content-Type"))
	}
	if r.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("raw nosniff missing")
	}
	etag := r.Header.Get("ETag")
	if etag == "" {
		t.Error("etag missing")
	}
	// Conditional GET -> 304.
	r = app.do(reqOpts{path: "/raw/o/r/master/index.md", headers: map[string]string{"If-None-Match": etag}})
	if r.Status != 304 {
		t.Errorf("conditional get: %d", r.Status)
	}
	// Range -> 206.
	r = app.do(reqOpts{path: "/raw/o/r/master/index.md", headers: map[string]string{"Range": "bytes=0-3"}})
	if r.Status != 206 || r.String() != "# He" {
		t.Errorf("range: %d %q", r.Status, r.String())
	}
	// Download disposition.
	r = app.do(reqOpts{path: "/raw/o/r/master/index.md?download=1"})
	if r.Status != 200 || !strings.Contains(r.Header.Get("Content-Disposition"), "attachment") || !strings.Contains(r.Header.Get("Content-Disposition"), "filename*=UTF-8''index.md") {
		t.Errorf("download disposition: %s", r.Header.Get("Content-Disposition"))
	}
	// Ignored tmp file absent, .git absent.
	if r = app.do(reqOpts{path: "/raw/o/r/master/ignored.tmp"}); r.Status != 404 {
		t.Errorf("ignored tmp should 404: %d", r.Status)
	}
	if r = app.do(reqOpts{path: "/raw/o/r/master/.git/config"}); r.Status != 404 {
		t.Errorf(".git should 404: %d", r.Status)
	}
	// Active content gets sandbox CSP.
	r = app.do(reqOpts{path: "/raw/o/r/master/page.html"})
	if r.Status != 200 || !strings.Contains(r.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("active content CSP: %d %v", r.Status, r.Header.Get("Content-Security-Policy"))
	}
	// Image raw.
	r = app.do(reqOpts{path: "/raw/o/r/master/img.png"})
	if r.Status != 200 || r.Header.Get("Content-Type") != "image/png" {
		t.Errorf("image raw: %d %s", r.Status, r.Header.Get("Content-Type"))
	}
	// Branch-root readme exception.
	r = app.do(reqOpts{path: "/raw/o/r/master/readme.md"})
	if r.Status != 200 || !strings.Contains(r.String(), "Root Readme") {
		t.Errorf("readme exception: %d %q", r.Status, r.String())
	}
	// Directory without index.html -> 302 to SPA page.
	r = app.do(reqOpts{path: "/raw/o/r/master/"})
	if r.Status != 302 || r.Header.Get("Location") != "/projects/o/r/master/?view=dir" {
		t.Errorf("raw dir root redirect: %d loc=%q", r.Status, r.Header.Get("Location"))
	}
	r = app.do(reqOpts{path: "/raw/o/r/master/sub"})
	if r.Status != 302 || r.Header.Get("Location") != "/projects/o/r/master/sub" {
		t.Errorf("raw subdir redirect: %d loc=%q", r.Status, r.Header.Get("Location"))
	}
	// Traversal defense.
	r = app.do(reqOpts{path: "/raw/o/r/master/%2e%2e/%2e%2e/secret"})
	if r.Status != 404 {
		t.Errorf("traversal should 404: %d %s", r.Status, r.Body)
	}
	// API endpoints.
	r = app.do(reqOpts{path: "/api/v1/meta"})
	if r.Status != 200 || !strings.Contains(r.String(), `"fileInfoMode":"lazy"`) {
		t.Fatalf("meta: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/projects"})
	if r.Status != 200 {
		t.Fatalf("projects: %d %s", r.Status, r.Body)
	}
	list := r.JSON(t)
	items := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("projects items: %v", items)
	}
	item := items[0].(map[string]any)
	if item["owner"] != "o" || item["repo"] != "r" || item["branch"] != "master" || item["branchKey"] != "master" {
		t.Errorf("project item: %v", item)
	}
	r = app.do(reqOpts{path: "/api/v1/users/o/projects"})
	if r.Status != 200 || !strings.Contains(r.String(), `"total":1`) {
		t.Errorf("user projects: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/users/nobody/projects"})
	if r.Status != 404 {
		t.Errorf("unknown user: %d", r.Status)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master"})
	if r.Status != 200 || !strings.Contains(r.String(), `"contentRoot":"docs"`) || !strings.Contains(r.String(), `"hasIndex":true`) {
		t.Fatalf("overview: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master/tree"})
	if r.Status != 200 || !strings.Contains(r.String(), `"name":"index.md"`) || !strings.Contains(r.String(), `"name":"sub"`) {
		t.Fatalf("tree: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master/catalog"})
	if r.Status != 200 || !strings.Contains(r.String(), `"file":"index.md"`) {
		t.Fatalf("catalog: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master/file?path=index.md"})
	if r.Status != 200 || !strings.Contains(r.String(), `"previewType":"markdown"`) || !strings.Contains(r.String(), `Welcome to **docs**`) {
		t.Fatalf("file api: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master/file?path=img.png"})
	if r.Status != 200 || !strings.Contains(r.String(), `"rawUrl":"/raw/o/r/master/img.png"`) || strings.Contains(r.String(), `"content":`) {
		t.Fatalf("binary file api: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master/file?path=../x"})
	if r.Status != 400 {
		t.Errorf("file api traversal: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master/file?path=missing.md"})
	if r.Status != 404 {
		t.Errorf("file api missing: %d", r.Status)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master/tree?path=../x"})
	if r.Status != 400 {
		t.Errorf("tree traversal: %d", r.Status)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master/file-meta?paths=index.md,sub/page.md"})
	if r.Status != 200 || !strings.Contains(r.String(), `"items"`) {
		t.Fatalf("file-meta: %d %s", r.Status, r.Body)
	}
	// Lazy mode should compute meta from the worktree via git log.
	if !strings.Contains(r.String(), `"message":"initial doc"`) {
		t.Errorf("lazy file-meta expected commit message: %s", r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master/deploy-status"})
	if r.Status != 200 || !strings.Contains(r.String(), `"state":"idle"`) {
		t.Fatalf("deploy status: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master/recent-updates"})
	if r.Status != 200 || !strings.Contains(r.String(), `"items"`) {
		t.Fatalf("recent updates: %d %s", r.Status, r.Body)
	}

	// Active deploy window: insert queued task -> /raw returns 503 with Retry-After.
	queued := &model.DeployTask{ID: platform.NewID("task"), RepositoryBindingID: bindID, Event: "manual", Ref: "refs/heads/master", Branch: "master", Status: model.TaskQueued}
	if err := app.st.CreateDeployTask(queued); err != nil {
		t.Fatalf("create queued task: %v", err)
	}
	r = app.do(reqOpts{path: "/raw/o/r/master/index.md"})
	if r.Status != 503 || r.Header.Get("Retry-After") == "" {
		t.Errorf("deploying raw should 503: %d headers=%v", r.Status, r.Header)
	}
	r = app.do(reqOpts{path: "/api/v1/projects/o/r/master/deploy-status"})
	if r.Status != 200 || !strings.Contains(r.String(), `"state":"queued"`) {
		t.Errorf("deploy status queued: %d %s", r.Status, r.Body)
	}
	// Clean up queued task to avoid worker processing it later.
	_, _ = app.st.DB.Exec(`UPDATE deploy_task SET status='success' WHERE id=?`, queued.ID)
}
