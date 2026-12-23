package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRedactionTable(t *testing.T) {
	queryCases := []struct {
		in   string
		want []string
		keep []string
	}{
		{"password=abc123&foo=bar", []string{"abc123"}, []string{"foo=bar", "password=***"}},
		{"passwd=abc123", []string{"abc123"}, []string{"passwd=***"}},
		{"token=xyz", []string{"xyz"}, []string{"token=***"}},
		{"access_token=xyz&access_token_secret=q", []string{"xyz", "q"}, []string{"access_token=***"}},
		{"sig=deadbeef&signature=feed", []string{"deadbeef", "feed"}, []string{"sig=***", "signature=***"}},
		{"key=k123&api_key=k456&apikey=k789", []string{"k123", "k456", "k789"}, []string{"key=***", "api_key=***", "apikey=***"}},
		{"private_token=pt123", []string{"pt123"}, []string{"private_token=***"}},
		{"code=authcode&state=st123", []string{"authcode", "st123"}, []string{"code=***", "state=***"}},
		{"secret=s123&token=t123", []string{"s123", "t123"}, []string{"secret=***", "token=***"}},
	}
	for _, tc := range queryCases {
		got := RedactQuery(tc.in)
		for _, w := range tc.want {
			if strings.Contains(got, w) {
				t.Errorf("RedactQuery(%q) leaked %q: %q", tc.in, w, got)
			}
		}
		for _, k := range tc.keep {
			if !strings.Contains(got, k) {
				t.Errorf("RedactQuery(%q) missing %q: %q", tc.in, k, got)
			}
		}
	}

	stringCases := []struct {
		name    string
		in      string
		secrets []string
		leaks   []string
		keep    []string
	}{
		{"url userinfo", "clone https://user:supersecret@host/repo.git", nil, []string{"supersecret", "user:"}, []string{"https://***@host"}},
		{"embedded query", "GET https://host/api?token=abc123&foo=bar", nil, []string{"abc123"}, []string{"token=***", "foo=bar"}},
		{"explicit secret", "failure with tok_live_123 and more", []string{"tok_live_123"}, []string{"tok_live_123"}, []string{"***"}},
		{"header bearer", "Authorization: Bearer eyJabc.def", nil, []string{"eyJabc.def"}, []string{"Authorization: ***"}},
		{"gitlab token header", "X-Gitlab-Token: gittok123", nil, []string{"gittok123"}, []string{"X-Gitlab-Token: ***"}},
	}
	for _, tc := range stringCases {
		got := RedactString(tc.in, tc.secrets...)
		for _, l := range tc.leaks {
			if strings.Contains(got, l) {
				t.Errorf("%s: leaked %q: %q", tc.name, l, got)
			}
		}
		for _, k := range tc.keep {
			if !strings.Contains(got, k) {
				t.Errorf("%s: missing %q: %q", tc.name, k, got)
			}
		}
	}
}

func TestRedactHeaders(t *testing.T) {
	h := http.Header{}
	h.Set("Authorization", "Bearer secret-token")
	h.Set("Cookie", "gitage_session=sess123")
	h.Set("X-Gitlab-Token", "glsecret")
	h.Set("Private-Token", "ptsecret")
	h.Set("X-Gitea-Event", "push")
	h.Set("User-Agent", "gitea-hook/1.0")
	h.Set("X-Forwarded-Uri", "/hook/?token=qsecret")
	out := RedactHeaders(h)
	for _, k := range []string{"Authorization", "Cookie", "X-Gitlab-Token", "Private-Token"} {
		if out[k] != "***" {
			t.Errorf("header %s = %q, want ***", k, out[k])
		}
	}
	if out["X-Gitea-Event"] != "push" || out["User-Agent"] != "gitea-hook/1.0" {
		t.Errorf("safe headers altered: %+v", out)
	}
	if strings.Contains(out["X-Forwarded-Uri"], "qsecret") {
		t.Errorf("query secret leaked in header: %q", out["X-Forwarded-Uri"])
	}
}

