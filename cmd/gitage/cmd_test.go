package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	w.Close()
	os.Stdout = old
	return <-done
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateImportsTokensAndValidatesProjects(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	writeTestFile(t, filepath.Join(legacy, "config"), "# old config\nHOST = 0.0.0.0\nPORT = 1997\nPROJECT_ROOT_PATH = projects\nPROJECT_ROOT_URL = ignored\nGIT_USERNAME = teamcity\nGIT_PASSWORD = super-secret-old-password\nKK_FILE_VIEW = http://kk.local:8012\nENABLE_FILE_INFO = true\n")
	writeTestFile(t, filepath.Join(legacy, "storage", "tokens.json"), `{"__storage_meta":{"version":1},"data":[
		{"id":"t1","url":"https://git.example.com/api/v1","username":"alice","token":"plain-token-abc12345","enabled":true},
		{"id":"t2","url":"https://github.com","username":"bob","token":"ghp_plain_token_9876","enabled":true},
		{"id":"t3","url":"","username":"x","token":"bad","enabled":true}
	]}`)
	// projects fixture with anomalies
	writeTestFile(t, filepath.Join(legacy, "projects", "o", "r", "master", "gitage.push.json"), `{"ref":"refs/heads/master"}`)
	writeTestFile(t, filepath.Join(legacy, "projects", "o", "r", "master", "gitage.config.json"), `{"type":"markdown"}`)
	writeTestFile(t, filepath.Join(legacy, "projects", "o", "r", "master", "docs", "index.md"), "# hi")
	writeTestFile(t, filepath.Join(legacy, "projects", "o", "r", "feature~x", "gitage.push.json"), `{"ref":"refs/heads/feature/x"}`)
	writeTestFile(t, filepath.Join(legacy, "projects", "#pending#", "o#r#master"), "pending")
	writeTestFile(t, filepath.Join(legacy, "projects", "o", "r", "master", ".git", "HEAD"), "ref")
	writeTestFile(t, filepath.Join(legacy, "projects", "o", "broken", "master", "gitage.push.json"), "not-json")

	newCfgPath := filepath.Join(root, "config.yaml")
	writeTestFile(t, newCfgPath, "security:\n  master_key: migrate-test-key\n")

	// Dry-run first: no DB created, output has no plaintext tokens.
	cfg, err := platform.LoadConfig(newCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if code := runMigrate([]string{"--legacy-root", legacy, "--config", newCfgPath, "--dry-run"}); code != 0 {
			t.Errorf("dry-run exit code %d", code)
		}
	})
	if _, err := os.Stat(cfg.Database.Path); err == nil {
		t.Error("dry-run should not create database")
	}
	if strings.Contains(out, "plain-token-abc12345") || strings.Contains(out, "ghp_plain_token_9876") || strings.Contains(out, "super-secret-old-password") {
		t.Errorf("dry-run leaked plaintext secret: %s", out)
	}
	if !strings.Contains(out, "token 尾号 2345") {
		t.Errorf("dry-run should show masked token tail: %s", out)
	}
	if !strings.Contains(out, "GIT_USERNAME/GIT_PASSWORD") {
		t.Errorf("dry-run should warn about git credentials: %s", out)
	}
	if !strings.Contains(out, "#pending#") || !strings.Contains(out, "内嵌 .git") || !strings.Contains(out, "多级分支") {
		t.Errorf("project anomalies not reported: %s", out)
	}

	// Real run imports tokens encrypted and is idempotent.
	out = captureStdout(t, func() {
		if code := runMigrate([]string{"--legacy-root", legacy, "--config", newCfgPath}); code != 0 {
			t.Errorf("migrate exit code %d", code)
		}
	})
	if strings.Contains(out, "plain-token-abc12345") || strings.Contains(out, "ghp_plain_token_9876") {
		t.Errorf("migrate leaked plaintext token: %s", out)
	}
	st, err := store.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	views, err := st.ListCredentials("")
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 2 {
		t.Fatalf("expected 2 imported credentials, got %d: %+v", len(views), views)
	}
	byName := map[string]model.CredentialView{}
	for _, v := range views {
		byName[v.Name] = v
		if v.Username == "" || v.BaseURL == "" {
			t.Errorf("credential fields missing: %+v", v)
		}
	}
	if _, ok := byName["legacy-alice@git.example.com"]; !ok {
		t.Errorf("missing gitea legacy credential: %+v", byName)
	}
	if v, ok := byName["legacy-bob@github.com"]; !ok || v.Platform != "github" {
		t.Errorf("github legacy credential wrong: %+v", v)
	}
	// Secrets encrypted at rest with master key.
	var enc string
	if err := st.DB.QueryRow(`SELECT secret_enc FROM platform_credential WHERE name = ?`, "legacy-alice@git.example.com").Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "v1:") || strings.Contains(enc, "plain-token") {
		t.Errorf("not encrypted at rest: %s", enc)
	}
	box, _ := platform.NewSecretBox("migrate-test-key")
	foundAlice := false
	for _, v := range views {
		if v.Name == "legacy-alice@git.example.com" {
			foundAlice = true
			var e2 string
			_ = st.DB.QueryRow(`SELECT secret_enc FROM platform_credential WHERE id = ?`, v.ID).Scan(&e2)
			pt, err2 := box.Decrypt(e2, v.ID, "secret")
			if err2 != nil || pt != "plain-token-abc12345" {
				t.Errorf("decrypt imported token failed: %q %v", pt, err2)
			}
		}
	}
	if !foundAlice {
		t.Error("alice credential not found")
	}
	st.Close()

	// Second run is idempotent.
	out = captureStdout(t, func() {
		if code := runMigrate([]string{"--legacy-root", legacy, "--config", newCfgPath}); code != 0 {
			t.Errorf("second migrate exit code %d", code)
		}
	})
	if !strings.Contains(out, "已存在，跳过") {
		t.Errorf("second migrate should skip existing: %s", out)
	}
	st2, _ := store.Open(cfg.Database.Path)
	views2, _ := st2.ListCredentials("")
	if len(views2) != 2 {
		t.Errorf("idempotent migration created duplicates: %d", len(views2))
	}
	st2.Close()
}

