//go:build integration

package historyrestore

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/media"
)

// withDirectWriters gives the service the content type and media services the direct kinds write through.
func (f *fx) withDirectWriters() {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	schemas := entity.NewPostgresSchemaRepository(f.db)
	f.svc.Schemas = entity.NewService(schemas, entity.NewPostgresEntityRepository(f.db), logger)
	f.svc.Media = media.NewService(media.NewPostgresRepository(f.db), media.Config{}, logger)
}

func schemaJSON(fields ...string) string {
	props := ""
	for i, name := range fields {
		if i > 0 {
			props += ","
		}
		props += `"` + name + `":{"type":"string"}`
	}
	return `{"type":"object","properties":{` + props + `}}`
}

func TestRestoreA1_Schema(t *testing.T) {
	f := newFx(t)
	f.withDirectWriters()
	id := uuid.New()
	f.exec(f.userA, `INSERT INTO hatamoto_entity_schemas (id, name, slug, schema) VALUES ($1, 'Recipe', 'recipe', $2::jsonb)`, id, schemaJSON("a", "b"))
	at := f.instant()
	f.exec(f.userA, `UPDATE hatamoto_entity_schemas SET name = 'Dish', schema = $2::jsonb WHERE id = $1`, id, schemaJSON("a", "c"))

	res := f.mustRestore(history.KindEntitySchema, id.String(), at, f.userA)
	if res.Changeset != 0 {
		t.Errorf("a content type restore is direct, changeset = %d", res.Changeset)
	}
	if by := f.newestBy(history.KindEntitySchema, id.String()); by == nil || *by != f.userA {
		t.Errorf("changed_by = %v, want %s", by, f.userA)
	}
	if got := query[string](f, `SELECT name || ' ' || (schema->'properties')::text FROM hatamoto_entity_schemas WHERE id = $1`, id); got != `Dish {"a": {"type": "string"}, "b": {"type": "string"}}` {
		t.Errorf("schema = %s (the name stays, the fields come back)", got)
	}
}

func TestRestoreA1_Media(t *testing.T) {
	f := newFx(t)
	f.withDirectWriters()
	id := uuid.New()
	f.exec(f.userA, `INSERT INTO hatamoto_media
		(id, filename, original_filename, mime_type, file_size, storage_path, public_url, width, height, variants, alt_text, caption, credit, folder)
		VALUES ($1, 'f.png', 'f.png', 'image/png', 1234, 'f.png', '/media/f.png', 640, 480, '[]', 'old alt', 'old caption', 'old credit', '/old')`, id)
	at := f.instant()
	f.exec(f.userA, `UPDATE hatamoto_media SET alt_text = 'new alt', caption = 'new caption', credit = '', folder = '/new',
		public_url = '/media/g.png', width = 800, file_size = 99 WHERE id = $1`, id)

	f.mustRestore(history.KindMediaMeta, id.String(), at, f.userA)
	if by := f.newestBy(history.KindMediaMeta, id.String()); by == nil || *by != f.userA {
		t.Errorf("changed_by = %v, want %s", by, f.userA)
	}
	if got := query[string](f, `SELECT alt_text || '|' || caption || '|' || credit || '|' || folder FROM hatamoto_media WHERE id = $1`, id); got != "old alt|old caption|old credit|/old" {
		t.Errorf("details = %q", got)
	}
	if got := query[string](f, `SELECT public_url || '|' || width || '|' || file_size FROM hatamoto_media WHERE id = $1`, id); got != "/media/g.png|800|99" {
		t.Errorf("file columns = %q, a restore must leave them", got)
	}
}

// termName is the live name of a term.
func termName(f *fx, id uuid.UUID) string {
	return query[string](f, `SELECT name FROM hatamoto_terms WHERE id = $1`, id)
}

// newTerm inserts a term as user and returns its id.
func newTerm(f *fx, user uuid.UUID, name string) uuid.UUID {
	id := uuid.New()
	f.exec(user, `INSERT INTO hatamoto_terms (id, kind, slug, name) VALUES ($1, 'tag', 'news', $2)`, id, name)
	return id
}

func TestRestoreA2(t *testing.T) {
	f := newFx(t)
	id := newTerm(f, f.userA, "v0")
	t0 := f.instant()
	f.exec(f.userA, `UPDATE hatamoto_terms SET name = 'v1' WHERE id = $1`, id)
	before := f.instant() // the state just before the restore

	f.mustRestore(history.KindTerm, id.String(), t0, f.userA)
	if got := termName(f, id); got != "v0" {
		t.Fatalf("after the restore name = %q, want v0", got)
	}
	f.mustRestore(history.KindTerm, id.String(), before, f.userA)
	if got := termName(f, id); got != "v1" {
		t.Errorf("after restoring the restore name = %q, want v1", got)
	}
}

