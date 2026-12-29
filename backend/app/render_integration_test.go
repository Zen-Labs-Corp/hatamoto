//go:build integration

package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/staticexport"
)

// renderCLISite points the process environment at a scratch database whose history holds
// a site as it was at the returned time T: home, /pricing "Old" and a menu entry "Old menu
// label". After T the page is renamed "New", the menu relabelled and /later created.
func renderCLISite(t *testing.T) (pool *pgxpool.Pool, at time.Time) {
	t.Helper()
	ctx := context.Background()
	dsn, pool := scratchDB(t)
	if err := migrateUp(ctx, pool, quietLogger()); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	page := func(id uuid.UUID, name, slug string) {
		t.Helper()
		exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes)
			SELECT $1,id,$2,$3,'published','2026-01-01T00:00:00Z','{"content":"<p>Body.</p>"}'::jsonb
			FROM hatamoto_entity_schemas WHERE slug='page'`, id, name, slug)
	}
	home := uuid.New()
	page(home, "Home", "home")
	page(uuid.New(), "Old", "pricing")
	exec(`INSERT INTO hatamoto_site_config (company_name, public_base_url, homepage_entity_id, site_access_mode)
		VALUES ('Render IT','https://render-it.example.test',$1,'open')`, home)
	exec(`DELETE FROM hatamoto_menu_items`)
	exec(`DELETE FROM hatamoto_menus WHERE location IN ('header','footer')`)
	menu := uuid.New()
	exec(`INSERT INTO hatamoto_menus (id,name,slug,location) VALUES ($1,'Main','main-render','header')`, menu)
	exec(`INSERT INTO hatamoto_menu_items (id,menu_id,label,link_type,url,position) VALUES ($1,$2,'Old menu label','custom','/pricing',0)`, uuid.New(), menu)

	if err := pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&at); err != nil {
		t.Fatal(err)
	}
	at = at.UTC()

	exec(`UPDATE hatamoto_entities SET name='New' WHERE slug='pricing'`)
	exec(`UPDATE hatamoto_menu_items SET label='New menu label'`)
	page(uuid.New(), "Later", "later")

	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "render-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Render IT")
	t.Setenv("SMTP_FROM", "it@example.test")
	t.Setenv("SMTP_FROM_NAME", "Render IT")
	t.Setenv("PUBLIC_BASE_URL", "")
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("MEDIA_UPLOAD_DIR", t.TempDir())
	t.Setenv("HATAMOTO_DATA", t.TempDir())
	t.Setenv("HATAMOTO_ADMIN_PATH", "")
	return pool, at
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRenderCLI_Paths(t *testing.T) {
	_, at := renderCLISite(t)
	ctx := context.Background()
	out := filepath.Join(t.TempDir(), "r")
	var buf bytes.Buffer
	if err := runRender(ctx, []string{"--as-of", at.Format(time.RFC3339Nano), "--out", out, "/pricing", "/"}, &buf); err != nil {
		t.Fatalf("render: %v\n%s", err, buf.String())
	}
	for _, f := range []string{"pricing/index.html", "index.html"} {
		html := readFile(t, filepath.Join(out, f))
		if !strings.Contains(html, "Old menu label") || strings.Contains(html, "New menu label") {
			t.Errorf("%s: menu is not the old one", f)
		}
		if strings.Contains(html, "hm-asof-bar") {
			t.Errorf("%s: carries the as-of notice", f)
		}
	}
	if html := readFile(t, filepath.Join(out, "pricing/index.html")); !strings.Contains(html, "Old") || strings.Contains(html, ">New<") {
		t.Error("pricing is not the old page")
	}
	if s := buf.String(); !strings.Contains(s, "render: as of") || !strings.Contains(s, "2 pages written") {
		t.Errorf("output = %s", s)
	}

	// A page that did not exist at T fails the run; the others are still written.
	out2 := filepath.Join(t.TempDir(), "r2")
	buf.Reset()
	err := runRender(ctx, []string{"--as-of", at.Format(time.RFC3339Nano), "--out", out2, "/pricing", "/later"}, &buf)
	if ee, ok := err.(exitError); !ok || ee.code != 1 {
		t.Fatalf("err = %v, want exit 1", err)
	}
	if !strings.Contains(buf.String(), "(1 failed)") {
		t.Errorf("output = %s", buf.String())
	}
	if _, err := os.Stat(filepath.Join(out2, "later")); err == nil {
		t.Error("a missing page left a file")
	}
}

// captureStderr runs fn with os.Stderr redirected and returns what it wrote. The swap is
// process-wide, so callers must not run in parallel (renderCLISite already forbids it).
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	defer func() { os.Stderr = old }()
	fn()
	os.Stderr = old
	w.Close()
	return <-done
}

// A page that fails to render must not stop --all: the error is reported, the exit code is 1
// and every other page is still written.
func TestRenderCLI_AllReportsFailedPage(t *testing.T) {
	pool, _ := renderCLISite(t)
	ctx := context.Background()
	// A page with slug "media" is listed in the sitemap, but /media is the media route and
	// answers 404, which Build reports as a failed page.
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes)
		SELECT $1,id,'Media','media','published','2026-01-01T00:00:00Z','{"content":"<p>Body.</p>"}'::jsonb
		FROM hatamoto_entity_schemas WHERE slug='page'`, uuid.New()); err != nil {
		t.Fatal(err)
	}
	var at time.Time
	if err := pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&at); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "all")
	var buf bytes.Buffer
	var err error
	stderr := captureStderr(t, func() {
		err = runRender(ctx, []string{"--as-of", at.UTC().Format(time.RFC3339Nano), "--out", out, "--all"}, &buf)
	})
	if ee, ok := err.(exitError); !ok || ee.code != 1 {
		t.Fatalf("err = %v, want exit 1\n%s", err, buf.String())
	}
	if !strings.Contains(buf.String(), "(1 failed)") {
		t.Errorf("output = %s", buf.String())
	}
	if !strings.Contains(stderr, "render: /media: render 404") {
		t.Errorf("stderr = %s", stderr)
	}
	for _, f := range []string{"index.html", "pricing/index.html", "later/index.html"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "media", "index.html")); err == nil {
		t.Error("the failed page left a file")
	}
}

