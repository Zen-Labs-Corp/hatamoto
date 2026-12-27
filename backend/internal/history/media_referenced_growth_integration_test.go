//go:build integration

package history

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// MediaReferenced reads the trigram indexes, not every row: on 10x the history
// it touches under 4x the buffers (a scan would touch ~10x). Buffer counts, not
// wall time, so the check is deterministic. Everything runs in a rolled-back
// transaction.
func TestMediaReferencedGrowth(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 50k rows")
	}
	db := newHistoryDB(t)
	ctx := context.Background()
	tx, err := db.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // nothing seeded here is ever committed

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var have int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM pg_indexes WHERE indexname IN
		('hatamoto_history_snapshot_trgm_idx', 'hatamoto_entity_versions_attributes_trgm_idx')`).Scan(&have); err != nil {
		t.Fatal(err)
	}
	if have != 2 {
		t.Skip("pg_trgm indexes not installed")
	}
	exec(`SET LOCAL lock_timeout = '5s'`)

	// ~4 KB snapshots under one shared media dir, as storage paths have, so the
	// trigrams of the path prefix are common to every row.
	dir := "media/" + uuid.NewString()
	seed := func(from, to int) {
		exec(`INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
			SELECT 'entity_published', gen_random_uuid()::text, jsonb_build_object('slug', 'post-' || g,
				'attributes', jsonb_build_object('content',
					repeat('<p>Lorem ipsum dolor sit amet ' || md5(g::text) || '.</p>', 40)
					|| '<img src="/' || $1::text || '/img-' || md5((g % 5000)::text) || '_large.webp">')),
				'update', now() FROM generate_series($2::int, $3::int) g`, dir, from, to)
		exec(`SELECT gin_clean_pending_list('hatamoto_history_snapshot_trgm_idx'::regclass)`)
		exec(`ANALYZE hatamoto_history`)
	}

	id := uuid.NewString()
	keys := []string{id, dir + "/target-0001.jpg", dir + "/target-0001_large.jpg", dir + "/target-0001_medium.webp"}
	patterns := []string{}
	for _, n := range mediaNeedles(id, keys) {
		patterns = append(patterns, likeContains(n))
	}

	// buffers explains the query and returns the shared buffers it touched and its plan.
	buffers := func() (int, string) {
		t.Helper()
		exec(`SET LOCAL enable_seqscan = off`)
		var raw []byte
		if err := tx.QueryRow(ctx, `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) `+mediaReferencedSQL, id, keys, patterns).Scan(&raw); err != nil {
			t.Fatalf("explain: %v", err)
		}
		var doc []struct {
			Plan json.RawMessage
		}
		if err := json.Unmarshal(raw, &doc); err != nil || len(doc) != 1 {
			t.Fatalf("explain output: %v: %s", err, raw)
		}
		// A node's buffers include its children's: the root alone is the total.
		var root map[string]any
		if err := json.Unmarshal(doc[0].Plan, &root); err != nil {
			t.Fatal(err)
		}
		total := 0
		for _, k := range []string{"Shared Hit Blocks", "Shared Read Blocks"} {
			if v, ok := root[k].(float64); ok {
				total += int(v)
			}
		}
		return total, string(doc[0].Plan)
	}
	assertIndexes := func(plan string, rows int) {
		t.Helper()
		for _, name := range []string{"hatamoto_history_snapshot_trgm_idx", "hatamoto_entity_versions_attributes_trgm_idx"} {
			if !strings.Contains(plan, name) {
				t.Fatalf("%d rows: plan does not use %s:\n%s", rows, name, plan)
			}
		}
	}

	seed(1, 5000)
	b5, plan := buffers()
	assertIndexes(plan, 5000)
	seed(5001, 50000)
	b50, plan := buffers()
	assertIndexes(plan, 50000)
	t.Logf("buffers: 5k rows %d, 50k rows %d", b5, b50)
	if b50 >= 4*b5 {
		t.Fatalf("buffers grew %d -> %d (%.1fx) on 10x rows, want under 4x", b5, b50, float64(b50)/float64(b5))
	}
}
