//go:build integration

package migrations_test

import (
	"context"
	"fmt"
	"testing"
)

// BenchmarkBulkEntityUpdate measures one UPDATE statement over n published
// entities, with the row-level history trigger on and off. Each statement
// changes a snapshot column, so every row closes its open history row and
// writes a new one. The gap between the two runs is the trigger's cost; the
// numbers and the decision they support are in docs/adr/0022-entity-history-per-row.md.
//
//	DATABASE_URL=... go test -tags integration -run '^$' -bench BulkEntityUpdate -benchtime 20x -timeout 30m ./migrations/
func BenchmarkBulkEntityUpdate(b *testing.B) {
	ctx := context.Background()
	db, _ := scratchDB(b)
	if _, err := provider(b, db).Up(ctx); err != nil {
		b.Fatalf("up: %v", err)
	}
	for i, n := range []int{1, 1000, 10000} {
		sid := fmt.Sprintf("00000000-0000-0000-0000-0000000b%04d", i)
		mustExec(b, db, `INSERT INTO hatamoto_entity_schemas (id, name, slug, schema, settings) VALUES ($1, $2, $2, '{"type":"object"}', '{}')`, sid, fmt.Sprintf("bench%d", n))
		mustExec(b, db, `INSERT INTO hatamoto_entities (schema_id, name, slug, status)
			SELECT $1, 'E' || g, 'e' || g, 'published' FROM generate_series(1, $2::int) g`, sid, n)
		for _, trigger := range []bool{true, false} {
			name := fmt.Sprintf("rows=%d/history=%s", n, map[bool]string{true: "on", false: "off"}[trigger])
			b.Run(name, func(b *testing.B) {
				if !trigger {
					mustExec(b, db, `ALTER TABLE hatamoto_entities DISABLE TRIGGER trg_history_upd_entities`)
					defer mustExec(b, db, `ALTER TABLE hatamoto_entities ENABLE TRIGGER trg_history_upd_entities`)
				}
				mustExec(b, db, `ANALYZE hatamoto_history`)
				mustExec(b, db, `ANALYZE hatamoto_entities`)
				before := histCount(b, db, `kind = 'entity_published'`)
				b.ResetTimer()
				for b.Loop() {
					mustExec(b, db, `UPDATE hatamoto_entities SET sort_order = sort_order + 1 WHERE schema_id = $1`, sid)
				}
				b.StopTimer()
				written := histCount(b, db, `kind = 'entity_published'`) - before
				if trigger && written < n {
					b.Fatalf("history rows written = %d, want at least %d", written, n)
				}
				if !trigger && written != 0 {
					b.Fatalf("trigger off still wrote %d history rows", written)
				}
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/row")
				b.ReportMetric(float64(written)/float64(b.N), "history_rows/op")
			})
		}
	}
}
