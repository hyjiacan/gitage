package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"github.com/gin-gonic/gin"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/service"
)

func attachFileLogger(t *testing.T, app *testApp) (accessPath, mainPath string) {
	t.Helper()
	dir := t.TempDir()
	cfg := app.cfg.Log
	cfg.Level = "debug"
	cfg.File = true
	cfg.Source = false
	log := platform.InitLoggerWithConfig(dir, cfg)
	app.handler.Log = log
	app.st.SetLogger(log.ForComponent("audit"))
	t.Cleanup(func() { _ = log.Close() })
	return filepath.Join(dir, "access.log"), filepath.Join(dir, "gitage.log")
}

func readLogFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log %s: %v", path, err)
	}
	return string(data)
}

func TestRequestIDAndAccessLogFields(t *testing.T) {
	app := newTestApp(t)
	accessPath, _ := attachFileLogger(t, app)

	longUA := "TestAgent/" + strings.Repeat("a", 300)
	resp := app.do(reqOpts{
		path: "/healthz",
		headers: map[string]string{
			"X-Request-Id": "client.id-123_abc",
			"User-Agent":   longUA,
		},
	})
	if resp.Status != http.StatusOK {
		t.Fatalf("healthz status = %d", resp.Status)
	}
	if got := resp.Header.Get("X-Request-Id"); got != "client.id-123_abc" {
		t.Fatalf("response X-Request-Id = %q", got)
	}

	// Invalid inbound id is replaced with a generated req_ id.
	bad := app.do(reqOpts{path: "/healthz", headers: map[string]string{"X-Request-Id": "bad id with spaces"}})
	genID := bad.Header.Get("X-Request-Id")
	if !strings.HasPrefix(genID, "req_") || !inboundRequestIDRe.MatchString(genID) {
		t.Fatalf("generated request id invalid: %q", genID)
	}

	// Wait-free read: lumberjack writes synchronously.
	text := readLogFile(t, accessPath)
	for _, want := range []string{
		"level=DEBUG",
		"event=http.request",
		"component=http",
		"requestId=client.id-123_abc",
		"method=GET",
		"route=/healthz",
		"path=/healthz",
		"status=200",
		"latencyMs=",
		"bytes=",
		"ip=",
		"userId=",
		"userAgent=",
		"errorCode=",
		"requestId=" + genID,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("access log missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, longUA) {
		t.Errorf("access log should truncate userAgent")
	}
}

func TestAccessLogSkipAndDisable(t *testing.T) {
	t.Run("health skipped at info", func(t *testing.T) {
		app := newTestApp(t)
		accessPath, _ := attachFileLogger(t, app)
		app.handler.Log.SetLevel("info")
		app.do(reqOpts{path: "/healthz", headers: map[string]string{"X-Request-Id": "health-skip"}})
		app.do(reqOpts{path: "/api/v1/auth/providers", headers: map[string]string{"X-Request-Id": "api-keep"}})
		text := readLogFile(t, accessPath)
		if strings.Contains(text, "requestId=health-skip") {
			t.Fatalf("health access log should be suppressed at info (downgraded to debug): %s", text)
		}
		if !strings.Contains(text, "requestId=api-keep") || !strings.Contains(text, "level=INFO") {
			t.Fatalf("regular access log missing info line: %s", text)
		}
	})

	t.Run("static skipped at info", func(t *testing.T) {
		app := newTestApp(t)
		accessPath, _ := attachFileLogger(t, app)
		app.handler.Log.SetLevel("info")
		app.do(reqOpts{path: "/assets/app.js", headers: map[string]string{"X-Request-Id": "static-skip"}})
		data, err := os.ReadFile(accessPath)
		if err != nil && !os.IsNotExist(err) {
			t.Fatalf("read access log: %v", err)
		}
		if strings.Contains(string(data), "requestId=static-skip") {
			t.Fatalf("static asset access log should be suppressed at info: %s", data)
		}
	})

	t.Run("skip disabled logs health at info", func(t *testing.T) {
		app := newTestApp(t)
		accessPath, _ := attachFileLogger(t, app)
		f := false
		app.cfg.Log.Access.SkipHealth = &f
		app.handler.Log.SetLevel("info")
		app.do(reqOpts{path: "/healthz", headers: map[string]string{"X-Request-Id": "health-info"}})
		text := readLogFile(t, accessPath)
		if !strings.Contains(text, "requestId=health-info") || !strings.Contains(text, "level=INFO") {
			t.Fatalf("health should log at info when skip_health=false: %s", text)
		}
	})

	t.Run("access disabled", func(t *testing.T) {
		app := newTestApp(t)
		accessPath, _ := attachFileLogger(t, app)
		f := false
		app.cfg.Log.Access.Enabled = &f
		app.do(reqOpts{path: "/api/v1/auth/providers", headers: map[string]string{"X-Request-Id": "access-off"}})
		data, err := os.ReadFile(accessPath)
		if err != nil && !os.IsNotExist(err) {
			t.Fatalf("read access log: %v", err)
		}
		if strings.Contains(string(data), "requestId=access-off") {
			t.Fatalf("access log written although access disabled: %s", data)
		}
	})
}

func TestHTTP5xxAndPanicLogging(t *testing.T) {
	gin.SetMode(gin.TestMode)
	app := newTestApp(t)
	accessPath, mainPath := attachFileLogger(t, app)
	h := app.handler

	r := gin.New()
	r.Use(h.requestIDMiddleware())
	r.Use(h.panicRecoveryMiddleware())
	r.Use(h.securityHeadersMiddleware())
	r.Use(h.requestLogMiddleware())
	r.GET("/boom", func(c *gin.Context) {
		respondError(c, model.ErrInternal(fmt.Errorf("db query failed: %w", fmt.Errorf("dial tcp: password=supersecret token=tok123"))))
	})
	r.GET("/panic", func(c *gin.Context) {
		panic("boom secret=panictoken")
	})
	ts := httptest.NewServer(r)
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/boom", nil)
	req.Header.Set("X-Request-Id", "req_boom_0001")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	for _, leak := range []string{"supersecret", "tok123", "dial tcp", "db query failed"} {
		if strings.Contains(string(body), leak) {
			t.Fatalf("5xx response leaked internal cause %q: %s", leak, body)
		}
	}
	if !strings.Contains(string(body), model.CodeInternal) {
		t.Fatalf("response missing INTERNAL code: %s", body)
	}

	req2, _ := http.NewRequest(http.MethodGet, ts.URL+"/panic", nil)
	req2.Header.Set("X-Request-Id", "req_panic_0002")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusInternalServerError {
		t.Fatalf("panic status = %d body=%s", resp2.StatusCode, body2)
	}
	if strings.Contains(string(body2), "panictoken") || !strings.Contains(string(body2), model.CodeInternal) {
		t.Fatalf("panic response body wrong: %s", body2)
	}

	mainText := readLogFile(t, mainPath)
	for _, want := range []string{
		"event=http.error",
		"requestId=req_boom_0001",
		"status=500",
		"errorCode=INTERNAL",
		"method=GET",
		"route=/boom",
		"path=/boom",
		"db query failed",
		"dial tcp",
		"password=***",
		"event=http.panic",
		"requestId=req_panic_0002",
		"panic=",
		"stack=",
		"route=/panic",
		"userId=",
	} {
		if !strings.Contains(mainText, want) {
			t.Errorf("main log missing %q:\n%s", want, mainText)
		}
	}
	for _, leak := range []string{"supersecret", "tok123", "panictoken"} {
		if strings.Contains(mainText, leak) {
			t.Errorf("main log leaked %q:\n%s", leak, mainText)
		}
	}

	accessText := readLogFile(t, accessPath)
	if !strings.Contains(accessText, "status=500") || !strings.Contains(accessText, "errorCode=INTERNAL") ||
		!strings.Contains(accessText, "requestId=req_boom_0001") || !strings.Contains(accessText, "level=ERROR") {
		t.Errorf("access log missing error context:\n%s", accessText)
	}
}

func TestCSRFRejectionLogged(t *testing.T) {
	app := newTestApp(t)
	_, mainPath := attachFileLogger(t, app)
	resp := app.do(reqOpts{
		method:  http.MethodPost,
		path:    "/api/v1/auth/login",
		body:    map[string]any{"username": "admin", "password": "admin12345"},
		noCSRF:  true,
		headers: map[string]string{"Origin": "http://evil.example", "X-Request-Id": "csrf-req-1"},
	})
	if resp.Status != http.StatusForbidden {
		t.Fatalf("csrf status = %d body=%s", resp.Status, resp.Body)
	}
	text := readLogFile(t, mainPath)
	for _, want := range []string{
		"level=WARN",
		"event=http.error",
		"requestId=csrf-req-1",
		"origin=http://evil.example",
		"path=/api/v1/auth/login",
		"ip=",
		"errorCode=FORBIDDEN",
		"status=403",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("csrf log missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "admin12345") {
		t.Errorf("csrf log leaked submitted password:\n%s", text)
	}
}

func TestLogTailEndpointAdminOnly(t *testing.T) {
	app := newTestApp(t)
	logDir := app.cfg.Paths.LogDir
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mainFile := filepath.Join(logDir, "gitage.log")
	if err := os.WriteFile(mainFile, []byte("line1\nline2\nline3\nline4\nline5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	accessFile := filepath.Join(logDir, "access.log")
	if err := os.WriteFile(accessFile, []byte("access1\naccess2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Anonymous -> 401.
	if resp := app.do(reqOpts{path: "/api/v1/admin/logs/tail"}); resp.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous tail status = %d", resp.Status)
	}

	// Auditor -> 403 (only admin may read server logs).
	auditorHash, _ := service.HashPassword("auditor12345")
	if err := app.st.CreateUser(&model.User{
		ID: "usr_auditor_log", Username: "auditor1", PasswordHash: auditorHash,
		DisplayName: "Auditor", Role: model.RoleAuditor, Enabled: true, Trusted: true,
	}); err != nil {
		t.Fatalf("create auditor: %v", err)
	}
	audClient := app.newJarClient()
	loginWith(t, audClient, app.ts.URL, "auditor1", "auditor12345")
	rAud := app.do(reqOpts{path: "/api/v1/admin/logs/tail", client: audClient})
	if rAud.Status != http.StatusForbidden {
		t.Fatalf("auditor tail status = %d body=%s", rAud.Status, rAud.Body)
	}

	// Admin -> 200 with trailing lines.
	if r := app.login("admin", "admin12345"); r.Status != http.StatusOK {
		t.Fatalf("admin login: %d %s", r.Status, r.Body)
	}
	resp := app.do(reqOpts{path: "/api/v1/admin/logs/tail?file=main&lines=2"})
	if resp.Status != http.StatusOK {
		t.Fatalf("admin tail status = %d body=%s", resp.Status, resp.Body)
	}
	var out struct {
		File      string   `json:"file"`
		Exists    bool     `json:"exists"`
		Lines     []string `json:"lines"`
		LineCount int      `json:"lineCount"`
		Truncated bool     `json:"truncated"`
	}
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		t.Fatalf("decode tail response: %v body=%s", err, resp.Body)
	}
	if !out.Exists || !out.Truncated || out.LineCount != 2 || len(out.Lines) != 2 ||
		out.Lines[0] != "line4" || out.Lines[1] != "line5" {
		t.Fatalf("unexpected tail response: %+v", out)
	}

	// Access log file selection.
	respAccess := app.do(reqOpts{path: "/api/v1/admin/logs/tail?file=access&lines=10"})
	if respAccess.Status != http.StatusOK || !strings.Contains(string(respAccess.Body), "access2") {
		t.Fatalf("access tail failed: %d %s", respAccess.Status, respAccess.Body)
	}

	// Invalid file selector.
	if bad := app.do(reqOpts{path: "/api/v1/admin/logs/tail?file=../../etc/passwd"}); bad.Status != http.StatusBadRequest {
		t.Fatalf("invalid file selector status = %d body=%s", bad.Status, bad.Body)
	}
}
