//go:build integration

package wpimport

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// Two runs importing the same image: the first ledgers the media row as created,
// the second as reused (never created). A run that sets the site title ledgers
// the company_name setting key.
func TestLedgerMedia_Integration(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wp ledger media') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}

	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 200, G: 30, B: 30, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()

	store := NewStore(pool, srv.URL)
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_runs WHERE source_ref = $1`, store.Ref()[len(SourceName)+1:])
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, store.Ref())
	})
	run := func(dump *Dump) *Runner {
		t.Helper()
		r, err := NewRunner(d, store, dump, Options{AllowPrivate: true, WorkDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if r.run, err = store.StartRun(ctx, RunRunning, nil); err != nil {
			t.Fatal(err)
		}
		r.state = &SiteState{Mode: ModeEmpty}
		return r
	}
	action := func(r *Runner, kind LedgerKind, target string) string {
		t.Helper()
		var a string
		if err := pool.QueryRow(ctx, `SELECT action FROM hatamoto_import_ledger WHERE run_id = $1 AND kind = $2 AND target = $3`, r.run.ID, string(kind), target).Scan(&a); err != nil {
			t.Fatalf("%s %s: %v", kind, target, err)
		}
		return a
	}

	src := Media{ID: "10", URL: srv.URL + "/ledger.png", Title: "Ledger"}
	dump := &Dump{Site: Site{URL: srv.URL, Title: "Ledger Media Site"}, Media: []Media{src}}
	r1 := run(dump)
	m, reused, err := r1.fetchMedia(ctx, &src)
	if err != nil || reused {
		t.Fatalf("first fetch: reused=%v err=%v", reused, err)
	}
	t.Cleanup(func() { _ = d.Media.Delete(ctx, m.ID) })
	if got := action(r1, LedgerMedia, m.ID.String()); got != ActionCreated {
		t.Errorf("first run: media action %q, want created", got)
	}

	r2 := run(dump)
	if _, reused, err := r2.fetchMedia(ctx, &src); err != nil || !reused {
		t.Fatalf("second fetch: reused=%v err=%v", reused, err)
	}
	if got := action(r2, LedgerMedia, m.ID.String()); got != ActionReused {
		t.Errorf("second run: media action %q, want reused", got)
	}

	// The same bytes under another source id are found by content hash: reused too.
	r3 := run(dump)
	other := Media{ID: "11", URL: srv.URL + "/ledger-copy.png", Title: "Copy"}
	if m3, reused, err := r3.fetchMedia(ctx, &other); err != nil || !reused || m3.ID != m.ID {
		t.Fatalf("hash fetch: reused=%v err=%v", reused, err)
	}
	if got := action(r3, LedgerMedia, m.ID.String()); got != ActionReused {
		t.Errorf("hash run: media action %q, want reused", got)
	}

	if err := r1.importSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if got := action(r1, LedgerSiteSetting, "company_name"); got != ActionChanged {
		t.Errorf("site title: action %q, want changed", got)
	}
}
