//go:build integration

package historyrestore

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	_ "github.com/jackc/pgx/v5/stdlib"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/taxonomy"
	"hatamoto.dev/core/migrations"
)

const testTheme = "testTheme"

// fx is a scratch database with the real changeset engine and writers.
type fx struct {
	t     *testing.T
	db    *database.DB
	eng   *changeset.Engine
	svc   *Service
	userA uuid.UUID
	userB uuid.UUID
}

// newFx migrates an empty database next to DATABASE_URL (the pattern of the branch tests).
func newFx(t *testing.T) *fx {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}
	ctx := context.Background()
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	name := "hm_hr_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create scratch db: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	raw, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, raw, migrations.FS, goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	db, err := database.New(ctx, config.DatabaseConfig{URL: u.String(), MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	f := &fx{t: t, db: db, userA: uuid.New(), userB: uuid.New()}
	for i, u := range []uuid.UUID{f.userA, f.userB} {
		if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_users (id, email, role, name) VALUES ($1, $2, 'editor', 'User')`,
			u, []string{"a@example.test", "b@example.test"}[i]); err != nil {
			t.Fatal(err)
		}
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	f.eng = &changeset.Engine{
		DB: db, Logger: logger,
		Writers: map[changeset.Kind]changeset.KindWriter{
			changeset.KindTerm:          changeset.TermWriter{Svc: taxonomy.NewService(taxonomy.NewPostgresRepository(db), logger)},
			changeset.KindMenu:          changeset.MenuWriter{Svc: menu.NewService(menu.NewPostgresRepository(db), logger)},
			changeset.KindRedirect:      changeset.RedirectWriter{Svc: redirect.NewService(db, logger)},
			changeset.KindSiteSettings:  changeset.SiteSettingsWriter{},
			changeset.KindThemeSettings: themeWriter(),
		},
		AuditTx: func(ctx context.Context, tx pgx.Tx, action, target string, detail map[string]any) error {
			return audit.Record(ctx, tx, audit.Event{Actor: "system", ActorKind: audit.KindSystem, Action: action, Target: target, Detail: detail})
		},
	}
	f.svc = &Service{History: history.NewStore(db), Engine: f.eng, DB: db, Theme: activeTheme{}, Entities: sqlEntities{db}}
	return f
}

func themeWriter() changeset.ThemeSettingsWriter {
	return changeset.ThemeSettingsWriter{
		Active: func() string { return testTheme },
		Put: func(ctx context.Context, tx changeset.Tx, th string, v jsontext.Value) error {
			_, err := tx.Exec(ctx, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, $2::jsonb)
				ON CONFLICT (theme) DO UPDATE SET settings = EXCLUDED.settings`, th, v)
			return err
		},
		Reload:     func(context.Context, string) {},
		Invalidate: func(context.Context) {},
	}
}

// activeTheme is a theme manager with one active theme that accepts every settings object.
type activeTheme struct{}

func (activeTheme) Active(context.Context) (string, error) { return testTheme, nil }
func (activeTheme) Validate(context.Context, string, jsontext.Value) ([]string, error) {
	return nil, nil
}

// sqlEntities answers Exists from the entries table.
type sqlEntities struct{ db *database.DB }