func TestErrorStringPreservesCause(t *testing.T) {
	root := errors.New("dial tcp failed password=supersecret")
	mid := fmt.Errorf("query failed: %w", root)
	top := fmt.Errorf("request rejected: %w", mid)
	got := ErrorString(top, "override")
	for _, want := range []string{"request rejected", "query failed", "dial tcp failed"} {
		if !strings.Contains(got, want) {
			t.Errorf("ErrorString missing %q: %q", want, got)
		}
	}
	if strings.Contains(got, "supersecret") {
		t.Errorf("ErrorString leaked password: %q", got)
	}
	if !strings.Contains(got, "password=***") {
		t.Errorf("ErrorString should redact query value: %q", got)
	}
	if got := ErrorString(nil); got != "" {
		t.Errorf("ErrorString(nil) = %q", got)
	}
	if long := ErrorString(errors.New(strings.Repeat("x", 3000))); len(long) > 2010 {
		t.Errorf("ErrorString not truncated: %d", len(long))
	}
}

func TestSlogAttrFallbackRedaction(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: redactSlogAttr}))
	logger.Info("login attempt",
		"username", "alice",
		"password", "hunter2",
		"token", "tok123",
		"cookie", "gitage_session=abc",
		"authorization", "Bearer xyz",
		"credentialId", "cred_123",
		"error", "open https://u:p@host/api?token=qtok failed",
		"path", "/api/v1/file?token=pathtok&x=1",
		"url", "https://user:pass@example.com/a?secret=s1",
		slog.Group("nested", "secret", "nestedsecret", "safe", "visible"),
	)
	out := buf.String()
	for _, leak := range []string{"hunter2", "tok123", "gitage_session=abc", "Bearer xyz", "u:p@", "qtok", "pathtok", "user:pass", "s1", "nestedsecret"} {
		if strings.Contains(out, leak) {
			t.Errorf("slog output leaked %q: %s", leak, out)
		}
	}
	for _, keep := range []string{"cred_123", "alice", "nested", "visible"} {
		if !strings.Contains(out, keep) {
			t.Errorf("slog output missing %q: %s", keep, out)
		}
	}
}

func TestInitLoggerConfigFilesAndAccessLog(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig().Log
	cfg.Level = "debug"
	cfg.File = true
	cfg.Source = true

	log := InitLoggerWithConfig(dir, cfg)
	defer log.Close()

	log.Info("main event", "event", "test.main", "error", "https://user:pw@host/x?token=abc")
	log.AccessLog().Info("access event", "event", "http.request", "path", "/x?token=secret")
	if log.WriteFailures() != 0 {
		t.Fatalf("unexpected write failures: %d", log.WriteFailures())
	}
	if !log.SetLevel("warn") {
		t.Fatal("SetLevel(warn) rejected")
	}
	if log.LevelName() != "warn" {
		t.Fatalf("LevelName = %s", log.LevelName())
	}
	log.Info("suppressed at warn")
	if log.SetLevel("bogus") {
		t.Fatal("SetLevel(bogus) accepted")
	}
	_ = log.Close()

	mainData, err := os.ReadFile(filepath.Join(dir, "gitage.log"))
	if err != nil {
		t.Fatalf("read main log: %v", err)
	}
	mainText := string(mainData)
	if !strings.Contains(mainText, "test.main") || !strings.Contains(mainText, "source=") {
		t.Errorf("main log missing fields/source: %s", mainText)
	}
	for _, leak := range []string{"user:pw", "token=abc", "access event", "suppressed at warn"} {
		if strings.Contains(mainText, leak) {
			t.Errorf("main log unexpected %q: %s", leak, mainText)
		}
	}
	accessData, err := os.ReadFile(filepath.Join(dir, "access.log"))
	if err != nil {
		t.Fatalf("read access log: %v", err)
	}
	accessText := string(accessData)
	if !strings.Contains(accessText, "http.request") {
		t.Errorf("access log missing access event: %s", accessText)
	}
	if strings.Contains(accessText, "secret") {
		t.Errorf("access log leaked query secret: %s", accessText)
	}
	if strings.Contains(accessText, "test.main") {
		t.Errorf("access log should not contain main events: %s", accessText)
	}
}

