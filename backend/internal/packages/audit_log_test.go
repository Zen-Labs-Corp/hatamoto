package packages

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestLogAuditEscapesUserValues(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, nil))
	logAudit(l, "a\nforged=1", "e\r\nforged=2", "t\nforged=3", "{\"d\":\"x\ny\"}")
	out := buf.String()
	if n := strings.Count(out, "\n"); n != 1 || !strings.HasSuffix(out, "\n") {
		t.Fatalf("log output has %d newlines, want 1 trailing: %q", n, out)
	}
	if strings.ContainsRune(out, '\r') {
		t.Fatalf("CR reached the log: %q", out)
	}
}
