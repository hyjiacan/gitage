package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gitage/internal/model"
	"gitage/internal/store"
)

type hookNamePlatformState struct {
	mu         sync.Mutex
	hookID     string
	hookURL    string
	hookName   string
	hookSecret string
	creates    int
	updates    int
	reqs       []map[string]any
}

func newHookNamePlatform(t *testing.T, initialURL, initialName string) (*httptest.Server, *hookNamePlatformState) {
	t.Helper()
	st := &hookNamePlatformState{hookID: "42", hookURL: initialURL, hookName: initialName}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		switch {
		case r.URL.Path == "/api/v1/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "hookuser"})
		case r.Method == "GET" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			if st.hookURL == "" {
				_ = json.NewEncoder(w).Encode([]any{})
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id":     st.hookID,
				"name":   st.hookName,
				"config": map[string]any{"url": st.hookURL},
			}})
		case r.Method == "POST" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			body := decodeHookNameRequest(t, r)
			cfg, _ := body["config"].(map[string]any)
			st.reqs = append(st.reqs, body)
			st.hookID = "43"
			st.hookName, _ = body["name"].(string)
			st.hookURL, _ = cfg["url"].(string)
			st.hookSecret, _ = cfg["secret"].(string)
			st.creates++
			_ = json.NewEncoder(w).Encode(map[string]any{"id": st.hookID})
		case r.Method == "PATCH" && strings.HasPrefix(r.URL.Path, "/api/v1/repos/o/r/hooks/"):
			body := decodeHookNameRequest(t, r)
			cfg, _ := body["config"].(map[string]any)
			st.reqs = append(st.reqs, body)
			st.hookName, _ = body["name"].(string)
			st.hookURL, _ = cfg["url"].(string)
			st.hookSecret, _ = cfg["secret"].(string)
			st.updates++
			_ = json.NewEncoder(w).Encode(map[string]any{"id": st.hookID})
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/v1/repos/o/r/hooks/"):
			st.hookURL = ""
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, st
}

func decodeHookNameRequest(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode hook body %q: %v", string(raw), err)
	}
	return body
}

func (s *hookNamePlatformState) snapshot() (creates, updates int, hookName, hookURL, hookSecret string, reqs []map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.creates, s.updates, s.hookName, s.hookURL, s.hookSecret, append([]map[string]any(nil), s.reqs...)
}

