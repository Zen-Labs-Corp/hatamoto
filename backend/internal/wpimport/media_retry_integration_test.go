//go:build integration

package wpimport

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// A retry fetches only the files the report lists as failed: a file mapped
// since is not fetched again, and nothing but the media rows and counts moves.
func TestRetryMediaFetchesOnlyFailed_Integration(t *testing.T) {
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
	if tag, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wp retry test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() {
			_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'wp retry test'`)
		})
	}
	d := NewDeps(db, DepsConfig{MediaDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(d.Close)

	pngOf := func(w int) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, 1))); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	bodies := map[string][]byte{
		"/ok.jpg":                        pngOf(2),
		"/fixed.pdf":                     []byte("%PDF-1.4\nfixed\n%%EOF\n"),
		"/wp-content/uploads/linked.png": pngOf(3),
	}
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		b, ok := bodies[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	store := NewStore(db.Pool(), srv.URL)
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_import_runs WHERE source = $1`, store.Ref())
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, store.Ref())
	})
	opts := func() Options { return Options{AllowPrivate: true, WorkDir: t.TempDir()} }
	r, err := NewRunner(d, store, &Dump{Site: Site{URL: srv.URL}}, opts())
	if err != nil {
		t.Fatal(err)
	}
	if r.run, err = store.StartRun(ctx, RunRunning, nil); err != nil {
		t.Fatal(err)
	}

	// File 8 was imported by an earlier run (or re-sync) and must not be fetched.
	okMedia, _, err := r.fetchMedia(ctx, &Media{ID: "8", URL: srv.URL + "/ok.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Media.Delete(ctx, okMedia.ID) })
	before, ok, err := store.Lookup(ctx, KindMedia, "8")
	if err != nil || !ok {
		t.Fatalf("lookup 8: %v %v", ok, err)
	}
	mu.Lock()
	hits = map[string]int{}
	mu.Unlock()

	prev := &Result{RunID: r.run.ID, Created: 2, Updated: 1, MediaImported: 1, MediaFailed: 3, Errors: []ItemError{
		{Kind: "media", ID: "8", Title: srv.URL + "/ok.jpg", Err: "old"},
		{Kind: "media", ID: "9", Title: srv.URL + "/fixed.pdf", Err: "old"},
		{Kind: "media", ID: "10", Title: srv.URL + "/gone.jpg", Err: "old"},
		{Kind: "media", Title: srv.URL + "/wp-content/uploads/linked.png", Err: "old"},
		{Kind: "entity", ID: "77", Title: "Landing", Err: "kept"},
	}}
	r2, err := NewRunner(d, store, &Dump{Site: Site{URL: srv.URL}}, opts())
	if err != nil {
		t.Fatal(err)
	}
	res := r2.RetryMedia(ctx, r.run.ID, prev)

	mu.Lock()
	defer mu.Unlock()
	if hits["/ok.jpg"] != 0 || hits["/fixed.pdf"] != 1 || hits["/wp-content/uploads/linked.png"] != 1 || hits["/gone.jpg"] < 1 {
		t.Fatalf("hits = %v", hits)
	}
	if len(hits) != 3 {
		t.Fatalf("unexpected requests: %v", hits)
	}
	after, _, err := store.Lookup(ctx, KindMedia, "8")
	if err != nil || after != before {
		t.Fatalf("map row 8 moved: %v -> %v (%v)", before, after, err)
	}
	for _, key := range []string{"9", "file:linked.png"} {
		id, ok, err := store.Lookup(ctx, KindMedia, key)
		if err != nil || !ok {
			t.Fatalf("no map row %q: %v", key, err)
		}
		t.Cleanup(func() { _ = d.Media.Delete(ctx, id) })
	}
	if len(res.Errors) != 2 || res.Errors[0].Title != srv.URL+"/gone.jpg" || res.Errors[0].Err == "old" || res.Errors[0].Err == "" || res.Errors[1] != prev.Errors[4] {
		t.Fatalf("errors = %+v", res.Errors)
	}
	// 8 was reused, 9 and the linked file imported, 10 still failing.
	if res.MediaFailed != 1 || res.MediaImported != 3 || res.MediaReused != 1 || res.MediaRetried != 3 || res.Created != 2 || res.Updated != 1 {
		t.Fatalf("result = %+v", res)
	}
	if prev.MediaRetried != 0 || len(prev.Errors) != 5 {
		t.Fatalf("prev mutated: %+v", prev)
	}
}

// Every file kept from wp-content/uploads is recorded under its old address,
// whether the media library listed it or only page text linked to it, and also
// for a library an earlier version imported without that record.
func TestImportRecordsOldFileAddresses_Integration(t *testing.T) {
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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("%PDF-1.4\n" + r.URL.Path + "\n%%EOF\n"))
	}))
	defer srv.Close()
	store := NewStore(db.Pool(), srv.URL)
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_import_runs WHERE source = $1`, store.Ref())
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, store.Ref())
	})
	r, err := NewRunner(d, store, &Dump{Site: Site{URL: srv.URL}}, Options{AllowPrivate: true, WorkDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if r.run, err = store.StartRun(ctx, RunRunning, nil); err != nil {
		t.Fatal(err)
	}
	listed, linked := "/wp-content/uploads/2025/03/price list.pdf", "/wp-content/uploads/2025/04/menu.pdf"
	src := &Media{ID: "21", URL: srv.URL + strings.ReplaceAll(listed, " ", "%20")}
	m, _, err := r.fetchMedia(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Media.Delete(ctx, m.ID) })
	recorded := func(path string) uuid.UUID {
		t.Helper()
		id, ok, err := store.Lookup(ctx, KindMedia, OldFileSourceID(path))
		if err != nil || !ok {
			t.Fatalf("no record of %s: %v", path, err)
		}
		return id
	}
	if recorded(listed) != m.ID {
		t.Fatal("listed file recorded for another file")
	}
	if _, err := db.Pool().Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1 AND source_id LIKE 'file:%'`, store.Ref()); err != nil {
		t.Fatal(err)
	}
	if _, reused, err := r.fetchMedia(ctx, src); err != nil || !reused || recorded(listed) != m.ID {
		t.Fatalf("re-sync: reused %v, %v", reused, err)
	}
	u, _ := url.Parse(srv.URL + linked)
	if _, ok := r.resolveMedia(ctx)(u); !ok {
		t.Fatal("linked file not imported")
	}
	id := recorded(linked)
	t.Cleanup(func() { _ = d.Media.Delete(ctx, id) })
}
