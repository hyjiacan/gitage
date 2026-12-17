package platform

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/natefinch/lumberjack.v2"
)

// Logger wraps slog.Logger plus a Close function for the rotating file writer.
type Logger struct {
	*slog.Logger
	closer io.Closer
}

// Close closes the underlying log file if any.
func (l *Logger) Close() error {
	if l == nil {
		return nil
	}
	if l.closer != nil {
		return l.closer.Close()
	}
	return nil
}

// InitLogger builds a structured logger writing to stdout and optionally a rotating file.
func InitLogger(logDir, level string, fileEnabled bool) *Logger {
	var lvl slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn", "warning":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	var writers []io.Writer
	writers = append(writers, os.Stdout)
	var closer io.Closer
	if fileEnabled && logDir != "" {
		_ = os.MkdirAll(logDir, 0o755)
		lj := &lumberjack.Logger{
			Filename:   filepath.Join(logDir, "gitage.log"),
			MaxSize:    50,
			MaxBackups: 5,
			MaxAge:     30,
			Compress:   true,
		}
		writers = append(writers, lj)
		closer = lj
	}
	handler := slog.NewTextHandler(io.MultiWriter(writers...), &slog.HandlerOptions{Level: lvl})
	return &Logger{Logger: slog.New(handler), closer: closer}
}

// NopLogger returns a logger that discards output (for tests).
func NopLogger() *Logger {
	handler := slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError + 100})
	return &Logger{Logger: slog.New(handler)}
}

var secretQueryRe = regexp.MustCompile(`(?i)(^|[?&])(secret|token|access_token|access_token_secret|password)=[^&]*`)

// RedactQuery redacts sensitive query parameter values.
func RedactQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	return secretQueryRe.ReplaceAllString(rawQuery, "${1}${2}=***")
}

// RedactString scrubs common secret patterns from a string (error messages, logs).
func RedactString(s string, secrets ...string) string {
	for _, sec := range secrets {
		if sec == "" {
			continue
		}
		s = strings.ReplaceAll(s, sec, "***")
	}
	// Strip URL userinfo: scheme://user:pass@host -> scheme://***@host
	s = redactUserInfo(s)
	return s
}

var userInfoRe = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/@\s]+)@`)

func redactUserInfo(s string) string {
	return userInfoRe.ReplaceAllString(s, "${1}***@")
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
