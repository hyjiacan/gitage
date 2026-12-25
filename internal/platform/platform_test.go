package platform

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitage/internal/model"
)

func TestLoadConfigDefaultsIgnoreEnv(t *testing.T) {
	// Environment variables must not override configuration; config file is the single source.
	t.Setenv("GITAGE_SERVER_PORT", "2097")
	t.Setenv("GITAGE_MASTER_KEY", "env-key")
	t.Setenv("GITAGE_FILE_INFO_MODE", "lazy")
	t.Setenv("GITAGE_DEPLOY_MAX_CONCURRENT", "5")
	cfg, err := LoadConfig("")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Server.Port != 1997 || cfg.Security.MasterKey != "" || cfg.FileInfo.Mode != "indexed" || cfg.Deploy.MaxConcurrent != 3 {
		t.Fatalf("config should use defaults and ignore env: %+v", cfg)
	}
	if !cfg.CookieSecureEnabled() || !cfg.LocalAuthEnabled() {
		t.Fatal("expected secure cookie and local auth defaults")
	}
}

func TestLoadConfigYAMLAndRelativePaths(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	yamlContent := `server:
  host: 127.0.0.1
  port: 18888
  public_url: https://g.example.com/
paths:
  project_root: myprojects
  checkout_root: myrepos
  log_dir: mylogs
  data_dir: mydata
security:
  cookie_secure: false
preview:
  kkfileview_url: http://kk.example.com/
file_info:
  mode: indexed
`
	if err := os.WriteFile(p, []byte(yamlContent), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(p)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Server.PublicURL != "https://g.example.com" || cfg.Preview.KKFileViewURL != "http://kk.example.com" {
		t.Fatalf("urls not normalized: %q %q", cfg.Server.PublicURL, cfg.Preview.KKFileViewURL)
	}
	if cfg.Paths.ProjectRoot != filepath.Join(dir, "myprojects") {
		t.Fatalf("relative path not resolved: %s", cfg.Paths.ProjectRoot)
	}
	if cfg.Database.Path != filepath.Join(dir, "mydata", "gitage.db") {
		t.Fatalf("default database path wrong: %s", cfg.Database.Path)
	}
	if cfg.CookieSecureEnabled() {
		t.Fatal("cookie_secure false not respected")
	}
}

func TestLoadConfigInvalid(t *testing.T) {
	if _, err := LoadConfig(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("expected error for missing config file")
	}
}

func TestLDAPStartTLSConfigDefaultAndOverride(t *testing.T) {
	cfg, err := LoadConfig("")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Auth.LDAP.StartTLS {
		t.Fatal("start_tls should default to false so ldap:// works in plaintext unless explicitly enabled")
	}

	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte("auth:\n  ldap:\n    url: ldap://ldap.example.com:389\n    start_tls: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(p)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.Auth.LDAP.StartTLS || cfg.Auth.LDAP.URL != "ldap://ldap.example.com:389" {
		t.Fatalf("ldap start_tls override not applied: %+v", cfg.Auth.LDAP)
	}
}

func TestHookVerifySignatureConfigDefaultAndOverride(t *testing.T) {
	cfg, err := LoadConfig("")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.HookVerifySignature() {
		t.Fatal("hook.verify_signature should default to true")
	}

	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte("hook:\n  verify_signature: false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(p)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.HookVerifySignature() {
		t.Fatal("explicit hook.verify_signature false not applied")
	}
	// Other hook defaults survive an explicit false.
	if !cfg.HookAutoSync() {
		t.Fatal("hook.auto_sync default should remain true")
	}

	// A file that omits verify_signature keeps the secure default.
	p2 := filepath.Join(dir, "config2.yaml")
	if err := os.WriteFile(p2, []byte("hook:\n  auto_sync: false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(p2)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.HookVerifySignature() || cfg.HookAutoSync() {
		t.Fatalf("hook defaults wrong: verify=%v autoSync=%v", cfg.HookVerifySignature(), cfg.HookAutoSync())
	}
}

func TestSecretBox(t *testing.T) {
	box, err := NewSecretBox("test-master-key")
	if err != nil {
		t.Fatal(err)
	}
	if !box.Enabled() || box.KeyID() == "" {
		t.Fatal("expected enabled box with key id")
	}
	env, err := box.Encrypt("my-secret-token", "cred_1", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(env, "v1:"+box.KeyID()+":") {
		t.Fatalf("unexpected envelope: %s", env)
	}
	if strings.Contains(env, "my-secret-token") {
		t.Fatal("plaintext leaked in envelope")
	}
	plain, err := box.Decrypt(env, "cred_1", "secret")
	if err != nil || plain != "my-secret-token" {
		t.Fatalf("decrypt failed: %q %v", plain, err)
	}
	if _, err := box.Decrypt(env, "cred_2", "secret"); err == nil {
		t.Fatal("expected AAD mismatch error")
	}
	if _, err := box.Decrypt(env, "cred_1", "webhook_secret"); err == nil {
		t.Fatal("expected field AAD mismatch error")
	}
	// Tampering fails.
	parts := strings.Split(env, ":")
	parts[3] = "AAAA" + parts[3][4:]
	if _, err := box.Decrypt(strings.Join(parts, ":"), "cred_1", "secret"); err == nil {
		t.Fatal("expected tamper error")
	}
	// Different key fails.
	box2, _ := NewSecretBox("another-key")
	if _, err := box2.Decrypt(env, "cred_1", "secret"); err == nil {
		t.Fatal("expected wrong key error")
	}
	// Disabled box.
	empty, _ := NewSecretBox("")
	if empty.Enabled() {
		t.Fatal("empty key should disable box")
	}
	if _, err := empty.Encrypt("x", "id", "f"); err != model.ErrMasterKeyNeeded {
		t.Fatalf("expected ErrMasterKeyNeeded, got %v", err)
	}
}

func TestSecretBoxKeyFormats(t *testing.T) {
	// hex 64 chars
	hexKey := strings.Repeat("ab", 32)
	b1, err := NewSecretBox(hexKey)
	if err != nil || !b1.Enabled() {
		t.Fatalf("hex key rejected: %v", err)
	}
	// deterministic for arbitrary passphrase
	b2, _ := NewSecretBox("passphrase")
	b3, _ := NewSecretBox("passphrase")
	if b2.KeyID() != b3.KeyID() {
		t.Fatal("key derivation not deterministic")
	}
	env, _ := b2.Encrypt("v", "id", "f")
	if pt, err := b3.Decrypt(env, "id", "f"); err != nil || pt != "v" {
		t.Fatalf("same passphrase must decrypt: %v", err)
	}
}

func TestMaskAndIDs(t *testing.T) {
	masked, last4 := MaskSecret("abcdef123456")
	if masked != "••••••••3456" || last4 != "3456" {
		t.Fatalf("unexpected mask: %q %q", masked, last4)
	}
	if id := NewID("cred"); !strings.HasPrefix(id, "cred_") || len(id) < 10 {
		t.Fatalf("unexpected id: %s", id)
	}
	if HashSessionID("abc") == HashSessionID("abd") {
		t.Fatal("session hash collision")
	}
}

func TestRedaction(t *testing.T) {
	q := RedactQuery("secret=abc123&foo=bar&token=xyz&access_token=123")
	if strings.Contains(q, "abc123") || strings.Contains(q, "xyz") || strings.Contains(q, "123") {
		t.Fatalf("query secrets not redacted: %s", q)
	}
	if !strings.Contains(q, "foo=bar") {
		t.Fatalf("non-secret query lost: %s", q)
	}
	s := RedactString("clone https://user:supersecret@host/repo.git failed with tok_123", "tok_123")
	if strings.Contains(s, "supersecret") || strings.Contains(s, "tok_123") || !strings.Contains(s, "***@host") {
		t.Fatalf("string not redacted: %s", s)
	}
	if len(SanitizeErrorSummary(strings.Repeat("x", 3000))) > 2010 {
		t.Fatal("summary not truncated")
	}
}

func TestEncodingDecode(t *testing.T) {
	// UTF-8 plain
	text, enc := DecodeText([]byte("hello 世界"))
	if text != "hello 世界" || enc != "utf-8" {
		t.Fatalf("utf8 decode: %q %q", text, enc)
	}
	// UTF-8 BOM
	text, enc = DecodeText(append([]byte{0xEF, 0xBB, 0xBF}, []byte("bom text")...))
	if text != "bom text" || enc != "utf-8" {
		t.Fatalf("utf8 bom decode: %q %q", text, enc)
	}
	// UTF-16LE BOM
	u16 := []byte{0xFF, 0xFE, 'h', 0, 'i', 0}
	text, enc = DecodeText(u16)
	if text != "hi" || enc != "utf-16le" {
		t.Fatalf("utf16le decode: %q %q", text, enc)
	}
	// GB18030 ("中文" in GBK)
	gbk := []byte{0xD6, 0xD0, 0xCE, 0xC4}
	text, enc = DecodeText(gbk)
	if text != "中文" || enc != "gb18030" {
		t.Fatalf("gbk decode: %q %q", text, enc)
	}
	name, bom, valid := DetectEncoding(gbk)
	if name != "gb18030" || bom || valid {
		t.Fatalf("detect gbk: %s %v %v", name, bom, valid)
	}
}

func TestPreviewAndMime(t *testing.T) {
	cases := map[string]string{
		".docx": model.PreviewOffice, ".xlsx": model.PreviewOffice, ".pptx": model.PreviewOffice,
		".vsdx": model.PreviewOffice, ".xmind": model.PreviewOffice,
		".pdf": model.PreviewPDF, ".png": model.PreviewImage, ".jpg": model.PreviewImage,
		".svg": model.PreviewSVG, ".md": model.PreviewMarkdown, ".markdown": model.PreviewMarkdown,
		".txt": model.PreviewText, ".js": model.PreviewCode, ".json": model.PreviewCode, ".sql": model.PreviewCode,
		".zip": model.PreviewDownload, ".bin": model.PreviewDownload,
	}
	for ext, want := range cases {
		if got := PreviewTypeOf(ext); got != want {
			t.Errorf("PreviewTypeOf(%q)=%q want %q", ext, got, want)
		}
	}
	if got := PreviewTypeOf("docs/readme.md"); got != model.PreviewMarkdown {
		t.Errorf("PreviewTypeOf(path) = %q", got)
	}
	if MIMEOf(".png") != "image/png" || MIMEOf("png") != "image/png" || MIMEOf(".unknownext") != "application/octet-stream" {
		t.Error("MIMEOf mapping wrong")
	}
	if !IsActiveContentMIME("image/svg+xml") || !IsActiveContentMIME("text/html; charset=utf-8") || IsActiveContentMIME("image/png") {
		t.Error("active content MIME detection wrong")
	}
	if !CatalogIncluded(".md") || !CatalogIncluded(".pdf") || !CatalogIncluded(".docx") || CatalogIncluded(".js") || CatalogIncluded(".zip") {
		t.Error("catalog inclusion wrong")
	}
	if !IsMarkdownHeuristic("# Title\n\n- item") || IsMarkdownHeuristic("plain text only") {
		t.Error("markdown heuristic wrong")
	}
}

func TestValidateRelPathAndSafeJoin(t *testing.T) {
	valid := []string{"", "a", "a/b.txt", ".assets/img.png", "中文/文件.md", "guide.md"}
	for _, p := range valid {
		if err := ValidateRelPath(p, true); err != nil {
			t.Errorf("ValidateRelPath(%q) unexpected error: %v", p, err)
		}
	}
	invalid := []string{"../x", "a/../b", "/abs", "a\\b", "C:/x", "a//b", "a/./b", "bad\x00name", "a/b.", "a/b ", "CON", "a/b:c", "a*b", "a?b", "a|b"}
	for _, p := range invalid {
		if err := ValidateRelPath(p, true); err == nil {
			t.Errorf("ValidateRelPath(%q) expected error", p)
		}
	}
	if err := ValidateRelPath("", false); err == nil {
		t.Error("empty should be rejected when allowEmpty=false")
	}
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "sub", "a.txt"), []byte("ok"), 0o644)
	got, err := SafeJoin(root, "sub/a.txt")
	if err != nil || !strings.HasSuffix(filepath.ToSlash(got), "sub/a.txt") {
		t.Fatalf("SafeJoin valid: %q %v", got, err)
	}
	if _, err := SafeJoin(root, "../../etc/passwd"); err == nil {
		t.Fatal("SafeJoin should reject traversal")
	}
	// Symlink escape (skip when symlink creation is not permitted).
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("s"), 0o644); err == nil {
		if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err == nil {
			if _, err := SafeJoin(root, "link.txt"); err == nil {
				t.Fatal("SafeJoin should reject symlink escape")
			}
		}
	}
}

