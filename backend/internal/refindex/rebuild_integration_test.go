//go:build integration

package refindex

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestRebuild(t *testing.T) {
	ctx := context.Background()
	db := newIntegrationDB(t)
	s1 := seedSchema(t, db, refsSchema)
	s2 := seedSchema(t, db, refsSchema)
	tag := uuid.NewString()[:8]
	a := seedEntity(t, db, s1, "a-"+tag, "published", `{}`)
	b := seedEntity(t, db, s2, "b-"+tag, "published", `{}`)
	u1 := seedEntity(t, db, s1, "u1-"+tag, "published", fmt.Sprintf(`{"main":"%s","related":["%s","b-%s"]}`, a, a, tag))
	u2 := seedEntity(t, db, s2, "u2-"+tag, "draft", fmt.Sprintf(`{"ctas":[{"page":"%s"},{"page":"%s"}]}`, a, b))
	u3 := seedEntity(t, db, s2, "u3-"+tag, "published", `{"title":"no refs"}`)
	users := []uuid.UUID{u1, u2, u3}

	menu := uuid.New()
	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, 'm', $2)`, menu, "rfui-"+menu.String()[:8])
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, menu) })
	mustExec(t, db, `INSERT INTO hatamoto_menu_items (menu_id, label, link_type, entity_id) VALUES ($1, 'x', 'entity', $2), ($1, 'y', 'entity', $3)`, menu, a, b)

	theme := "rfui-theme-" + tag
	mustExec(t, db, `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source)
		VALUES ('theme', $1, '1.0.0', $2::jsonb, '\x00', 'x', 'dev')`, theme,
		`{"settings_schema":{"type":"object","properties":{"cta":{"type":"string","x-entity-schema":"page"}}}}`)
	mustExec(t, db, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, $2::jsonb)`, theme, fmt.Sprintf(`{"cta":"%s"}`, b))
	t.Cleanup(func() {
		mustExec(t, db, `DELETE FROM hatamoto_theme_settings WHERE theme = $1`, theme)
		mustExec(t, db, `DELETE FROM hatamoto_packages WHERE name = $1`, theme)
	})

	// The rows of this test, as a sorted comparable set.
	snapshot := func() []string {
		rows, err := db.Pool().Query(ctx, `
			SELECT user_kind || '|' || user_id || '|' || field_path || '|' || target_entity_id || '|' || COALESCE(user_entity_id::text, '')
			FROM hatamoto_entry_refs
			WHERE user_entity_id = ANY($1) OR user_id = $2 OR user_id = $3`, users, menu.String(), theme)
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
		slices.Sort(out)
		return out
	}

	// Seeded rows were written without the index (raw SQL): start from a corrupt table.
	mustExec(t, db, `INSERT INTO hatamoto_entry_refs (user_kind, user_id, field_path, target_entity_id, user_entity_id)
		VALUES ('entity', $1::text, 'main', $2, $1::uuid)`, u1, uuid.New()) // wrong target
	orphanMenu := uuid.New()
	mustExec(t, db, `INSERT INTO hatamoto_entry_refs (user_kind, user_id, field_path, target_entity_id) VALUES ('menu_item', $1::text, $1::text, $2)`, orphanMenu, a)
	orphanTheme := "gone-" + tag
	mustExec(t, db, `INSERT INTO hatamoto_entry_refs (user_kind, user_id, field_path, target_entity_id) VALUES ('theme_setting', $1, 'cta', $2)`, orphanTheme, a)
	t.Cleanup(func() {
		mustExec(t, db, `DELETE FROM hatamoto_entry_refs WHERE user_id = ANY($1)`, []string{orphanMenu.String(), orphanTheme})
	})

	st, err := Rebuild(ctx, db)
	if err != nil || st.Skipped {
		t.Fatalf("Rebuild = %+v, %v", st, err)
	}
	if st.Entities < 3 || st.Menus < 1 || st.Themes < 1 || st.Rows < 8 {
		t.Fatalf("stats = %+v", st)
	}
	first := snapshot()
	want := []string{
		fmt.Sprintf("entity|%s|main|%s|%s", u1, a, u1),
		fmt.Sprintf("entity|%s|related|%s|%s", u1, a, u1),
		fmt.Sprintf("entity|%s|related|%s|%s", u1, b, u1),
		fmt.Sprintf("entity|%s|ctas[0].page|%s|%s", u2, a, u2),
		fmt.Sprintf("entity|%s|ctas[1].page|%s|%s", u2, b, u2),
		fmt.Sprintf("theme_setting|%s|cta|%s|", theme, b),
	}
	var wantMenu int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_entry_refs WHERE user_kind = 'menu_item' AND user_id = $1`, menu.String()).Scan(&wantMenu); err != nil || wantMenu != 2 {
		t.Fatalf("menu rows = %d, %v", wantMenu, err)
	}
	var n int
	for _, w := range want {
		if !slices.Contains(first, w) {
			t.Errorf("missing row %q in %v", w, first)
		}
	}
	if len(first) != len(want)+2 {
		t.Errorf("rows = %d, want %d: %v", len(first), len(want)+2, first)
	}
	for _, orphan := range []string{orphanMenu.String(), orphanTheme} {
		if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_entry_refs WHERE user_id = $1`, orphan).Scan(&n); err != nil || n != 0 {
			t.Errorf("orphan %s rows = %d, %v", orphan, n, err)
		}
	}

	// A second run gives the same set.
	if _, err := Rebuild(ctx, db); err != nil {
		t.Fatal(err)
	}
	if second := snapshot(); !slices.Equal(first, second) {
		t.Fatalf("second rebuild differs:\n%v\n%v", first, second)
	}
}

func TestRebuild_SkippedWhileLocked(t *testing.T) {
	ctx := context.Background()
	db := newIntegrationDB(t)
	conn, err := db.Pool().Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('hatamoto_entry_refs_rebuild'))`).Scan(&locked); err != nil || !locked {
		t.Fatalf("lock = %v, %v", locked, err)
	}
	st, err := Rebuild(ctx, db)
	if err != nil || !st.Skipped {
		t.Fatalf("Rebuild while locked = %+v, %v", st, err)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('hatamoto_entry_refs_rebuild'))`); err != nil {
		t.Fatal(err)
	}
	if st, err := Rebuild(ctx, db); err != nil || st.Skipped {
		t.Fatalf("Rebuild after unlock = %+v, %v", st, err)
	}
}
