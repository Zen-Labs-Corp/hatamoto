//go:build integration

package refindex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// newIntegrationDB opens DATABASE_URL (a migrated database) or skips.
func newIntegrationDB(t testing.TB) *database.DB {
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

func mustExec(t testing.TB, db *database.DB, sql string, args ...any) {
	t.Helper()
	if _, err := db.Pool().Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// refsSchema has a single reference field, one array reference field and a repeater.
const refsSchema = `{"type":"object","properties":{
	"title":{"type":"string"},
	"main":{"type":"string","x-entity-schema":"page"},
	"related":{"type":"array","items":{"type":"string"},"x-entity-schema":"page"},
	"ctas":{"type":"array","items":{"type":"object","properties":{"page":{"type":"string","x-entity-schema":"page"}}}}}}`

func seedSchema(t testing.TB, db *database.DB, schema string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	slug := "rfui-" + id.String()[:8]
	mustExec(t, db, `INSERT INTO hatamoto_entity_schemas (id, name, slug, schema) VALUES ($1, $2, $2, $3::jsonb)`, id, slug, schema)
	t.Cleanup(func() {
		mustExec(t, db, `DELETE FROM hatamoto_entities WHERE schema_id = $1`, id)
		mustExec(t, db, `DELETE FROM hatamoto_entity_schemas WHERE id = $1`, id)
	})
	return id
}

func seedEntity(t testing.TB, db *database.DB, schemaID uuid.UUID, slug, status, attrs string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	mustExec(t, db, `INSERT INTO hatamoto_entities (id, schema_id, name, slug, status, attributes, published_at)
		VALUES ($1, $2, $3, $3, $4::text, $5::jsonb, CASE WHEN $4::text = 'published' THEN now() END)`, id, schemaID, slug, status, attrs)
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_entities WHERE id = $1`, id) })
	return id
}

func inTx(t testing.TB, db *database.DB, fn func(pgx.Tx) error) {
	t.Helper()
	if err := db.WithTx(context.Background(), fn); err != nil {
		t.Fatal(err)
	}
}

// userRows is "path>target" for every row of one user, sorted.
func userRows(t testing.TB, db *database.DB, kind, userID string) []string {
	t.Helper()
	rows, err := db.Pool().Query(context.Background(),
		`SELECT field_path, target_entity_id FROM hatamoto_entry_refs WHERE user_kind = $1 AND user_id = $2`, kind, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		var id uuid.UUID
		if err := rows.Scan(&p, &id); err != nil {
			t.Fatal(err)
		}
		out = append(out, p+">"+id.String())
	}
	slices.Sort(out)
	return out
}

func wantRows(t testing.TB, got []string, want ...string) {
	t.Helper()
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
}

func syncEntity(t testing.TB, db *database.DB, id uuid.UUID) {
	t.Helper()
	inTx(t, db, func(tx pgx.Tx) error { return SyncEntitiesTx(context.Background(), tx, id) })
}

func TestSyncEntities_RewritesOnChange(t *testing.T) {
	db := newIntegrationDB(t)
	sch := seedSchema(t, db, refsSchema)
	a := seedEntity(t, db, sch, "a-"+uuid.NewString()[:8], "published", `{}`)
	b := seedEntity(t, db, sch, "b-"+uuid.NewString()[:8], "published", `{}`)
	user := seedEntity(t, db, sch, "user-"+uuid.NewString()[:8], "draft", fmt.Sprintf(`{"related":["%s"]}`, a))

	syncEntity(t, db, user)
	wantRows(t, userRows(t, db, KindEntity, user.String()), "related>"+a.String())

	mustExec(t, db, `UPDATE hatamoto_entities SET attributes = $2::jsonb WHERE id = $1`, user,
		fmt.Sprintf(`{"related":["%s"],"ctas":[{"page":"%s"}]}`, b, a))
	syncEntity(t, db, user)
	wantRows(t, userRows(t, db, KindEntity, user.String()), "related>"+b.String(), "ctas[0].page>"+a.String())

	// Draft users are indexed and carry their user entity and locale.
	var n int
	if err := db.Pool().QueryRow(context.Background(),
		`SELECT count(*) FROM hatamoto_entry_refs WHERE user_id = $1 AND user_entity_id = $2
		AND locale = (SELECT locale FROM hatamoto_entities WHERE id = $2)`, user.String(), user).Scan(&n); err != nil || n != 2 {
		t.Fatalf("user_entity_id rows = %d, err %v", n, err)
	}
}

func TestSyncEntities_SlugAndMissingTargets(t *testing.T) {
	db := newIntegrationDB(t)
	sch := seedSchema(t, db, refsSchema)
	slug := "target-" + uuid.NewString()[:8]
	pub := seedEntity(t, db, sch, slug, "published", `{}`)
	missing := uuid.New()
	user := seedEntity(t, db, sch, "user-"+uuid.NewString()[:8], "published",
		fmt.Sprintf(`{"main":"%s","related":["%s","no-such-slug-%s"]}`, slug, missing, uuid.NewString()[:8]))

	syncEntity(t, db, user)
	// The slug resolves to the published row, the id of a missing entity is kept,
	// the unknown slug is skipped.
	wantRows(t, userRows(t, db, KindEntity, user.String()), "main>"+pub.String(), "related>"+missing.String())

	// A draft with the slug is not a target.
	draftSlug := "draft-" + uuid.NewString()[:8]
	seedEntity(t, db, sch, draftSlug, "draft", `{}`)
	mustExec(t, db, `UPDATE hatamoto_entities SET attributes = $2::jsonb WHERE id = $1`, user, fmt.Sprintf(`{"main":"%s"}`, draftSlug))
	syncEntity(t, db, user)
	wantRows(t, userRows(t, db, KindEntity, user.String()))
}

func TestSyncEntities_MissingUserLeavesNoRows(t *testing.T) {
	db := newIntegrationDB(t)
	gone := uuid.New()
	mustExec(t, db, `INSERT INTO hatamoto_entry_refs (user_kind, user_id, field_path, target_entity_id) VALUES ('entity', $1::text, 'x', $2)`, gone, uuid.New())
	syncEntity(t, db, gone)
	wantRows(t, userRows(t, db, KindEntity, gone.String()))
}

func TestSyncMenu(t *testing.T) {
	db := newIntegrationDB(t)
	sch := seedSchema(t, db, refsSchema)
	a := seedEntity(t, db, sch, "a-"+uuid.NewString()[:8], "published", `{}`)
	b := seedEntity(t, db, sch, "b-"+uuid.NewString()[:8], "published", `{}`)
	menu := uuid.New()
	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, 'm', $2)`, menu, "rfui-"+menu.String()[:8])
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, menu) })
	items := map[uuid.UUID]*uuid.UUID{uuid.New(): &a, uuid.New(): &b, uuid.New(): nil}
	for id, target := range items {
		if target != nil {
			mustExec(t, db, `INSERT INTO hatamoto_menu_items (id, menu_id, label, link_type, entity_id) VALUES ($1, $2, 'x', 'entity', $3)`, id, menu, *target)
		} else {
			mustExec(t, db, `INSERT INTO hatamoto_menu_items (id, menu_id, label, link_type, url) VALUES ($1, $2, 'x', 'external', 'https://example.com')`, id, menu)
		}
	}
	inTx(t, db, func(tx pgx.Tx) error { return SyncMenuTx(context.Background(), tx, menu) })
	var want []string
	for id, target := range items {
		if target != nil {
			want = append(want, id.String()+">"+target.String())
		}
	}
	wantRows(t, userRows(t, db, KindMenuItem, menu.String()), want...)

	inTx(t, db, func(tx pgx.Tx) error { return DeleteUserTx(context.Background(), tx, KindMenuItem, menu.String()) })
	wantRows(t, userRows(t, db, KindMenuItem, menu.String()))
}

