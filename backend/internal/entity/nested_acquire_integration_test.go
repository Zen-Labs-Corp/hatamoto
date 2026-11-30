//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// singleConnDB opens a pool of exactly one connection: any read that takes a
// second connection while holding the first can never be served.
func singleConnDB(t *testing.T) *database.DB {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; needs Postgres")
	}
	db, err := database.New(context.Background(), config.DatabaseConfig{
		URL: dsn, MaxConnections: 1, MinConnections: 0,
		MaxConnLifetime: 30 * time.Minute, MaxConnIdleTime: 5 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

// A public read must hold at most one pool connection at a time: on a pool of
// one with a short bound every read returns its value, never ErrPoolBusy.
func TestPublicReadsHoldOneConnAtATime(t *testing.T) {
	ctx := context.Background()
	setup := newIntegrationDB(t)
	schemas := NewPostgresSchemaRepository(setup)
	s, err := schemas.Create(ctx, &CreateSchemaInput{Name: "it-nested", Slug: "it-nested", Schema: jsontext.Value(`{"type":"object","properties":{}}`)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = schemas.Delete(ctx, s.ID) })
	slug := "nested-" + uuid.NewString()[:8]
	id := seedRow(t, ctx, schemas, s.ID, slug, "Nested", "")

	var prev *uuid.UUID
	if _, err := setup.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('it') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if err := setup.Pool().QueryRow(ctx, `SELECT homepage_entity_id FROM hatamoto_site_config WHERE id = TRUE`).Scan(&prev); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.Pool().Exec(ctx, `UPDATE hatamoto_site_config SET homepage_entity_id = $1 WHERE id = TRUE`, id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = setup.Pool().Exec(ctx, `UPDATE hatamoto_site_config SET homepage_entity_id = $1 WHERE id = TRUE`, prev)
	})

	pub := NewPostgresPublicRepository(singleConnDB(t))
	cases := map[string]func(ctx context.Context) (*Entity, error){
		"GetPublishedByPath": func(ctx context.Context) (*Entity, error) {
			return pub.GetPublishedByPath(ctx, []string{slug}, []string{"it-nested"})
		},
		"GetHomepage": func(ctx context.Context) (*Entity, error) { return pub.GetHomepage(ctx) },
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			bctx := database.WithPoolBusyScope(database.WithAcquireBound(ctx, 300*time.Millisecond))
			ent, err := call(bctx)
			if errors.Is(err, database.ErrPoolBusy) || database.PoolBusyHit(bctx) {
				t.Fatalf("pool busy on a pool of one (err %v, hit %v): the read holds two connections", err, database.PoolBusyHit(bctx))
			}
			if err != nil || ent == nil || ent.ID != id {
				t.Fatalf("got %v, %v; want entity %s", ent, err, id)
			}
		})
	}

	// Regression net: no public read may need a second connection while it
	// holds one, whatever it returns.
	reads := map[string]func(ctx context.Context) error{
		"GetPublishedBySlug": func(c context.Context) error { _, err := pub.GetPublishedBySlug(c, slug); return err },
		"GetPublishedByID":   func(c context.Context) error { _, err := pub.GetPublishedByID(c, id); return err },
		"GetPublishedByIDs":  func(c context.Context) error { _, err := pub.GetPublishedByIDs(c, []uuid.UUID{id}); return err },
		"GetPublishedNames":  func(c context.Context) error { _, err := pub.GetPublishedNames(c, []uuid.UUID{id}); return err },
		"ListPublished":      func(c context.Context) error { _, err := pub.ListPublished(c, "it-nested", 1, 10); return err },
		"ListPublishedBySchemasNoCount": func(c context.Context) error {
			_, err := pub.ListPublishedBySchemasNoCount(c, []string{"it-nested"}, 10)
			return err
		},
		"ListAllPublished": func(c context.Context) error { _, err := pub.ListAllPublished(c); return err },
		"GetAncestorSlugs": func(c context.Context) error { _, err := pub.GetAncestorSlugs(c, []uuid.UUID{id}); return err },
		"GetEntityPath":    func(c context.Context) error { _, err := pub.GetEntityPath(c, id); return err },
		"GetPublishedBySlugAndSchema": func(c context.Context) error {
			_, err := pub.GetPublishedBySlugAndSchema(c, slug, "it-nested")
			return err
		},
		"ListPublishedByAttribute": func(c context.Context) error {
			_, _, err := pub.ListPublishedByAttribute(c, []string{"it-nested"}, "k", "v", 10, 0)
			return err
		},
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			bctx := database.WithPoolBusyScope(database.WithAcquireBound(ctx, 300*time.Millisecond))
			err := read(bctx)
			if errors.Is(err, database.ErrPoolBusy) || database.PoolBusyHit(bctx) {
				t.Fatalf("pool busy on a pool of one: %v", err)
			}
		})
	}
}
