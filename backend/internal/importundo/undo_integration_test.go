//go:build integration

package importundo

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/historyrestore"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/taxonomy"
	"hatamoto.dev/core/internal/wpimport"
	"hatamoto.dev/core/migrations"
)

const (
	undoHost  = "https://undo.example.test"
	undoTheme = "aurora"
)

// themeFake is the theme manager of both the history restore and undo: it knows the active theme
// and the installed ones, and records every activation.
type themeFake struct {
	active    string
	installed map[string]bool
	activated []string
}

func (f *themeFake) Active(context.Context) (string, error) { return f.active, nil }

func (f *themeFake) Validate(context.Context, string, jsontext.Value) ([]string, error) {
	return nil, nil
}

func (f *themeFake) Activate(_ context.Context, name string) error {
	f.active = name
	f.activated = append(f.activated, name)
	return nil
}

func (f *themeFake) Installed(_ context.Context, name string) bool { return f.installed[name] }

// sqlEntities answers whether an entity exists from the entities table.
type sqlEntities struct{ db *database.DB }

func (s sqlEntities) Exists(ctx context.Context, id uuid.UUID) (bool, error) {
	var ok bool
	err := s.db.Pool().QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hatamoto_entities WHERE id = $1)`, id).Scan(&ok)
	return ok, err
}

// fx is a scratch database with the real services, the real history restore and an importer.
type fx struct {
	t      *testing.T
	db     *database.DB
	deps   *wpimport.Deps
	svc    *Service
	themes *themeFake
	user   uuid.UUID
	media  *httptest.Server
	store  *wpimport.Store
}

// newFx migrates an empty database next to DATABASE_URL and wires every service undo uses.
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
	name := "hm_iu_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	db, err := database.New(ctx, config.DatabaseConfig{URL: u.String(), MaxConnections: 6, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	f := &fx{t: t, db: db, user: uuid.New(), themes: &themeFake{active: undoTheme, installed: map[string]bool{}}}
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_users (id, email, role, name) VALUES ($1, 'undo@example.test', 'editor', 'Undo')`, f.user); err != nil {
		t.Fatal(err)
	}
	f.deps = wpimport.NewDeps(db, wpimport.DepsConfig{MediaDir: t.TempDir()}, logger)
	t.Cleanup(f.deps.Close)

	eng := &changeset.Engine{
		DB: db, Logger: logger,
		Writers: map[changeset.Kind]changeset.KindWriter{
			changeset.KindTerm:         changeset.TermWriter{Svc: f.deps.Taxonomy},
			changeset.KindMenu:         changeset.MenuWriter{Svc: f.deps.Menus},
			changeset.KindRedirect:     changeset.RedirectWriter{Svc: f.deps.Redirects},
			changeset.KindSiteSettings: changeset.SiteSettingsWriter{},
			changeset.KindThemeSettings: changeset.ThemeSettingsWriter{
				Active: func() string { return f.themes.active },
				Put: func(ctx context.Context, tx changeset.Tx, th string, v jsontext.Value) error {
					_, err := tx.Exec(ctx, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, $2::jsonb)
						ON CONFLICT (theme) DO UPDATE SET settings = EXCLUDED.settings`, th, v)
					return err
				},
				Reload:     func(context.Context, string) {},
				Invalidate: func(context.Context) {},
			},
		},
		AuditTx: func(ctx context.Context, tx pgx.Tx, action, target string, detail map[string]any) error {
			return audit.Record(ctx, tx, audit.Event{Actor: "system", ActorKind: audit.KindSystem, Action: action, Target: target, Detail: detail})
		},
	}
	hist := history.NewStore(db)
	f.svc = &Service{
		Pool: db.Pool(), Entities: f.deps.Entities, Media: f.deps.Media, Terms: f.deps.Taxonomy, Menus: f.deps.Menus, Redirects: f.deps.Redirects,
		History: hist, Themes: f.themes,
		Restore: &historyrestore.Service{History: hist, Engine: eng, DB: db, Theme: f.themes, Entities: sqlEntities{db}},
	}
	f.media = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		img := image.NewRGBA(image.Rect(0, 0, 2, 2))
		img.Set(0, 0, color.RGBA{R: uint8(len(r.URL.Path)) * 20, G: 30, B: 30, A: 255})
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(buf.Bytes())
	}))
	t.Cleanup(f.media.Close)
	f.store = wpimport.NewStore(db.Pool(), undoHost)
	return f
}

// exec runs one statement.
func (f *fx) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Pool().Exec(context.Background(), q, args...); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
}

// scalar reads one string value.
func (f *fx) scalar(q string, args ...any) string {
	f.t.Helper()
	var s sql.NullString
	if err := f.db.Pool().QueryRow(context.Background(), q, args...).Scan(&s); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
	return s.String
}

// importOptions describes what one import run reads.
type importOptions struct {
	post     string // replaces the first post's text when not empty
	media    []string
	terms    []wpimport.Term
	menu     bool
	title    string
	redirect string // target of the rule /undo-old; "" for none
	noPosts  bool   // import no posts or pages
}

// run imports a dump built from the plain blog fixture and options, and returns its run id.
func (f *fx) run(o importOptions) uuid.UUID {
	f.t.Helper()
	raw, err := os.ReadFile("../wpimport/testdata/plain-blog.wxr.xml")
	if err != nil {
		f.t.Fatal(err)
	}
	wxr := strings.ReplaceAll(string(raw), "old.example.test", "undo.example.test")
	if o.post != "" {
		wxr = strings.Replace(wxr, "Hello from the sample blog.", o.post, 1)
	}
	dump, err := wpimport.ParseWXR(strings.NewReader(wxr), wpimport.WXROptions{})
	if err != nil {
		f.t.Fatal(err)
	}
	if o.noPosts {
		dump.Items = nil
	}
	dump.Site.Title = o.title
	dump.Terms = o.terms
	for i, p := range o.media {
		dump.Media = append(dump.Media, wpimport.Media{ID: string(rune('1' + i)), URL: f.media.URL + p, Title: p})
	}
	if o.menu {
		dump.Menus = []wpimport.Menu{{ID: "7", Name: "Undo menu", Slug: "undo-menu", Shown: menu.LocationHeader, Items: []wpimport.MenuItem{{ID: "1", Title: "Home", URL: "/", Type: "custom"}}}}
	}
	opts := wpimport.Options{AllowPrivate: true, WorkDir: f.t.TempDir()}
	if o.redirect != "" {
		opts.RedirectsFile = &wpimport.RedirectsFile{Rules: []wpimport.RedirectRule{{Source: "/undo-old", Target: o.redirect, Code: 301, Enabled: true, Origin: wpimport.OriginRedirection}}}
	}
	r, err := wpimport.NewRunner(f.deps, f.store, dump, opts)
	if err != nil {
		f.t.Fatal(err)
	}
	res, err := r.Run(context.Background(), uuid.Nil)
	if err != nil {
		f.t.Fatalf("import: %v", err)
	}
	if res.Failed != 0 || len(res.Errors) > 0 {
		f.t.Fatalf("import failed=%d errors=%+v", res.Failed, res.Errors)
	}
	return res.RunID
}

// ledger lists the ledger rows of run as "kind/action" mapped to their targets.
func (f *fx) ledger(run uuid.UUID) map[string][]string {
	f.t.Helper()
	rows, err := f.svc.store().Rows(context.Background(), run)
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[string][]string{}
	for _, r := range rows {
		out[r.Kind+"/"+r.Action] = append(out[r.Kind+"/"+r.Action], r.Target)
	}
	return out
}

// undo applies an undo of run, choosing the given Ask rows.
func (f *fx) undo(run uuid.UUID, choose ...string) Result {
	f.t.Helper()
	res, err := f.svc.Apply(context.Background(), Request{Run: run, User: f.user, Undo: choose, CanTheme: true})
	if err != nil {
		f.t.Fatalf("Apply: %v", err)
	}
	return res
}

func (f *fx) plan(run uuid.UUID) *Plan {
	f.t.Helper()
	p, err := f.svc.Preview(context.Background(), run, f.user, true)
	if err != nil {
		f.t.Fatalf("Preview: %v", err)
	}
	return p
}

func (f *fx) state(run uuid.UUID) string {
	return f.scalar(`SELECT undo_state FROM hatamoto_import_runs WHERE id = $1`, run)
}

// entityGone reports whether the entity no longer exists.
func (f *fx) entityGone(id string) bool {
	_, err := f.deps.Entities.GetEntity(context.Background(), uuid.MustParse(id))
	if err != nil && !errors.Is(err, entity.ErrEntityNotFound) {
		f.t.Fatal(err)
	}
	return err != nil
}

func mustHave(t *testing.T, got map[string][]string, key string) []string {
	t.Helper()
	if len(got[key]) == 0 {
		t.Fatalf("ledger has no %s row: %v", key, got)
	}
	return got[key]
}

// A1: undo removes what a run created and puts back what it changed, and a re-sync recreates the pages.
func TestUndoImportRemovesCreatedAndRestoresChanged(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	f.exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('Before Co')`)
	if _, err := f.deps.Taxonomy.CreateTerm(ctx, taxonomy.CreateTermInput{Kind: "category", Name: "Before News", Slug: "undo-news"}); err != nil {
		t.Fatal(err)
	}
	// An earlier run owns the shared image and the redirect the run under test changes.
	f.run(importOptions{noPosts: true, media: []string{"/shared.png"}, redirect: "/undo-a"})
	time.Sleep(20 * time.Millisecond)

	run := f.run(importOptions{title: "Imported Co", media: []string{"/shared.png", "/fresh-image.png"}, menu: true, redirect: "/undo-b",
		terms: []wpimport.Term{{ID: "5", Taxonomy: "category", Slug: "undo-news", Name: "Undo News"}, {ID: "6", Taxonomy: "category", Slug: "undo-fresh", Name: "Undo Fresh"}}})
	got := f.ledger(run)
	pages := mustHave(t, got, "entity/created")
	media := mustHave(t, got, "media/created")
	reused := mustHave(t, got, "media/reused")
	terms := mustHave(t, got, "term/created")
	changedTerm := mustHave(t, got, "term/changed")
	menus := mustHave(t, got, "menu/created")
	changedRedirect := mustHave(t, got, "redirect/changed")
	mustHave(t, got, "site_setting/changed")
	if f.scalar(`SELECT target_url FROM hatamoto_redirects WHERE source_path = '/undo-old'`) != "/undo-b" {
		t.Fatal("the run did not change the redirect")
	}

	if p := f.plan(run); p.Counts["entity"][Delete] != len(pages) || p.Counts["media"][Stays] != len(reused) {
		t.Fatalf("plan counts = %v", p.Counts)
	}
	res := f.undo(run)
	if res.State != "undone" || res.Failed != 0 {
		t.Fatalf("result = %+v", res)
	}
	for _, id := range pages {
		if !f.entityGone(id) {
			t.Errorf("page %s still exists", id)
		}
	}
	for _, id := range media {
		if _, err := f.deps.Media.Get(ctx, uuid.MustParse(id)); err == nil {
			t.Errorf("created media %s still exists", id)
		}
	}
	for _, id := range reused {
		if _, err := f.deps.Media.Get(ctx, uuid.MustParse(id)); err != nil {
			t.Errorf("reused media %s was deleted: %v", id, err)
		}
	}
	for _, id := range terms {
		if _, err := f.deps.Taxonomy.GetTerm(ctx, uuid.MustParse(id)); err == nil {
			t.Errorf("created term %s still exists", id)
		}
	}
	for _, id := range menus {
		if _, err := f.deps.Menus.GetMenu(ctx, uuid.MustParse(id)); err == nil {
			t.Errorf("created menu %s still exists", id)
		}
	}
	if name := f.scalar(`SELECT name FROM hatamoto_terms WHERE id = $1`, changedTerm[0]); name != "Before News" {
		t.Errorf("changed term name = %q, want Before News", name)
	}
	if target := f.scalar(`SELECT target_url FROM hatamoto_redirects WHERE id = $1`, changedRedirect[0]); target != "/undo-a" {
		t.Errorf("changed redirect target = %q, want /undo-a", target)
	}
	if name := f.scalar(`SELECT company_name FROM hatamoto_site_config LIMIT 1`); name != "Before Co" {
		t.Errorf("company name = %q, want Before Co", name)
	}
	gone := append(append(append([]string{}, pages...), media...), terms...)
	if n := f.scalar(`SELECT count(*)::text FROM hatamoto_import_map WHERE target_id = ANY($1::uuid[])`, "{"+strings.Join(append(gone, menus...), ",")+"}"); n != "0" {
		t.Errorf("%s import map rows still point at deleted targets", n)
	}
	if f.state(run) != "undone" {
		t.Errorf("undo_state = %s", f.state(run))
	}
	if _, err := f.svc.Preview(ctx, run, f.user, true); !errors.Is(err, ErrUndone) {
		t.Errorf("Preview after undo: %v, want ErrUndone", err)
	}

	// A re-sync creates the pages again instead of treating them as deleted by the owner.
	again := f.ledger(f.run(importOptions{title: "Imported Co"}))
	if len(again["entity/created"]) != len(pages) {
		t.Errorf("re-sync created %d pages, want %d: %v", len(again["entity/created"]), len(pages), again)
	}
}

// A1b: a re-sync that changed a page is undone to the text the first run left.
func TestUndoRestoresChangedPage(t *testing.T) {
	f := newFx(t)
	f.run(importOptions{})
	run := f.run(importOptions{post: "Hello again from the sample blog."})
	changed := mustHave(t, f.ledger(run), "entity/changed")
	var edited string
	for _, id := range changed {
		if strings.Contains(f.scalar(`SELECT attributes::text FROM hatamoto_entities WHERE id = $1`, id), "Hello again") {
			edited = id
		}
	}
	if edited == "" {
		t.Fatal("no page holds the new text")
	}
	if res := f.undo(run); res.State != "undone" || res.Restored == 0 {
		t.Fatalf("result = %+v", res)
	}
	if text := f.scalar(`SELECT attributes::text FROM hatamoto_entities WHERE id = $1`, edited); !strings.Contains(text, "Hello from the sample blog.") {
		t.Errorf("page text after undo = %s", text)
	}
}

// A2: rows edited since the import are kept unless the user picks them.
func TestUndoAsksAboutRowsEditedSinceImport(t *testing.T) {
	setup := func(t *testing.T) (*fx, uuid.UUID, string, string) {
		f := newFx(t)
		f.exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('Before Co')`)
		if _, err := f.deps.Taxonomy.CreateTerm(context.Background(), taxonomy.CreateTermInput{Kind: "category", Name: "Before News", Slug: "undo-news"}); err != nil {
			t.Fatal(err)
		}
		run := f.run(importOptions{terms: []wpimport.Term{{ID: "5", Taxonomy: "category", Slug: "undo-news", Name: "Undo News"}}})
		got := f.ledger(run)
		page := mustHave(t, got, "entity/created")[0]
		term := mustHave(t, got, "term/changed")[0]
		time.Sleep(20 * time.Millisecond)
		attrs := jsontext.Value(`{"content": "<p>Edited by hand</p>"}`)
		if _, err := f.deps.Entities.UpdateEntity(database.WithUser(context.Background(), f.user), uuid.MustParse(page), &f.user, &entity.UpdateEntityInput{Attributes: &attrs, MergeAttributes: true, KeepUpdatedAt: true}); err != nil {
			t.Fatalf("edit page: %v", err)
		}
		if _, err := f.deps.Taxonomy.UpdateTerm(database.WithUser(context.Background(), f.user), taxonomy.UpdateTermInput{ID: uuid.MustParse(term), Name: "Edited term", Slug: "undo-news"}); err != nil {
			t.Fatalf("edit term: %v", err)
		}
		return f, run, page, term
	}

	t.Run("kept unless chosen", func(t *testing.T) {
		f, run, page, term := setup(t)
		p := f.plan(run)
		for _, c := range []struct{ kind, id string }{{"entity", page}, {"term", term}} {
			var d Decision
			for _, r := range p.Rows {
				if r.Kind == c.kind && r.Target == c.id {
					d = r.Do
				}
			}
			if d != Ask {
				t.Errorf("%s %s: Do = %q, want ask", c.kind, c.id, d)
			}
		}
		res := f.undo(run)
		if res.Kept != 2 {
			t.Errorf("result = %+v, want 2 kept", res)
		}
		if f.entityGone(page) {
			t.Error("the edited page was deleted")
		}
		if name := f.scalar(`SELECT name FROM hatamoto_terms WHERE id = $1`, term); name != "Edited term" {
			t.Errorf("term name = %q, want the hand edit kept", name)
		}
	})
	t.Run("chosen page is deleted", func(t *testing.T) {
		f, run, page, _ := setup(t)
		f.undo(run, "entity:"+page)
		if !f.entityGone(page) {
			t.Error("the chosen page still exists")
		}
	})
}

// A3: undo of a design step puts the theme settings back, or activates the earlier theme.
func TestUndoDesignImportRestoresThemeSettings(t *testing.T) {
	const s0, s1 = `{"accent": "red"}`, `{"accent": "blue"}`
	for _, c := range []struct {
		name, previous string
		wantActivated  []string
	}{{"same theme", undoTheme, nil}, {"other earlier theme", "classic", []string{"classic"}}} {
		t.Run(c.name, func(t *testing.T) {
			f := newFx(t)
			ctx := context.Background()
			f.themes.installed["classic"] = true
			f.exec(`INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, $2::jsonb)`, undoTheme, s0)
			time.Sleep(20 * time.Millisecond)
			run, err := f.store.StartRun(ctx, wpimport.RunRunning, nil)
			if err != nil {
				t.Fatal(err)
			}
			f.exec(`UPDATE hatamoto_import_runs SET status = 'completed' WHERE id = $1`, run.ID)
			var now time.Time
			if err := f.db.Pool().QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
				t.Fatal(err)
			}
			before := jsontext.Value(`{"theme":"` + c.previous + `"}`)
			for _, e := range []wpimport.LedgerEntry{
				{Kind: wpimport.LedgerThemeActive, Target: undoTheme, Action: wpimport.ActionChanged, Label: "Aurora", Before: before, BeforeAt: now},
				{Kind: wpimport.LedgerThemeSettings, Target: undoTheme, Action: wpimport.ActionChanged, Label: "Aurora", BeforeAt: now},
			} {
				if err := f.store.Ledger(ctx, run.ID, e); err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(20 * time.Millisecond)
			f.exec(`UPDATE hatamoto_theme_settings SET settings = $2::jsonb WHERE theme = $1`, undoTheme, s1)

			res := f.undo(run.ID)
			if res.State != "undone" || res.Failed != 0 {
				t.Fatalf("result = %+v", res)
			}
			settings := f.scalar(`SELECT settings::text FROM hatamoto_theme_settings WHERE theme = $1`, undoTheme)
			if c.previous == undoTheme {
				if !strings.Contains(settings, "red") {
					t.Errorf("settings = %s, want S0", settings)
				}
			} else if !strings.Contains(settings, "blue") {
				t.Errorf("settings of the switched-away theme = %s, want them left alone", settings)
			}
			if strings.Join(f.themes.activated, ",") != strings.Join(c.wantActivated, ",") {
				t.Errorf("activated = %v, want %v", f.themes.activated, c.wantActivated)
			}
		})
	}
}

// The import takes a menu location from the owner's menu; undo gives it back.
func TestUndoGivesMenuLocationBack(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	loc := menu.LocationHeader
	mine, err := f.deps.Menus.CreateMenu(ctx, &menu.CreateMenuInput{Name: "My header", Slug: "my-header", Location: &loc})
	if err != nil {
		t.Fatal(err)
	}
	run := f.run(importOptions{menu: true})
	created := mustHave(t, f.ledger(run), "menu/created")[0]
	if held := f.scalar(`SELECT COALESCE(location, '') FROM hatamoto_menus WHERE id = $1`, created); held != loc {
		t.Skipf("the import placed its menu at %q, not %q", held, loc)
	}
	if held := f.scalar(`SELECT COALESCE(location, '') FROM hatamoto_menus WHERE id = $1`, mine.ID); held != "" {
		t.Fatalf("the owner's menu still holds %q", held)
	}
	var back string
	for _, r := range f.plan(run).Rows {
		if r.Target == mine.ID.String() && r.TakenLocation() == loc {
			back = string(r.Do)
		}
	}
	if back != string(Restore) {
		t.Fatalf("preview decision for the owner's menu = %q, want restore", back)
	}
	if res := f.undo(run); res.State != "undone" {
		t.Fatalf("result = %+v", res)
	}
	if held := f.scalar(`SELECT COALESCE(location, '') FROM hatamoto_menus WHERE id = $1`, mine.ID); held != loc {
		t.Errorf("the owner's menu holds %q after undo, want %q", held, loc)
	}
}