func TestIgnoreMatcherAndCopyTree(t *testing.T) {
	m, err := NewIgnoreMatcher([]string{"node_modules", "dist/**", "*.log", "/secret.txt", "docs\\tmp"})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		"node_modules":      true,
		"a/node_modules":    true,
		"node_modules/x.js": true,
		"dist/a.js":         true,
		"a.log":             true,
		"sub/b.log":         true,
		"secret.txt":        true,
		"sub/secret.txt":    false,
		"docs/tmp":          true,
		"docs/tmp/file.txt": false,
		"src/main.go":       false,
	}
	for p, want := range cases {
		if got := m.Match(p, false); got != want {
			t.Errorf("Match(%q)=%v want %v", p, got, want)
		}
	}
	if _, err := NewIgnoreMatcher([]string{"[invalid"}); err == nil {
		t.Fatal("expected invalid pattern error")
	}

	src := t.TempDir()
	dst := t.TempDir()
	mustWrite := func(rel, content string) {
		p := filepath.Join(src, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("gitage.config.json", `{"type":"markdown"}`)
	mustWrite("gitage.push.json", `{}`)
	mustWrite("docs/index.md", "# hi")
	mustWrite(".git/config", "gitdir")
	mustWrite(".git/HEAD", "ref")
	mustWrite("docs/tmp/ignored.md", "x")
	mustWrite("docs/keep.md", "keep")
	mustWrite("docs/note.log", "log")
	count, err := CopyTreeWithIgnore(src, dst, []string{"docs/tmp", "*.log", "gitage.config.json", "gitage.push.json"})
	if err != nil {
		t.Fatalf("copy: %v", err)
	}
	check := func(rel string, want bool) {
		_, err := os.Stat(filepath.Join(dst, filepath.FromSlash(rel)))
		exists := err == nil
		if exists != want {
			t.Errorf("dst %s exists=%v want %v", rel, exists, want)
		}
	}
	check("gitage.config.json", true)
	check("gitage.push.json", true)
	check("docs/index.md", true)
	check("docs/keep.md", true)
	check(".git/config", false)
	check("docs/tmp/ignored.md", false)
	check("docs/note.log", false)
	if count != 4 {
		t.Errorf("copied count = %d, want 4", count)
	}
}

func TestCloneURLAndAskpass(t *testing.T) {
	if got := DeriveCloneURL("gitea", "https://git.example.com/", "o", "r"); got != "https://git.example.com/o/r.git" {
		t.Errorf("gitea clone url: %s", got)
	}
	if got := DeriveCloneURL("github", "https://api.github.com", "o", "r"); got != "https://github.com/o/r.git" {
		t.Errorf("github clone url: %s", got)
	}
	if got := DeriveCloneURL("github", "https://ghe.example.com/api/v3", "o", "r"); got != "https://ghe.example.com/o/r.git" {
		t.Errorf("github enterprise clone url: %s", got)
	}
	if got := DeriveCloneURL("gitlab", "https://gitlab.example.com", "o", "r"); got != "https://gitlab.example.com/o/r.git" {
		t.Errorf("gitlab clone url: %s", got)
	}
	t.Setenv("GITAGE_GIT_USERNAME", "user1")
	t.Setenv("GITAGE_GIT_PASSWORD", "pass1")
	if AskpassAnswer("Username for 'https://x':") != "user1" {
		t.Error("askpass username")
	}
	if AskpassAnswer("Password for 'https://x':") != "pass1" {
		t.Error("askpass password")
	}
	r := &GitRunner{AskpassPath: "/tmp/askpass"}
	env := r.Env(&GitCredential{Username: "u", Password: "secretpw"})
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "GIT_TERMINAL_PROMPT=1") || !strings.Contains(joined, "GIT_TERMINAL_PROMPT=0") {
		t.Error("terminal prompt not disabled")
	}
	if !strings.Contains(joined, "GIT_ASKPASS=/tmp/askpass") || !strings.Contains(joined, "GITAGE_GIT_PASSWORD=secretpw") {
		t.Error("askpass env missing")
	}
	if !strings.Contains(joined, "GITAGE_ASKPASS=1") {
		t.Error("binary askpass mode expected for non-script path")
	}
	// argv never contains credentials because Run only takes explicit args; verify helper defaults.
	c := GitCredentialFor("gitlab", model.AuthToken, "", "tok")
	if c.Username != "oauth2" || c.Password != "tok" {
		t.Errorf("gitlab token credential: %+v", c)
	}
	c = GitCredentialFor("gitea", model.AuthBasic, "u", "p")
	if c.Username != "u" || c.Password != "p" {
		t.Errorf("basic credential: %+v", c)
	}
}

