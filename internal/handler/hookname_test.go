package handler

import (
	"strings"
	"testing"
)

func TestBindingHookNameAPI(t *testing.T) {
	app := newTestApp(t)
	fp := newFakePlatform(t)
	if r := app.login("admin", "admin12345"); r.Status != 200 {
		t.Fatalf("login: %d %s", r.Status, r.Body)
	}
	r := app.do(reqOpts{method: "POST", path: "/api/v1/me/credentials", body: map[string]any{
		"platform": "gitea", "baseUrl": fp.server.URL, "authType": "token", "name": "fake", "secret": "pat-123456",
	}})
	if r.Status != 201 {
		t.Fatalf("create credential: %d %s", r.Status, r.Body)
	}
	credID := r.JSON(t)["id"].(string)

	// Invalid hook names fail with 400 before creating a binding.
	for _, bad := range []string{strings.Repeat("a", 101), "bad\nname", "bad\tname"} {
		r = app.do(reqOpts{method: "POST", path: "/api/v1/me/repositories", body: map[string]any{
			"credentialId": credID, "owner": "o", "repo": "r", "branch": "master", "hookName": bad,
		}})
		if r.Status != 400 {
			t.Fatalf("create invalid hookName %q: %d %s", bad, r.Status, r.Body)
		}
	}
	if r = app.do(reqOpts{path: "/api/v1/me/repositories"}); r.Status != 200 || !strings.Contains(r.String(), `"total":0`) {
		t.Fatalf("invalid creates should not persist bindings: %d %s", r.Status, r.Body)
	}

	// Create with custom hookName (trimmed) and register the platform hook.
	r = app.do(reqOpts{method: "POST", path: "/api/v1/me/repositories", body: map[string]any{
		"credentialId": credID, "owner": "o", "repo": "r", "branch": "master", "registerHook": true, "hookName": "  api-hook  ",
	}})
	if r.Status != 201 {
		t.Fatalf("create binding: %d %s", r.Status, r.Body)
	}
	bind := r.JSON(t)
	bindID := bind["id"].(string)
	if bind["hookName"] != "api-hook" || bind["hookNameEffective"] != "api-hook" || bind["webhookId"] != "42" {
		t.Fatalf("create response hook fields wrong: %v", bind)
	}
	fp.mu.Lock()
	if fp.hookName != "api-hook" {
		t.Fatalf("platform hook name on create = %q, want api-hook", fp.hookName)
	}
	fp.mu.Unlock()

	// List response includes hookName and hookNameEffective.
	r = app.do(reqOpts{path: "/api/v1/me/repositories"})
	if r.Status != 200 || !strings.Contains(r.String(), `"hookName":"api-hook"`) || !strings.Contains(r.String(), `"hookNameEffective":"api-hook"`) {
		t.Fatalf("list response missing hook name fields: %d %s", r.Status, r.Body)
	}

	// Update without hookName leaves it unchanged.
	r = app.do(reqOpts{method: "PUT", path: "/api/v1/me/repositories/" + bindID, body: map[string]any{"enabled": true}})
	if r.Status != 200 || r.JSON(t)["hookName"] != "api-hook" {
		t.Fatalf("update without hookName changed it: %d %s", r.Status, r.Body)
	}

	// Update validation returns 400.
	for _, bad := range []string{strings.Repeat("a", 101), "bad\nname"} {
		r = app.do(reqOpts{method: "PUT", path: "/api/v1/me/repositories/" + bindID, body: map[string]any{"hookName": bad}})
		if r.Status != 400 {
			t.Fatalf("update invalid hookName %q: %d %s", bad, r.Status, r.Body)
		}
	}

	// Rename saves to DB only; remote hook updates on re-register.
	r = app.do(reqOpts{method: "PUT", path: "/api/v1/me/repositories/" + bindID, body: map[string]any{"hookName": "api-hook-2"}})
	if r.Status != 200 || r.JSON(t)["hookNameEffective"] != "api-hook-2" {
		t.Fatalf("rename binding: %d %s", r.Status, r.Body)
	}
	fp.mu.Lock()
	if fp.updates != 0 || fp.hookName != "api-hook" {
		t.Fatalf("UpdateBinding must not touch remote hook: updates=%d name=%q", fp.updates, fp.hookName)
	}
	fp.mu.Unlock()
	r = app.do(reqOpts{method: "POST", path: "/api/v1/me/repositories/" + bindID + "/hook"})
	if r.Status != 200 {
		t.Fatalf("re-register hook: %d %s", r.Status, r.Body)
	}
	fp.mu.Lock()
	if fp.updates != 1 || fp.hookName != "api-hook-2" {
		t.Fatalf("platform hook name on re-register: updates=%d name=%q", fp.updates, fp.hookName)
	}
	fp.mu.Unlock()

	// Empty string clears the custom name back to the auto default.
	r = app.do(reqOpts{method: "PUT", path: "/api/v1/me/repositories/" + bindID, body: map[string]any{"hookName": ""}})
	if r.Status != 200 {
		t.Fatalf("clear hookName: %d %s", r.Status, r.Body)
	}
	cleared := r.JSON(t)
	if cleared["hookNameEffective"] != "gitage-o/r-master" {
		t.Fatalf("cleared hookNameEffective = %v", cleared["hookNameEffective"])
	}
	if v, ok := cleared["hookName"]; ok && v != "" {
		t.Fatalf("cleared hookName should be empty/omitted, got %v", v)
	}
	if r = app.do(reqOpts{method: "POST", path: "/api/v1/me/repositories/" + bindID + "/hook"}); r.Status != 200 {
		t.Fatalf("re-register after clear: %d %s", r.Status, r.Body)
	}
	fp.mu.Lock()
	if fp.updates != 2 || fp.hookName != "gitage-o/r-master" {
		t.Fatalf("platform hook name after clear: updates=%d name=%q", fp.updates, fp.hookName)
	}
	fp.mu.Unlock()
}
