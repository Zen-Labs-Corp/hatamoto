//go:build integration

package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/gallery"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/packages"
)

// galleryKitRegistry serves a signed registry listing the fixture theme and the fixture kit,
// points the CLI at it and returns the kit.json that was published.
func galleryKitRegistry(t *testing.T) []byte {
	t.Helper()
	key, err := packages.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	kitJSON, err := os.ReadFile(filepath.Join("testdata", "gallery", "fixture-kit", "kit.json"))
	if err != nil {
		t.Fatal(err)
	}
	themeRaw, err := packages.PackDir(filepath.Join("testdata", "gallery", "fixture-ok"), &key)
	if err != nil {
		t.Fatal(err)
	}
	kitRaw, err := packages.PackFiles(map[string][]byte{"kit.json": kitJSON}, &key)
	if err != nil {
		t.Fatal(err)
	}
	blobs := map[string][]byte{"/fixture-ok.hmp": themeRaw, "/fixture-kit.hmp": kitRaw}
	now := time.Now().UTC()
	idx := packages.Index{Version: 1, IssuedAt: now.Add(-time.Minute).Format(time.RFC3339), ExpiresAt: now.Add(24 * time.Hour).Format(time.RFC3339)}
	for _, e := range []struct {
		kind packages.Kind
		name string
	}{{packages.KindTheme, "fixture-ok"}, {packages.KindKit, "fixture-kit"}} {
		raw := blobs["/"+e.name+".hmp"]
		p, err := packages.Parse(raw, packages.DefaultLimits)
		if err != nil {
			t.Fatal(err)
		}
		sum := p.SHA256()
		idx.Packages = append(idx.Packages, packages.Entry{Kind: e.kind, Name: e.name, Version: "1.0.0", URL: "/" + e.name + ".hmp",
			SHA256: hex.EncodeToString(sum[:]), Size: int64(len(raw))})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/registry.json" {
			b, _ := jsonx.Marshal(idx)
			doc, err := packages.SignIndex(b, key)
			if err != nil {
				t.Error(err)
			}
			_, _ = w.Write(doc)
			return
		}
		if b, ok := blobs[r.URL.Path]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	saved := registryClientOptions
	registryClientOptions.AllowPrivate = true
	t.Cleanup(func() { registryClientOptions = saved })
	t.Setenv("HATAMOTO_REGISTRY_URL", srv.URL+"/registry.json")
	t.Setenv("HATAMOTO_REGISTRY_ALLOW_HTTP", "true")
	t.Setenv("HATAMOTO_TRUSTED_KEYS", key.Public)
	t.Setenv("HATAMOTO_DEVELOPER_REGISTRY_URL", "off")
	return kitJSON
}

