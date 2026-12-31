//go:build integration

package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
)

// TestTrashedEntityPublic_Integration covers A2: an entry in Trash is gone from every public
// surface, its former URL answers 410 only when it was published, and a restore brings it back.
func TestTrashedEntityPublic_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; needs a migrated Postgres")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "trash-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Trash IT")
	t.Setenv("SMTP_FROM", "it@example.test")
	t.Setenv("SMTP_FROM_NAME", "Trash IT")
	t.Setenv("PUBLIC_BASE_URL", "https://trash-it.example.test")
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("ENVIRONMENT", "development")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := database.New(ctx, cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Pool().Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	sfx := uuid.NewString()[:6]
	schemaSlug := "tpit" + sfx
	schemaID, menuID := uuid.New(), uuid.New()
	pageID, postID, draftID := uuid.New(), uuid.New(), uuid.New()
	pageSlug, postSlug, draftSlug := "tpage"+sfx, "tpost"+sfx, "tdraft"+sfx
	label := "Menu link " + sfx
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}',$3)`,
		schemaID, schemaSlug, `{"url_pattern":"/{slug}"}`)
	ins := func(id uuid.UUID, slug, status string) {
		exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes)
			VALUES ($1,$2,$3,$3,$4::text,CASE WHEN $4::text = 'published' THEN now() END,'{}'::jsonb)`, id, schemaID, slug, status)
	}
	ins(pageID, pageSlug, "published")
	ins(postID, postSlug, "published")
	ins(draftID, draftSlug, "draft")
	exec(`DELETE FROM hatamoto_menu_items`)
	exec(`DELETE FROM hatamoto_menus WHERE location IN ('header','footer')`)
	exec(`INSERT INTO hatamoto_menus (id,name,slug,location) VALUES ($1,'Main',$2,'header')`, menuID, "main-"+sfx)
	exec(`INSERT INTO hatamoto_menu_items (id,menu_id,label,link_type,entity_id,position) VALUES ($1,$2,$3,'entity',$4,0)`,
		uuid.New(), menuID, label, pageID)
	hadSite := db.Pool().QueryRow(ctx, `SELECT true FROM hatamoto_site_config`).Scan(new(bool)) == nil
	if !hadSite {
		exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('Trash IT')`)
	}
	t.Cleanup(func() {
		c := context.Background()
		if !hadSite {
			_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_site_config`)
		}
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_menu_items WHERE menu_id = $1`, menuID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_menus WHERE id = $1`, menuID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE schema_id = $1`, schemaID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entity_schemas WHERE id = $1`, schemaID)
	})

	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := srv.siteConfig.SetPublicContentAPI(ctx, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.siteConfig.SetPublicContentAPI(context.Background(), false) })
	calls := 0
	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		calls++ // a new client address per call keeps the rate limit out of the way
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:5000", calls%250+1)
		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, req)
		return rec
	}
	status := func(path string, want int) {
		t.Helper()
		if rec := get(path); rec.Code != want {
			t.Fatalf("GET %s = %d, want %d\n%s", path, rec.Code, want, rec.Body)
		}
	}
	sitemap := func() string {
		t.Helper()
		index := get("/sitemap.xml").Body.String()
		var all strings.Builder
		for _, part := range strings.Split(index, "<loc>")[1:] {
			loc, _, _ := strings.Cut(part, "</loc>")
			all.WriteString(get(strings.TrimPrefix(loc, "https://trash-it.example.test")).Body.String())
		}
		return all.String()
	}
	apiList := "/api/v1/public/content/" + schemaSlug

	// Live: everything shows.
	status("/"+pageSlug, 200)
	if !strings.Contains(sitemap(), "/"+pageSlug+"<") {
		t.Fatal("live sitemap lacks the page")
	}
	if !strings.Contains(get("/"+postSlug).Body.String(), `href="/`+pageSlug+`"`) {
		t.Fatalf("live menu lacks the link to the page")
	}
	if !strings.Contains(get(apiList).Body.String(), pageSlug) {
		t.Fatalf("live content API lacks the page")
	}

	// Trash the published page and the never-published draft.
	if err := srv.entityService.DeleteEntity(ctx, pageID); err != nil {
		t.Fatal(err)
	}
	if err := srv.entityService.DeleteEntity(ctx, draftID); err != nil {
		t.Fatal(err)
	}
	if rec := get("/" + pageSlug); rec.Code != http.StatusGone || !strings.Contains(rec.Body.String(), "<html") ||
		rec.Header().Get("Cache-Control") == "" || strings.Contains(rec.Header().Get("Cache-Control"), "public") {
		t.Fatalf("trashed page = %d, Cache-Control %q, want a private 410 page", rec.Code, rec.Header().Get("Cache-Control"))
	}
	status("/"+draftSlug, 404)
	status("/"+postSlug, 200)
	if strings.Contains(sitemap(), pageSlug) {
		t.Errorf("sitemap lists the trashed page")
	}
	if body := get("/" + postSlug).Body.String(); strings.Contains(body, `href="/`+pageSlug+`"`) {
		t.Errorf("menu still links to the trashed page")
	}
	if body := get(apiList).Body.String(); strings.Contains(body, pageSlug) || !strings.Contains(body, postSlug) {
		t.Errorf("content API list after trash:\n%s", body)
	}
	status(apiList+"/"+pageSlug, 404)
	rows, _, err := entity.NewPostgresPublicRepository(db).ListPublishedFiltered(ctx,
		entity.ListFilter{SchemaSlugs: []string{schemaSlug}, Search: pageSlug}, 1, 10)
	if err != nil || len(rows) != 0 {
		t.Errorf("search finds the trashed page: %d rows, %v", len(rows), err)
	}

	// Restore: back on every surface.
	if _, err := srv.entityService.RestoreEntity(ctx, pageID); err != nil {
		t.Fatal(err)
	}
	status("/"+pageSlug, 200)
	if !strings.Contains(sitemap(), "/"+pageSlug+"<") {
		t.Errorf("sitemap lacks the restored page")
	}
	if !strings.Contains(get("/"+postSlug).Body.String(), `href="/`+pageSlug+`"`) {
		t.Errorf("menu link did not come back")
	}
}