func TestSyncTheme(t *testing.T) {
	db := newIntegrationDB(t)
	sch := seedSchema(t, db, refsSchema)
	a := seedEntity(t, db, sch, "a-"+uuid.NewString()[:8], "published", `{}`)
	theme := "rfui-theme-" + uuid.NewString()[:8]
	mustExec(t, db, `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source)
		VALUES ('theme', $1, '1.0.0', $2::jsonb, '\x00', 'x', 'dev')`, theme,
		`{"settings_schema":{"type":"object","properties":{"cta":{"type":"string","x-entity-schema":"page"},"tagline":{"type":"string"}}}}`)
	mustExec(t, db, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, $2::jsonb)`, theme,
		fmt.Sprintf(`{"cta":"%s","tagline":"hello"}`, a))
	t.Cleanup(func() {
		mustExec(t, db, `DELETE FROM hatamoto_theme_settings WHERE theme = $1`, theme)
		mustExec(t, db, `DELETE FROM hatamoto_packages WHERE name = $1`, theme)
	})
	inTx(t, db, func(tx pgx.Tx) error { return SyncThemeTx(context.Background(), tx, theme) })
	wantRows(t, userRows(t, db, KindThemeSetting, theme), "cta>"+a.String())

	// A slug value is not indexed for themes (the form stores ids).
	mustExec(t, db, `UPDATE hatamoto_theme_settings SET settings = '{"cta":"some-slug"}' WHERE theme = $1`, theme)
	inTx(t, db, func(tx pgx.Tx) error { return SyncThemeTx(context.Background(), tx, theme) })
	wantRows(t, userRows(t, db, KindThemeSetting, theme))
}

func TestSync_RolledBackTxLeavesTableUnchanged(t *testing.T) {
	db := newIntegrationDB(t)
	sch := seedSchema(t, db, refsSchema)
	a := seedEntity(t, db, sch, "a-"+uuid.NewString()[:8], "published", `{}`)
	user := seedEntity(t, db, sch, "user-"+uuid.NewString()[:8], "published", fmt.Sprintf(`{"main":"%s"}`, a))
	syncEntity(t, db, user)
	before := userRows(t, db, KindEntity, user.String())
	wantRows(t, before, "main>"+a.String())

	boom := errors.New("rollback")
	err := db.WithTx(context.Background(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), `UPDATE hatamoto_entities SET attributes = '{}' WHERE id = $1`, user); err != nil {
			return err
		}
		if err := SyncEntitiesTx(context.Background(), tx, user); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM hatamoto_entry_refs WHERE user_id = $1`, user.String()).Scan(&n); err != nil || n != 0 {
			return fmt.Errorf("inside the tx rows = %d, err %v", n, err)
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("tx error = %v", err)
	}
	wantRows(t, userRows(t, db, KindEntity, user.String()), before...)
}

