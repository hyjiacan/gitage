package store

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"gitage/internal/model"
)

func TestAuditWriteFailureLogged(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	st, err := Open(filepath.Join(t.TempDir(), "gitage.db"), logger)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	// Migration version is logged at startup.
	if !strings.Contains(buf.String(), "event=db.migrated") || !strings.Contains(buf.String(), "toVersion=") {
		t.Errorf("migration version not logged: %s", buf.String())
	}
	// Close the database so the audit insert fails, and verify the failure is visible in logs.
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	auditErr := st.AppendAudit(&model.AuditLog{
		ActorUsername: "admin", Action: "auth.login", Target: "admin", Result: "success", IP: "127.0.0.1",
	})
	if auditErr == nil {
		t.Fatal("expected audit insert to fail on closed DB")
	}
	out := buf.String()
	for _, want := range []string{"event=audit.write_failed", "action=auth.login", "target=admin", "error="} {
		if !strings.Contains(out, want) {
			t.Errorf("audit failure log missing %q: %s", want, out)
		}
	}
	// Unified WriteAudit entry does not panic or expose errors to callers.
	st.WriteAudit("", "admin", "auth.logout", "admin", "success", "127.0.0.1", "")
}