func TestRenderCLI_All(t *testing.T) {
	_, at := renderCLISite(t)
	ctx := context.Background()
	out := filepath.Join(t.TempDir(), "all")
	var buf bytes.Buffer
	if err := runRender(ctx, []string{"--as-of", at.Format(time.RFC3339Nano), "--out", out, "--all"}, &buf); err != nil {
		t.Fatalf("render --all: %v\n%s", err, buf.String())
	}
	for _, f := range []string{"index.html", "pricing/index.html"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	for _, f := range []string{"robots.txt", "sitemap.xml", "llms.txt", "later/index.html"} {
		if _, err := os.Stat(filepath.Join(out, f)); err == nil {
			t.Errorf("unexpected %s", f)
		}
	}

	// A directory with something in it is a usage error.
	err := runRender(ctx, []string{"--as-of", at.Format(time.RFC3339Nano), "--out", out, "--all"}, &buf)
	if ee, ok := err.(exitError); !ok || ee.code != 2 {
		t.Fatalf("non-empty --out: err = %v, want exit 2", err)
	}
}

func TestRenderCLI_RecordsNoTraffic(t *testing.T) {
	pool, at := renderCLISite(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_redirects (source_path,target_url,status_code) VALUES ('/old-pricing','/pricing',301)`); err != nil {
		t.Fatal(err)
	}
	counts := func() []int64 {
		t.Helper()
		var out []int64
		for _, q := range []string{
			`SELECT count(*) FROM hatamoto_404_log`,
			`SELECT coalesce(sum(hit_count),0) FROM hatamoto_redirects`,
			`SELECT count(*) FROM hatamoto_static_export_runs`,
			`SELECT count(*) FROM hatamoto_agent_hits`,
			`SELECT coalesce(sum(count),0) FROM hatamoto_analytics_daily`,
		} {
			var n int64
			if err := pool.QueryRow(ctx, q).Scan(&n); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
			out = append(out, n)
		}
		return out
	}
	before := counts()
	asOf := at.Format(time.RFC3339Nano)
	_ = runRender(ctx, []string{"--as-of", asOf, "--out", filepath.Join(t.TempDir(), "a"), "/pricing", "/later", "/old-pricing"}, &bytes.Buffer{})
	if err := runRender(ctx, []string{"--as-of", asOf, "--out", filepath.Join(t.TempDir(), "b"), "--all"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	after := counts()
	for i := range before {
		if before[i] != after[i] {
			t.Errorf("counter %d changed: %d -> %d", i, before[i], after[i])
		}
	}
}

// A render never leaves anything in the live caches: the same server, asked afterwards,
// answers with today's state.
func TestRenderCLI_DoesNotPoisonLive(t *testing.T) {
	_, at := renderCLISite(t)
	ctx := context.Background()
	ip, closeIP, err := openInProcess(ctx, quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer closeIP()
	ar, err := ip.srv.AsOfRender(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	src := ar.Source(ctx)
	site, err := src.Site(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := staticexport.Build(ctx, src, site, filepath.Join(t.TempDir(), "o"), staticexport.BuildOptions{Concurrency: 2}); err != nil {
		t.Fatal(err)
	}

	h := ip.srv.Handler()
	get := func(path string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "https://render-it.example.test"+path, nil)
		req.RemoteAddr = "198.51.100.9:5000"
		req.Header.Set("Sec-Fetch-Site", "none")
		req.Header.Set("Sec-Fetch-Mode", "navigate")
		req.Header.Set("Sec-Fetch-Dest", "document")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("GET %s = %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	if body := get("/pricing"); !strings.Contains(body, "New menu label") || strings.Contains(body, "Old menu label") {
		t.Error("live /pricing is not today's page")
	}
	index := get("/sitemap.xml")
	var child string
	for _, f := range strings.Fields(strings.NewReplacer("<", " ", ">", " ").Replace(index)) {
		if strings.HasPrefix(f, "https://render-it.example.test/sitemap-") {
			child += get(strings.TrimPrefix(f, "https://render-it.example.test"))
		}
	}
	if !strings.Contains(child, "/later") {
		t.Errorf("live sitemap lacks a page created after the rendered time:\n%s\n%s", index, child)
	}
}

func TestRenderCLI_Retention(t *testing.T) {
	pool, _ := renderCLISite(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_site_config SET history_retention_years = 1`); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	old := time.Now().UTC().AddDate(-3, 0, 0).Format(time.RFC3339)
	err := runRender(ctx, []string{"--as-of", old, "--out", filepath.Join(t.TempDir(), "x"), "/"}, &buf)
	if ee, ok := err.(exitError); !ok || ee.code != 1 {
		t.Fatalf("err = %v, want exit 1", err)
	}
	if !strings.Contains(buf.String(), "before the kept history") {
		t.Errorf("output = %s", buf.String())
	}
}
