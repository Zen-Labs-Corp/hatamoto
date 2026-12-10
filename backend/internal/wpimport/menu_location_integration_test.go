//go:build integration

package wpimport

import (
	"context"
	"io"
	"log/slog"
	"os"
	"reflect"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/menu"
)

// A WordPress menu mapped to a location takes it from the menu that held it
// (a seeded Header, say). The old menu is kept, unassigned, and nothing is
// reported as a warning. Importing again changes nothing.
func TestImportMenu_TakesLocationFromPreviousHolder(t *testing.T) {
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

	const host = "wpm.example.test"
	// A shared test database may hold a real Header menu: park it and put it back.
	var parked []string
	rows, err := pool.Query(ctx, `SELECT id::text FROM hatamoto_menus WHERE location = 'header'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		parked = append(parked, id)
	}
	rows.Close()
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_menus SET location = NULL WHERE location = 'header'`); err != nil {
		t.Fatal(err)
	}
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_menus WHERE slug IN ('wpm-seeded', 'wpm-primary')`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, SourceName+":https://"+host)
	}
	t.Cleanup(func() {
		cleanup()
		for _, id := range parked {
			_, _ = pool.Exec(ctx, `UPDATE hatamoto_menus SET location = 'header' WHERE id = $1::uuid AND NOT EXISTS (SELECT 1 FROM hatamoto_menus WHERE location = 'header')`, id)
		}
	})
	cleanup()

	header := menu.LocationHeader
	seeded, err := d.Menus.CreateMenu(ctx, &menu.CreateMenuInput{Name: "Header", Slug: "wpm-seeded", Location: &header})
	if err != nil {
		t.Fatal(err)
	}

	dump := &Dump{Site: Site{URL: "https://" + host}, Menus: []Menu{{ID: "7", Name: "Primary", Slug: "wpm-primary", Locations: []string{"primary"},
		Items: []MenuItem{{ID: "1", Title: "Home", URL: "/", Type: "custom"}}}}}
	r, err := NewRunner(d, NewStore(pool, "https://"+host), dump, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // the second pass is the idempotent re-run
		if err := r.importMenus(ctx); err != nil {
			t.Fatal(err)
		}
		if len(r.res.Errors) > 0 || len(r.res.Warnings) > 0 {
			t.Fatalf("pass %d: errors=%+v warnings=%v", i, r.res.Errors, r.res.Warnings)
		}
		holder, err := d.Menus.GetMenuByLocation(ctx, "header")
		if err != nil || holder.Slug != "wpm-primary" {
			t.Fatalf("pass %d: header holder = %+v, %v", i, holder, err)
		}
		old, err := d.Menus.GetMenu(ctx, seeded.ID)
		if err != nil || old.Location != nil {
			t.Fatalf("pass %d: previous holder = %+v, %v; want kept and unassigned", i, old, err)
		}
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_menus WHERE location = 'header'`).Scan(&n)
		if n != 1 {
			t.Fatalf("pass %d: %d menus at header", i, n)
		}
	}
}

