//go:build integration

package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/cache"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
)

// A page with an entry_list section is cached; publishing an entry of the
// listed type through the entity service (real hooks) drops it, and the next
// request shows the new entry.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run EntryListCache
func TestEntryListCache_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set — skipping integration test")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "el-it")
	t.Setenv("HATAMOTO_SITE_NAME", "EL IT")
	t.Setenv("SMTP_FROM", "it@example.test")
	t.Setenv("SMTP_FROM_NAME", "EL IT")
	t.Setenv("PUBLIC_BASE_URL", "https://el-it.example.test")
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("HATAMOTO_PAGE_CACHE_TTL", "24h")
	t.Setenv("MEDIA_UPLOAD_DIR", t.TempDir())
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PageCacheTTL != 24*time.Hour {
		t.Fatalf("PageCacheTTL = %s", cfg.PageCacheTTL)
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
	pageSchema, itemSchema, draftID := uuid.New(), uuid.New(), uuid.New()
	itemSlug, pageSlug := "items-"+sfx, "list-"+sfx
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}',$3)`,
		pageSchema, "elp-"+sfx, `{"url_pattern":"/{slug}"}`)
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}',$3)`,
		itemSchema, itemSlug, `{"url_pattern":"/`+itemSlug+`/{slug}"}`)
	sections := `{"page_sections":[{"id":"s1","type":"entry_list","sort_order":0,"content":{"heading":"Latest","schema":"` + itemSlug + `","limit":6}}]}`
	exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes)
		VALUES ($1,$2,'List',$3,'published',now(),$4::jsonb)`, uuid.New(), pageSchema, pageSlug, sections)
	exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes)
		VALUES ($1,$2,'First item','first-'||$3::text,'published',now() - interval '1 hour','{}'::jsonb)`, uuid.New(), itemSchema, sfx)
	exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes)
		VALUES ($1,$2,'Fresh item','fresh-'||$3::text,'draft',NULL,'{}'::jsonb)`, draftID, itemSchema, sfx)
	// The public render needs the site config row; add it only when absent.
	var hadSite bool
	_ = db.Pool().QueryRow(ctx, `SELECT true FROM hatamoto_site_config LIMIT 1`).Scan(&hadSite)
	if !hadSite {
		exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('EL IT')`)
	}
	t.Cleanup(func() {
		c := context.Background()
		if !hadSite {
			_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_site_config`)
		}
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE schema_id = ANY($1)`, []uuid.UUID{pageSchema, itemSchema})
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entity_schemas WHERE id = ANY($1)`, []uuid.UUID{pageSchema, itemSchema})
	})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(cfg, db, log)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}

	path := "/" + pageSlug
	rec := get(path)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "hm-entry-list") || !strings.Contains(body, "First item") || strings.Contains(body, "Fresh item") {
		t.Fatalf("first render: %d %.600s", rec.Code, body)
	}
	key := cache.RenderedPageKey(srv.renderEngine.Version(), path)
	if _, err := srv.infra.Cache.Get(ctx, key); err != nil {
		t.Fatalf("page was not cached: %v", err)
	}

	if _, err := srv.entityService.UpdateEntityStatus(ctx, draftID, nil, entity.StatusPublished); err != nil {
		t.Fatal(err)
	}
	srv.hooks.Wait()

	rec = get(path)
	body = rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "Fresh item") || !strings.Contains(body, "First item") {
		t.Fatalf("after publish: %d %.600s", rec.Code, body)
	}
}