func TestRestoreA3(t *testing.T) {
	f := newFx(t)
	id := newTerm(f, f.userA, "v0")
	at := f.instant()
	f.exec(f.userB, `UPDATE hatamoto_terms SET name = 'by b' WHERE id = $1`, id)

	p, err := f.svc.Preview(f.as(f.userA), Target{Kind: history.KindTerm, Object: id.String(), At: at}, f.userA)
	if err != nil {
		t.Fatal(err)
	}
	c := p.Items[0].Conflict
	if c == nil || c.Actor == nil || *c.Actor != f.userB || c.Count != 1 {
		t.Fatalf("conflict = %+v, want one edit by user B", c)
	}

	rows := f.historyRows(history.KindTerm, id.String())
	_, err = f.svc.Apply(f.as(f.userA), Request{Target: p.Target, Basis: p.Basis, User: f.userA})
	if !errors.Is(err, ErrUnconfirmed) {
		t.Fatalf("without confirm: %v, want ErrUnconfirmed", err)
	}
	if got, n := termName(f, id), f.historyRows(history.KindTerm, id.String()); got != "by b" || n != rows {
		t.Errorf("a refused restore wrote: name = %q, history rows %d -> %d", got, rows, n)
	}

	res, err := f.svc.Apply(f.as(f.userA), Request{Target: p.Target, Basis: p.Basis, Confirmed: []string{"term"}, User: f.userA})
	if err != nil {
		t.Fatalf("with confirm: %v", err)
	}
	if len(res.Forced) != 1 || res.Forced[0] != "term" {
		t.Errorf("Forced = %v", res.Forced)
	}
	if got := termName(f, id); got != "v0" {
		t.Errorf("name = %q, want v0", got)
	}
}

func TestRestoreStale(t *testing.T) {
	f := newFx(t)
	id := newTerm(f, f.userA, "v0")
	at := f.instant()
	f.exec(f.userA, `UPDATE hatamoto_terms SET name = 'v1' WHERE id = $1`, id)

	p, err := f.svc.Preview(f.as(f.userA), Target{Kind: history.KindTerm, Object: id.String(), At: at}, f.userA)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(f.userA, `UPDATE hatamoto_terms SET name = 'v2' WHERE id = $1`, id) // between the page and the button

	rows := f.historyRows(history.KindTerm, id.String())
	if _, err := f.svc.Apply(f.as(f.userA), Request{Target: p.Target, Basis: p.Basis, User: f.userA}); !errors.Is(err, ErrStale) {
		t.Fatalf("err = %v, want ErrStale", err)
	}
	if got, n := termName(f, id), f.historyRows(history.KindTerm, id.String()); got != "v2" || n != rows {
		t.Errorf("a stale restore wrote: name = %q, history rows %d -> %d", got, rows, n)
	}
}

func TestRestoreA4(t *testing.T) {
	f := newFx(t)
	f.withDirectWriters()
	id := uuid.New()
	f.exec(f.userA, `INSERT INTO hatamoto_entity_schemas (id, name, slug, schema) VALUES ($1, 'Recipe', 'recipe', $2::jsonb)`, id, schemaJSON("a"))
	at := f.instant()
	f.exec(f.userA, `UPDATE hatamoto_entity_schemas SET schema = $2::jsonb WHERE id = $1`, id, schemaJSON("a", "b"))
	for _, slug := range []string{"one", "two"} {
		f.exec(f.userA, `INSERT INTO hatamoto_entities (schema_id, name, slug, attributes) VALUES ($1, $2, $2, '{"a":"x","b":"keep me"}')`, id, slug)
	}
	entries := func() string {
		return query[string](f, `SELECT coalesce(string_agg(e::text, '|' ORDER BY slug), '') FROM hatamoto_entities e WHERE schema_id = $1`, id)
	}
	before := entries()

	p, err := f.svc.Preview(f.as(f.userA), Target{Kind: history.KindEntitySchema, Object: id.String(), At: at}, f.userA)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Removed) != 1 || p.Removed[0].Field != "b" {
		t.Fatalf("Removed = %+v, want field b", p.Removed)
	}
	if _, err := f.svc.Apply(f.as(f.userA), Request{Target: p.Target, Basis: p.Basis, User: f.userA}); err != nil {
		t.Fatal(err)
	}
	if got := query[string](f, `SELECT (schema->'properties')::text FROM hatamoto_entity_schemas WHERE id = $1`, id); got != `{"a": {"type": "string"}}` {
		t.Errorf("fields = %s", got)
	}
	if after := entries(); after != before {
		t.Errorf("entries changed:\n before %s\n after  %s", before, after)
	}
}
