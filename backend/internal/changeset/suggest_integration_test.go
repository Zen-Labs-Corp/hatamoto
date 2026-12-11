//go:build integration

package changeset

import (
	"errors"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

// madeBy publishes an entry as plugin ("" is the owner) and returns its id.
func (f *fixture) madeBy(plugin, slug string) string {
	f.t.Helper()
	cs := f.begin(plugin)
	f.stage(cs, f.entityItem("", slug, "x"))
	f.publish(cs)
	var id string
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT id FROM hatamoto_entities WHERE schema_id = $1 AND slug = $2`, f.schema.ID, slug).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) suggestion(target string, attrs map[string]any) Item {
	fields := make([]string, 0, len(attrs))
	for k := range attrs {
		fields = append(fields, k)
	}
	if len(fields) == 2 && fields[0] > fields[1] {
		fields[0], fields[1] = fields[1], fields[0]
	}
	return Item{Kind: KindEntity, Op: OpUpsert, TargetID: target, Suggested: true,
		Payload: raw(map[string]any{"schema": f.schema.Slug, "attributes": attrs, "fields": fields})}
}

func (f *fixture) counters(cs int64) (items, bytes int) {
	f.t.Helper()
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT item_count, payload_bytes FROM hatamoto_changesets WHERE id = $1`, cs).Scan(&items, &bytes); err != nil {
		f.t.Fatal(err)
	}
	return items, bytes
}

