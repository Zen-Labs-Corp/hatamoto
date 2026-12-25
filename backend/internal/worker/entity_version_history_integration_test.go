//go:build integration

package worker

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
)

// DATABASE_URL=... go test -tags=integration ./internal/worker -run EntityVersionHistory
func TestEntityVersionHistoryCap_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set — skipping integration test")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Pool().Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	// One entity with 14 versions: v1 live 2 years ago, v2 live 40 days ago, the rest drafts.
	schemaID, entityID := uuid.New(), uuid.New()
	slug := "vhist-" + uuid.NewString()[:8]
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}','{}')`, schemaID, slug)
	exec(`INSERT INTO hatamoto_entities (id, schema_id, name, slug, status, attributes) VALUES ($1,$2,$3,$3,'draft','{"n":0}')`, entityID, schemaID, slug)
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE id = $1`, entityID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entity_schemas WHERE id = $1`, schemaID)
	})
	for v := 1; v <= 14; v++ {
		live := "NULL"
		switch v {
		case 1:
			live = "now() - interval '2 years'"
		case 2:
			live = "now() - interval '40 days'"
		}
		exec(fmt.Sprintf(`INSERT INTO hatamoto_entity_versions (entity_id, version, attributes, live_at) VALUES ($1,$2,$3,%s)`, live),
			entityID, v, jsontext.Value(fmt.Sprintf(`{"n":%d}`, v+100)))
	}

	// History rows: closed 2 years ago, closed 40 days ago, and an open one.
	kind := "menu"
	oldObj, recentObj, openObj := uuid.NewString(), uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_history WHERE kind = $1 AND object_id = ANY($2)`,
			kind, []string{oldObj, recentObj, openObj})
	})
	insertHist := func(obj, from, to string) {
		exec(fmt.Sprintf(`INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from, valid_to)
			VALUES ($1, $2, '{}', 'insert', now() - interval '%s', %s)`, from, to), kind, obj)
	}
	insertHist(oldObj, "3 years", "now() - interval '2 years'")
	insertHist(recentObj, "1 year", "now() - interval '40 days'")
	insertHist(openObj, "3 years", "NULL")

	versions := func() map[int]bool {
		rows, err := db.Pool().Query(ctx, `SELECT version FROM hatamoto_entity_versions WHERE entity_id = $1`, entityID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		got := map[int]bool{}
		for rows.Next() {
			var v int
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			got[v] = true
		}
		return got
	}
	histRows := func() map[string]bool {
		rows, err := db.Pool().Query(ctx, `SELECT object_id FROM hatamoto_history WHERE kind = $1 AND object_id = ANY($2)`,
			kind, []string{oldObj, recentObj, openObj})
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		got := map[string]bool{}
		for rows.Next() {
			var o string
			if err := rows.Scan(&o); err != nil {
				t.Fatal(err)
			}
			got[o] = true
		}
		return got
	}
	check := func(label string, got map[int]bool, want map[int]bool) {
		t.Helper()
		for v := 1; v <= 14; v++ {
			if got[v] != want[v] {
				t.Errorf("%s: version %d kept=%v, want %v", label, v, got[v], want[v])
			}
		}
	}

	keep := func(context.Context) (int, error) { return 10, nil } // the clamped minimum
	repo := entity.NewPostgresEntityRepository(db)

	// No cap: every live version and every history row stays; drafts 3 and 4 fall out of keep=10 (12 unprotected, newest 10 stay).
	NewEntityVersionWorker(repo, keep, logger).Run(ctx)
	check("no cap", versions(), map[int]bool{1: true, 2: true, 5: true, 6: true, 7: true, 8: true, 9: true, 10: true, 11: true, 12: true, 13: true, 14: true})
	if h := histRows(); !h[oldObj] || !h[recentObj] || !h[openObj] {
		t.Errorf("no cap: history rows = %v, want all kept", h)
	}

	// Cap of one year: v1 loses its protection, the 2-year-old history row goes.
	// v1 now counts against keep with the drafts and is older than all of them.
	one := 1
	w := NewEntityVersionWorker(repo, keep, logger)
	w.SetHistory(history.NewStore(db), func(context.Context) (*int, error) { return &one, nil })
	if err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	got := versions()
	if got[2] != true {
		t.Errorf("cap: version 2 (live 40 days ago) pruned, want kept")
	}
	if got[1] {
		t.Errorf("cap: version 1 (live 2 years ago) kept, want pruned")
	}
	if h := histRows(); h[oldObj] || !h[recentObj] || !h[openObj] {
		t.Errorf("cap: history rows = %v, want only the 2-year row deleted", h)
	}
}
