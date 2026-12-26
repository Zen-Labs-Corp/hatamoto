//go:build integration

package history

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// The past view finds an entity by slug or id through the history indexes, not a scan
// of every published-entity row (the shape of the entity lookups run through the
// as-of source).
func TestAsOfEntityLookupsUseIndexes(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	tx, err := db.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) // nothing seeded here is ever committed

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`SET LOCAL lock_timeout = '5s'`)
	exec(`INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
		SELECT 'entity_published', u::text, jsonb_build_object('id', u, 'slug', 'p1-' || g, 'status', 'published'), 'baseline', '2001-01-01T00:00:00Z'
		FROM (SELECT g, gen_random_uuid() AS u FROM generate_series(1, 5000) g) x`)
	exec(`ANALYZE hatamoto_history`)

	at := time.Date(2001, 6, 1, 0, 0, 0, 0, time.UTC)
	rel, _ := Relation("hatamoto_entities", at)
	plan := func(q string, arg any) string {
		t.Helper()
		rows, err := tx.Query(ctx, "EXPLAIN "+q, arg)
		if err != nil {
			t.Fatalf("explain: %v", err)
		}
		defer rows.Close()
		var lines []string
		for rows.Next() {
			var l string
			if err := rows.Scan(&l); err != nil {
				t.Fatal(err)
			}
			lines = append(lines, l)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return strings.Join(lines, "\n")
	}

	bySlug := plan(`WITH hatamoto_entities AS (`+rel+`) SELECT e.id FROM hatamoto_entities e
		WHERE e.slug = $1 AND e.status = 'published' AND e.variant_key IS NULL ORDER BY e.created_at, e.id LIMIT 1`, "p1-42")
	if !strings.Contains(bySlug, "hatamoto_history_entity_slug_idx") {
		t.Fatalf("slug lookup does not use the slug index:\n%s", bySlug)
	}

	var id string
	if err := tx.QueryRow(ctx, `SELECT object_id FROM hatamoto_history WHERE kind = 'entity_published' AND snapshot ->> 'slug' = 'p1-42' AND op = 'baseline' AND valid_from = '2001-01-01T00:00:00Z'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	byID := plan(`WITH hatamoto_entities AS (`+rel+`) SELECT e.slug FROM hatamoto_entities e WHERE e.id = $1`, id)
	if !strings.Contains(byID, "hatamoto_history_entity_id_idx") {
		t.Fatalf("id lookup does not use the id index:\n%s", byID)
	}

	var slug string
	err = tx.QueryRow(ctx, `WITH hatamoto_entities AS (`+rel+`) SELECT e.slug FROM hatamoto_entities e WHERE e.id = $1`, id).Scan(&slug)
	if err != nil && err != pgx.ErrNoRows {
		t.Fatal(err)
	}
	if slug != "p1-42" {
		t.Fatalf("lookup by id returned %q, want p1-42", slug)
	}
}