func TestValidateLegacyProjectsAcceptsConfigCandidates(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		writeTestFile(t, filepath.Join(root, rel), content)
	}
	write("o/json/master/gitage.push.json", `{}`)
	write("o/json/master/gitage.config.json", `{}`)
	write("o/yaml/master/gitage.push.json", `{}`)
	write("o/yaml/master/gitage.config.yaml", "type: markdown\n")
	write("o/toml/master/gitage.push.json", `{}`)
	write("o/toml/master/gitage.config.toml", "type = \"markdown\"\n")
	write("o/missing/master/gitage.push.json", `{}`)

	rep := validateLegacyProjects(root)
	if rep.Branches != 4 {
		t.Fatalf("branches = %d, want 4 (anomalies=%v)", rep.Branches, rep.Anomalies)
	}
	missingCount := 0
	for _, a := range rep.Anomalies {
		if strings.Contains(a, "o/missing/master") {
			missingCount++
			continue
		}
		if strings.Contains(a, "缺少分支内容配置") {
			t.Errorf("unexpected missing-config anomaly for branch with a candidate: %s", a)
		}
	}
	if missingCount != 1 {
		t.Fatalf("expected exactly one missing-config anomaly for o/missing/master, got %d: %v", missingCount, rep.Anomalies)
	}
}

func TestMigrateJSONOutputAndArgErrors(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	writeTestFile(t, filepath.Join(legacy, "config"), "PORT = 1997\n")
	cfgPath := filepath.Join(root, "config.yaml")
	writeTestFile(t, cfgPath, "security:\n  master_key: k\n")
	var out string
	out = captureStdout(t, func() {
		if code := runMigrate([]string{"--legacy-root", legacy, "--config", cfgPath, "--dry-run", "--json"}); code != 0 {
			t.Errorf("json migrate exit %d", code)
		}
	})
	var report map[string]any
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("json output invalid: %v\n%s", err, out)
	}
	if report["legacyRoot"] != legacy {
		t.Errorf("report legacyRoot: %v", report["legacyRoot"])
	}
	mapping := report["configMapping"].(map[string]any)
	if mapping["server.port"] != "1997" {
		t.Errorf("mapping port: %v", mapping)
	}
	if code := runMigrate([]string{"--config", cfgPath}); code != 2 {
		t.Errorf("missing legacy-root should exit 2, got %d", code)
	}
}

func TestInitAdminCommand(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, "config.yaml")
	writeTestFile(t, cfgPath, "security:\n  master_key: init-test-key\n")
	out := captureStdout(t, func() {
		if code := runInitAdmin([]string{"--config", cfgPath, "--username", "root", "--password", "rootpass1"}); code != 0 {
			t.Errorf("init-admin exit %d", code)
		}
	})
	if !strings.Contains(out, "管理员已创建") || strings.Contains(out, "rootpass1") {
		t.Errorf("unexpected init-admin output: %s", out)
	}
	cfg, _ := platform.LoadConfig(cfgPath)
	st, err := store.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	u, err := st.GetUserByUsername("root")
	if err != nil || u == nil || u.Role != model.RoleAdmin {
		t.Fatalf("admin not created: %+v %v", u, err)
	}
	if u.PasswordHash == "" || strings.Contains(u.PasswordHash, "rootpass1") {
		t.Errorf("password hash wrong: %s", u.PasswordHash)
	}
	// Duplicate rejected.
	if code := runInitAdmin([]string{"--config", cfgPath, "--username", "root", "--password", "rootpass1"}); code == 0 {
		t.Error("duplicate init-admin should fail")
	}
	// Short password rejected.
	if code := runInitAdmin([]string{"--config", cfgPath, "--username", "other", "--password", "short"}); code == 0 {
		t.Error("short password init-admin should fail")
	}
}

