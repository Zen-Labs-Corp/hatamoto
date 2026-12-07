//go:build integration

package platformimport

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/wpimport"
)

// testEnv is a database with the importer's services. It skips without
// DATABASE_URL and removes everything the source imported, before and after.
type testEnv struct {
	d    *wpimport.Deps
	pool *pgxpool.Pool
}

func newTestEnv(t *testing.T, source string) *testEnv {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	d := wpimport.NewDeps(db, wpimport.DepsConfig{MediaDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(d.Close)
	e := &testEnv{d: d, pool: db.Pool()}
	e.cleanup(source)
	t.Cleanup(func() { e.cleanup(source) })
	return e
}

// cleanup deletes the entities, terms, id-map rows and runs of one source.
func (e *testEnv) cleanup(source string) {
	ctx := context.Background()
	like := source + ":%"
	for _, q := range []string{
		`DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE $1`,
		`DELETE FROM hatamoto_terms WHERE id IN (SELECT target_id FROM hatamoto_import_map WHERE source LIKE $1 AND kind = 'term')`,
		`DELETE FROM hatamoto_redirects WHERE id IN (SELECT target_id FROM hatamoto_import_map WHERE source LIKE $1 AND kind = 'redirect')`,
		`DELETE FROM hatamoto_media WHERE id IN (SELECT target_id FROM hatamoto_import_map WHERE source LIKE $1 AND kind = 'media')`,
		`DELETE FROM hatamoto_import_map WHERE source LIKE $1`,
		`DELETE FROM hatamoto_import_runs WHERE source = $2`,
	} {
		args := []any{like}
		if q[len(q)-2:] == "$2" {
			args = append(args, source)
		}
		_, _ = e.pool.Exec(ctx, q, args...)
	}
}

// run imports exp and returns the result.
func (e *testEnv) run(t *testing.T, exp *Export, o Options) *Result {
	t.Helper()
	st := wpimport.NewSourceStore(e.pool, exp.Source, exp.Ref)
	r, err := NewRunner(e.d, st, exp, o)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Run(context.Background(), uuid.Nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return res
}

// count runs a count query.
func (e *testEnv) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// entityCount counts the entities a source imported.
func (e *testEnv) entityCount(t *testing.T, source string) int {
	return e.count(t, `SELECT count(*) FROM hatamoto_entities WHERE metadata->>'import_key' LIKE $1`, source+":%")
}

// pickedPerson makes the person an owner picks in the wizard.
func (e *testEnv) pickedPerson(t *testing.T, source string) uuid.UUID {
	t.Helper()
	res, err := e.d.Entities.Import(context.Background(), nil, entity.ImportBatch{Source: source, Items: []entity.ImportItem{{
		Key: source + ":author:picked", SchemaSlug: person.SchemaSlug, Name: "Picked Author", Slug: source + "-picked-author",
		Status: entity.StatusDraft, Attributes: []byte(`{"public":false}`),
	}}})
	if err != nil || res.Items[0].Err != nil {
		t.Fatalf("picked person: %v %v", err, res)
	}
	return res.Items[0].ID
}

// entityRow is what the tests read back of an imported entity.
type entityRow struct {
	Slug, Status, Schema string
	Published            *time.Time
	Attrs                map[string]any
	Byline               *uuid.UUID
}

func (e *testEnv) row(t *testing.T, key string) entityRow {
	t.Helper()
	var r entityRow
	var raw []byte
	err := e.pool.QueryRow(context.Background(), `
		SELECT e.slug, e.status, s.slug, e.published_at, e.attributes, e.byline_person_id
		FROM hatamoto_entities e JOIN hatamoto_entity_schemas s ON s.id = e.schema_id
		WHERE e.metadata->>'import_key' = $1`, key).Scan(&r.Slug, &r.Status, &r.Schema, &r.Published, &raw, &r.Byline)
	if err != nil {
		t.Fatalf("entity %s: %v", key, err)
	}
	r.Attrs = map[string]any{}
	if err := jsonUnmarshal(raw, &r.Attrs); err != nil {
		t.Fatal(err)
	}
	return r
}