// Main Menu gets the header whatever the export order; the mobile menu gets no
// location; mega-menu layout items are left out and their links move up; the
// report says so and nothing is a warning.
func TestImportMenus_MainBeatsMobileAndLayoutItemsGo(t *testing.T) {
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

	// A shared test database may hold a real Header menu: park it and put it back.
	var parked []string
	rows, err := pool.Query(ctx, `SELECT id::text FROM hatamoto_menus WHERE location = 'header'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		parked = append(parked, id)
	}
	rows.Close()
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_menus SET location = NULL WHERE location = 'header'`); err != nil {
		t.Fatal(err)
	}
	const host = "wpm2.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_menus WHERE slug IN ('wpm-main-menu', 'wpm-mobile-main-menu')`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, SourceName+":https://"+host)
	}
	t.Cleanup(func() {
		cleanup()
		for _, id := range parked {
			_, _ = pool.Exec(ctx, `UPDATE hatamoto_menus SET location = 'header' WHERE id = $1::uuid AND NOT EXISTS (SELECT 1 FROM hatamoto_menus WHERE location = 'header')`, id)
		}
	})

	for _, order := range []string{"main-first", "mobile-first"} {
		t.Run(order, func(t *testing.T) {
			cleanup()
			mainMenu := Menu{ID: "71", Name: "Main Menu", Slug: "wpm-main-menu", Items: []MenuItem{
				{ID: "1", Title: "Column", URL: "#column", Type: "custom", Layout: "column"},
				{ID: "2", Title: "Services", URL: "/services/", Type: "custom", ParentID: "1"},
				{ID: "3", Title: "Image", Type: "custom", Layout: "widget", ParentID: "1"},
			}}
			mobile := Menu{ID: "72", Name: "Mobile main menu", Slug: "wpm-mobile-main-menu", Items: []MenuItem{
				{ID: "4", Title: "Home", URL: "/", Type: "custom"},
			}}
			menus := []Menu{mainMenu, mobile}
			if order == "mobile-first" {
				menus = []Menu{mobile, mainMenu}
			}
			dump := &Dump{Site: Site{URL: "https://" + host}, Menus: menus}
			r, err := NewRunner(d, NewStore(pool, "https://"+host), dump, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
				t.Fatal(err)
			}
			if err := r.importMenus(ctx); err != nil {
				t.Fatal(err)
			}
			if len(r.res.Errors) > 0 || len(r.res.Warnings) > 0 {
				t.Fatalf("errors=%+v warnings=%v", r.res.Errors, r.res.Warnings)
			}
			holder, err := d.Menus.GetMenuByLocation(ctx, "header")
			if err != nil || holder.Slug != "wpm-main-menu" {
				t.Fatalf("header holder = %+v, %v", holder, err)
			}
			mob, err := d.Menus.GetMenuBySlug(ctx, "wpm-mobile-main-menu")
			if err != nil || mob.Location != nil {
				t.Fatalf("mobile menu = %+v, %v; want no location", mob, err)
			}
			irows, err := pool.Query(ctx, `SELECT label, parent_id IS NULL FROM hatamoto_menu_items WHERE menu_id = $1 ORDER BY position`, holder.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer irows.Close()
			var got []string
			for irows.Next() {
				var label string
				var top bool
				if err := irows.Scan(&label, &top); err != nil {
					t.Fatal(err)
				}
				if !top {
					label += " (nested)"
				}
				got = append(got, label)
			}
			if want := []string{"Services"}; !reflect.DeepEqual(got, want) {
				t.Errorf("main menu items = %v, want %v", got, want)
			}
			rep := r.res.MenuReport
			if rep == nil || len(rep.Menus) != 2 {
				t.Fatalf("report = %+v", rep)
			}
			for _, p := range rep.Menus {
				switch p.Name {
				case "Main Menu":
					if p.Location != "header" || p.Items != 1 || !reflect.DeepEqual(p.LayoutRemoved, []string{"Column", "Image"}) {
						t.Errorf("main placement = %+v", p)
					}
				case "Mobile main menu":
					if p.Location != "" || p.Why != "mobile menu" || p.Items != 1 {
						t.Errorf("mobile placement = %+v", p)
					}
				}
			}
		})
	}
}

// A menu this run leaves unplaced that still holds a location from an earlier
// import is reported as holding it; when another menu of the run takes that
// location it is reported as having none.
func TestImportMenus_ReportsLocationHeldFromEarlierImport(t *testing.T) {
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

	// A shared test database may hold a real Footer menu: park it and put it back.
	var parked []string
	rows, err := pool.Query(ctx, `SELECT id::text FROM hatamoto_menus WHERE location = 'footer'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		parked = append(parked, id)
	}
	rows.Close()
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_menus SET location = NULL WHERE location = 'footer'`); err != nil {
		t.Fatal(err)
	}
	const host = "wpm3.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_menus WHERE slug IN ('wpm-held-a', 'wpm-held-b')`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, SourceName+":https://"+host)
	}
	t.Cleanup(func() {
		cleanup()
		for _, id := range parked {
			_, _ = pool.Exec(ctx, `UPDATE hatamoto_menus SET location = 'footer' WHERE id = $1::uuid AND NOT EXISTS (SELECT 1 FROM hatamoto_menus WHERE location = 'footer')`, id)
		}
	})
	cleanup()

	items := []MenuItem{{ID: "1", Title: "Home", URL: "/", Type: "custom"}}
	run := func(menus ...Menu) map[string]MenuPlacement {
		t.Helper()
		dump := &Dump{Site: Site{URL: "https://" + host}, Menus: menus}
		r, err := NewRunner(d, NewStore(pool, "https://"+host), dump, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
			t.Fatal(err)
		}
		if err := r.importMenus(ctx); err != nil {
			t.Fatal(err)
		}
		out := map[string]MenuPlacement{}
		for _, p := range r.res.MenuReport.Menus {
			out[p.Name] = p
		}
		return out
	}

	// First import: the menu named Footer takes the footer.
	if got := run(Menu{ID: "81", Name: "Footer", Slug: "wpm-held-a", Items: items})["Footer"]; got.Location != "footer" || got.Held {
		t.Fatalf("first import: %+v", got)
	}
	// Re-import: the same menu is now named so it gets no location, nothing
	// else wants the footer: it still holds it.
	got := run(Menu{ID: "81", Name: "Spare", Slug: "wpm-held-a", Items: items})["Spare"]
	if got.Location != "footer" || !got.Held || got.Why != "" {
		t.Fatalf("held: %+v", got)
	}
	// Re-import with a second menu that takes the footer: the first reports none.
	got2 := run(Menu{ID: "81", Name: "Spare", Slug: "wpm-held-a", Items: items}, Menu{ID: "82", Name: "Footer", Slug: "wpm-held-b", Items: items})
	if p := got2["Spare"]; p.Location != "" || p.Held {
		t.Fatalf("stolen: %+v", p)
	}
	if p := got2["Footer"]; p.Location != "footer" || p.Held {
		t.Fatalf("taker: %+v", p)
	}
}
