package handler

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hSeedBranch(t *testing.T, app *testApp, owner, repo, branchKey string) {
	t.Helper()
	dir := filepath.Join(app.cfg.Paths.ProjectRoot, owner, repo, branchKey)
	hWriteFile(t, filepath.Join(dir, "gitage.push.json"), `{"ref":"refs/heads/master","repository":{"name":"`+repo+`","full_name":"`+owner+`/`+repo+`","description":"demo","owner":{"login":"`+owner+`"}},"head_commit":{"message":"init","author":{"name":"Alice"}}}`)
	hWriteFile(t, filepath.Join(dir, "docs", "index.md"), "# Hello\n\nSecret content marker")
	hWriteFile(t, filepath.Join(dir, "docs", "hidden.txt"), "hidden")
}

func adminClient(t *testing.T, app *testApp) *http.Client {
	t.Helper()
	c := app.newJarClient()
	loginWith(t, c, app.ts.URL, "admin", "admin12345")
	return c
}

func TestAllowDownloadRuntimeConfigHTTP(t *testing.T) {
	app := newTestApp(t)
	hSeedBranch(t, app, "o", "r", "master")
	admin := adminClient(t, app)
	meta := app.do(reqOpts{path: "/api/v1/meta"}).JSON(t)
	if meta["allowDownload"] != false {
		t.Fatalf("allowDownload should default false: %+v", meta)
	}
	// Default: explicit download rejected without content.
	r := app.do(reqOpts{path: "/raw/o/r/master/index.md?download=1"})
	if r.Status != 403 || strings.Contains(r.String(), "Secret content") {
		t.Fatalf("default download should be 403 without content: %d %s", r.Status, r.String())
	}
	// Preview (no download param) still works.
	if r := app.do(reqOpts{path: "/raw/o/r/master/index.md"}); r.Status != 200 || !strings.Contains(r.String(), "Secret content") {
		t.Fatalf("preview should still work: %d", r.Status)
	}
	// Validation rejects non-bool.
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{"content.allow_download": "maybe"}}); r.Status != 400 {
		t.Fatalf("invalid bool should 400: %d %s", r.Status, r.String())
	}
	// Enable via admin config PATCH.
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{"content.allow_download": true}}); r.Status != 200 {
		t.Fatalf("enable download: %d %s", r.Status, r.String())
	}
	r = app.do(reqOpts{path: "/raw/o/r/master/index.md?download=1"})
	if r.Status != 200 || !strings.Contains(r.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("enabled download should attach: %d %s", r.Status, r.Header.Get("Content-Disposition"))
	}
	meta = app.do(reqOpts{path: "/api/v1/meta"}).JSON(t)
	if meta["allowDownload"] != true {
		t.Fatalf("meta should expose allowDownload true: %+v", meta)
	}
	// Persisted in SQLite.
	v, ok, _ := app.st.GetSetting("content.allow_download")
	if !ok || v != "true" {
		t.Fatalf("setting not persisted: ok=%v v=%q", ok, v)
	}
}