func TestInitLoggerAccessMergedAndDisabled(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig().Log
	cfg.Level = "info"
	cfg.File = true
	f := false
	cfg.Access.SeparateFile = &f
	log := InitLoggerWithConfig(dir, cfg)
	log.AccessLog().Info("merged access", "event", "http.request")
	_ = log.Close()
	if _, err := os.Stat(filepath.Join(dir, "access.log")); !os.IsNotExist(err) {
		t.Fatalf("access.log should not exist when separate_file=false (err=%v)", err)
	}
	mainData, _ := os.ReadFile(filepath.Join(dir, "gitage.log"))
	if !strings.Contains(string(mainData), "merged access") {
		t.Fatalf("merged access log missing from main log: %s", mainData)
	}

	dir2 := t.TempDir()
	cfg2 := DefaultConfig().Log
	cfg2.Level = "info"
	cfg2.File = true
	cfg2.Access.Enabled = &f
	log2 := InitLoggerWithConfig(dir2, cfg2)
	if log2.AccessLog() != nil {
		t.Fatal("AccessLog should be nil when access logging disabled")
	}
	_ = log2.Close()
	if _, err := os.Stat(filepath.Join(dir2, "access.log")); !os.IsNotExist(err) {
		t.Fatalf("access.log should not exist when access disabled (err=%v)", err)
	}
}

func TestLogConfigDefaultsAndParsing(t *testing.T) {
	def := DefaultConfig()
	if def.Log.Level != "info" || !def.Log.File || def.Log.Source {
		t.Fatalf("unexpected log defaults: %+v", def.Log)
	}
	if !def.Log.AccessEnabled() || !def.Log.AccessSeparateFile() || !def.Log.SkipHealth() || !def.Log.SkipStatic() {
		t.Fatalf("unexpected access defaults: %+v", def.Log.Access)
	}
	rot := def.Log.Rotation
	if rot.MaxSizeMB != 50 || rot.MaxBackups != 5 || rot.MaxAgeDays != 30 || !rot.CompressValue() {
		t.Fatalf("unexpected rotation defaults: %+v", rot)
	}

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	yaml := `log:
  level: DEBUG
  file: false
  source: true
  access:
    enabled: false
    separate_file: false
    skip_health: false
    skip_static: false
  rotation:
    max_size_mb: 10
    max_backups: 2
    max_age_days: 7
    compress: false
`
	if err := os.WriteFile(cfgPath, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Log.Level != "debug" || cfg.Log.File || !cfg.Log.Source {
		t.Fatalf("parsed log config wrong: %+v", cfg.Log)
	}
	if cfg.Log.AccessEnabled() || cfg.Log.AccessSeparateFile() || cfg.Log.SkipHealth() || cfg.Log.SkipStatic() {
		t.Fatalf("parsed access config wrong: %+v", cfg.Log.Access)
	}
	if cfg.Log.Rotation.MaxSizeMB != 10 || cfg.Log.Rotation.MaxBackups != 2 || cfg.Log.Rotation.MaxAgeDays != 7 || cfg.Log.Rotation.CompressValue() {
		t.Fatalf("parsed rotation config wrong: %+v", cfg.Log.Rotation)
	}

	// Invalid/partial config falls back to sane defaults without breaking startup.
	badPath := filepath.Join(dir, "bad.yaml")
	bad := `log:
  level: verbose
  rotation:
    max_size_mb: -1
    max_backups: 0
    max_age_days: 99999
`
	if err := os.WriteFile(badPath, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg2, err := LoadConfig(badPath)
	if err != nil {
		t.Fatalf("LoadConfig(bad): %v", err)
	}
	if cfg2.Log.Level != "info" {
		t.Fatalf("invalid level should fall back to info: %q", cfg2.Log.Level)
	}
	if cfg2.Log.Rotation.MaxSizeMB != 50 || cfg2.Log.Rotation.MaxBackups != 5 || cfg2.Log.Rotation.MaxAgeDays != 3650 {
		t.Fatalf("rotation fallback wrong: %+v", cfg2.Log.Rotation)
	}
	if !cfg2.Log.AccessEnabled() || !cfg2.Log.AccessSeparateFile() || !cfg2.Log.SkipHealth() || !cfg2.Log.SkipStatic() {
		t.Fatalf("access defaults lost: %+v", cfg2.Log.Access)
	}

	// Runtime level helpers.
	cfg2.SetLogLevel("WARN")
	if cfg2.LogLevel() != "warn" {
		t.Fatalf("LogLevel = %q", cfg2.LogLevel())
	}
	if ValidLogLevel("bogus") || !ValidLogLevel("debug") {
		t.Fatalf("ValidLogLevel behavior wrong")
	}
}

func TestHostClientGetFileQuietSkips404Log(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	var buf bytes.Buffer
	h := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: redactSlogAttr})
	client := NewHostClient("gitea", srv.URL, "token", "u", "pat-secret")
	client.Logger = slog.New(h)
	_, err := client.GetFileQuiet(context.Background(), "o", "r", "master", "gitage.config.yaml")
	if StatusCode(err) != http.StatusNotFound {
		t.Fatalf("expected 404 error, got %v", err)
	}
	if strings.Contains(buf.String(), "platform.api.failed") {
		t.Fatalf("quiet 404 probe should not log platform.api.failed: %s", buf.String())
	}
}

