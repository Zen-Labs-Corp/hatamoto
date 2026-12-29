//go:build integration

package history

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// newHistoryDB opens DATABASE_URL (a migrated database) or skips.
func newHistoryDB(t *testing.T) *database.DB {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set — skipping integration test")
	}
	db, err := database.New(context.Background(), config.DatabaseConfig{
		URL: dsn, MaxConnections: 6, MinConnections: 1,
		MaxConnLifetime: 30 * time.Minute, MaxConnIdleTime: 5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("database.New: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

func mustExec(t *testing.T, db *database.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Pool().Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// mark returns the database clock after a pause, so each write before it
// is at or before the mark and each write after it is later.
func mark(t *testing.T, db *database.DB) time.Time {
	t.Helper()
	time.Sleep(5 * time.Millisecond)
	var ts time.Time
	if err := db.Pool().QueryRow(context.Background(), `SELECT clock_timestamp()`).Scan(&ts); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	return ts
}

func field(t *testing.T, v *Version, key string) string {
	t.Helper()
	var m map[string]any
	if err := jsonx.Unmarshal(v.Snapshot, &m); err != nil {
		t.Fatal(err)
	}
	s, _ := m[key].(string)
	return s
}

func asOf(t *testing.T, s *Store, k Kind, id string, at time.Time) *Version {
	t.Helper()
	v, err := s.AsOf(context.Background(), k, id, at)
	if err != nil {
		t.Fatalf("AsOf %s %s: %v", k, id, err)
	}
	return v
}

// ensureSiteConfig makes sure the singleton row exists, removing it again if
// the test created it.
func ensureSiteConfig(t *testing.T, db *database.DB) {
	t.Helper()
	tag, err := db.Pool().Exec(context.Background(),
		`INSERT INTO hatamoto_site_config (id, company_name) VALUES (TRUE, 'Example') ON CONFLICT (id) DO NOTHING`)
	if err != nil {
		t.Fatal(err)
	}
	if tag.RowsAffected() > 0 {
		t.Cleanup(func() {
			mustExec(t, db, `DELETE FROM hatamoto_site_config WHERE id = TRUE`)
			mustExec(t, db, `DELETE FROM hatamoto_history WHERE kind = 'site_config'`)
		})
	}
}

func forgetHistory(t *testing.T, db *database.DB, k Kind, id string) {
	t.Helper()
	t.Cleanup(func() {
		mustExec(t, db, `DELETE FROM hatamoto_history WHERE kind = $1 AND object_id = $2`, string(k), id)
	})
}

func TestAsOfMenuItemRedirectSiteConfig(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	menuID, itemID, redirID := uuid.New(), uuid.New(), uuid.New()
	pre := uuid.NewString()[:8]
	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, $2, $2)`, menuID, "m-"+pre)
	t.Cleanup(func() {
		mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, menuID)
		mustExec(t, db, `DELETE FROM hatamoto_redirects WHERE id = $1`, redirID)
	})
	forgetHistory(t, db, KindMenu, menuID.String())
	forgetHistory(t, db, KindMenuItem, itemID.String())
	forgetHistory(t, db, KindRedirect, redirID.String())

	ensureSiteConfig(t, db)
	var oldTagline *string
	if err := db.Pool().QueryRow(ctx, `SELECT tagline FROM hatamoto_site_config WHERE id = TRUE`).Scan(&oldTagline); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		mustExec(t, db, `UPDATE hatamoto_site_config SET tagline = $1 WHERE id = TRUE`, oldTagline)
	})

	mustExec(t, db, `INSERT INTO hatamoto_menu_items (id, menu_id, label, link_type) VALUES ($1, $2, 'one', 'custom')`, itemID, menuID)
	mustExec(t, db, `INSERT INTO hatamoto_redirects (id, source_path, target_url) VALUES ($1, $2, '/one')`, redirID, "/r-"+pre)
	mustExec(t, db, `UPDATE hatamoto_site_config SET tagline = $1 WHERE id = TRUE`, "one-"+pre)
	t1 := mark(t, db)

	mustExec(t, db, `UPDATE hatamoto_menu_items SET label = 'two' WHERE id = $1`, itemID)
	mustExec(t, db, `UPDATE hatamoto_redirects SET target_url = '/two' WHERE id = $1`, redirID)
	mustExec(t, db, `UPDATE hatamoto_site_config SET tagline = $1 WHERE id = TRUE`, "two-"+pre)
	t2 := mark(t, db)

	for _, c := range []struct {
		kind     Kind
		id, key  string
		one, two string
	}{
		{KindMenuItem, itemID.String(), "label", "one", "two"},
		{KindRedirect, redirID.String(), "target_url", "/one", "/two"},
		{KindSiteConfig, SiteObject, "tagline", "one-" + pre, "two-" + pre},
	} {
		if got := field(t, asOf(t, s, c.kind, c.id, t1), c.key); got != c.one {
			t.Errorf("%s at T1: %s = %q, want %q", c.kind, c.key, got, c.one)
		}
		if got := field(t, asOf(t, s, c.kind, c.id, t2), c.key); got != c.two {
			t.Errorf("%s at T2: %s = %q, want %q", c.kind, c.key, got, c.two)
		}
	}

	// Strict: before the first state there is none.
	if _, err := s.AsOf(ctx, KindMenuItem, itemID.String(), t1.Add(-time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Errorf("AsOf before creation = %v, want ErrNotFound", err)
	}
	if start, ok, err := s.Start(ctx, KindMenuItem); err != nil || !ok || start.After(t1) {
		t.Errorf("Start = %v %v %v", start, ok, err)
	}
}

func TestRawUpdateRecorded(t *testing.T) {
	db := newHistoryDB(t)
	s := NewStore(db)
	id := uuid.New()
	slug := "t-" + uuid.NewString()[:8]
	mustExec(t, db, `INSERT INTO hatamoto_terms (id, kind, slug, name) VALUES ($1, 'category', $2, 'before')`, id, slug)
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_terms WHERE id = $1`, id) })
	forgetHistory(t, db, KindTerm, id.String())

	t1 := mark(t, db)
	mustExec(t, db, `UPDATE hatamoto_terms SET name = $2 WHERE id = $1`, id, "after")
	t2 := mark(t, db)

	if got := field(t, asOf(t, s, KindTerm, id.String(), t1), "name"); got != "before" {
		t.Errorf("name at T1 = %q", got)
	}
	if got := field(t, asOf(t, s, KindTerm, id.String(), t2), "name"); got != "after" {
		t.Errorf("name at T2 = %q", got)
	}
}

