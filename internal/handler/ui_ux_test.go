package handler

import (
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

func TestMetaPasswordPolicyAndSetupStatusHTTP(t *testing.T) {
	app := newTestAppNoAdmin(t)

	app.cfg.Auth.Local.PasswordMinLength = 12
	app.cfg.Auth.Local.PasswordRequireUpper = true
	app.cfg.Auth.Local.PasswordRequireDigit = true

	r := app.do(reqOpts{path: "/api/v1/meta"})
	if r.Status != 200 {
		t.Fatalf("meta: %d %s", r.Status, r.Body)
	}
	meta := r.JSON(t)
	policy, ok := meta["passwordPolicy"].(map[string]any)
	if !ok {
		t.Fatalf("passwordPolicy missing: %+v", meta)
	}
	if policy["minLength"] != float64(12) || policy["requireUpper"] != true || policy["requireDigit"] != true || policy["requireSymbol"] != false {
		t.Fatalf("passwordPolicy wrong: %+v", policy)
	}

	r = app.do(reqOpts{path: "/api/v1/setup/status"})
	if r.Status != 200 {
		t.Fatalf("setup status: %d %s", r.Status, r.Body)
	}
	st := r.JSON(t)
	if _, ok := st["setupTokenRequired"]; !ok {
		t.Fatalf("setupTokenRequired missing: %+v", st)
	}
	if st["setupTokenRequired"] != false {
		t.Fatalf("setupTokenRequired should default false: %+v", st)
	}
	sp, ok := st["passwordPolicy"].(map[string]any)
	if !ok || sp["minLength"] != float64(12) {
		t.Fatalf("setup status passwordPolicy wrong: %+v", st)
	}

	r = app.do(reqOpts{path: "/api/v1/auth/providers"})
	if r.Status != 200 {
		t.Fatalf("providers: %d %s", r.Status, r.Body)
	}
	pv := r.JSON(t)
	if pv["setupTokenRequired"] != false {
		t.Fatalf("providers setupTokenRequired wrong: %+v", pv)
	}
}

func TestAdminUsersTrustedFilterHTTP(t *testing.T) {
	app := newTestApp(t)
	if r := app.login("admin", "admin12345"); r.Status != 200 {
		t.Fatalf("admin login: %d %s", r.Status, r.Body)
	}
	create := func(body map[string]any) {
		t.Helper()
		if r := app.do(reqOpts{method: "POST", path: "/api/v1/admin/users", body: body}); r.Status != 201 {
			t.Fatalf("create user: %d %s", r.Status, r.Body)
		}
	}
	create(map[string]any{"username": "trusted1", "password": "trustedpass1", "trusted": true})
	create(map[string]any{"username": "plain1", "password": "plainpass12", "trusted": false})

	list := func(query string) []any {
		t.Helper()
		r := app.do(reqOpts{path: "/api/v1/admin/users?status=enabled" + query})
		if r.Status != 200 {
			t.Fatalf("list users: %d %s", r.Status, r.Body)
		}
		items, _ := r.JSON(t)["items"].([]any)
		return items
	}
	usernames := func(items []any) map[string]bool {
		out := map[string]bool{}
		for _, it := range items {
			if m, ok := it.(map[string]any); ok {
				out[m["username"].(string)] = true
			}
		}
		return out
	}

	trusted := usernames(list("&trusted=trusted"))
	if !trusted["trusted1"] || !trusted["admin"] || trusted["plain1"] {
		t.Fatalf("trusted filter wrong: %+v", trusted)
	}
	untrusted := usernames(list("&trusted=untrusted"))
	if !untrusted["plain1"] || untrusted["trusted1"] || untrusted["admin"] {
		t.Fatalf("untrusted filter wrong: %+v", untrusted)
	}
}

func TestAuditTimeRangeFilterHTTP(t *testing.T) {
	app := newTestApp(t)
	if r := app.login("admin", "admin12345"); r.Status != 200 {
		t.Fatalf("admin login: %d %s", r.Status, r.Body)
	}
	old := &model.AuditLog{
		ID:            "aud_old",
		ActorUsername: "admin",
		Action:        "user.create",
		Result:        "success",
		CreatedAt:     time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	recent := &model.AuditLog{
		ID:            "aud_recent",
		ActorUsername: "admin",
		Action:        "repository.update",
		Result:        "success",
		CreatedAt:     time.Now().UTC(),
	}
	if err := app.st.AppendAudit(old); err != nil {
		t.Fatal(err)
	}
	if err := app.st.AppendAudit(recent); err != nil {
		t.Fatal(err)
	}

	from := url.QueryEscape(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339))
	r := app.do(reqOpts{path: "/api/v1/admin/audit-logs?action=user.create&from=" + from})
	if r.Status != 200 {
		t.Fatalf("audit list: %d %s", r.Status, r.Body)
	}
	res := r.JSON(t)
	if res["total"] != float64(0) {
		t.Fatalf("old log should be filtered out by from: %s", r.Body)
	}

	r = app.do(reqOpts{path: "/api/v1/admin/audit-logs?action=repository.update&from=" + from})
	if r.Status != 200 || r.JSON(t)["total"] != float64(1) {
		t.Fatalf("recent log should match from filter: %d %s", r.Status, r.Body)
	}

	if r = app.do(reqOpts{path: "/api/v1/admin/audit-logs?from=not-a-time"}); r.Status != 400 {
		t.Fatalf("invalid from should 400: %d %s", r.Status, r.Body)
	}

	r = app.do(reqOpts{path: "/api/v1/admin/audit-logs/export?from=" + from + "&action=repository.update"})
	if r.Status != 200 {
		t.Fatalf("audit export: %d %s", r.Status, r.Body)
	}
	var exp struct {
		Items        []model.AuditLog `json:"items"`
		Total        int              `json:"total"`
		MatchedTotal int              `json:"matchedTotal"`
		Truncated    bool             `json:"truncated"`
		Limit        int              `json:"limit"`
	}
	if err := json.Unmarshal(r.Body, &exp); err != nil {
		t.Fatalf("export decode: %v", err)
	}
	if exp.Total != 1 || exp.MatchedTotal != 1 || exp.Truncated || exp.Limit != 10000 {
		t.Fatalf("export payload wrong: %+v", exp)
	}
}

func TestAdminAuditLogsAllUsersHTTP(t *testing.T) {
	app := newTestApp(t)
	if r := app.login("admin", "admin12345"); r.Status != 200 {
		t.Fatalf("admin login: %d %s", r.Status, r.Body)
	}
	r := app.do(reqOpts{method: "POST", path: "/api/v1/admin/users", body: map[string]any{"username": "alice", "password": "alicepass123", "role": "user", "trusted": true}})
	if r.Status != 201 {
		t.Fatalf("create alice: %d %s", r.Status, r.Body)
	}
	aliceClient := app.newJarClient()
	loginWith(t, aliceClient, app.ts.URL, "alice", "alicepass123")

	// Default listing must include all users' records (not just the caller's).
	r = app.do(reqOpts{path: "/api/v1/admin/audit-logs?pageSize=100"})
	if r.Status != 200 {
		t.Fatalf("audit list: %d %s", r.Status, r.Body)
	}
	var list struct {
		Items []model.AuditLog `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(r.Body, &list); err != nil {
		t.Fatalf("decode audit list: %v", err)
	}
	actors := map[string]bool{}
	var aliceLogin *model.AuditLog
	for i := range list.Items {
		item := &list.Items[i]
		actors[item.ActorUsername] = true
		if item.Action == "auth.login" && item.ActorUsername == "alice" {
			aliceLogin = item
		}
	}
	if !actors["admin"] || !actors["alice"] {
		t.Fatalf("audit list should include all users, got actors=%v total=%d", actors, list.Total)
	}
	if aliceLogin == nil {
		t.Fatalf("alice login audit missing: %+v", list.Items)
	}

	// Explicit actor filter narrows results to that user only.
	r = app.do(reqOpts{path: "/api/v1/admin/audit-logs?actor=alice&pageSize=100"})
	if r.Status != 200 {
		t.Fatalf("audit actor filter: %d %s", r.Status, r.Body)
	}
	var filtered struct {
		Items []model.AuditLog `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(r.Body, &filtered); err != nil {
		t.Fatalf("decode filtered audit list: %v", err)
	}
	if filtered.Total == 0 {
		t.Fatal("actor filter should return alice records")
	}
	for _, item := range filtered.Items {
		if item.ActorUsername != "alice" {
			t.Fatalf("actor filter leaked other user: %+v", item)
		}
	}

	// Normal users cannot read the audit log endpoint.
	if r = app.do(reqOpts{path: "/api/v1/admin/audit-logs", client: aliceClient}); r.Status != 403 {
		t.Fatalf("normal user audit list should 403: %d %s", r.Status, r.Body)
	}
}

func TestExternalSessionHTTPAccess(t *testing.T) {
	app := newTestApp(t)
	const rawToken = "external-session-raw-token"
	sess := &model.Session{
		IDHash:              platform.HashSessionID(rawToken),
		UserID:              "ext_oidc_testuser",
		ExpiresAt:           time.Now().UTC().Add(time.Hour),
		CreatedAt:           time.Now().UTC(),
		UserAgent:           "test-agent",
		IP:                  "198.51.100.8",
		ExternalProvider:    "oidc",
		ExternalSubject:     "sub-testuser",
		ExternalUsername:    "oidc:alice",
		ExternalDisplayName: "Alice External",
		ExternalEmail:       "alice@corp.example",
		ExternalRole:        model.RoleUser,
	}
	if err := app.st.CreateSession(sess); err != nil {
		t.Fatalf("create external session: %v", err)
	}
	cookie := sessionCookieName + "=" + rawToken

	r := app.do(reqOpts{path: "/api/v1/auth/me", cookie: cookie})
	if r.Status != 200 {
		t.Fatalf("external me: %d %s", r.Status, r.Body)
	}
	u, _ := r.JSON(t)["user"].(map[string]any)
	if u == nil || u["external"] != true || u["username"] != "oidc:alice" || u["displayName"] != "Alice External" || u["role"] != "user" || u["trusted"] != false {
		t.Fatalf("external me payload wrong: %+v", u)
	}
	// External users never get admin access.
	if r = app.do(reqOpts{path: "/api/v1/admin/users", cookie: cookie}); r.Status != 403 {
		t.Fatalf("external user admin access should 403: %d %s", r.Status, r.Body)
	}
	// Local profile/password mutations are rejected for external identities.
	if r = app.do(reqOpts{method: "PATCH", path: "/api/v1/me/profile", cookie: cookie, body: map[string]any{"displayName": "Changed"}}); r.Status != 403 {
		t.Fatalf("external profile update should 403: %d %s", r.Status, r.Body)
	}
	if r = app.do(reqOpts{method: "PUT", path: "/api/v1/me/password", cookie: cookie, body: map[string]any{"currentPassword": "", "newPassword": "newpassword123"}}); r.Status != 403 {
		t.Fatalf("external password change should 403: %d %s", r.Status, r.Body)
	}
	// No local user row exists for the external identity.
	if n, _ := app.st.CountUsers(); n != 1 {
		t.Fatalf("expected only admin local user, got %d", n)
	}
	// Logout works and records an audit entry for the external actor.
	if r = app.do(reqOpts{method: "POST", path: "/api/v1/auth/logout", cookie: cookie}); r.Status != 204 {
		t.Fatalf("external logout: %d %s", r.Status, r.Body)
	}
	logs, _, err := app.st.ListAuditLogs(store.AuditFilter{Action: "auth.logout", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range logs {
		if l.ActorUsername == "oidc:alice" && l.ActorUserID == "ext_oidc_testuser" {
			found = true
		}
	}
	if !found {
		t.Fatalf("external logout audit missing: %+v", logs)
	}
}
