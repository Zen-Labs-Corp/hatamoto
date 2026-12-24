//go:build integration

package wpimport

import (
	"context"
	"io"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/menu"
)

// A menu changed here since the last import is kept with KeepEdited, and
// overwritten and listed without it. An untouched menu follows WordPress and is
// never called edited.
func TestImportMenus_ResyncKeepsEditedMenu(t *testing.T) {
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
	d := NewDeps(db, DepsConfig{MediaDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(d.Close)
	pool := db.Pool()
	const host, slug = "https://wpmedit.example.test", "wpmedit-extra"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_menus WHERE slug = $1`, slug)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, SourceName+":"+host)
	}
	t.Cleanup(cleanup)
	cleanup()

	sync := func(second string, keep bool) *Result {
		t.Helper()
		dump := &Dump{Site: Site{URL: host}, Menus: []Menu{{ID: "7", Name: "Extra", Slug: slug, Items: []MenuItem{
			{ID: "1", Title: "Home", URL: "/", Type: "custom"},
			{ID: "2", Title: second, URL: "https://other.example.test/", Type: "custom", ParentID: "1"},
		}}}}
		r, err := NewRunner(d, NewStore(pool, host), dump, Options{KeepEdited: keep})
		if err != nil {
			t.Fatal(err)
		}
		if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
			t.Fatal(err)
		}
		if err := r.importMenus(ctx); err != nil {
			t.Fatal(err)
		}
		if len(r.res.Errors) > 0 {
			t.Fatalf("errors: %+v", r.res.Errors)
		}
		return r.res
	}
	current := func() *menu.Menu {
		t.Helper()
		m, err := d.Menus.GetMenuBySlug(ctx, slug)
		if err == nil {
			m, err = d.Menus.GetMenuWithItems(ctx, m.ID)
		}
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	sync("Shop", true)
	if res := sync("Store", true); len(res.KeptEdits)+len(res.OverwrittenEdits) > 0 {
		t.Fatalf("untouched menu reported as edited: kept %v, overwritten %v", res.KeptEdits, res.OverwrittenEdits)
	}
	if got := current().Items[0].Children[0].Label; got != "Store" {
		t.Fatalf("untouched menu did not follow WordPress: %q", got)
	}

	mine := "My shop"
	if _, err := d.Menus.UpdateMenuItem(ctx, current().Items[0].Children[0].ID, &menu.UpdateMenuItemInput{Label: &mine}); err != nil {
		t.Fatal(err)
	}
	for pass := range 2 { // still an edit on the next sync
		res := sync("Outlet", true)
		if got := current().Items[0].Children[0].Label; got != mine || !slices.Contains(res.KeptEdits, `menu "Extra"`) {
			t.Fatalf("pass %d: label %q, kept %v", pass, got, res.KeptEdits)
		}
	}
	res := sync("Outlet", false)
	if got := current().Items[0].Children[0].Label; got != "Outlet" || !slices.Contains(res.OverwrittenEdits, `menu "Extra"`) {
		t.Fatalf("label %q, overwritten %v", got, res.OverwrittenEdits)
	}
}
