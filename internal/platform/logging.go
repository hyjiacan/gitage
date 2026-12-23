package platform

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"gopkg.in/natefinch/lumberjack.v2"
)

// Logger wraps slog.Logger plus a Close function for the rotating file writers.
type Logger struct {
	*slog.Logger
	closer        io.Closer
	access        *slog.Logger
	accessCloser  io.Closer
	levelVar      *slog.LevelVar
	writeFailures *atomic.Int64
}

// Close closes the underlying log files if any.
func (l *Logger) Close() error {
	if l == nil {
		return nil
	}
	var firstErr error
	if l.closer != nil {
		if err := l.closer.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if l.accessCloser != nil {
		if err := l.accessCloser.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// AccessLog returns the logger for HTTP access logs, or nil when access logging
// is disabled. When separate_file is disabled it shares the main logger.
func (l *Logger) AccessLog() *slog.Logger {
	if l == nil {
		return nil
	}
	return l.access
}

// ForComponent returns a child logger tagged with component=<name> so log lines
// can be filtered by module (handler/auth/webhook/deploy/content/platform/git/maintenance).
func (l *Logger) ForComponent(name string) *slog.Logger {
	if l == nil {
		return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError + 100}))
	}
	return l.With("component", name)
}

// SetLevel adjusts the runtime log level. It returns false for unknown levels.
func (l *Logger) SetLevel(level string) bool {
	if l == nil {
		return false
	}
	lvl, ok := parseSlogLevel(level)
	if !ok {
		return false
	}
	if l.levelVar != nil {
		l.levelVar.Set(lvl)
	}
	return true
}

// LevelName returns the effective level name (debug|info|warn|error).
func (l *Logger) LevelName() string {
	if l == nil || l.levelVar == nil {
		return "info"
	}
	return levelName(l.levelVar.Level())
}

// WriteFailures returns the number of failed log write attempts observed.
func (l *Logger) WriteFailures() int64 {
	if l == nil || l.writeFailures == nil {
		return 0
	}
	return l.writeFailures.Load()
}

// ParseLevel normalizes a level string and reports whether it was recognized.
func ParseLevel(level string) (slog.Level, string) {
	if lvl, ok := parseSlogLevel(level); ok {
		return lvl, levelName(lvl)
	}
	return slog.LevelInfo, "info"
}

func parseSlogLevel(level string) (slog.Level, bool) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug, true
	case "info", "":
		return slog.LevelInfo, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	}
	return slog.LevelInfo, false
}

func levelName(lvl slog.Level) string {
	switch {
	case lvl <= slog.LevelDebug:
		return "debug"
	case lvl < slog.LevelWarn:
		return "info"
	case lvl < slog.LevelError:
		return "warn"
	default:
		return "error"
	}
}

// NormalizeLevel canonicalizes a log level string, falling back to "info".
func NormalizeLevel(level string) string {
	_, name := ParseLevel(level)
	return name
}

// ValidLogLevel reports whether level is a supported log level name.
func ValidLogLevel(level string) bool {
	_, ok := parseSlogLevel(strings.TrimSpace(level))
	return ok && strings.TrimSpace(level) != ""
}

type countingWriter struct {
	w        io.Writer
	failures *atomic.Int64
}

// Write swallows write errors after counting them so logging failures never break the main flow.
func (c countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if err != nil || n < len(p) {
		if c.failures != nil {
			c.failures.Add(1)
		}
		return len(p), nil
	}
	return n, nil
}

type multiCloser []io.Closer

