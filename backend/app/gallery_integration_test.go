//go:build integration

package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/gallery"
	"hatamoto.dev/core/internal/packages"
)

// packFixture packs testdata/gallery/<name> into a zip under dir.
func packFixture(t *testing.T, dir, name string) string {
	t.Helper()
	raw, err := packages.PackDir(filepath.Join("testdata", "gallery", name), nil)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name+".zip")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// galleryDatabases counts the throwaway databases on the server behind dsn.
func galleryDatabases(t *testing.T, dsn string) int {
	t.Helper()
	ctx := context.Background()
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	var n int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM pg_database WHERE datname LIKE 'hatamoto\_gallery\_%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestGalleryIntegration builds a working and a broken fixture theme end to end: the real server
// over a throwaway database, the ledger in a separate migrated database, the result on disk.
func TestGalleryIntegration(t *testing.T) {
	serverDSN := os.Getenv("DATABASE_URL")
	ledgerDSN, ledgerPool := scratchDB(t) // skips when DATABASE_URL is unset
	ctx := context.Background()
	logger := slog.New(slog.DiscardHandler)
	if err := migrateUp(ctx, ledgerPool, logger); err != nil {
		t.Fatal(err)
	}
	// The throwaway databases go on the original server, the ledger in the scratch database.
	t.Setenv(galleryPGEnv, serverDSN)
	t.Setenv("DATABASE_URL", ledgerDSN)

	tmp := t.TempDir()
	out := filepath.Join(tmp, "gallery")
	okPkg, brokenPkg := packFixture(t, tmp, "fixture-ok"), packFixture(t, tmp, "fixture-broken")
	bundle := filepath.Join("testdata", "gallery", "seed")
	dbsBefore := galleryDatabases(t, serverDSN)

	run := func(args ...string) (string, error) {
		var buf bytes.Buffer
		err := runGallery(ctx, args, logger, &buf)
		return buf.String(), err
	}
	build := func(ref, pkg string) (string, error) {
		return run("build", ref, "--package", pkg, "--bundle", bundle, "--out", out)
	}
	rows := func(failedOnly bool) int {
		var n int
		q := `SELECT count(*) FROM hatamoto_gallery_builds`
		if failedOnly {
			q += ` WHERE status = 'failed'`
		}
		if err := ledgerPool.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	demo := filepath.Join(out, "demos", "fixture-ok", "1.0.0")

	t.Run("ok theme builds", func(t *testing.T) {
		log, err := build("fixture-ok@1.0.0", okPkg)
		if err != nil {
			t.Fatalf("build: %v\n%s", err, log)
		}
		index, err := os.ReadFile(filepath.Join(demo, "index.html"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(index), "Fixture Journal") {
			t.Errorf("index.html lacks the seeded site name")
		}
		for _, f := range []string{"404.html", "manifest.json", "result.json", "theme/assets/site.css"} {
			if _, err := os.Stat(filepath.Join(demo, f)); err != nil {
				t.Errorf("missing %s: %v", f, err)
			}
		}
		for _, m := range regexp.MustCompile(`href="(/t/fixture-ok/[^"?#]+\.css)`).FindAllStringSubmatch(string(index), -1) {
			if _, err := os.Stat(filepath.Join(demo, strings.TrimPrefix(m[1], "/t/fixture-ok/"))); err != nil {
				t.Errorf("stylesheet %s does not resolve: %v", m[1], err)
			}
		}
		if strings.Contains(string(index), `href="/theme/`) {
			t.Errorf("index.html keeps a root-relative theme URL")
		}
		res, ok, err := gallery.Folder{Root: filepath.Join(out, "demos")}.Existing("fixture-ok", "1.0.0")
		if err != nil || !ok || res.Status != gallery.StatusBuilt {
			t.Fatalf("result = %+v, ok %v, err %v", res, ok, err)
		}
		if len(res.Kinds) < 5 {
			t.Errorf("want the 5 required kinds probed, got %d", len(res.Kinds))
		}
		for _, k := range res.Kinds {
			if !k.OK {
				t.Errorf("kind %s failed: %s", k.Kind, k.Reason)
			}
		}
		if rows(false) != 1 {
			t.Errorf("ledger rows = %d, want 1", rows(false))
		}
	})

	t.Run("rebuild is a no-op", func(t *testing.T) {
		log, err := build("fixture-ok@1.0.0", okPkg)
		if err != nil || !strings.Contains(log, "already built") {
			t.Fatalf("err %v, log %q", err, log)
		}
		if rows(false) != 1 {
			t.Errorf("ledger rows = %d, want still 1", rows(false))
		}
	})

	t.Run("broken theme fails with a reason", func(t *testing.T) {
		log, err := build("fixture-broken@1.0.0", brokenPkg)
		t.Logf("build output:\n%s", log)
		if !errors.Is(err, exitError{1}) {
			t.Fatalf("err = %v, want exit 1\n%s", err, log)
		}
		if !strings.Contains(log, `kind "archive"`) {
			t.Errorf("output does not name the failing kind:\n%s", log)
		}
		raw, err := os.ReadFile(filepath.Join(out, "demos", "fixture-broken", "1.0.0", "result.json"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), `"status":"failed"`) && !strings.Contains(string(raw), `"status": "failed"`) {
			t.Errorf("result.json is not failed:\n%s", raw)
		}
		if !strings.Contains(string(raw), `kind \"archive\"`) && !strings.Contains(string(raw), `kind "archive"`) {
			t.Errorf("result.json lacks the archive reason:\n%s", raw)
		}
		if _, err := os.Lstat(filepath.Join(out, "demos", "fixture-broken", "current")); !os.IsNotExist(err) {
			t.Errorf("a failed build created current: %v", err)
		}
		if _, err := os.Stat(filepath.Join(out, "demos", "fixture-broken", "1.0.0", "index.html")); err == nil {
			t.Errorf("a failed version holds rendered files")
		}
		if rows(true) != 1 {
			t.Errorf("failed ledger rows = %d, want 1", rows(true))
		}
	})

	t.Run("publish and list", func(t *testing.T) {
		if _, err := run("publish", "fixture-broken@1.0.0", "--out", out); !errors.Is(err, exitError{1}) {
			t.Errorf("publishing a failed version: err = %v, want exit 1", err)
		}
		if _, err := run("publish", "fixture-ok@1.0.0", "--out", out); err != nil {
			t.Fatal(err)
		}
		target, err := os.Readlink(filepath.Join(out, "demos", "fixture-ok", "current"))
		if err != nil || target != "1.0.0" {
			t.Errorf("current -> %q, %v", target, err)
		}
		listed, err := run("list", "--failed")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(listed, "fixture-broken@1.0.0  failed  ") || !strings.Contains(listed, `kind "archive"`) || strings.Contains(listed, "fixture-ok") {
			t.Errorf("list --failed = %q", listed)
		}
	})

	t.Run("throwaway databases are dropped", func(t *testing.T) {
		if n := galleryDatabases(t, serverDSN); n != dbsBefore {
			t.Errorf("throwaway databases = %d, want %d", n, dbsBefore)
		}
		if os.Getenv("DATABASE_URL") != ledgerDSN {
			t.Errorf("DATABASE_URL was not restored")
		}
	})
}