func TestHostClientAPIFailureLogging(t *testing.T) {
	secret := "pat-super-secret-value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" && r.Header.Get("PRIVATE-TOKEN") == "" {
			t.Errorf("expected auth header on platform request")
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"upstream exploded","token":"` + secret + `"}`))
	}))
	defer srv.Close()

	var buf bytes.Buffer
	h := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: redactSlogAttr})
	client := NewHostClient("gitea", srv.URL, "token", "u", secret)
	client.Logger = slog.New(h)
	if _, err := client.TestConnection(context.Background()); err == nil {
		t.Fatal("expected platform error")
	}
	out := buf.String()
	for _, want := range []string{"event=platform.api.failed", "method=GET", "host=", "status=500", "durationMs=", "error="} {
		if !strings.Contains(out, want) {
			t.Errorf("platform failure log missing %q: %s", want, out)
		}
	}
	if strings.Contains(out, secret) {
		t.Errorf("platform failure log leaked secret: %s", out)
	}
}

func TestHostClientFailureLogContextAndNoDuplicateFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	var buf bytes.Buffer
	h := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: redactSlogAttr})
	client := NewHostClient("gitlab", srv.URL, "token", "u", "pat-secret")
	client.Logger = slog.New(h).With("component", "platform")
	client.CredentialID = "cred_60d5923e"
	ctx, cancel := context.WithTimeout(WithRequestID(context.Background(), "req_test"), 50*time.Millisecond)
	defer cancel()
	if _, err := client.TestConnection(ctx); err == nil {
		t.Fatal("expected timeout error")
	} else {
		if strings.Count(err.Error(), "context deadline exceeded") != 1 {
			t.Fatalf("error message duplicated underlying cause: %s", err.Error())
		}
		if errors.Unwrap(err) == nil {
			t.Fatalf("error chain should preserve underlying cause: %s", err.Error())
		}
	}
	out := buf.String()
	if strings.Count(out, "component=") != 1 {
		t.Errorf("component attribute should appear exactly once: %s", out)
	}
	for _, want := range []string{"event=platform.api.failed", "requestId=req_test", "credentialId=cred_60d5923e", "status=0", "error="} {
		if !strings.Contains(out, want) {
			t.Errorf("platform failure log missing %q: %s", want, out)
		}
	}
}
