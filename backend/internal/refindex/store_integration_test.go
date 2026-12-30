//go:build integration

package refindex

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestStore(t *testing.T) {
	ctx := context.Background()
	db := newIntegrationDB(t)
	st := NewStore(db)
	sch := seedSchema(t, db, refsSchema)
	slug := uuid.NewString()[:8]
	a := seedEntity(t, db, sch, "target-a-"+slug, "published", `{}`)
	b := seedEntity(t, db, sch, "target-b-"+slug, "published", `{}`)
	none := seedEntity(t, db, sch, "target-none-"+slug, "published", `{}`)
	live := seedEntity(t, db, sch, "live-"+slug, "published", fmt.Sprintf(`{"main":"%s","related":["%s"]}`, a, b))
	draft := seedEntity(t, db, sch, "draft-"+slug, "draft", fmt.Sprintf(`{"main":"%s"}`, a))
	self := seedEntity(t, db, sch, "self-"+slug, "published", `{}`)
	mustExec(t, db, `UPDATE hatamoto_entities SET attributes = $2::jsonb WHERE id = $1`, self, fmt.Sprintf(`{"main":"%s"}`, self))
	inTx(t, db, func(tx pgx.Tx) error { return SyncEntitiesTx(ctx, tx, live, draft, self) })

	t.Run("entity uses carry name and status, self use is left out", func(t *testing.T) {
		uses, total, err := st.Uses(ctx, a, 10)
		if err != nil || total != 2 || len(uses) != 2 {
			t.Fatalf("Uses = %v, %d, %v; want 2 uses", uses, total, err)
		}
		byName := map[string]UseView{}
		for _, u := range uses {
			byName[u.Name] = u
		}
		if u := byName["live-"+slug]; u.Status != "published" || u.Kind != KindEntity || u.EntityID == nil || *u.EntityID != live || u.Detail != "main" {
			t.Fatalf("live use = %+v", u)
		}
		if u := byName["draft-"+slug]; u.Status != "draft" {
			t.Fatalf("draft use = %+v", u)
		}
		if _, total, _ := st.Uses(ctx, self, 10); total != 0 {
			t.Fatalf("self-reference listed: %d", total)
		}
	})

	t.Run("limit caps the list, not the total", func(t *testing.T) {
		uses, total, err := st.Uses(ctx, a, 1)
		if err != nil || total != 2 || len(uses) != 1 {
			t.Fatalf("Uses = %v, %d, %v", uses, total, err)
		}
	})

	menu := uuid.New()
	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, 'Main nav', $2)`, menu, "rfui-"+menu.String()[:8])
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, menu) })
	mustExec(t, db, `INSERT INTO hatamoto_menu_items (menu_id, label, link_type, entity_id) VALUES ($1, 'Contact us', 'entity', $2)`, menu, b)
	inTx(t, db, func(tx pgx.Tx) error { return SyncMenuTx(ctx, tx, menu) })

	t.Run("menu use has the menu name and the item label", func(t *testing.T) {
		uses, total, err := st.Uses(ctx, b, 10)
		if err != nil || total != 2 {
			t.Fatalf("Uses = %v, %d, %v", uses, total, err)
		}
		// Entities sort before menus.
		if uses[0].Kind != KindEntity || uses[1].Kind != KindMenuItem || uses[1].Name != "Main nav" || uses[1].Detail != "Contact us" || uses[1].Status != "" {
			t.Fatalf("uses = %+v", uses)
		}
	})

	t.Run("CountByTargets", func(t *testing.T) {
		got, err := st.CountByTargets(ctx, []uuid.UUID{a, b, none})
		if err != nil {
			t.Fatal(err)
		}
		if got[a] != 2 || got[b] != 2 || got[none] != 0 || len(got) != 2 {
			t.Fatalf("counts = %v", got)
		}
		if got, err := st.CountByTargets(ctx, nil); err != nil || len(got) != 0 {
			t.Fatalf("empty ids = %v, %v", got, err)
		}
	})

	t.Run("UsersOf", func(t *testing.T) {
		ids, every, err := st.UsersOf(ctx, []uuid.UUID{a})
		slices.SortFunc(ids, func(x, y uuid.UUID) int { return slices.Compare(x[:], y[:]) })
		want := []uuid.UUID{live, draft}
		slices.SortFunc(want, func(x, y uuid.UUID) int { return slices.Compare(x[:], y[:]) })
		if err != nil || every || !slices.Equal(ids, want) {
			t.Fatalf("UsersOf(a) = %v, %v, %v; want %v, false", ids, every, err, want)
		}
		ids, every, err = st.UsersOf(ctx, []uuid.UUID{b})
		if err != nil || !every || !slices.Equal(ids, []uuid.UUID{live}) {
			t.Fatalf("UsersOf(b) = %v, %v, %v; want [live], true", ids, every, err)
		}
		if ids, every, err := st.UsersOf(ctx, nil); err != nil || every || ids != nil {
			t.Fatalf("UsersOf(nil) = %v, %v, %v", ids, every, err)
		}
	})

	t.Run("an orphan menu row is not listed", func(t *testing.T) {
		orphan := seedEntity(t, db, sch, "orphan-target-"+slug, "published", `{}`)
		mustExec(t, db, `INSERT INTO hatamoto_entry_refs (user_kind, user_id, field_path, target_entity_id) VALUES ('menu_item', $1::text, $1::text, $2)`, uuid.New(), orphan)
		t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_entry_refs WHERE target_entity_id = $1`, orphan) })
		if _, total, err := st.Uses(ctx, orphan, 10); err != nil || total != 0 {
			t.Fatalf("orphan total = %d, %v", total, err)
		}
		if _, every, _ := st.UsersOf(ctx, []uuid.UUID{orphan}); every {
			t.Fatal("orphan row marks every page")
		}
	})

	t.Run("an embed row is a use of its page", func(t *testing.T) {
		target := seedEntity(t, db, sch, "embed-target-"+slug, "published", `{}`)
		mustExec(t, db, `INSERT INTO hatamoto_entry_refs (user_kind, user_id, field_path, locale, target_entity_id, user_entity_id) VALUES ('embed', $1::text, 'hours.friday', '', $2, $1::uuid)`, live, target)
		mustExec(t, db, `INSERT INTO hatamoto_entry_refs (user_kind, user_id, field_path, locale, target_entity_id, user_entity_id) VALUES ('entity', $1::text, 'related', '', $2, $1::uuid)`, live, target)
		t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_entry_refs WHERE target_entity_id = $1`, target) })
		uses, total, err := st.Uses(ctx, target, 10)
		if err != nil || total != 2 || len(uses) != 2 {
			t.Fatalf("Uses = %v, %d, %v; want 2 uses", uses, total, err)
		}
		var embed *UseView
		for i := range uses {
			if uses[i].Kind == KindEmbed {
				embed = &uses[i]
			}
		}
		if embed == nil || embed.Name != "live-"+slug || embed.Detail != "hours.friday" || embed.EntityID == nil || *embed.EntityID != live {
			t.Fatalf("embed use = %+v", embed)
		}
		if counts, err := st.CountByTargets(ctx, []uuid.UUID{target}); err != nil || counts[target] != 2 {
			t.Fatalf("CountByTargets = %v, %v", counts, err)
		}
		if ids, every, err := st.UsersOf(ctx, []uuid.UUID{target}); err != nil || every || len(ids) != 1 || ids[0] != live {
			t.Fatalf("UsersOf = %v, %v, %v; want the page once", ids, every, err)
		}
	})
}