func TestBindingHookNameValidationAndSemantics(t *testing.T) {
	cfg := testConfig(t)
	cfg.Hook.AutoSync = boolPtr(false)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	admin := createTestAdmin(t, st, cfg)
	ps := NewPlatformService(st, cfg, box, testLogger())

	var mu sync.Mutex
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		if r.URL.Path == "/api/v1/user" {
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "hookuser"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	cred, err := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: model.PlatformGitea, BaseURL: srv.URL, Name: "c", Secret: "secret-token"})
	if err != nil {
		t.Fatalf("create credential: %v", err)
	}

	// Create validation: overlong and control characters return 400-class errors.
	longName := strings.Repeat("a", model.HookNameMaxRunes+1)
	for _, bad := range []string{longName, "line\nbreak", "tab\tname", "cr\rname"} {
		_, _, err := ps.CreateBinding(admin, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "master", HookName: bad}, "")
		if err == nil || model.AsAPIError(err).HTTPStatus != 400 {
			t.Fatalf("create hookName %q should return 400, got %v", bad, err)
		}
	}

	// Create: absent/blank hookName => auto default; response exposes both fields.
	autoBinding, _, err := ps.CreateBinding(admin, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "master", HookName: "   "}, "")
	if err != nil {
		t.Fatalf("create auto binding: %v", err)
	}
	if autoBinding.HookName != "" || autoBinding.HookNameEffective != "gitage-o/r-master" {
		t.Fatalf("auto binding hook name fields = %+v", autoBinding)
	}

	customBinding, _, err := ps.CreateBinding(admin, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "dev", HookName: "  My-Hook  "}, "")
	if err != nil {
		t.Fatalf("create custom binding: %v", err)
	}
	if customBinding.HookName != "My-Hook" || customBinding.HookNameEffective != "My-Hook" {
		t.Fatalf("custom binding hook name fields = %+v", customBinding)
	}

	// List returns both hookName and read-only hookNameEffective.
	list, err := ps.ListBindings(admin, true, "", "")
	if err != nil || len(list) != 2 {
		t.Fatalf("list bindings: %+v %v", list, err)
	}
	byID := map[string]model.RepositoryBinding{}
	for _, b := range list {
		byID[b.ID] = b
	}
	if b := byID[autoBinding.ID]; b.HookName != "" || b.HookNameEffective != "gitage-o/r-master" {
		t.Fatalf("list auto binding hook name fields = %+v", b)
	}
	if b := byID[customBinding.ID]; b.HookName != "My-Hook" || b.HookNameEffective != "My-Hook" {
		t.Fatalf("list custom binding hook name fields = %+v", b)
	}

	// Update semantics: nil => unchanged, empty/blank => clear to auto, non-empty => set.
	if _, err := ps.UpdateBinding(admin, "1.1.1.1", customBinding.ID, BindingUpdateInput{Visibility: stringPtrBinding("public")}); err != nil {
		t.Fatalf("update without hookName: %v", err)
	}
	got, _ := ps.GetBindingForActor(admin, customBinding.ID)
	if got.HookName != "My-Hook" || got.HookNameEffective != "My-Hook" {
		t.Fatalf("omitted hookName should not change: %+v", got)
	}

	if _, err := ps.UpdateBinding(admin, "1.1.1.1", customBinding.ID, BindingUpdateInput{HookName: stringPtrBinding("  renamed  ")}); err != nil {
		t.Fatalf("update rename hookName: %v", err)
	}
	got, _ = ps.GetBindingForActor(admin, customBinding.ID)
	if got.HookName != "renamed" || got.HookNameEffective != "renamed" {
		t.Fatalf("rename hookName wrong: %+v", got)
	}

	// Updating branch while auto name is active changes the effective default name.
	if _, err := ps.UpdateBinding(admin, "1.1.1.1", autoBinding.ID, BindingUpdateInput{Branch: "release/v1"}); err != nil {
		t.Fatalf("update branch: %v", err)
	}
	got, _ = ps.GetBindingForActor(admin, autoBinding.ID)
	if got.HookNameEffective != "gitage-o/r-release/v1" {
		t.Fatalf("auto effective name after branch change = %q", got.HookNameEffective)
	}

	// Clearing (empty or whitespace) reverts to the auto default.
	for _, clear := range []string{"", "   "} {
		if _, err := ps.UpdateBinding(admin, "1.1.1.1", customBinding.ID, BindingUpdateInput{HookName: stringPtrBinding(clear)}); err != nil {
			t.Fatalf("clear hookName %q: %v", clear, err)
		}
		got, _ = ps.GetBindingForActor(admin, customBinding.ID)
		if got.HookName != "" || got.HookNameEffective != "gitage-o/r-dev" {
			t.Fatalf("cleared hookName %q -> %+v", clear, got)
		}
		if _, err := ps.UpdateBinding(admin, "1.1.1.1", customBinding.ID, BindingUpdateInput{HookName: stringPtrBinding("set-again")}); err != nil {
			t.Fatalf("set hookName: %v", err)
		}
	}

	// Update validation: overlong and control characters return 400.
	for _, bad := range []string{longName, "bad\nname", "bad\tname"} {
		_, err := ps.UpdateBinding(admin, "1.1.1.1", customBinding.ID, BindingUpdateInput{HookName: stringPtrBinding(bad)})
		if err == nil || model.AsAPIError(err).HTTPStatus != 400 {
			t.Fatalf("update hookName %q should return 400, got %v", bad, err)
		}
	}

	// UpdateBinding only writes the database: even with hook.auto_sync enabled it
	// must not touch the platform hook APIs.
	cfg.Hook.AutoSync = boolPtr(true)
	before := 0
	mu.Lock()
	before = hits
	mu.Unlock()
	if _, err := ps.UpdateBinding(admin, "1.1.1.1", customBinding.ID, BindingUpdateInput{HookName: stringPtrBinding("no-remote-sync")}); err != nil {
		t.Fatalf("update before no-sync assertion: %v", err)
	}
	time.Sleep(120 * time.Millisecond)
	mu.Lock()
	after := hits
	mu.Unlock()
	if after != before {
		t.Fatalf("UpdateBinding should not call platform remote: hits %d -> %d", before, after)
	}
}

