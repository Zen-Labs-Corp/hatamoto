//go:build integration

package server

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/siteconfig"
)

// A switched post of a custom post-editor type, read through the repository,
// the resolver and the page loader, still carries its Schema (slug and
// settings), so the gate serves the sheet.
func TestCrawlerSheetFromRepositoryEntity_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	const slug = "crawler-note"
	schemaID := uuid.New()
	cleanup := func() {
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_entities WHERE schema_id IN (SELECT id FROM hatamoto_entity_schemas WHERE slug = $1)`, slug)
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_entity_schemas WHERE slug = $1`, slug)
	}
	cleanup()
	t.Cleanup(cleanup)
	// Schema first: the entity trigger reads slug_nested from it and yields NULL
	// when it is missing, so the order must not come from a map.
	for _, st := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}',$3)`, []any{schemaID, slug, `{"editor":"post","url_pattern":"/notes/{slug}"}`}},
		{`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes) VALUES ($1,$2,'Facts','facts','published',now(),$3::jsonb)`, []any{uuid.New(), schemaID, `{"seo":{"crawler_version":true}}`}},
	} {
		if _, err := db.Pool().Exec(ctx, st.q, st.args...); err != nil {
			t.Fatal(err)
		}
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := &Server{db: db, logger: logger, siteConfig: siteconfig.NewStore(db, logger),
		entityService: entity.NewService(entity.NewPostgresSchemaRepository(db), nil, logger)}
	res, out, err := srv.loadPublicPage(httptest.NewRequest("GET", "/facts", nil), "facts")
	if err != nil || out.NotFound || res == nil {
		t.Fatalf("loadPublicPage: %v %+v", err, out)
	}
	if e := res.Entity; e.Schema == nil || e.Schema.Slug != slug || !switchedPost(e) {
		t.Fatalf("entity from the loader: schema %+v, switched %v", e.Schema, switchedPost(e))
	}
	on := true
	f := newRenderFixture(t)
	f.withCrawler(&on)
	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{Page: res, Kind: resolveKindEntity}, pageOutcome{Status: 200}, nil
	}
	assertSheet(t, "GPTBot", f.crawlerGet("GET", "/p", uaGPT), "# Facts\n")
}
