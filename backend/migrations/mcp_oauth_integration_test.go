//go:build integration

package migrations_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

const mcpOAuthVersion = 202612261100

var mcpOAuthTables = []string{
	"hatamoto_mcp_oauth_clients",
	"hatamoto_mcp_oauth_pending",
	"hatamoto_mcp_oauth_codes",
	"hatamoto_mcp_oauth_grants",
	"hatamoto_mcp_oauth_tokens",
}

func TestMCPOAuthMigrationUpDownUp(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)

	present := func() (tables int, column bool) {
		t.Helper()
		for _, name := range mcpOAuthTables {
			var ok bool
			if err := db.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, name).Scan(&ok); err != nil {
				t.Fatal(err)
			}
			if ok {
				tables++
			}
		}
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
			WHERE table_name = 'hatamoto_mcp_audit' AND column_name = 'grant_id')`).Scan(&column); err != nil {
			t.Fatal(err)
		}
		return tables, column
	}

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n, col := present(); n != len(mcpOAuthTables) || !col {
		t.Fatalf("after up: tables=%d column=%v", n, col)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO hatamoto_mcp_audit (api_key_name, tool, ok) VALUES ('k', 'entities_list', TRUE)`); err != nil {
		t.Fatalf("old-shape insert: %v", err)
	}

	var userID, clientID string
	if err := db.QueryRowContext(ctx, `INSERT INTO hatamoto_users (id, email, role) VALUES (gen_random_uuid(), 'm@example.test', 'editor') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO hatamoto_mcp_oauth_clients (name, redirect_uris) VALUES ('Example MCP client', ARRAY['https://client.example/cb']) RETURNING id`).Scan(&clientID); err != nil {
		t.Fatal(err)
	}
	const insertGrant = `INSERT INTO hatamoto_mcp_oauth_grants (user_id, client_id, scopes, resource, revoked_at)
		VALUES ($1, $2, ARRAY['read:entities'], 'https://site.example/mcp', $3)`
	if _, err := db.ExecContext(ctx, insertGrant, userID, clientID, "2026-01-01T00:00:00Z"); err != nil {
		t.Fatalf("revoked grant: %v", err)
	}
	if _, err := db.ExecContext(ctx, insertGrant, userID, clientID, nil); err != nil {
		t.Fatalf("live grant beside a revoked one: %v", err)
	}
	var pg *pgconn.PgError
	if _, err := db.ExecContext(ctx, insertGrant, userID, clientID, nil); !errors.As(err, &pg) || pg.Code != "23505" {
		t.Errorf("second live grant: err = %v, want unique violation", err)
	}

	if _, err := p.DownTo(ctx, mcpOAuthVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n, col := present(); n != 0 || col {
		t.Fatalf("after down: tables=%d column=%v", n, col)
	}
	if _, err := p.UpTo(ctx, mcpOAuthVersion); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if n, col := present(); n != len(mcpOAuthTables) || !col {
		t.Fatalf("after re-up: tables=%d column=%v", n, col)
	}
}