func TestMaintenanceAndAnonymousGateHTTP(t *testing.T) {
	app := newTestApp(t)
	hSeedBranch(t, app, "o", "r", "master")
	admin := adminClient(t, app)
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{
		"site.maintenance_mode": true, "site.maintenance_message": "系统升级维护 <b>10:00-11:00</b>", "site.announcement": "欢迎使用",
	}}); r.Status != 200 {
		t.Fatalf("enable maintenance: %d %s", r.Status, r.String())
	}
	// Meta remains available and announces maintenance/announcement.
	meta := app.do(reqOpts{path: "/api/v1/meta"}).JSON(t)
	if meta["maintenanceMode"] != true || meta["announcement"] != "欢迎使用" || !strings.Contains(meta["maintenanceMessage"].(string), "系统升级") {
		t.Fatalf("meta maintenance fields wrong: %+v", meta)
	}
	// Public content API returns 503 maintenance JSON.
	r := app.do(reqOpts{path: "/api/v1/projects"})
	if r.Status != 503 || !strings.Contains(r.String(), "系统升级维护") {
		t.Fatalf("public api should be 503 maintenance: %d %s", r.Status, r.String())
	}
	r = app.do(reqOpts{path: "/raw/o/r/master/index.md"})
	if r.Status < 500 || strings.Contains(r.String(), "Secret content") {
		t.Fatalf("raw should be blocked during maintenance: %d", r.Status)
	}
	// Public page returns 503 maintenance HTML (message escaped).
	r = app.do(reqOpts{path: "/"})
	if r.Status != 503 || !strings.Contains(r.String(), "系统升级维护") || strings.Contains(r.String(), "<b>10:00") {
		t.Fatalf("public page maintenance wrong: %d %s", r.Status, r.String())
	}
	// Health check and admin login page remain available.
	if r := app.do(reqOpts{path: "/healthz"}); r.Status != 200 {
		t.Fatalf("healthz should stay 200: %d", r.Status)
	}
	if r := app.do(reqOpts{path: "/manage/login"}); r.Status != 200 || !strings.Contains(r.String(), "ADMIN-ENTRY") {
		t.Fatalf("admin login page should stay available: %d", r.Status)
	}
	// Admin still accesses public content and public site.
	if r := app.do(reqOpts{path: "/api/v1/projects", client: admin}); r.Status != 200 {
		t.Fatalf("admin should bypass maintenance: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{path: "/", client: admin}); r.Status != 200 || !strings.Contains(r.String(), "PUBLIC-ENTRY") {
		t.Fatalf("admin should access public page: %d", r.Status)
	}

	// Turn maintenance off; disable anonymous content access.
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{
		"site.maintenance_mode": false, "content.allow_anonymous": false,
	}}); r.Status != 200 {
		t.Fatalf("patch: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{path: "/api/v1/projects"}); r.Status != 401 {
		t.Fatalf("anonymous content should 401: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{path: "/raw/o/r/master/index.md"}); r.Status != 401 {
		t.Fatalf("anonymous raw should 401: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{path: "/api/v1/meta"}); r.Status != 200 {
		t.Fatalf("meta should stay available: %d", r.Status)
	}
	if r := app.do(reqOpts{path: "/api/v1/projects", client: admin}); r.Status != 200 {
		t.Fatalf("logged-in user should access content: %d", r.Status)
	}
	meta = app.do(reqOpts{path: "/api/v1/meta"}).JSON(t)
	if meta["allowAnonymous"] != false {
		t.Fatalf("meta allowAnonymous should be false: %+v", meta)
	}
}

func TestVisibilityEnforcementHTTP(t *testing.T) {
	app := newTestApp(t)
	hSeedBranch(t, app, "o", "r", "master")
	admin := adminClient(t, app)
	// Disable hook auto-sync to avoid outbound platform calls in tests.
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{"hook.auto_sync": false}}); r.Status != 200 {
		t.Fatalf("disable auto sync: %d %s", r.Status, r.String())
	}
	// Create users: alice (allowed), bob (other), owner (binding owner), auditor.
	for _, name := range []string{"alice", "bob", "owner"} {
		if r := app.do(reqOpts{method: "POST", path: "/api/v1/admin/users", client: admin, body: map[string]any{
			"username": name, "password": "password123", "role": "user",
		}}); r.Status != 201 {
			t.Fatalf("create user %s: %d %s", name, r.Status, r.String())
		}
	}
	credResp := app.do(reqOpts{method: "POST", path: "/api/v1/admin/credentials", client: admin, body: map[string]any{
		"platform": "gitea", "baseUrl": "https://git.example.com", "name": "c1", "secret": "s",
	}})
	if credResp.Status != 201 {
		t.Fatalf("create credential: %d %s", credResp.Status, credResp.String())
	}
	credID := credResp.JSON(t)["id"].(string)
	bindResp := app.do(reqOpts{method: "POST", path: "/api/v1/admin/repositories", client: admin, body: map[string]any{
		"credentialId": credID, "owner": "o", "repo": "r", "branch": "master", "visibility": "restricted",
	}})
	if bindResp.Status != 201 {
		t.Fatalf("create binding: %d %s", bindResp.Status, bindResp.String())
	}
	bind := bindResp.JSON(t)
	bindID := bind["id"].(string)
	if bind["visibility"] != "restricted" {
		t.Fatalf("binding visibility: %+v", bind)
	}

	alice := app.newJarClient()
	loginWith(t, alice, app.ts.URL, "alice", "password123")
	bob := app.newJarClient()
	loginWith(t, bob, app.ts.URL, "bob", "password123")

	endpoints := []string{
		"/api/v1/projects/o/r/master",
		"/api/v1/projects/o/r/master/tree",
		"/api/v1/projects/o/r/master/catalog",
		"/api/v1/projects/o/r/master/file?path=index.md",
		"/api/v1/projects/o/r/master/file-meta?paths=index.md",
		"/api/v1/projects/o/r/master/deploy-status",
		"/api/v1/projects/o/r/master/recent-updates",
		"/api/v1/projects/o/r/master/search?q=index",
		"/raw/o/r/master/index.md",
	}
	// Anonymous and unrelated user get 403 on every content endpoint.
	for _, c := range []*http.Client{app.client, bob} {
		for _, ep := range endpoints {
			r := app.do(reqOpts{path: ep, client: c})
			if r.Status != 403 || strings.Contains(r.String(), "Secret content") {
				t.Errorf("expected 403 for %s, got %d %s", ep, r.Status, r.String())
			}
		}
	}
	// Listings hide the restricted branch from bob (and empty for anonymous).
	if r := app.do(reqOpts{path: "/api/v1/projects", client: bob}); r.Status != 200 || strings.Contains(r.String(), `"repo":"r"`) {
		t.Fatalf("restricted branch leaked in project list: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{path: "/api/v1/users/o/projects", client: bob}); r.Status == 200 && strings.Contains(r.String(), `"repo":"r"`) {
		t.Fatalf("restricted branch leaked in user list: %s", r.String())
	}
	// Owner and admin see it.
	for _, c := range []*http.Client{admin} {
		if r := app.do(reqOpts{path: "/api/v1/projects/o/r/master", client: c}); r.Status != 200 {
			t.Fatalf("admin should see branch: %d %s", r.Status, r.String())
		}
	}
	// Authorize alice via PUT visibility (admin path).
	visResp := app.do(reqOpts{method: "PUT", path: "/api/v1/admin/repositories/" + bindID + "/visibility", client: admin, body: map[string]any{
		"visibility": "restricted", "usernames": []string{"alice"},
	}})
	if visResp.Status != 200 {
		t.Fatalf("set visibility: %d %s", visResp.Status, visResp.String())
	}
	if r := app.do(reqOpts{path: "/api/v1/projects/o/r/master", client: alice}); r.Status != 200 {
		t.Fatalf("allowed user should see branch: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{path: "/api/v1/projects/o/r/master/file?path=index.md", client: alice}); r.Status != 200 {
		t.Fatalf("allowed user should read file: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{path: "/api/v1/projects/o/r/master", client: bob}); r.Status != 403 {
		t.Fatalf("bob should still be 403: %d", r.Status)
	}
	// Unknown username rejected with 400.
	if r := app.do(reqOpts{method: "PUT", path: "/api/v1/admin/repositories/" + bindID + "/visibility", client: admin, body: map[string]any{
		"visibility": "restricted", "usernames": []string{"ghost"},
	}}); r.Status != 400 {
		t.Fatalf("unknown username should 400: %d %s", r.Status, r.String())
	}

	// Transfer ownership to "owner", then the owner manages visibility via /me.
	transfer := app.do(reqOpts{method: "POST", path: "/api/v1/admin/repositories/" + bindID + "/transfer", client: admin, body: map[string]any{"username": "owner"}})
	if transfer.Status != 200 || transfer.JSON(t)["ownerUsername"] != "owner" {
		t.Fatalf("transfer: %d %s", transfer.Status, transfer.String())
	}
	owner := app.newJarClient()
	loginWith(t, owner, app.ts.URL, "owner", "password123")
	ownerVis := app.do(reqOpts{method: "PUT", path: "/api/v1/me/repositories/" + bindID + "/visibility", client: owner, body: map[string]any{
		"visibility": "restricted", "usernames": []string{"alice", "bob"},
	}})
	if ownerVis.Status != 200 {
		t.Fatalf("owner set visibility: %d %s", ownerVis.Status, ownerVis.String())
	}
	if r := app.do(reqOpts{path: "/api/v1/projects/o/r/master", client: bob}); r.Status != 200 {
		t.Fatalf("bob should now be allowed: %d %s", r.Status, r.String())
	}
	// A non-owner non-admin user cannot change visibility.
	if r := app.do(reqOpts{method: "PUT", path: "/api/v1/me/repositories/" + bindID + "/visibility", client: alice, body: map[string]any{
		"visibility": "public",
	}}); r.Status != 403 {
		t.Fatalf("non-owner visibility change should 403: %d %s", r.Status, r.String())
	}
	// User search endpoint requires login and returns options.
	if r := app.do(reqOpts{path: "/api/v1/users/search?q=ali"}); r.Status != 401 {
		t.Fatalf("anonymous user search should 401: %d", r.Status)
	}
	if r := app.do(reqOpts{path: "/api/v1/users/search?q=ali", client: owner}); r.Status != 200 || !strings.Contains(r.String(), "alice") {
		t.Fatalf("user search wrong: %d %s", r.Status, r.String())
	}
}

func TestAuditorReadOnlyHTTP(t *testing.T) {
	app := newTestApp(t)
	admin := adminClient(t, app)
	if r := app.do(reqOpts{method: "POST", path: "/api/v1/admin/users", client: admin, body: map[string]any{
		"username": "aud", "password": "password123", "role": "auditor",
	}}); r.Status != 201 {
		t.Fatalf("create auditor: %d %s", r.Status, r.String())
	}
	aud := app.newJarClient()
	loginWith(t, aud, app.ts.URL, "aud", "password123")
	// Read-only admin endpoints work.
	for _, ep := range []string{"/api/v1/admin/users", "/api/v1/admin/config", "/api/v1/admin/audit-logs", "/api/v1/admin/repositories", "/api/v1/admin/credentials", "/api/v1/admin/deploy-tasks", "/api/v1/admin/sessions", "/api/v1/admin/health"} {
		if r := app.do(reqOpts{path: ep, client: aud}); r.Status != 200 {
			t.Errorf("auditor GET %s should 200: %d %s", ep, r.Status, r.String())
		}
	}
	// Every write is forbidden.
	writes := []reqOpts{
		{method: "POST", path: "/api/v1/admin/users", client: aud, body: map[string]any{"username": "x2", "password": "password123"}},
		{method: "PATCH", path: "/api/v1/admin/config", client: aud, body: map[string]any{"site.name": "Hacked"}},
		{method: "POST", path: "/api/v1/admin/cache/rebuild", client: aud},
		{method: "DELETE", path: "/api/v1/admin/sessions/abc", client: aud},
		{method: "POST", path: "/api/v1/admin/credentials", client: aud, body: map[string]any{"platform": "gitea", "baseUrl": "https://x.example.com", "name": "n", "secret": "s"}},
		{method: "POST", path: "/api/v1/admin/users/x/approve", client: aud},
		{method: "DELETE", path: "/api/v1/admin/users/x/sessions", client: aud},
		{method: "POST", path: "/api/v1/me/credentials", client: aud, body: map[string]any{"platform": "gitea", "baseUrl": "https://x.example.com", "name": "n", "secret": "s"}},
	}
	for _, w := range writes {
		r := app.do(w)
		if r.Status != 403 {
			t.Errorf("auditor write %s %s should 403: %d %s", w.method, w.path, r.Status, r.String())
		}
	}
	// Admin can still write.
	if r := app.do(reqOpts{method: "POST", path: "/api/v1/admin/cache/rebuild", client: admin}); r.Status != 200 {
		t.Fatalf("admin write should still work: %d %s", r.Status, r.String())
	}
	// Role persists as auditor.
	u, _ := app.st.GetUserByUsername("aud")
	if u == nil || u.Role != "auditor" {
		t.Fatalf("auditor role not stored: %+v", u)
	}
}

func TestRegistrationApprovalHTTP(t *testing.T) {
	app := newTestApp(t)
	admin := adminClient(t, app)
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{
		"auth.local.registration_enabled": true,
	}}); r.Status != 200 {
		t.Fatalf("enable registration: %d %s", r.Status, r.String())
	}
	// Default approval=true: register creates pending account without session.
	aliceClient := app.newJarClient()
	r := app.do(reqOpts{method: "POST", path: "/api/v1/auth/register", client: aliceClient, body: map[string]any{
		"username": "alice", "password": "alicepass1", "displayName": "Alice",
	}})
	if r.Status != 201 || r.JSON(t)["pendingApproval"] != true {
		t.Fatalf("pending registration: %d %s", r.Status, r.String())
	}
	userObj := r.JSON(t)["user"].(map[string]any)
	userID := userObj["id"].(string)
	if userObj["pendingApproval"] != true || userObj["trusted"] != false {
		t.Fatalf("pending user fields wrong: %+v", userObj)
	}
	if r := app.do(reqOpts{path: "/api/v1/auth/me", client: aliceClient}); r.Status != 401 {
		t.Fatalf("pending registration must not create session: %d", r.Status)
	}
	// Login rejected with clear approval message.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/auth/login", body: map[string]any{"username": "alice", "password": "alicepass1"}})
	if r.Status != 403 || !strings.Contains(r.String(), "审批") {
		t.Fatalf("pending login should 403 with message: %d %s", r.Status, r.String())
	}
	// Filter pending users.
	if r := app.do(reqOpts{path: "/api/v1/admin/users?status=pending", client: admin}); r.Status != 200 || !strings.Contains(r.String(), "alice") {
		t.Fatalf("pending filter failed: %d %s", r.Status, r.String())
	}
	// Approve -> login works, still untrusted.
	if r := app.do(reqOpts{method: "POST", path: "/api/v1/admin/users/" + userID + "/approve", client: admin}); r.Status != 200 {
		t.Fatalf("approve: %d %s", r.Status, r.String())
	}
	loginWith(t, aliceClient, app.ts.URL, "alice", "alicepass1")
	if r := app.do(reqOpts{method: "POST", path: "/api/v1/me/credentials", client: aliceClient, body: map[string]any{
		"platform": "gitea", "baseUrl": "https://git.example.com", "name": "n", "secret": "s",
	}}); r.Status != 403 {
		t.Fatalf("approved self-registered user remains untrusted: %d %s", r.Status, r.String())
	}
	// Admin grants trusted flag; credential creation now succeeds.
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/users/" + userID, client: admin, body: map[string]any{"trusted": true}}); r.Status != 200 {
		t.Fatalf("grant trusted: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{method: "POST", path: "/api/v1/me/credentials", client: aliceClient, body: map[string]any{
		"platform": "gitea", "baseUrl": "https://git.example.com", "name": "n", "secret": "s",
	}}); r.Status != 201 {
		t.Fatalf("trusted user should create credential: %d %s", r.Status, r.String())
	}
	// Approval disabled -> immediate registration + session.
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{
		"auth.local.registration_approval": false,
	}}); r.Status != 200 {
		t.Fatalf("disable approval: %d %s", r.Status, r.String())
	}
	bobClient := app.newJarClient()
	r = app.do(reqOpts{method: "POST", path: "/api/v1/auth/register", client: bobClient, body: map[string]any{
		"username": "bob", "password": "bobpass12",
	}})
	if r.Status != 201 || r.JSON(t)["pendingApproval"] != false {
		t.Fatalf("immediate registration: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{path: "/api/v1/auth/me", client: bobClient}); r.Status != 200 {
		t.Fatalf("immediate registration should create session: %d %s", r.Status, r.String())
	}
}