func (m multiCloser) Close() error {
	var firstErr error
	for _, c := range m {
		if c == nil {
			continue
		}
		if err := c.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// InitLoggerWithConfig builds a structured logger writing to stdout and optionally
// rotating files according to cfg (main log, separate access log, rotation, source).
func InitLoggerWithConfig(logDir string, cfg LogConfig) *Logger {
	lvl, _ := ParseLevel(cfg.Level)
	levelVar := &slog.LevelVar{}
	levelVar.Set(lvl)
	failures := &atomic.Int64{}
	rot := cfg.Rotation.Normalized()

	writers := []io.Writer{countingWriter{w: os.Stdout, failures: failures}}
	var closers []io.Closer
	if cfg.File && logDir != "" {
		_ = os.MkdirAll(logDir, 0o755)
		lj := &lumberjack.Logger{
			Filename:   filepath.Join(logDir, "gitage.log"),
			MaxSize:    rot.MaxSizeMB,
			MaxBackups: rot.MaxBackups,
			MaxAge:     rot.MaxAgeDays,
			Compress:   rot.CompressValue(),
		}
		writers = append(writers, countingWriter{w: lj, failures: failures})
		closers = append(closers, lj)
	}
	opts := &slog.HandlerOptions{
		Level:       levelVar,
		AddSource:   cfg.Source,
		ReplaceAttr: redactSlogAttr,
	}
	mainLogger := slog.New(slog.NewTextHandler(io.MultiWriter(writers...), opts))
	l := &Logger{
		Logger:        mainLogger,
		levelVar:      levelVar,
		writeFailures: failures,
	}
	if len(closers) > 0 {
		if len(closers) == 1 {
			l.closer = closers[0]
		} else {
			l.closer = multiCloser(closers)
		}
	}
	if cfg.AccessEnabled() {
		if cfg.AccessSeparateFile() && cfg.File && logDir != "" {
			_ = os.MkdirAll(logDir, 0o755)
			alj := &lumberjack.Logger{
				Filename:   filepath.Join(logDir, "access.log"),
				MaxSize:    rot.MaxSizeMB,
				MaxBackups: rot.MaxBackups,
				MaxAge:     rot.MaxAgeDays,
				Compress:   rot.CompressValue(),
			}
			aw := []io.Writer{countingWriter{w: os.Stdout, failures: failures}, countingWriter{w: alj, failures: failures}}
			l.access = slog.New(slog.NewTextHandler(io.MultiWriter(aw...), &slog.HandlerOptions{
				Level:       levelVar,
				AddSource:   cfg.Source,
				ReplaceAttr: redactSlogAttr,
			}))
			l.accessCloser = alj
		} else {
			l.access = mainLogger
		}
	}
	return l
}

// InitLogger builds a structured logger writing to stdout and optionally a rotating file.
// It is kept for compatibility with callers that do not configure access/rotation options.
func InitLogger(logDir, level string, fileEnabled bool) *Logger {
	cfg := DefaultConfig().Log
	cfg.Level = level
	cfg.File = fileEnabled
	return InitLoggerWithConfig(logDir, cfg)
}

// NopLogger returns a logger that discards output (for tests).
func NopLogger() *Logger {
	levelVar := &slog.LevelVar{}
	levelVar.Set(slog.LevelError + 100)
	failures := &atomic.Int64{}
	logger := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: levelVar}))
	return &Logger{Logger: logger, access: logger, levelVar: levelVar, writeFailures: failures}
}

// requestID context helpers.

type requestIDCtxKey struct{}

// WithRequestID stores a request identifier on the context.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if requestID == "" {
		return ctx
	}
	return context.WithValue(ctx, requestIDCtxKey{}, requestID)
}

// RequestIDFromContext returns the request identifier carried by ctx ("" if absent).
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(requestIDCtxKey{}).(string); ok {
		return v
	}
	return ""
}

// ---- Redaction ----

var secretQueryRe = regexp.MustCompile(`(?i)(^|[?&])(secret|token|access_token|access_token_secret|password|passwd|sig|signature|key|api_key|apikey|private_token|code|state)=[^&#\s]*`)

// RedactQuery redacts sensitive query parameter values.
func RedactQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	return secretQueryRe.ReplaceAllString(rawQuery, "${1}${2}=***")
}