func (s sqlEntities) Exists(ctx context.Context, id uuid.UUID) (bool, error) {
	var ok bool
	err := s.db.Pool().QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hatamoto_entities WHERE id = $1)`, id).Scan(&ok)
	return ok, err
}

// as is a context that carries user as the signed-in user.
func (f *fx) as(user uuid.UUID) context.Context {
	return database.WithUser(context.Background(), user)
}

// exec runs one write in a transaction stamped with user, so the history row names them.
func (f *fx) exec(user uuid.UUID, q string, args ...any) {
	f.t.Helper()
	ctx := f.as(user)
	err := database.InTx(ctx, f.db.Pool(), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, q, args...)
		return err
	})
	if err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
}

// instant is the newest instant any history row started at: a point after everything written so far.
func (f *fx) instant() time.Time {
	f.t.Helper()
	var at time.Time
	if err := f.db.Pool().QueryRow(context.Background(), `SELECT max(valid_from) FROM hatamoto_history`).Scan(&at); err != nil {
		f.t.Fatal(err)
	}
	return at
}

// restore previews and applies a restore as user, ticking confirm.
func (f *fx) restore(kind history.Kind, object string, at time.Time, user uuid.UUID, confirm ...string) (Result, error) {
	f.t.Helper()
	ctx := f.as(user)
	p, err := f.svc.Preview(ctx, Target{Kind: kind, Object: object, At: at}, user)
	if err != nil {
		return Result{}, err
	}
	return f.svc.Apply(ctx, Request{Target: p.Target, Basis: p.Basis, Confirmed: confirm, User: user})
}

// mustRestore is restore that fails the test on an error.
func (f *fx) mustRestore(kind history.Kind, object string, at time.Time, user uuid.UUID, confirm ...string) Result {
	f.t.Helper()
	res, err := f.restore(kind, object, at, user, confirm...)
	if err != nil {
		f.t.Fatalf("restore %s %s: %v", kind, object, err)
	}
	return res
}

// newestBy is who wrote the open history row of an object.
func (f *fx) newestBy(kind history.Kind, object string) *uuid.UUID {
	f.t.Helper()
	var by *uuid.UUID
	err := f.db.Pool().QueryRow(context.Background(),
		`SELECT changed_by FROM hatamoto_history WHERE kind = $1 AND object_id = $2 AND valid_to IS NULL`, string(kind), object).Scan(&by)
	if err != nil {
		f.t.Fatalf("newest row of %s %s: %v", kind, object, err)
	}
	return by
}

// historyRows counts every row of one object.
func (f *fx) historyRows(kind history.Kind, object string) int {
	f.t.Helper()
	var n int
	if err := f.db.Pool().QueryRow(context.Background(),
		`SELECT count(*) FROM hatamoto_history WHERE kind = $1 AND object_id = $2`, string(kind), object).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// query reads one value.
func query[T any](f *fx, q string, args ...any) T {
	f.t.Helper()
	var v T
	if err := f.db.Pool().QueryRow(context.Background(), q, args...).Scan(&v); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
	return v
}

// wantRestored fails unless the newest row of an object was written by user, and the restore's changeset is published.
func (f *fx) wantRestored(kind history.Kind, object string, user uuid.UUID, res Result) {
	f.t.Helper()
	if by := f.newestBy(kind, object); by == nil || *by != user {
		f.t.Errorf("changed_by = %v, want %s", by, user)
	}
	if res.Changeset == 0 {
		f.t.Fatal("no changeset")
	}
	if state := query[string](f, `SELECT state FROM hatamoto_changesets WHERE id = $1`, res.Changeset); state != changeset.StatePublished {
		f.t.Errorf("changeset state = %q, want published", state)
	}
}

func TestRestoreA1_Menu(t *testing.T) {
	f := newFx(t)
	menuID, home, docs := uuid.New(), uuid.New(), uuid.New()
	f.exec(f.userA, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, 'Main', 'main')`, menuID)
	f.exec(f.userA, `INSERT INTO hatamoto_menu_items (id, menu_id, label, link_type, url, position) VALUES ($1, $2, 'Home', 'custom', '/', 0)`, home, menuID)
	f.exec(f.userA, `INSERT INTO hatamoto_menu_items (id, menu_id, parent_id, label, link_type, url, position) VALUES ($1, $2, $3, 'Docs', 'custom', '/docs', 0)`, docs, menuID, home)
	at := f.instant()

	f.exec(f.userA, `UPDATE hatamoto_menus SET name = 'Renamed' WHERE id = $1`, menuID)
	f.exec(f.userA, `UPDATE hatamoto_menu_items SET label = 'Start' WHERE id = $1`, home)
	f.exec(f.userA, `DELETE FROM hatamoto_menu_items WHERE id = $1`, docs)
	f.exec(f.userA, `INSERT INTO hatamoto_menu_items (menu_id, label, link_type, url, position) VALUES ($1, 'New', 'custom', '/new', 1)`, menuID)

	res := f.mustRestore(history.KindMenu, menuID.String(), at, f.userA)
	f.wantRestored(history.KindMenu, menuID.String(), f.userA, res)
	if name := query[string](f, `SELECT name FROM hatamoto_menus WHERE id = $1`, menuID); name != "Main" {
		t.Errorf("name = %q", name)
	}
	labels := query[[]string](f, `SELECT array_agg(label ORDER BY (parent_id IS NOT NULL), position) FROM hatamoto_menu_items WHERE menu_id = $1`, menuID)
	if len(labels) != 2 || labels[0] != "Home" || labels[1] != "Docs" {
		t.Errorf("labels = %v, want [Home Docs]", labels)
	}
	if n := query[int](f, `SELECT count(*) FROM hatamoto_menu_items i JOIN hatamoto_menu_items p ON p.id = i.parent_id WHERE i.menu_id = $1 AND i.label = 'Docs' AND p.label = 'Home'`, menuID); n != 1 {
		t.Errorf("Docs is not below Home")
	}
}