func TestEntityPublishedAsOf(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	schemaID := uuid.New()
	slug := "hist-" + uuid.NewString()[:8]
	mustExec(t, db, `INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}','{}')`, schemaID, slug)
	repo := entity.NewPostgresEntityRepository(db)
	svc := entity.NewService(entity.NewPostgresSchemaRepository(db), repo, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var ids []uuid.UUID
	t.Cleanup(func() {
		c := context.Background()
		mustExec(t, db, `DELETE FROM hatamoto_entities WHERE schema_id = $1`, schemaID)
		mustExec(t, db, `DELETE FROM hatamoto_entity_schemas WHERE id = $1`, schemaID)
		for _, id := range ids {
			_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_history WHERE kind = 'entity_published' AND object_id = $1`, id.String())
		}
	})
	create := func() *entity.Entity {
		e, err := svc.CreateEntity(ctx, nil, &entity.CreateEntityInput{SchemaID: schemaID, Name: "e-" + uuid.NewString()[:8], Attributes: jsontext.Value(`{"n":0}`)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, e.ID)
		return e
	}
	count := func(id uuid.UUID) int {
		var n int
		if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_history WHERE kind = 'entity_published' AND object_id = $1`, id.String()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	attrN := func(v *Version) float64 {
		var m struct {
			Attributes map[string]float64 `json:"attributes"`
		}
		if err := jsonx.Unmarshal(v.Snapshot, &m); err != nil {
			t.Fatal(err)
		}
		return m.Attributes["n"]
	}

	// A draft, edited, never appears.
	draft := create()
	if _, err := svc.UpdateEntity(ctx, draft.ID, nil, &entity.UpdateEntityInput{Attributes: ptr(jsontext.Value(`{"n":9}`))}); err != nil {
		t.Fatal(err)
	}
	if n := count(draft.ID); n != 0 {
		t.Errorf("draft has %d entity_published rows", n)
	}

	e := create()
	if n := count(e.ID); n != 0 {
		t.Fatalf("new draft has %d entity_published rows", n)
	}
	if _, err := svc.UpdateEntityStatus(ctx, e.ID, nil, entity.StatusPublished); err != nil {
		t.Fatal(err)
	}
	t1 := mark(t, db)

	// A draft save of the version table does not touch the entity row.
	if _, err := repo.CreateVersion(ctx, e.ID, 100, jsontext.Value(`{"n":0}`), nil, ptr(entity.AutosaveSummary)); err != nil {
		t.Fatal(err)
	}
	if n := count(e.ID); n != 1 {
		t.Fatalf("rows after version save = %d, want 1", n)
	}

	if _, err := svc.UpdateEntity(ctx, e.ID, nil, &entity.UpdateEntityInput{Attributes: ptr(jsontext.Value(`{"n":2}`))}); err != nil {
		t.Fatal(err)
	}
	t2 := mark(t, db)

	if _, err := svc.UpdateEntityStatus(ctx, e.ID, nil, entity.StatusDraft); err != nil {
		t.Fatal(err)
	}
	t3 := mark(t, db)

	if got := attrN(asOf(t, s, KindEntityPublished, e.ID.String(), t1)); got != 0 {
		t.Errorf("n in [T1,T2) = %v, want 0", got)
	}
	if got := attrN(asOf(t, s, KindEntityPublished, e.ID.String(), t2)); got != 2 {
		t.Errorf("n in [T2,T3) = %v, want 2", got)
	}
	if _, err := s.AsOf(ctx, KindEntityPublished, e.ID.String(), t3); !errors.Is(err, ErrNotFound) {
		t.Errorf("AsOf after unpublish = %v, want ErrNotFound", err)
	}
	all, err := s.AllAsOf(ctx, KindEntityPublished, t1)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, v := range all {
		if v.ObjectID == e.ID.String() {
			found = true
		}
		if v.ObjectID == draft.ID.String() {
			t.Error("draft entity in AllAsOf")
		}
	}
	if !found {
		t.Error("published entity missing from AllAsOf")
	}
}

func TestHiddenSecrets(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	ensureSiteConfig(t, db)
	var old *string
	if err := db.Pool().QueryRow(ctx, `SELECT site_access_password_hash FROM hatamoto_site_config WHERE id = TRUE`).Scan(&old); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		mustExec(t, db, `UPDATE hatamoto_site_config SET site_access_password_hash = $1 WHERE id = TRUE`, old)
	})
	count := func() int {
		var n int
		if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_history WHERE kind = 'site_config'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	mustExec(t, db, `UPDATE hatamoto_site_config SET site_access_password_hash = $1 WHERE id = TRUE`, "hash-"+uuid.NewString())
	if after := count(); after != before {
		t.Errorf("site_config rows %d -> %d after a secret-only update", before, after)
	}
}

func ptr[T any](v T) *T { return &v }