var (
	sensitiveKeyRe  = regexp.MustCompile(`(?i)(password|passwd|secret|token|cookie|authorization|credential|api[_-]?key|private[_-]?token)`)
	headerSecretRe  = regexp.MustCompile(`(?i)\b(authorization|proxy-authorization|private-token|x-gitlab-token|x-gitlab-signature|x-hub-signature(?:-256)?|x-gitea-signature|x-gogs-signature|x-api-key)\b\s*[:=]\s*(?:(?:bearer|token|basic)\s+)?[^\s,;]+`)
	looseSecretKVRe = regexp.MustCompile(`(?i)\b(secret|token|access_token|access_token_secret|password|passwd|sig|signature|key|api_key|apikey|private_token)=[^&#\s,;]+`)
	userInfoRe      = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/@\s]+)@`)
)

// RedactString scrubs common secret patterns from a string (error messages, logs).
// It first redacts sensitive query parameters, then URL userinfo and header-like
// credentials, then any explicitly supplied secrets.
func RedactString(s string, secrets ...string) string {
	if s == "" {
		return s
	}
	s = RedactQuery(s)
	s = looseSecretKVRe.ReplaceAllString(s, "${1}=***")
	s = redactUserInfo(s)
	s = headerSecretRe.ReplaceAllString(s, "${1}: ***")
	for _, sec := range secrets {
		if sec == "" {
			continue
		}
		s = strings.ReplaceAll(s, sec, "***")
	}
	return s
}

func redactUserInfo(s string) string {
	return userInfoRe.ReplaceAllString(s, "${1}***@")
}

var sensitiveLogAttrKeys = map[string]bool{
	"error": true, "err": true, "msg": true, "message": true, "path": true, "url": true,
	"reason": true, "stderr": true, "stdout": true, "response": true, "body": true,
	"detail": true, "details": true, "panic": true, "args": true, "query": true, "rawquery": true,
}

// redactSlogAttr is the ReplaceAttr fallback that redacts sensitive keys and free-form values.
func redactSlogAttr(_ []string, a slog.Attr) slog.Attr {
	key := strings.TrimSpace(a.Key)
	if a.Value.Kind() == slog.KindGroup {
		group := a.Value.Group()
		out := make([]slog.Attr, len(group))
		for i, sub := range group {
			out[i] = redactSlogAttr(nil, sub)
		}
		a.Value = slog.GroupValue(out...)
		return a
	}
	if key != "" && isSensitiveLogKey(key) {
		return slog.String(a.Key, "***")
	}
	if a.Value.Kind() == slog.KindString {
		lk := strings.ToLower(key)
		if sensitiveLogAttrKeys[lk] {
			return slog.String(a.Key, RedactString(a.Value.String()))
		}
	}
	return a
}

// isSensitiveLogKey reports whether a slog attribute key carries a secret value.
// Object identifiers such as credentialId/bindingId are not secrets and must stay visible.
func isSensitiveLogKey(key string) bool {
	lk := strings.ToLower(key)
	if strings.HasSuffix(lk, "id") || strings.HasSuffix(lk, "ids") || strings.HasSuffix(lk, "count") || strings.HasSuffix(lk, "state") || strings.HasSuffix(lk, "enabled") {
		return false
	}
	return sensitiveKeyRe.MatchString(key)
}

var sensitiveHeaderNames = map[string]bool{
	"authorization":        true,
	"proxy-authorization":  true,
	"cookie":               true,
	"set-cookie":           true,
	"private-token":        true,
	"x-gitlab-token":       true,
	"x-gitlab-signature":   true,
	"x-hub-signature":      true,
	"x-hub-signature-256":  true,
	"x-gitea-signature":    true,
	"x-gogs-signature":     true,
	"x-api-key":            true,
	"x-auth-token":         true,
	"x-setup-token":        true,
	"x-requested-with":     false,
}

// RedactHeaders returns a copy of HTTP headers with credentials masked and values
// redacted/truncated, suitable for logging webhook or platform API requests.
func RedactHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, vs := range h {
		lk := strings.ToLower(k)
		if sensitiveHeaderNames[lk] || sensitiveKeyRe.MatchString(lk) {
			out[k] = "***"
			continue
		}
		v := RedactString(strings.Join(vs, ", "))
		if len(v) > 200 {
			v = v[:200] + "…"
		}
		out[k] = v
	}
	return out
}

// ErrorString expands an error chain (preserving causes), redacts secrets and
// truncates the result for use as a safe log field value.
func ErrorString(err error, secrets ...string) string {
	if err == nil {
		return ""
	}
	var parts []string
	for e := err; e != nil; e = errors.Unwrap(e) {
		msg := strings.TrimSpace(e.Error())
		if msg == "" {
			continue
		}
		duplicate := false
		for _, prev := range parts {
			if prev == msg || strings.Contains(prev, msg) {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		parts = append(parts, msg)
	}
	s := RedactString(strings.Join(parts, ": "), secrets...)
	if len(s) > 2000 {
		s = s[:2000] + "…"
	}
	return s
}

// SanitizeErrorSummary truncates and scrubs an error message for storage.
func SanitizeErrorSummary(msg string, secrets ...string) string {
	msg = RedactString(msg, secrets...)
	msg = strings.TrimSpace(msg)
	if len(msg) > 2000 {
		msg = msg[:2000] + "…"
	}
	return msg
}

// TruncateString bounds a string to max bytes, appending an ellipsis when cut.
func TruncateString(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
