//go:build integration

package history

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

// legacyMediaReferencedSQL is the query before the single-conversion rewrite,
// kept to measure the gain.
const legacyMediaReferencedSQL = `SELECT
	EXISTS (SELECT 1 FROM hatamoto_history h, unnest($2::text[]) k
		WHERE NOT (h.kind = 'media_meta' AND h.object_id = $1) AND strpos(h.snapshot::text, k) > 0)
	OR EXISTS (SELECT 1 FROM hatamoto_entity_versions v, unnest($2::text[]) k
		WHERE strpos(v.attributes::text, k) > 0)`

// TestMediaReferencedSeeded100k: on 100 000 history rows MediaReferenced answers
// within the media delete timeout (5 s) and at least 5x faster than the old query.
// Only the history arm is seeded (entity_versions rows need entities and users);
// it holds the bulk of the data. Everything runs in a rolled-back transaction.
func TestMediaReferencedSeeded100k(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 100k rows")
	}
	db := newHistoryDB(t)
	ctx := context.Background()
	tx, err := db.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// ~4 KB snapshots whose HTML embeds OTHER media paths, never the target.
	if _, err := tx.Exec(ctx, `INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
		SELECT 'entity_published', gen_random_uuid()::text, jsonb_build_object('slug', 'post-' || g,
			'attributes', jsonb_build_object('content',
				repeat('<p>Lorem ipsum dolor sit amet ' || md5(g::text) || '.</p>', 40)
				|| '<img src="/media/perf/img-' || md5((g % 5000)::text) || '_large.webp">')),
			'update', now() FROM generate_series(1, 100000) g`); err != nil {
		t.Fatalf("seed: %v", err)
	}

	id := uuid.NewString()
	keys := []string{id, "perf/target-0001.jpg"}
	for _, s := range []string{"thumbnail", "medium", "large", "xlarge", "xxlarge"} {
		keys = append(keys, "perf/target-0001_"+s+".jpg")
	}
	for _, s := range []string{"medium", "large", "xlarge", "xxlarge"} {
		keys = append(keys, "perf/target-0001_"+s+".webp")
	}
	// The item's own media_meta row holds its keys and must not count.
	if _, err := tx.Exec(ctx, `INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
		VALUES ('media_meta', $1, '{"storage_path": "perf/target-0001.jpg"}', 'update', now())`, id); err != nil {
		t.Fatalf("seed media_meta: %v", err)
	}

	timeNew := func() (bool, time.Duration) {
		start := time.Now()
		ok, err := mediaReferenced(ctx, tx, id, keys)
		if err != nil {
			t.Fatalf("mediaReferenced: %v", err)
		}
		return ok, time.Since(start)
	}
	if ok, _ := timeNew(); ok { // warm-up
		t.Fatal("miss case reported a reference")
	}
	_, best := timeNew()
	for range 2 {
		if _, d := timeNew(); d < best {
			best = d
		}
	}
	t.Logf("new MediaReferenced on 100k rows: %v", best)

	if os.Getenv("HATAMOTO_PERF_STRICT") != "0" {
		if best >= 5*time.Second { // keepFilesTimeout, internal/media/service.go
			t.Errorf("new query took %v, want under the 5s media delete timeout", best)
		}
		start := time.Now()
		var old bool
		if err := tx.QueryRow(ctx, legacyMediaReferencedSQL, id, keys).Scan(&old); err != nil {
			t.Fatal(err)
		}
		legacy := time.Since(start)
		t.Logf("old query: %v (%.1fx)", legacy, float64(legacy)/float64(best))
		if old {
			t.Fatal("legacy query found a reference in the miss case")
		}
		if legacy < 5*best {
			t.Errorf("new query %v is not 5x faster than old %v", best, legacy)
		}
	}

	// Hit case: one row embeds a variant path.
	if _, err := tx.Exec(ctx, `INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from)
		VALUES ('entity_published', gen_random_uuid()::text, jsonb_build_object('attributes', jsonb_build_object('content',
			'<img src="https://cdn.example/perf/target-0001_large.webp">')), 'update', now())`); err != nil {
		t.Fatalf("seed hit: %v", err)
	}
	if ok, err := mediaReferenced(ctx, tx, id, keys); err != nil || !ok {
		t.Errorf("hit case = %v, %v; want true", ok, err)
	}
}