// TestGalleryKitIntegration builds the fixture kit from a registry and from a file, end to end:
// the real server over a throwaway database, the ledger in a separate migrated database.
func TestGalleryKitIntegration(t *testing.T) {
	serverDSN := os.Getenv("DATABASE_URL")
	ledgerDSN, ledgerPool := scratchDB(t) // skips when DATABASE_URL is unset
	ctx := context.Background()
	logger := slog.New(slog.DiscardHandler)
	if err := migrateUp(ctx, ledgerPool, logger); err != nil {
		t.Fatal(err)
	}
	kitJSON := galleryKitRegistry(t)
	t.Setenv(galleryPGEnv, serverDSN)
	t.Setenv("DATABASE_URL", ledgerDSN)

	tmp := t.TempDir()
	out := filepath.Join(tmp, "gallery")
	dbsBefore := galleryDatabases(t, serverDSN)
	run := func(args ...string) (string, error) {
		var buf bytes.Buffer
		err := runGallery(ctx, args, logger, &buf)
		return buf.String(), err
	}
	ledgerRows := func(where string) int {
		var n int
		if err := ledgerPool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_gallery_builds WHERE `+where).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	kitDir := filepath.Join(out, "kits", "fixture-kit", "1.0.0")

	checkFolder := func(t *testing.T, dir string) {
		t.Helper()
		for _, f := range []string{"index.html", "404.html", "manifest.json", "result.json",
			"guide/index.html", filepath.Join("guide", "chapter", "index.html")} {
			if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
				t.Errorf("missing %s: %v", f, err)
			}
		}
		index, err := os.ReadFile(filepath.Join(dir, "index.html"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(index), `href="/k/fixture-kit/theme/`) {
			t.Errorf("index.html was not rebased to /k/fixture-kit/:\n%s", index)
		}
		search, err := os.ReadFile(filepath.Join(dir, "search", "index.html"))
		if err != nil || !strings.Contains(string(search), "Search needs a live Hatamoto site.") {
			t.Errorf("search/index.html lacks the search note: %v", err)
		}
		if strings.Contains(string(index), `href="/theme/`) || strings.Contains(string(index), "/t/") {
			t.Errorf("index.html keeps a root-relative theme URL or a /t/ prefix")
		}
	}

	t.Run("registry kit builds", func(t *testing.T) {
		log, err := run("build-kit", "fixture-kit@1.0.0", "--out", out)
		if err != nil {
			t.Fatalf("build-kit: %v\n%s", err, log)
		}
		if !strings.Contains(log, "pages    3/3 declared pages exported") {
			t.Errorf("output lacks the pages line:\n%s", log)
		}
		checkFolder(t, kitDir)
		res, ok, err := gallery.Folder{Root: filepath.Join(out, "kits")}.Existing("fixture-kit", "1.0.0")
		if err != nil || !ok || res.Status != gallery.StatusBuilt {
			t.Fatalf("result = %+v, ok %v, err %v", res, ok, err)
		}
		if n := ledgerRows(`theme = 'kit-fixture-kit' AND version = '1.0.0' AND status = 'built'`); n != 1 {
			t.Errorf("built ledger rows = %d, want 1", n)
		}
		if _, err := os.Stat(filepath.Join(out, "demos")); err == nil {
			t.Error("a kit build wrote into the theme folder")
		}
	})

	t.Run("rebuild is a no-op", func(t *testing.T) {
		log, err := run("build-kit", "fixture-kit@1.0.0", "--out", out)
		if err != nil || !strings.Contains(log, "already built") {
			t.Fatalf("err %v, log %q", err, log)
		}
		if n := ledgerRows(`theme = 'kit-fixture-kit'`); n != 1 {
			t.Errorf("ledger rows = %d, want still 1", n)
		}
	})

	t.Run("a version the registry does not hold fails with a reason", func(t *testing.T) {
		log, err := run("build-kit", "fixture-kit@9.9.9", "--out", out)
		if !errors.Is(err, exitError{1}) {
			t.Fatalf("err = %v, want exit 1\n%s", err, log)
		}
		if !strings.Contains(log, "not 9.9.9") {
			t.Errorf("output does not name the version problem:\n%s", log)
		}
		raw, err := os.ReadFile(filepath.Join(out, "kits", "fixture-kit", "9.9.9", "result.json"))
		if err != nil || !strings.Contains(string(raw), "failed") || !strings.Contains(string(raw), "9.9.9") {
			t.Errorf("result.json: %v\n%s", err, raw)
		}
		if n := ledgerRows(`theme = 'kit-fixture-kit' AND version = '9.9.9' AND status = 'failed'`); n != 1 {
			t.Errorf("failed ledger rows = %d, want 1", n)
		}
		if _, err := os.Stat(filepath.Join(out, "kits", "fixture-kit", "9.9.9", "index.html")); err == nil {
			t.Error("a failed version holds rendered files")
		}
	})

	t.Run("publish and gc --kit", func(t *testing.T) {
		if _, err := run("publish", "fixture-kit@1.0.0", "--kit", "--out", out); err != nil {
			t.Fatal(err)
		}
		target, err := os.Readlink(filepath.Join(out, "kits", "fixture-kit", "current"))
		if err != nil || target != "1.0.0" {
			t.Errorf("current -> %q, %v", target, err)
		}
		if n := ledgerRows(`theme = 'kit-fixture-kit' AND version = '1.0.0' AND status = 'published'`); n != 1 {
			t.Errorf("published ledger rows = %d, want 1", n)
		}
		if _, err := run("gc", "fixture-kit", "--kit", "--out", out); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(out, "kits", "fixture-kit", "9.9.9")); err == nil {
			t.Error("gc kept the failed version")
		}
		if _, err := os.Stat(kitDir); err != nil {
			t.Errorf("gc removed the published version: %v", err)
		}
	})

	t.Run("local kit file builds", func(t *testing.T) {
		raw, err := packages.PackFiles(map[string][]byte{"kit.json": kitJSON}, nil)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(tmp, "fixture-kit.hmp")
		if err := os.WriteFile(file, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		fileOut := filepath.Join(tmp, "from-file")
		log, err := run("build-kit", file, "--out", fileOut)
		if err != nil {
			t.Fatalf("build-kit: %v\n%s", err, log)
		}
		checkFolder(t, filepath.Join(fileOut, "kits", "fixture-kit", "1.0.0"))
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
