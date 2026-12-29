//go:build integration

package menu

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// refTargets returns the entry ids indexed for one menu, as sorted strings.
func refTargets(t *testing.T, f *csFixture, menuID uuid.UUID) []string {
	t.Helper()
	rows, err := f.db.Pool().Query(context.Background(),
		`SELECT target_entity_id::text FROM hatamoto_entry_refs WHERE user_kind = 'menu_item' AND user_id = $1 ORDER BY 1`, menuID.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func sortedIDs(ids ...uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	slices.Sort(out)
	return out
}

func TestEntryRefs_MenuSavePaths(t *testing.T) {
	f := newCSFixture(t)
	ctx := context.Background()
	schemaID := uuid.New()
	e1, e2 := uuid.New(), uuid.New()
	sfx := schemaID.String()[:8]
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.db.Pool().Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO hatamoto_entity_schemas (id, name, slug, schema) VALUES ($1, $2, $2, '{"type":"object","properties":{}}')`, schemaID, "it-refs-"+sfx)
	t.Cleanup(func() { _, _ = f.db.Pool().Exec(ctx, `DELETE FROM hatamoto_entity_schemas WHERE id=$1`, schemaID) })
	for i, id := range []uuid.UUID{e1, e2} {
		mustExec(`INSERT INTO hatamoto_entities (id, schema_id, name, slug, status) VALUES ($1,$2,'E',$3,'published')`, id, schemaID, "e"+string(rune('a'+i))+"-"+sfx)
	}
	t.Cleanup(func() { _, _ = f.db.Pool().Exec(ctx, `DELETE FROM hatamoto_entities WHERE schema_id=$1`, schemaID) })

	m, err := f.repo.CreateMenu(ctx, &CreateMenuInput{Name: "refs-" + sfx, Slug: "refs-" + sfx})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.repo.DeleteMenu(ctx, m.ID) })
	want := func(ids ...uuid.UUID) {
		t.Helper()
		if got := refTargets(t, f, m.ID); !slices.Equal(got, sortedIDs(ids...)) {
			t.Fatalf("menu refs = %v, want %v", got, sortedIDs(ids...))
		}
	}

	ext := "https://example.com/"
	if err := f.repo.ReplaceMenu(ctx, m.ID, nil, []ReplaceItem{
		{Label: "One", LinkType: LinkTypeEntity, EntityID: &e1, Parent: -1},
		{Label: "Two", LinkType: LinkTypeEntity, EntityID: &e2, Parent: -1},
		{Label: "Ext", LinkType: LinkTypeCustom, URL: &ext, Parent: -1},
	}); err != nil {
		t.Fatal(err)
	}
	want(e1, e2)
	if err := f.repo.ReplaceMenu(ctx, m.ID, nil, []ReplaceItem{{Label: "One", LinkType: LinkTypeEntity, EntityID: &e1, Parent: -1}}); err != nil {
		t.Fatal(err)
	}
	want(e1)

	item, err := f.repo.CreateMenuItem(ctx, m.ID, &CreateMenuItemInput{Label: "Two", LinkType: LinkTypeEntity, EntityID: &e2})
	if err != nil {
		t.Fatal(err)
	}
	want(e1, e2)
	none := "none"
	if _, err := f.repo.UpdateMenuItem(ctx, item.ID, &UpdateMenuItemInput{LinkType: &none}); err != nil {
		t.Fatal(err)
	}
	want(e1)
	if err := f.repo.DeleteMenuItem(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	want(e1)

	// A changeset applied in a rolled-back transaction leaves the index unchanged.
	if err := f.db.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := f.svc.ApplyChangesetTx(ctx, tx, MenuOp{ID: &m.ID, Name: m.Name, Items: []ReplaceItem{{Label: "Two", LinkType: LinkTypeEntity, EntityID: &e2, Parent: -1}}}); err != nil {
			return err
		}
		return context.Canceled
	}); err == nil {
		t.Fatal("want rollback")
	}
	want(e1)

	if err := f.repo.DeleteMenu(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	want()
}