func TestLegacyParsing(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config")
	_ = os.WriteFile(cfgPath, []byte("# comment\nHOST = 127.0.0.1\nPORT = 1997\nGIT_USERNAME = teamcity\nPLACEHOLDER =\n"), 0o644)
	lc, err := ParseLegacyConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if lc.Values["HOST"] != "127.0.0.1" || lc.Values["PORT"] != "1997" || lc.Values["GIT_USERNAME"] != "teamcity" {
		t.Fatalf("legacy config parse wrong: %+v", lc.Values)
	}
	if _, ok := lc.Values["PLACEHOLDER"]; ok {
		t.Fatal("empty value should be skipped")
	}
	tokPath := filepath.Join(dir, "tokens.json")
	_ = os.WriteFile(tokPath, []byte(`{"__storage_meta":{"version":1},"data":[{"id":"1","url":"https://git.example.com/api/v1","username":"u","token":"secret","enabled":true}]}`), 0o644)
	toks, err := ParseLegacyTokens(tokPath)
	if err != nil || len(toks) != 1 || toks[0].Token != "secret" {
		t.Fatalf("tokens parse: %+v %v", toks, err)
	}
	if InferPlatform("https://github.com/x") != "github" || InferPlatform("https://gitlab.x") != "gitlab" || InferPlatform("https://gogs.x") != "gogs" || InferPlatform("https://x") != "gitea" {
		t.Fatal("platform inference wrong")
	}
	if NormalizeHookURL("https://x/hook/?secret=abc") != "https://x/hook" {
		t.Fatal("NormalizeHookURL wrong")
	}
}

func TestWriteFileAtomicAndRenameRetry(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := WriteFileAtomic(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	if !bytes.Equal(data, []byte("hello")) {
		t.Fatal("atomic write content mismatch")
	}
	if err := RenameWithRetry(filepath.Join(dir, "nope"), filepath.Join(dir, "x"), 2); err == nil {
		t.Fatal("expected rename error for missing source")
	}
}
