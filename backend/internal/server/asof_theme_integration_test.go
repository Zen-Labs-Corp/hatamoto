//go:build integration

package server

import (
	"context"
	"html"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

// asOfThemeFiles is a theme whose footer and stylesheet name its version.
func asOfThemeFiles(name, version, footer string) map[string][]byte {
	if footer == "" {
		footer = `{{define "footer"}}<footer id="` + name + `">v=` + version + `</footer>{{end}}`
	}
	return map[string][]byte{
		packages.ThemeManifest: []byte(`{"name":"` + name + `","version":"` + version + `"}`),
		"partials/footer.html": []byte(footer),
		"assets/css/base.css":  []byte(`.v-` + name + `-` + strings.ReplaceAll(version, ".", "-") + `{color:red}`),
	}
}

// TestAsOfThemeRender_Integration is theme history end to end: a past date renders with the
// theme version that was active then, a version that no longer loads shows today's theme
// with a notice (status 200), and live and anonymous requests are untouched.
//
//	HATAMOTO_TEST_DB_URL=... go test -tags integration ./internal/server -run AsOfThemeRender
func TestAsOfThemeRender_Integration(t *testing.T) {
	base := budgetDBURL(t)
	dsn := scratchMigratedDB(t, base)
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("JWT_SECRET", strings.Repeat("a", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "asof-theme")
	t.Setenv("HATAMOTO_SITE_NAME", "AsOf Theme")
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("MEDIA_UPLOAD_DIR", t.TempDir())
	t.Setenv("HATAMOTO_WORKER", "off")
	t.Setenv("PUBLIC_BASE_URL", "https://asof-theme.example.test")
	t.Setenv("HATAMOTO_PAGE_CACHE_TTL", "24h")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pcfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	pcfg.MaxConns, pcfg.MinConns = 4, 1
	db, err := database.NewWithConfig(ctx, pcfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('AsOf Theme') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes,origin)
		SELECT $1,id,'Home','home','published','2026-01-01T00:00:00Z','{"content":"<p>Body.</p>"}'::jsonb,'test'
		FROM hatamoto_entity_schemas WHERE slug='page'`, uuid.New()); err != nil {
		t.Fatal(err)
	}
	s := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if s.renderErr != nil {
		t.Fatal(s.renderErr)
	}
	t.Cleanup(func() { s.stopProbes() })
	if s.asOf == nil || s.packages == nil {
		t.Fatal("as-of gate or packages are not wired")
	}
	if err := s.packages.SetAllowUnsigned(ctx, true, nil, ""); err != nil {
		t.Fatal(err)
	}
	install := func(files map[string][]byte) {
		t.Helper()
		raw, err := packages.PackFiles(files, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.packages.Install(ctx, raw, packages.InstallRequest{Source: packages.SourceUpload, Confirm: true}); err != nil {
			t.Fatalf("install: %v", err)
		}
	}
	activate := func(name string) {
		t.Helper()
		if err := s.packages.Activate(ctx, name, false); err != nil {
			t.Fatal(err)
		}
	}
	now := func() time.Time {
		t.Helper()
		var at time.Time
		if err := db.Pool().QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at.UTC()
	}

	// All state is built before the first as-of request: the packages cache keeps results,
	// negative ones too.
	install(asOfThemeFiles("sunrise", "1.0.0", ""))
	activate("sunrise")
	t1 := now()
	install(asOfThemeFiles("sunrise", "2.0.0", ""))
	install(asOfThemeFiles("dusk", "1.0.0", ""))
	activate("dusk")
	t2 := now()
	install(asOfThemeFiles("dusk", "2.0.0", ""))
	broken, err := packages.PackFiles(asOfThemeFiles("dusk", "1.0.0", `{{define "footer"}}{{.Settings.x{{end}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_package_versions SET data = $1, signature = NULL, signer_key_id = NULL WHERE name = 'dusk' AND version = '1.0.0'`, broken); err != nil {
		t.Fatal(err)
	}

	// A4 state: ember 1.0.0 was live at t3, but its footer fails on the real home page. It
	// must fail only there: CheckTheme smoke-renders every layout with Page.Name "Smoke", and a
	// failure in that render makes the whole theme unloadable (the A3 path), not a page-level
	// fallback.
	install(asOfThemeFiles("ember", "1.0.0", ""))
	activate("ember")
	t3 := now()
	activate("dusk")
	failingHome, err := packages.PackFiles(asOfThemeFiles("ember", "1.0.0", `{{define "footer"}}{{if eq .Page.Name "Home"}}{{len 3}}{{end}}{{end}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_package_versions SET data = $1, signature = NULL, signer_key_id = NULL WHERE name = 'ember' AND version = '1.0.0'`, failingHome); err != nil {
		t.Fatal(err)
	}

	ownerID := uuid.New()
	s.asOf.validate = func(_ context.Context, tok string) (*auth.Claims, error) {
		if tok == "owner" {
			return &auth.Claims{UserID: ownerID, Role: "owner"}, nil
		}
		return nil, auth.ErrInvalidToken
	}

	// A1: a cold miss on an old version compiles the theme once, in the source engine.
	var previews, engines atomic.Int32
	if prev := s.packages.NewPreview; prev != nil {
		s.packages.NewPreview = func(l []fs.FS, st map[string]any) (*render.Engine, error) {
			previews.Add(1)
			return prev(l, st)
		}
	}
	build := s.asOf.build
	s.asOf.build = func(ctx context.Context, at time.Time, th asOfTheme) (*asOfSource, error) {
		src, err := build(ctx, at, th)
		if src != nil && th.Old {
			inner := src.buildEngine
			src.buildEngine = func(a *asOfSource) (*render.Engine, error) {
				engines.Add(1)
				return inner(a)
			}
		}
		return src, err
	}
	h := s.Handler()
	mintCookie := func(at time.Time) *http.Cookie {
		return &http.Cookie{Name: asOfCookie, Value: s.asOf.sign(at, ownerID, time.Now().Add(time.Hour))}
	}
	owner := &http.Cookie{Name: auth.SessionCookieName, Value: "owner"}
	do := func(path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "198.51.100.9:5000"
		req.Header.Set("Sec-Fetch-Site", "none")
		req.Header.Set("Sec-Fetch-Mode", "navigate")
		req.Header.Set("Sec-Fetch-Dest", "document")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	expect := func(t *testing.T, rec *httptest.ResponseRecorder, has []string, hasNot ...string) {
		t.Helper()
		body := rec.Body.String()
		if rec.Code != 200 {
			t.Errorf("status = %d, want 200: %.300s", rec.Code, body)
		}
		for _, w := range has {
			if !strings.Contains(body, w) {
				t.Errorf("body lacks %q", w)
			}
		}
		for _, w := range hasNot {
			if strings.Contains(body, w) {
				t.Errorf("body has %q", w)
			}
		}
	}
	cssRe := regexp.MustCompile(`/theme/assets/theme\.[0-9a-f]+\.css`)

	t.Run("A1_old_version_and_assets", func(t *testing.T) {
		cookies := []*http.Cookie{mintCookie(t1), owner}
		rec := do("/", cookies...)
		expect(t, rec, []string{`id="sunrise">v=1.0.0`, "Theme: sunrise 1.0.0 (as it was then)"}, "v=2.0.0")
		href := cssRe.FindString(rec.Body.String())
		if href == "" {
			t.Fatalf("no stylesheet link in the page")
		}
		css := do(href, cookies...)
		if css.Code != 200 || !strings.Contains(css.Body.String(), "v-sunrise-1-0-0") {
			t.Fatalf("as-of stylesheet: %d %.200s", css.Code, css.Body.String())
		}
		if live := do(href); live.Code == 200 && strings.Contains(live.Body.String(), "v-sunrise-1-0-0") {
			t.Error("the old stylesheet is served without the as-of cookies")
		}
		if p, e := previews.Load(), engines.Load(); p != 0 || e != 1 {
			t.Errorf("one as-of miss built %d preview + %d source engines, want 0 + 1", p, e)
		}
	})

	t.Run("A3_unloadable_version_shows_today", func(t *testing.T) {
		expect(t, do("/", mintCookie(t2), owner),
			[]string{`id="dusk">v=2.0.0`, html.EscapeString("Shown in today's theme: dusk 1.0.0 could not be loaded by this version of Hatamoto.")})
	})

	t.Run("A4_fallback_page_stylesheet", func(t *testing.T) {
		// The page fails in ember 1.0.0 and is rendered in today's theme, so it links today's
		// fingerprinted stylesheet, which ember's asset handler does not have.
		cookies := []*http.Cookie{mintCookie(t3), owner}
		rec := do("/", cookies...)
		expect(t, rec, []string{`id="dusk">v=2.0.0`, html.EscapeString("Shown in today's theme: ember 1.0.0")})
		href := cssRe.FindString(rec.Body.String())
		if href == "" {
			t.Fatalf("no stylesheet link in the page")
		}
		css := do(href, cookies...)
		if css.Code != 200 || !strings.Contains(css.Body.String(), "v-dusk-2-0-0") {
			t.Fatalf("fallback stylesheet: %d %.200s", css.Code, css.Body.String())
		}
		if cc := css.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Errorf("Cache-Control = %q, want no-store", cc)
		}
	})

	t.Run("live", func(t *testing.T) {
		expect(t, do("/"), []string{`id="dusk">v=2.0.0`}, "hm-asof-bar")
	})

	t.Run("anonymous_with_as_of_cookie", func(t *testing.T) {
		expect(t, do("/", mintCookie(t1)), []string{`id="dusk">v=2.0.0`}, "hm-asof-bar")
	})
}
