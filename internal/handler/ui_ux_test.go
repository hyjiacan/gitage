package handler

import (
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"gitage/internal/model"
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