func TestPasswordPolicyAndSessionsHTTP(t *testing.T) {
	app := newTestApp(t)
	admin := adminClient(t, app)
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{
		"auth.local.password_min_length": 12, "auth.local.password_require_digit": true,
	}}); r.Status != 200 {
		t.Fatalf("set policy: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{method: "POST", path: "/api/v1/admin/users", client: admin, body: map[string]any{
		"username": "shortpw", "password": "short1", "role": "user",
	}}); r.Status != 400 {
		t.Fatalf("short password should 400: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{method: "POST", path: "/api/v1/admin/users", client: admin, body: map[string]any{
		"username": "longpw", "password": "longpasswordab", "role": "user",
	}}); r.Status != 400 {
		t.Fatalf("missing digit should 400: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{method: "POST", path: "/api/v1/admin/users", client: admin, body: map[string]any{
		"username": "okpw", "password": "longpassword12", "role": "user",
	}}); r.Status != 201 {
		t.Fatalf("strong password should 201: %d %s", r.Status, r.String())
	}
	// Session TTL runtime update changes cookie max-age for new sessions.
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{
		"security.session_ttl_hours": 2,
	}}); r.Status != 200 {
		t.Fatalf("set ttl: %d %s", r.Status, r.String())
	}
	c := app.newJarClient()
	r := app.do(reqOpts{method: "POST", path: "/api/v1/auth/login", client: c, body: map[string]any{"username": "okpw", "password": "longpassword12"}})
	if r.Status != 200 {
		t.Fatalf("login: %d %s", r.Status, r.String())
	}
	setCookie := r.Header.Get("Set-Cookie")
	if !strings.Contains(setCookie, "Max-Age=7200") {
		t.Fatalf("session TTL not applied to new session cookie: %q", setCookie)
	}
	// Admin lists online sessions and force-logs-out the user.
	list := app.do(reqOpts{path: "/api/v1/admin/sessions?userId=", client: admin})
	if list.Status != 200 || !strings.Contains(list.String(), "okpw") {
		t.Fatalf("admin sessions list: %d %s", list.Status, list.String())
	}
	u, _ := app.st.GetUserByUsername("okpw")
	if r := app.do(reqOpts{method: "DELETE", path: "/api/v1/admin/users/" + u.ID + "/sessions", client: admin}); r.Status != 200 {
		t.Fatalf("revoke user sessions: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{path: "/api/v1/me/profile", client: c}); r.Status != 401 {
		t.Fatalf("revoked session should be invalid: %d %s", r.Status, r.String())
	}
	// Per-session revoke: login again, list via admin, delete by public id.
	c2 := app.newJarClient()
	loginWith(t, c2, app.ts.URL, "okpw", "longpassword12")
	sessResp := app.do(reqOpts{path: "/api/v1/admin/users/" + u.ID + "/sessions", client: admin})
	if sessResp.Status != 200 || !strings.Contains(sessResp.String(), "okpw") {
		t.Fatalf("user sessions list: %d %s", sessResp.Status, sessResp.String())
	}
	items := sessResp.JSON(t)["items"].([]any)
	sessionID := items[0].(map[string]any)["id"].(string)
	if r := app.do(reqOpts{method: "DELETE", path: "/api/v1/admin/sessions/" + sessionID, client: admin}); r.Status != 204 {
		t.Fatalf("revoke session: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{path: "/api/v1/me/profile", client: c2}); r.Status != 401 {
		t.Fatalf("revoked session should be invalid: %d", r.Status)
	}
}

func TestPlatformFeatureSwitchAndPublicURLHTTP(t *testing.T) {
	app := newTestApp(t)
	admin := adminClient(t, app)
	if r := app.do(reqOpts{method: "POST", path: "/api/v1/admin/users", client: admin, body: map[string]any{
		"username": "trusted1", "password": "password123", "role": "user",
	}}); r.Status != 201 {
		t.Fatalf("create trusted user: %d %s", r.Status, r.String())
	}
	u := app.newJarClient()
	loginWith(t, u, app.ts.URL, "trusted1", "password123")
	if r := app.do(reqOpts{method: "POST", path: "/api/v1/me/credentials", client: u, body: map[string]any{
		"platform": "gitea", "baseUrl": "https://git.example.com", "name": "n", "secret": "s",
	}}); r.Status != 201 {
		t.Fatalf("trusted user credential create: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{"platform.user_features_enabled": false}}); r.Status != 200 {
		t.Fatalf("disable platform features: %d %s", r.Status, r.String())
	}
	if r := app.do(reqOpts{method: "POST", path: "/api/v1/me/credentials", client: u, body: map[string]any{
		"platform": "gitea", "baseUrl": "https://git.example.com", "name": "n2", "secret": "s",
	}}); r.Status != 403 || !strings.Contains(r.String(), "关闭") {
		t.Fatalf("feature switch off should 403: %d %s", r.Status, r.String())
	}
	meta := app.do(reqOpts{path: "/api/v1/meta"}).JSON(t)
	if meta["features"].(map[string]any)["userFeaturesEnabled"] != false {
		t.Fatalf("meta should expose userFeaturesEnabled false: %+v", meta)
	}
	// public_url runtime update.
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{"server.public_url": "https://new.example.com/"}}); r.Status != 200 {
		t.Fatalf("set public url: %d %s", r.Status, r.String())
	}
	cfgView := app.do(reqOpts{path: "/api/v1/admin/config", client: admin}).JSON(t)
	if cfgView["server"].(map[string]any)["publicUrl"] != "https://new.example.com" {
		t.Fatalf("public url not normalized: %+v", cfgView["server"])
	}
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{"server.public_url": "not-a-url"}}); r.Status != 400 {
		t.Fatalf("invalid public url should 400: %d", r.Status)
	}
	// Invalid timezone rejected; valid stored.
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{"site.timezone": "Mars/Base"}}); r.Status != 400 {
		t.Fatalf("invalid timezone should 400: %d", r.Status)
	}
	if r := app.do(reqOpts{method: "PATCH", path: "/api/v1/admin/config", client: admin, body: map[string]any{"site.timezone": "Asia/Shanghai"}}); r.Status != 200 {
		t.Fatalf("valid timezone should 200: %d %s", r.Status, r.String())
	}
	meta = app.do(reqOpts{path: "/api/v1/meta"}).JSON(t)
	if meta["timezone"] != "Asia/Shanghai" {
		t.Fatalf("meta timezone wrong: %+v", meta)
	}
}