func TestSuggestStage(t *testing.T) {
	f := newFixture(t)
	ownerEntry := f.madeBy("", "sg-owner-"+f.tag)
	otherEntry := f.madeBy("beta", "sg-beta-"+f.tag)
	ownEntry := f.madeBy("alpha", "sg-own-"+f.tag)

	cs := f.begin("alpha")
	for _, id := range []string{ownerEntry, otherEntry} {
		f.stage(cs, f.suggestion(id, map[string]any{"content": "y"}))
		if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1 AND target_id = $2 AND suggested_by = 'plugin:alpha'`, cs, id); n != 1 {
			t.Errorf("suggestion on %s: %d rows, want 1", id, n)
		}
	}
	items, err := loadItems(f.ctx, f.db.Pool(), cs, false)
	if err != nil || len(items) != 2 || !items[0].Suggested {
		t.Fatalf("loadItems = %+v, %v", items, err)
	}

	if err := f.eng.Stage(f.ctx, cs, f.suggestion(ownEntry, map[string]any{"content": "y"})); !errors.Is(err, ErrSuggestOwn) || !errors.Is(err, ErrInvalidItem) {
		t.Errorf("own entry: err = %v, want invalid item", err)
	}
	wrong := f.suggestion(ownerEntry, map[string]any{"content": "y"})
	wrong.Payload = raw(map[string]any{"schema": "other-schema", "attributes": map[string]any{"content": "y"}, "fields": []string{"content"}})
	if err := f.eng.Stage(f.ctx, cs, wrong); !errors.Is(err, ErrNotOwned) {
		t.Errorf("wrong schema: err = %v, want not owned", err)
	}
	if err := f.eng.Stage(f.ctx, cs, f.suggestion("00000000-0000-4000-8000-000000000001", map[string]any{"content": "y"})); !errors.Is(err, entity.ErrEntityNotFound) {
		t.Errorf("missing entry: err = %v, want not found", err)
	}
	mismatch := f.suggestion(ownerEntry, map[string]any{"content": "y"})
	mismatch.Payload = raw(map[string]any{"schema": f.schema.Slug, "attributes": map[string]any{"content": "y"}, "fields": []string{"other"}})
	if err := f.eng.Stage(f.ctx, cs, mismatch); !errors.Is(err, ErrInvalidItem) || errors.Is(err, ErrSuggestOwn) {
		t.Errorf("fields mismatch: err = %v, want invalid item", err)
	}

	edit, err := f.eng.BeginEdit(f.ctx, EditOptions{Requester: "owner", Stages: []StageSpec{{Name: "review", Group: "owner"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.eng.Stage(f.ctx, edit, f.suggestion(ownerEntry, map[string]any{"content": "y"})); !errors.Is(err, ErrInvalidItem) {
		t.Errorf("edit changeset: err = %v, want invalid item", err)
	}
}

func TestSuggestReplacesOpen(t *testing.T) {
	f := newFixture(t)
	target := f.madeBy("", "sg-rep-"+f.tag)

	first := f.begin("alpha")
	f.stage(first, f.suggestion(target, map[string]any{"content": "one"}))
	f.stage(first, f.entityItem("k", "sg-rep-new-"+f.tag, "z"))
	before, bytesBefore := f.counters(first)
	if before != 2 {
		t.Fatalf("items = %d", before)
	}

	// The same run replaces it.
	f.stage(first, f.suggestion(target, map[string]any{"content": "two"}))
	if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE suggested_by = 'plugin:alpha' AND target_id = $1`, target); n != 1 {
		t.Errorf("same run: %d rows, want 1", n)
	}
	if items, _ := f.counters(first); items != 2 {
		t.Errorf("same run item_count = %d, want 2", items)
	}

	// A later run replaces it in the older changeset, whose counters drop.
	itemsBefore, bytesBefore := f.counters(first)
	second := f.begin("alpha")
	f.stage(second, f.suggestion(target, map[string]any{"content": "three"}))
	if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE suggested_by = 'plugin:alpha' AND target_id = $1`, target); n != 1 {
		t.Errorf("later run: %d rows, want 1", n)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1 AND suggested_by IS NOT NULL`, second); n != 1 {
		t.Errorf("the new suggestion is not in the later changeset")
	}
	itemsAfter, bytesAfter := f.counters(first)
	if itemsAfter != itemsBefore-1 || bytesAfter >= bytesBefore {
		t.Errorf("counters %d/%d -> %d/%d, want one item and its bytes less", itemsBefore, bytesBefore, itemsAfter, bytesAfter)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1`, first); n != itemsAfter {
		t.Errorf("item rows = %d, item_count = %d", n, itemsAfter)
	}
	// The counter is exactly what the remaining rows weigh, after every replace.
	for _, id := range []int64{first, second} {
		if n, b := f.counters(id); n < 0 || b != f.count(`SELECT COALESCE(sum(octet_length(payload::text)), 0) FROM hatamoto_changeset_items WHERE changeset_id = $1`, id) {
			t.Errorf("changeset %d: item_count %d payload_bytes %d do not match its rows", id, n, b)
		}
	}
}

func TestSuggestionStates(t *testing.T) {
	f := newFixture(t)
	target := f.madeBy("", "sg-state-"+f.tag)
	other := f.madeBy("", "sg-state2-"+f.tag)

	cs := f.begin("alpha")
	f.stage(cs, f.suggestion(target, map[string]any{"content": "y"}))
	got, err := f.eng.SuggestionStates(f.ctx, "alpha", []string{target, other})
	if err != nil {
		t.Fatal(err)
	}
	if got[target] != SuggestionOpen || got[other] != SuggestionNone {
		t.Errorf("states = %v, want open/none", got)
	}
	// Another plugin's suggestion is not alpha's.
	if got, _ := f.eng.SuggestionStates(f.ctx, "beta", []string{target}); got[target] != SuggestionNone {
		t.Errorf("beta sees %q, want none", got[target])
	}
}

// SuggestionStates reads decided suggestions too, which the open-only unique
// index cannot serve: the lookup needs an index over every suggested item.
func TestSuggestionLookupIndexExists(t *testing.T) {
	f := newFixture(t)
	if n := f.count(`SELECT count(*) FROM pg_indexes WHERE tablename = 'hatamoto_changeset_items'
		AND indexname = 'hatamoto_changeset_items_suggestion_target' AND indexdef NOT LIKE '%result%'`); n != 1 {
		t.Errorf("suggestion lookup index missing or limited to open items")
	}
}
