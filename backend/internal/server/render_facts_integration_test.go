//go:build integration

package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/refindex"
)

// oldContent is a content source that shows hatamoto_entities as a snapshot table.
type oldContent struct{ table string }

func (oldContent) At() (time.Time, bool) { return time.Now().Add(-time.Hour).UTC(), true }
func (oldContent) ReadOnly() bool        { return true }
func (o oldContent) Relation(t string) string {
	if t == "hatamoto_entities" {
		return "SELECT * FROM " + o.table
	}
	return ""
}
func (oldContent) Tables() []string { return []string{"hatamoto_entities"} }
func (oldContent) Memo(_ string, build func() (any, error)) (any, error) {
	return build()
}

// Fact lookups on a two-locale site: the page locale wins, the default locale
// is the fallback, a draft or missing target is absent, and a content source
// (the as-of view) gives the older value; a one-locale site reads the entry as is.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run RenderFacts
func TestRenderFacts_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set - skipping render facts integration test")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "rf-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Render Facts IT")
	t.Setenv("PUBLIC_BASE_URL", "https://rf-it.example.test")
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
	schemaID := uuid.New()
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,$4,$3)`,
		schemaID, "rf-"+sfx, `{"url_pattern":"/{slug}"}`, factTestSchema)
	insert := func(slug, locale, status, attrs string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,locale,status,published_at,attributes)
			VALUES ($1,$2,$3,$3,$4,$5::text,CASE WHEN $5::text = 'published' THEN now() ELSE NULL END,$6::jsonb)`,
			id, schemaID, slug+"-"+sfx, locale, status, attrs)
		return id
	}
	hoursEn := insert("hours", "en", "published", `{"hours":{"friday":"9 to 5"}}`)
	hoursFr := insert("hoursfr", "fr", "published", `{"hours":{"friday":"9h a 17h"}}`)
	menuEn := insert("menu", "en", "published", `{"price":"12"}`)
	draftEn := insert("draft", "en", "draft", `{"price":"1"}`)
	if _, err := entity.NewGroupStore(db.Pool()).Link(ctx, hoursEn, hoursFr); err != nil {
		t.Fatal(err)
	}
	pageFr := insert("pagefr", "fr", "published", fmt.Sprintf(`{"content":"<p><span data-fact-entry=\"%s\" data-fact-field=\"hours.friday\"></span></p>"}`, hoursEn))
	if err := db.WithTx(ctx, func(tx pgx.Tx) error { return refindex.SyncEntitiesTx(ctx, tx, pageFr) }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { exec(`DELETE FROM hatamoto_entry_refs WHERE user_entity_id=$1`, pageFr) })
	// The real index stores hoursEn, but an update of hoursFr must queue pageFr.
	n := &fakeNotifier{}
	sink := purgeSink{r: n, users: refindex.NewStore(db).UsersOf, logger: slog.Default()}
	sink.Emit(ctx, entity.Event{Kind: entity.EventUpdated, ID: hoursFr, Status: "published", PrevStatus: "published"})
	if len(n.items) != 2 || len(n.items[1].IDs) != 1 || n.items[1].IDs[0] != pageFr {
		t.Fatalf("French fact update purge = %+v; want embedding page %s", n.items, pageFr)
	}
	snap := "zz_facts_old_" + sfx
	exec(`CREATE TABLE ` + snap + ` AS SELECT * FROM hatamoto_entities`)
	exec(`UPDATE hatamoto_entities SET attributes = '{"hours":{"friday":"10 to 6"}}'::jsonb WHERE id = $1`, hoursEn)

	var prev struct {
		name, lang, xdef string
		locales          []byte
		prefixAll        bool
	}
	hadSite := db.Pool().QueryRow(ctx, `SELECT company_name, language, locales, prefix_all, x_default_locale FROM hatamoto_site_config`).
		Scan(&prev.name, &prev.lang, &prev.locales, &prev.prefixAll, &prev.xdef) == nil
	setLocales := func(locales string) {
		exec(`INSERT INTO hatamoto_site_config (company_name, language, locales, prefix_all) VALUES ('Render Facts IT', 'en', $1::jsonb, false)
			ON CONFLICT (id) DO UPDATE SET language = 'en', locales = EXCLUDED.locales, prefix_all = false, homepage_entity_id = NULL`, locales)
	}
	t.Cleanup(func() {
		c := context.Background()
		if hadSite {
			_, _ = db.Pool().Exec(c, `UPDATE hatamoto_site_config SET locales=$1::jsonb, prefix_all=$2, x_default_locale=$3`, string(prev.locales), prev.prefixAll, prev.xdef)
		} else {
			_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_site_config`)
		}
		_, _ = db.Pool().Exec(c, `DROP TABLE IF EXISTS `+snap)
		_, _ = db.Pool().Exec(c, `UPDATE hatamoto_entities SET translation_group = NULL WHERE schema_id=$1`, schemaID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE schema_id=$1`, schemaID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entity_schemas WHERE id=$1`, schemaID)
	})

	friday := func(attrs map[string]any) string {
		h, _ := attrs["hours"].(map[string]any)
		s, _ := h["friday"].(string)
		return s
	}
	newData := func() *renderData {
		return newRenderData(New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil))))
	}

	setLocales(`[{"tag":"en","segment":""},{"tag":"fr","segment":"fr"}]`)
	d := newData()
	ids := []string{hoursEn.String(), menuEn.String(), draftEn.String(), uuid.NewString(), "not-a-uuid"}

	got, ok := d.FactEntries(ids, "fr")
	if !ok || friday(got[hoursEn.String()]) != "9h a 17h" {
		t.Errorf("fr page: ok=%v hours=%v, want the fr translation", ok, got[hoursEn.String()])
	}
	if got[menuEn.String()]["price"] != "12" {
		t.Errorf("fr page: the en-only entry must fall back to the default locale, got %v", got[menuEn.String()])
	}
	if _, in := got[draftEn.String()]; in || len(got) != 2 {
		t.Errorf("fr page: draft or unknown ids resolved: %v", got)
	}
	if got, _ = d.FactEntries(ids, "en"); friday(got[hoursEn.String()]) != "10 to 6" {
		t.Errorf("en page: hours = %v", got[hoursEn.String()])
	}
	if d.Failures() != 0 {
		t.Errorf("failures = %d after misses", d.Failures())
	}

	// The as-of view: a content source serves the snapshot taken before the edit.
	old := newData()
	old.src = oldContent{table: snap}
	if got, ok = old.FactEntries(ids, "en"); !ok || friday(got[hoursEn.String()]) != "9 to 5" {
		t.Errorf("as-of: ok=%v hours=%v, want the older value", ok, got[hoursEn.String()])
	}

	// One-locale site: the entry as stored.
	setLocales(`[{"tag":"en","segment":""}]`)
	one := newData()
	if got, ok = one.FactEntries(ids, "en"); !ok || friday(got[hoursEn.String()]) != "10 to 6" || got[menuEn.String()]["price"] != "12" {
		t.Errorf("single locale: ok=%v got=%v", ok, got)
	}
}
