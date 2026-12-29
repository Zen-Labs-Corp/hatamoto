//go:build integration

package portability

import (
	"bytes"
	"context"
	"testing"
)

// The import loads menu items, terms and entities with their triggers off.
// Each imported row, and each published entity only, must still end with one
// open history row.
func TestImportRecordsHistoryForSelfRefTables(t *testing.T) {
	ctx := context.Background()
	src := scratchPool(t)
	if _, err := src.Exec(ctx, `
		WITH m AS (INSERT INTO hatamoto_menus (name, slug) VALUES ('Main', 'hist-main') RETURNING id),
		top AS (INSERT INTO hatamoto_menu_items (menu_id, label, link_type, url)
			SELECT id, 'Top', 'custom', '/top' FROM m RETURNING id, menu_id)
		INSERT INTO hatamoto_menu_items (menu_id, parent_id, label, link_type, url)
			SELECT menu_id, id, 'Child', 'custom', '/child' FROM top;
		WITH p AS (INSERT INTO hatamoto_terms (kind, slug, name) VALUES ('category', 'hist-parent', 'P') RETURNING id)
		INSERT INTO hatamoto_terms (kind, slug, name, parent_id) SELECT 'category', 'hist-child', 'C', id FROM p;
		INSERT INTO hatamoto_entities (schema_id, name, slug, status, attributes)
			SELECT id, 'Live', 'hist-live', 'published', '{}' FROM hatamoto_entity_schemas WHERE slug = 'post';
		INSERT INTO hatamoto_entities (schema_id, name, slug, status, attributes)
			SELECT id, 'Draft', 'hist-draft', 'draft', '{}' FROM hatamoto_entity_schemas WHERE slug = 'post'`); err != nil {
		t.Fatal(err)
	}
	archive := exportArchive(t, src, t.TempDir())

	dst := scratchPool(t)
	if _, err := Import(ctx, dst, bytes.NewReader(archive), ImportOptions{MediaDir: t.TempDir()}); err != nil {
		t.Fatalf("import: %v", err)
	}
	for _, c := range []struct{ kind, table, where string }{
		{"menu_item", "hatamoto_menu_items", "true"},
		{"term", "hatamoto_terms", "true"},
		{"entity_published", "hatamoto_entities", "status = 'published'"},
	} {
		var rows, missing, dup int
		if err := dst.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM `+c.table+` WHERE `+c.where+`),
			(SELECT count(*) FROM `+c.table+` r WHERE `+c.where+` AND NOT EXISTS (
				SELECT 1 FROM hatamoto_history h WHERE h.kind = $1 AND h.object_id = r.id::text AND h.valid_to IS NULL)),
			(SELECT count(*) FROM (SELECT 1 FROM hatamoto_history WHERE kind = $1 AND valid_to IS NULL
				GROUP BY object_id HAVING count(*) > 1) d)`, c.kind).Scan(&rows, &missing, &dup); err != nil {
			t.Fatal(err)
		}
		if rows == 0 || missing != 0 || dup != 0 {
			t.Errorf("%s: %d rows, %d without an open history row, %d duplicated", c.kind, rows, missing, dup)
		}
	}
	var draft int
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM hatamoto_history h JOIN hatamoto_entities e ON e.id::text = h.object_id
		WHERE h.kind = 'entity_published' AND e.status <> 'published'`).Scan(&draft); err != nil || draft != 0 {
		t.Errorf("history rows for unpublished entities: %d (%v)", draft, err)
	}
}
