//go:build integration

package wpimport

import (
	"context"
	"errors"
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

// The import reads the host ceilings and the owner's saved limits: a 25 MB
// document and a 56 MB video come in by default, and a lower saved document
// limit refuses the document with the plain size error.
func TestImportMediaLimits_Integration(t *testing.T) {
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
	// The limits live on the site row a booted site has.
	if tag, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wp limits test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() {
			_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'wp limits test'`)
		})
	}
	d := NewDeps(db, DepsConfig{MediaDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(d.Close)

	body := func(n int, head string) []byte {
		b := make([]byte, n<<20)
		copy(b, head)
		return b
	}
	pdf := body(25, "%PDF-1.4\n")
	mp4 := body(56, "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/brochure.pdf" {
			_, _ = w.Write(pdf)
			return
		}
		_, _ = w.Write(mp4)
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

	for _, f := range []string{"/brochure.pdf", "/clip.mp4"} {
		m, _, _, err := r.download(ctx, srv.URL+f, "", f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		t.Cleanup(func() { _ = d.Media.Delete(ctx, m.ID) })
	}

	twenty := 20
	if err := d.Site.SetMediaLimits(ctx, &twenty, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Site.SetMediaLimits(ctx, nil, nil) })
	// A fresh Runner: the first one remembers the bytes it already stored.
	r2, err := NewRunner(d, store, &Dump{Site: Site{URL: srv.URL}}, Options{AllowPrivate: true, WorkDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	r2.run = r.run
	_, _, _, err = r2.download(ctx, srv.URL+"/brochure.pdf", "", "brochure")
	var te *TooLargeError
	if !errors.As(err, &te) || te.LimitMB != 20 {
		t.Fatalf("err = %v, want *TooLargeError with LimitMB 20", err)
	}
}