func TestBuildAppFailClosedWithoutMasterKey(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, "config.yaml")
	writeTestFile(t, cfgPath, "security:\n  master_key: first-key\n")
	cfg, err := platform.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	box, _ := platform.NewSecretBox("first-key")
	enc, _ := box.Encrypt("secret", "cred_1", "secret")
	if err := st.CreateCredential(&model.PlatformCredential{ID: "cred_1", Platform: "gitea", BaseURL: "https://x", AuthType: "token", SecretEnc: enc, Name: "existing"}); err != nil {
		t.Fatal(err)
	}
	st.Close()

	// Now start without master key -> must fail closed.
	noKeyCfgPath := filepath.Join(root, "config-nokey.yaml")
	writeTestFile(t, noKeyCfgPath, "security:\n  master_key: \"\"\n")
	cfg2, err := platform.LoadConfig(noKeyCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	// Point at the same database/paths.
	cfg2.Database.Path = cfg.Database.Path
	log := platform.NopLogger()
	app, err := buildApp(cfg2, log)
	if err == nil {
		if app != nil && app.store != nil {
			app.store.Close()
		}
		t.Fatal("buildApp should fail closed when encrypted secrets exist without master key")
	}
	if !strings.Contains(err.Error(), "主密钥") && !strings.Contains(err.Error(), "fail-closed") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestBuildAppLoadsAuthRuntimeOverrides(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, "config.yaml")
	writeTestFile(t, cfgPath, "security:\n  master_key: startup-test-key\n")
	cfg, err := platform.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	box, _ := platform.NewSecretBox("startup-test-key")
	enc, err := box.Encrypt("startup-secret-value", "setting:auth.oauth2.client_secret", "secret")
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	settings := map[string]string{
		"auth.local.registration_enabled":   "false",
		"auth.oauth2.enabled":               "true",
		"auth.oauth2.auth_url":              "https://oauth.example/auth",
		"auth.oauth2.token_url":             "https://oauth.example/token",
		"auth.oauth2.userinfo_url":          "https://oauth.example/userinfo",
		"auth.oauth2.client_id":             "startup-client",
		"auth.oauth2.client_secret":         enc,
		"auth.oauth2.allowed_email_domains": `["corp.example"]`,
	}
	for k, v := range settings {
		if err := st.SetSetting(k, v); err != nil {
			st.Close()
			t.Fatal(err)
		}
	}
	st.Close()

	app, err := buildApp(cfg, platform.NopLogger())
	if err != nil {
		t.Fatalf("buildApp: %v", err)
	}
	defer app.store.Close()
	if app.cfg.Auth.OAuth2.ClientSecret != "startup-secret-value" {
		t.Errorf("encrypted auth secret not loaded: %q", app.cfg.Auth.OAuth2.ClientSecret)
	}
	if !app.cfg.Auth.OAuth2.Enabled || app.cfg.Auth.OAuth2.ClientID != "startup-client" {
		t.Errorf("auth overrides not loaded: %+v", app.cfg.Auth.OAuth2)
	}
	if app.cfg.LocalRegistrationEnabled() {
		t.Error("registration_enabled=false override not loaded")
	}
	if got := strings.Join(app.cfg.Auth.OAuth2.AllowedEmailDomains, ","); got != "corp.example" {
		t.Errorf("allowed domains override = %q", got)
	}
	active := false
	for _, name := range app.auth.ProviderNames() {
		if name == "oauth2" {
			active = true
		}
	}
	if !active {
		t.Errorf("oauth2 provider not active after startup override load: %v", app.auth.ProviderNames())
	}
}

func TestBuildAppFailClosedOnAuthSecret(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, "config.yaml")
	writeTestFile(t, cfgPath, "security:\n  master_key: initial-secret-key\n")
	cfg, err := platform.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	box, _ := platform.NewSecretBox("initial-secret-key")
	enc, err := box.Encrypt("bind-secret", "setting:auth.ldap.bind_password", "secret")
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if err := st.SetSetting("auth.ldap.bind_password", enc); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	noKeyPath := filepath.Join(root, "config-nokey.yaml")
	writeTestFile(t, noKeyPath, "security:\n  master_key: \"\"\n")
	cfg2, err := platform.LoadConfig(noKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg2.Database.Path = cfg.Database.Path
	app, err := buildApp(cfg2, platform.NopLogger())
	if err == nil {
		if app != nil && app.store != nil {
			app.store.Close()
		}
		t.Fatal("buildApp should fail closed when encrypted auth secrets exist without a master key")
	}
	if !strings.Contains(err.Error(), "主密钥") {
		t.Errorf("unexpected error: %v", err)
	}
}