// A save holds its entity row and then rewrites the index rows; a rebuild batch
// must not take the index rows first, or the two deadlock (40P01).
func TestSyncEntities_NoDeadlockWithSave(t *testing.T) {
	db := newIntegrationDB(t)
	ctx := context.Background()
	sch := seedSchema(t, db, refsSchema)
	target := seedEntity(t, db, sch, "t-"+uuid.NewString()[:8], "published", `{}`)
	attrs := fmt.Sprintf(`{"main":"%s"}`, target)
	x := seedEntity(t, db, sch, "x-"+uuid.NewString()[:8], "published", attrs)
	y := seedEntity(t, db, sch, "y-"+uuid.NewString()[:8], "published", attrs)
	syncEntity(t, db, x)
	syncEntity(t, db, y)

	save, err := db.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer save.Rollback(ctx)
	if _, err := save.Exec(ctx, `UPDATE hatamoto_entities SET attributes = $2::jsonb WHERE id = $1`, x, attrs); err != nil {
		t.Fatal(err)
	}

	rebuild := make(chan error, 1)
	go func() {
		rebuild <- db.WithTx(ctx, func(tx pgx.Tx) error { return SyncEntitiesTx(ctx, tx, y, x) })
	}()
	// Wait until the rebuild is blocked on the save's entity lock.
	for i := 0; ; i++ {
		var n int
		if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%FOR SHARE OF e%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			break
		}
		if i > 100 {
			t.Fatal("the rebuild never waited for the save")
		}
		time.Sleep(50 * time.Millisecond)
	}

	if err := SyncEntitiesTx(ctx, save, x); err != nil {
		t.Fatalf("save sync: %v", err)
	}
	if err := save.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-rebuild:
		if err != nil {
			t.Fatalf("rebuild: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("rebuild still blocked")
	}
	wantRows(t, userRows(t, db, KindEntity, x.String()), "main>"+target.String())
	wantRows(t, userRows(t, db, KindEntity, y.String()), "main>"+target.String())
}