func TestRestoreA1_Term(t *testing.T) {
	f := newFx(t)
	id := uuid.New()
	f.exec(f.userA, `INSERT INTO hatamoto_terms (id, kind, slug, name, description) VALUES ($1, 'tag', 'news', 'News', 'first')`, id)
	at := f.instant()
	f.exec(f.userA, `UPDATE hatamoto_terms SET name = 'Updates', description = 'second' WHERE id = $1`, id)

	res := f.mustRestore(history.KindTerm, id.String(), at, f.userA)
	f.wantRestored(history.KindTerm, id.String(), f.userA, res)
	if name := query[string](f, `SELECT name || '/' || description FROM hatamoto_terms WHERE id = $1`, id); name != "News/first" {
		t.Errorf("term = %q", name)
	}
}

func TestRestoreA1_Redirect(t *testing.T) {
	f := newFx(t)
	id := uuid.New()
	f.exec(f.userA, `INSERT INTO hatamoto_redirects (id, source_path, target_url, status_code) VALUES ($1, '/old', '/one', 301)`, id)
	at := f.instant()
	f.exec(f.userA, `UPDATE hatamoto_redirects SET target_url = '/two', status_code = 302 WHERE id = $1`, id)

	res := f.mustRestore(history.KindRedirect, id.String(), at, f.userA)
	f.wantRestored(history.KindRedirect, id.String(), f.userA, res)
	if got := query[string](f, `SELECT target_url || ' ' || status_code FROM hatamoto_redirects WHERE id = $1`, id); got != "/one 301" {
		t.Errorf("redirect = %q", got)
	}
}

func TestRestoreA1_SiteConfig(t *testing.T) {
	f := newFx(t)
	f.exec(f.userA, `INSERT INTO hatamoto_site_config (company_name, tagline, timezone) VALUES ('Acme', 'first', 'UTC')
		ON CONFLICT (id) DO UPDATE SET company_name = 'Acme', tagline = 'first', timezone = 'UTC'`)
	at := f.instant()
	f.exec(f.userA, `UPDATE hatamoto_site_config SET company_name = 'Other', tagline = 'second', timezone = 'Europe/Paris'`)

	res := f.mustRestore(history.KindSiteConfig, history.SiteObject, at, f.userA)
	f.wantRestored(history.KindSiteConfig, history.SiteObject, f.userA, res)
	if got := query[string](f, `SELECT company_name || '/' || tagline FROM hatamoto_site_config`); got != "Acme/first" {
		t.Errorf("site = %q", got)
	}
	// The timezone is not on the allowlist: it stays as the later edit left it.
	if tz := query[string](f, `SELECT timezone FROM hatamoto_site_config`); tz != "Europe/Paris" {
		t.Errorf("timezone = %q, a restore must not write it", tz)
	}
}

func TestRestoreA1_ThemeSettings(t *testing.T) {
	f := newFx(t)
	f.exec(f.userA, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, '{"accent":"red","title":"Hi"}')`, testTheme)
	at := f.instant()
	f.exec(f.userA, `UPDATE hatamoto_theme_settings SET settings = '{"accent":"blue","title":"Hi","extra":true}' WHERE theme = $1`, testTheme)

	res := f.mustRestore(history.KindThemeSettings, testTheme, at, f.userA)
	f.wantRestored(history.KindThemeSettings, testTheme, f.userA, res)
	if got := query[string](f, `SELECT settings::text FROM hatamoto_theme_settings WHERE theme = $1`, testTheme); got != `{"title": "Hi", "accent": "red"}` {
		t.Errorf("settings = %s", got)
	}
}