func TestRegisterHookNameSyncAndUrlMatching(t *testing.T) {
	cfg := testConfig(t)
	cfg.Hook.AutoSync = boolPtr(false)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	admin := createTestAdmin(t, st, cfg)
	ps := NewPlatformService(st, cfg, box, testLogger())

	// Existing hook matches by normalized URL (trailing slash/query removed) even
	// though its remote name is stale; RegisterHook must update it, not create.
	srv, state := newHookNamePlatform(t, "http://test.local/hook/?legacy=1", "old-remote-name")
	cred, err := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: model.PlatformGitea, BaseURL: srv.URL, Name: "c", Secret: "pat-123456"})
	if err != nil {
		t.Fatalf("create credential: %v", err)
	}
	b, _, err := ps.CreateBinding(admin, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "master", HookName: "custom-initial"}, "")
	if err != nil {
		t.Fatalf("create binding: %v", err)
	}

	updated, secret, err := ps.RegisterHook(admin, "1.1.1.1", b.ID, "")
	if err != nil {
		t.Fatalf("register hook: %v", err)
	}
	creates, updates, remoteName, remoteURL, remoteSecret, _ := state.snapshot()
	if creates != 0 || updates != 1 {
		t.Fatalf("URL-matched hook should be updated, not created: creates=%d updates=%d", creates, updates)
	}
	if remoteName != "custom-initial" || updated.WebhookID != "42" || updated.HookURL != "http://test.local/hook/" {
		t.Fatalf("remote hook after register: name=%q binding=%+v", remoteName, updated)
	}
	if remoteSecret != secret || remoteURL != "http://test.local/hook/" {
		t.Fatalf("remote hook secret/url mismatch: secret=%v url=%q", remoteSecret == secret, remoteURL)
	}

	// Rename via UpdateBinding does not touch remote; RegisterHook pushes the new name.
	if _, err := ps.UpdateBinding(admin, "1.1.1.1", b.ID, BindingUpdateInput{HookName: stringPtrBinding("custom-renamed")}); err != nil {
		t.Fatalf("rename binding: %v", err)
	}
	creates, updates, remoteName, _, _, _ = state.snapshot()
	if creates != 0 || updates != 1 || remoteName != "custom-initial" {
		t.Fatalf("UpdateBinding should not sync remote: creates=%d updates=%d name=%q", creates, updates, remoteName)
	}
	if _, _, err := ps.RegisterHook(admin, "1.1.1.1", b.ID, ""); err != nil {
		t.Fatalf("re-register after rename: %v", err)
	}
	creates, updates, remoteName, _, _, _ = state.snapshot()
	if creates != 0 || updates != 2 || remoteName != "custom-renamed" {
		t.Fatalf("re-register should reuse URL-matched hook id and rename: creates=%d updates=%d name=%q", creates, updates, remoteName)
	}

	// Clearing the custom name and re-registering writes the auto default name.
	if _, err := ps.UpdateBinding(admin, "1.1.1.1", b.ID, BindingUpdateInput{HookName: stringPtrBinding("")}); err != nil {
		t.Fatalf("clear custom name: %v", err)
	}
	if _, _, err := ps.RegisterHook(admin, "1.1.1.1", b.ID, ""); err != nil {
		t.Fatalf("re-register after clear: %v", err)
	}
	creates, updates, remoteName, _, _, _ = state.snapshot()
	if creates != 0 || updates != 3 || remoteName != "gitage-o/r-master" {
		t.Fatalf("cleared name should sync default: creates=%d updates=%d name=%q", creates, updates, remoteName)
	}
}

func TestHookRegisterAuditRecordsTruncatedNameWithoutSecret(t *testing.T) {
	cfg := testConfig(t)
	cfg.Hook.AutoSync = boolPtr(false)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	admin := createTestAdmin(t, st, cfg)
	ps := NewPlatformService(st, cfg, box, testLogger())

	srv, state := newHookNamePlatform(t, "", "")
	cred, err := ps.CreateCredential(admin, "1.1.1.1", CredentialInput{Platform: model.PlatformGitea, BaseURL: srv.URL, Name: "c", Secret: "pat-123456"})
	if err != nil {
		t.Fatalf("create credential: %v", err)
	}
	longName := strings.Repeat("hook-name-", 10) // 100 ASCII runes
	if len([]rune(longName)) != model.HookNameMaxRunes {
		t.Fatalf("test long name length = %d", len([]rune(longName)))
	}
	b, _, err := ps.CreateBinding(admin, "1.1.1.1", BindingInput{CredentialID: cred.ID, Owner: "o", Repo: "r", Branch: "master", HookName: longName}, "")
	if err != nil {
		t.Fatalf("create binding with 100-rune name: %v", err)
	}
	_, secret, err := ps.RegisterHook(admin, "1.1.1.1", b.ID, "")
	if err != nil {
		t.Fatalf("register hook: %v", err)
	}
	_, _, remoteName, _, _, _ := state.snapshot()
	if remoteName != longName {
		t.Fatalf("remote hook should receive full validated name: got %q", remoteName)
	}
	logs, _, err := st.ListAuditLogs(store.AuditFilter{Action: "hook.register", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list audit logs: %v", err)
	}
	if len(logs) == 0 {
		t.Fatal("expected hook.register audit log")
	}
	var detail string
	for _, a := range logs {
		if a.Result == "success" {
			detail = a.Detail
			break
		}
	}
	if detail == "" {
		t.Fatal("expected successful hook.register audit detail")
	}
	if !strings.Contains(detail, "hookId=43") || !strings.Contains(detail, "name=") {
		t.Fatalf("audit detail missing hook id/name: %q", detail)
	}
	if strings.Contains(detail, longName) {
		t.Fatalf("audit detail should truncate long hook name: %q", detail)
	}
	wantPrefix := longName[:hookAuditNameMaxRunes] + "…"
	if !strings.Contains(detail, wantPrefix) {
		t.Fatalf("audit detail %q should contain truncated name prefix %q", detail, wantPrefix)
	}
	if secret == "" || strings.Contains(detail, secret) {
		t.Fatalf("audit detail must not contain webhook secret: %q", detail)
	}
}

func stringPtrBinding(s string) *string { return &s }
