//go:build integration

package server

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/sdk"
)

// mediaAccessRig serves a gated media file through the real access index over
// Postgres and the access provider test plugin (named "club"). The file is
// 2026/g.png, with a regenerated copy 2026/g_large.png the item does not list.
func mediaAccessRig(t *testing.T, sdkRange, mode string, load bool) http.Handler {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "ma-it")
	t.Setenv("HATAMOTO_SITE_NAME", "MA IT")
	t.Setenv("SMTP_FROM", "it@example.test")
	t.Setenv("SMTP_FROM_NAME", "MA IT")
	t.Setenv("PUBLIC_BASE_URL", "https://ma-it.example.test")
	t.Setenv("DATABASE_URL", dsn)
	cfg, err := config.Load()
	must(t, err, "setup")
	db, err := database.New(context.Background(), cfg.Database)
	must(t, err, "setup")
	t.Cleanup(db.Close)

	dir := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, "2026"), 0o755), "setup")
	for _, n := range []string{"g.png", "g_large.png"} {
		must(t, os.WriteFile(filepath.Join(dir, "2026", n), []byte(gatedPNG), 0o644), "setup")
	}
	id := uuid.New()
	_, err = db.Pool().Exec(context.Background(), `INSERT INTO hatamoto_media (id, filename, original_filename, mime_type, file_size, storage_path)
		VALUES ($1, 'g.png', 'g.png', 'image/png', 18, '2026/g.png')`, id)
	must(t, err, "insert media")
	t.Cleanup(func() { _, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_media WHERE id = $1`, id) })
	index := media.NewAccessIndex(db, false)
	must(t, index.Set(context.Background(), id, entity.Access{Level: entity.LevelMembers}), "gate media")

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	engine := hooks.New(log)
	rt, err := pluginhost.NewRuntime(log, engine, "")
	must(t, err, "runtime")
	t.Cleanup(func() { rt.Close(context.Background()) })
	rt.Configure(pluginhost.Config{})
	if load {
		m := sdk.Manifest{Name: "club", Version: "0.1.0", SDK: sdkRange, AccessProvider: true,
			Cookies: []string{"s"}, Config: map[string]string{"mode": mode}}
		if st := rt.Load(context.Background(), m, plugintest.Build(t, "accessprovider")); !st.Loaded {
			t.Fatalf("access provider: %s", st.Error)
		}
	}

	theme := fstest.MapFS{
		"theme.json":              {Data: []byte(`{"name":"acc","version":"1.0.0"}`)},
		"layouts/base.html":       {Data: []byte(`[{{range .Blocks}}{{template "section" .}}{{end}}]`)},
		"sections/club_gate.html": {Data: []byte(`{{define "section-club_gate"}}<aside class="club-gate">join {{.Content.level}}</aside>{{end}}`)},
	}
	re, err := render.New(render.Options{Layers: []fs.FS{theme}})
	must(t, err, "theme")
	f := newRenderFixture(t)
	f.h.engine = re

	s := &Server{
		mediaService:   media.NewService(nil, media.Config{UploadDir: dir, MaxSizeMB: 1}, log),
		renderHandlers: f.h,
		mediaGate:      &mediaGate{index: index, check: pluginhost.NewAccessChecker(rt, engine, log), provider: rt.AccessProvider},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)
	mux.HandleFunc("HEAD /media/{rest...}", s.handleServeMedia)
	return mux
}

func mediaGet(h http.Handler, method, path, cookie string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/media/"+path, nil)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestMediaAccess_AnonymousGetsGatePage(t *testing.T) {
	h := mediaAccessRig(t, "^0.32", "grant-media", true)
	w := mediaGet(h, http.MethodGet, "2026/g.png", "", nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `class="club-gate"`) || strings.Contains(w.Body.String(), "0123456789") {
		t.Fatalf("anonymous = %d %q", w.Code, w.Body.String())
	}
	wantPrivate(t, w)
	if h2 := mediaGet(h, http.MethodHead, "2026/g.png", "", nil); h2.Code != http.StatusForbidden || h2.Body.Len() != 0 {
		t.Errorf("HEAD = %d", h2.Code)
	}
}

func TestMediaAccess_ProviderGrantsBytesRangeAndVariant(t *testing.T) {
	h := mediaAccessRig(t, "^0.32", "grant-media", true)
	for _, p := range []string{"2026/g.png", "2026/g_large.png"} {
		w := mediaGet(h, http.MethodGet, p, "hmp_club_s=ok", nil)
		if w.Code != 200 || w.Body.String() != gatedPNG {
			t.Fatalf("%s granted = %d %q", p, w.Code, w.Body.String())
		}
		wantPrivate(t, w)
	}
	w := mediaGet(h, http.MethodGet, "2026/g.png", "hmp_club_s=ok", map[string]string{"Range": "bytes=0-3"})
	if w.Code != http.StatusPartialContent || w.Body.Len() != 4 {
		t.Errorf("range = %d %q", w.Code, w.Body.String())
	}
	wantPrivate(t, w)
	if w := mediaGet(h, http.MethodGet, "2026/g_large.png", "hmp_club_s=bad", nil); w.Code != http.StatusForbidden {
		t.Errorf("variant with a refused session = %d", w.Code)
	}
	if w := mediaGet(h, http.MethodGet, "2026/g.png", "hmp_club_s=bad", nil); w.Code != http.StatusForbidden {
		t.Errorf("refused session = %d", w.Code)
	}
}

func TestMediaAccess_ProviderFailuresDeny(t *testing.T) {
	for name, tc := range map[string]struct {
		sdk, mode string
		load      bool
	}{
		"error":       {"^0.32", "error", true},
		"timeout":     {"^0.32", "sleep", true},
		"old range":   {"^0.31", "grant-all", true},
		"no provider": {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			h := mediaAccessRig(t, tc.sdk, tc.mode, tc.load)
			w := mediaGet(h, http.MethodGet, "2026/g.png", "hmp_club_s=ok", nil)
			if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "0123456789") {
				t.Errorf("%s = %d", name, w.Code)
			}
			wantPrivate(t, w)
		})
	}
}
