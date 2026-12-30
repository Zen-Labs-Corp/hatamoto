//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"testing"
	"time"
)

// TestListAttrValues_ColdQueryTime seeds a few thousand entities and prints the
// time of the distinct/count query the attrValues cache saves per render.
func TestListAttrValues_ColdQueryTime(t *testing.T) {
	ctx := context.Background()
	db := newIntegrationDB(t)
	schemas := NewPostgresSchemaRepository(db)
	pub := NewPostgresPublicRepository(db)
	sch, err := schemas.Create(ctx, &CreateSchemaInput{Name: "attr-proof", Slug: "attr-proof", Schema: jsontext.Value(`{"type":"object","properties":{}}`)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = schemas.Delete(ctx, sch.ID) })
	conn, err := db.GetConn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	const n = 5000
	if _, err := conn.Exec(ctx, `
		INSERT INTO hatamoto_entities (schema_id, name, slug, status, published_at, attributes)
		SELECT $1, 'e'||g, 'attr-proof-'||g, 'published', now(), jsonb_build_object('city', 'city-'||(g % 200))
		FROM generate_series(1, $2) g`, sch.ID, n); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.ExecWithTimeout(ctx, 30*time.Second, `DELETE FROM hatamoto_entities WHERE schema_id = $1`, sch.ID)
	})
	if _, err := conn.Exec(ctx, `ANALYZE hatamoto_entities`); err != nil {
		t.Fatal(err)
	}

	const runs = 20
	var total time.Duration
	var rows int
	for range runs {
		start := time.Now()
		got, err := pub.ListAttrValues(ctx, []string{"attr-proof"}, "city", 100)
		if err != nil {
			t.Fatal(err)
		}
		total += time.Since(start)
		rows = len(got)
	}
	fmt.Printf("PROOF entities=%d distinct_rows=%d avg_query=%s over %d runs\n", n, rows, total/runs, runs)
}
