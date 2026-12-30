//go:build integration

package server

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// An event whose location reads the address of a venue entry: the page
// JSON-LD carries the venue's typed address, never the raw id, and under a
// content source (the as-of view) the older address.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run JSONLDRefPath
func TestPageJSONLDRefPath_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set - skipping JSON-LD reference path integration test")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "rp-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Ref Path IT")
	t.Setenv("PUBLIC_BASE_URL", "https://rp-it.example.test")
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

	sfx := "x" + strings.ReplaceAll(uuid.NewString()[:6], "-", "")
	venueSchema, eventSchema := uuid.New(), uuid.New()
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}',$3)`,
		venueSchema, "rpv-"+sfx, `{"url_pattern":"/{slug}"}`)
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,$3,$4)`,
		eventSchema, "rpe-"+sfx, `{"type":"object","x-schema-org-type":"Event","properties":{"location":{"type":"string",
			"x-entity-schema":"rpv-`+sfx+`","x-schema-org-property":"location","x-schema-org-from":"address"}}}`, `{"url_pattern":"/{slug}"}`)
	insert := func(schema uuid.UUID, slug, attrs string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,locale,status,published_at,attributes)
			VALUES ($1,$2,$3,$3,'en','published',now(),$4::jsonb)`, id, schema, slug+"-"+sfx, attrs)
		return id
	}
	venue := insert(venueSchema, "venue", `{"address":{"city":"Oslo"}}`)
	event := insert(eventSchema, "event", `{"location":"`+venue.String()+`"}`)
	snap := "zz_refpath_old_" + sfx
	exec(`CREATE TABLE ` + snap + ` AS SELECT * FROM hatamoto_entities`)
	exec(`UPDATE hatamoto_entities SET attributes = '{"address":{"city":"Bergen"}}'::jsonb WHERE id = $1`, venue)
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DROP TABLE IF EXISTS `+snap)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE schema_id IN ($1,$2)`, venueSchema, eventSchema)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entity_schemas WHERE id IN ($1,$2)`, venueSchema, eventSchema)
	})

	// The venue schema carries the typed address annotation.
	exec(`UPDATE hatamoto_entity_schemas SET schema = $2 WHERE id = $1`, venueSchema,
		`{"type":"object","properties":{"address":{"type":"object","x-schema-org-type":"PostalAddress","properties":{
			"city":{"type":"string","x-schema-org-property":"addressLocality"}}}}}`)

	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ent, err := entity.NewPostgresPublicRepository(db).GetPublishedByID(ctx, event)
	if err != nil {
		t.Fatal(err)
	}
	locality := func(c context.Context) string {
		t.Helper()
		doc, _, err := buildPageJSONLD(c, ent, "https://rp-it.example.test", "/event", nil, srv.bylinesOf(c, event))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := jsonx.Marshal(doc)
		if strings.Contains(string(raw), venue.String()) {
			t.Errorf("the raw venue id leaked into %s", raw)
		}
		loc, _ := doc["location"].(map[string]any)
		if loc["@type"] != "PostalAddress" {
			return ""
		}
		s, _ := loc["addressLocality"].(string)
		return s
	}
	if got := locality(ctx); got != "Bergen" {
		t.Errorf("live address = %q, want Bergen", got)
	}
	if got := locality(contentsource.With(ctx, oldContent{table: snap})); got != "Oslo" {
		t.Errorf("as-of address = %q, want Oslo", got)
	}
}
