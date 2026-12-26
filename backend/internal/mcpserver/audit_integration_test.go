//go:build integration

package mcpserver

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

func TestAuditorGrantRow(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	const tool = "grnt_test_tool"
	clean := func() {
		if _, err := db.Pool().Exec(ctx, `DELETE FROM hatamoto_mcp_audit WHERE tool = $1`, tool); err != nil {
			t.Fatal(err)
		}
	}
	clean()
	t.Cleanup(clean)

	a := NewPostgresAuditor(db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	grant, key := uuid.New(), uuid.New()
	a.Record(ctx, AuditEntry{GrantID: grant, KeyName: "Ada", Tool: tool, Args: []byte(`{}`)})
	a.Record(ctx, AuditEntry{KeyID: key, KeyName: "ci", Tool: tool, Args: []byte(`{}`)})

	rows, err := db.Pool().Query(ctx, `SELECT api_key_id, grant_id, api_key_name FROM hatamoto_mcp_audit WHERE tool = $1 ORDER BY id`, tool)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type row struct {
		keyID, grantID *uuid.UUID
		name           string
	}
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.keyID, &r.grantID, &r.name); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if len(got) != 2 {
		t.Fatalf("rows = %d, want 2", len(got))
	}
	if g := got[0]; g.keyID != nil || g.grantID == nil || *g.grantID != grant || g.name != "Ada" {
		t.Fatalf("grant row = %+v", g)
	}
	if k := got[1]; k.grantID != nil || k.keyID == nil || *k.keyID != key || k.name != "ci" {
		t.Fatalf("key row = %+v", k)
	}
}
