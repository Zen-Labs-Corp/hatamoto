//go:build integration

package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/cache"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/render"
)

// Entry references end to end: refs resolves stored values in order (ids, then
// slugs, skipping drafts and missing ones), query ref/ref_to finds the entries
// pointing at an id (list or scalar), and a cached page is dropped when a
// referenced entry is published.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run EntryRefs
func TestEntryRefs_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set — skipping integration test")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "er-it")
	t.Setenv("HATAMOTO_SITE_NAME", "ER IT")
	t.Setenv("SMTP_FROM", "it@example.test")
	t.Setenv("SMTP_FROM_NAME", "ER IT")
	t.Setenv("PUBLIC_BASE_URL", "https://er-it.example.test")
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("HATAMOTO_PAGE_CACHE_TTL", "24h")
	t.Setenv("MEDIA_UPLOAD_DIR", t.TempDir())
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
	peopleSchema, episodesSchema := uuid.New(), uuid.New()
	peopleSlug, episodesSlug := "people-"+sfx, "episodes-"+sfx
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}',$3)`,
		peopleSchema, peopleSlug, `{"url_pattern":"/`+peopleSlug+`/{slug}"}`)
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}',$3)`,
		episodesSchema, episodesSlug, `{"url_pattern":"/`+episodesSlug+`/{slug}"}`)

	insert := func(schema uuid.UUID, id uuid.UUID, name, slug, status string, attrs string) {
		t.Helper()
		exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes)
			VALUES ($1,$2,$3,$4,$5::text,CASE WHEN $5::text = 'published' THEN now() ELSE NULL END,$6::jsonb)`,
			id, schema, name, slug, status, attrs)
	}
	a, b, d, s := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	sSlug := "s-" + sfx
	insert(peopleSchema, a, "Person A", "a-"+sfx, "published", `{}`)
	insert(peopleSchema, b, "Person B", "b-"+sfx, "published", `{}`)
	insert(peopleSchema, d, "Person D", "d-"+sfx, "draft", `{}`)
	insert(peopleSchema, s, "Person S", sSlug, "published", `{}`)
	e1Values := []string{b.String(), a.String(), d.String(), uuid.NewString(), sSlug, a.String()}
	e1Attrs := `{"guests":["` + strings.Join(e1Values, `","`) + `"]}`
	insert(episodesSchema, uuid.New(), "Episode 1", "e1-"+sfx, "published", e1Attrs)
	insert(episodesSchema, uuid.New(), "Episode 2", "e2-"+sfx, "published", `{"guests":"`+a.String()+`"}`)
	insert(episodesSchema, uuid.New(), "Episode 3", "e3-"+sfx, "published", `{"guests":["`+b.String()+`"]}`)

	var hadSite bool
	_ = db.Pool().QueryRow(ctx, `SELECT true FROM hatamoto_site_config LIMIT 1`).Scan(&hadSite)
	if !hadSite {
		exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('ER IT')`)
	}
	t.Cleanup(func() {
		c := context.Background()
		if !hadSite {
			_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_site_config`)
		}
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE schema_id = ANY($1)`, []uuid.UUID{peopleSchema, episodesSchema})
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entity_schemas WHERE id = ANY($1)`, []uuid.UUID{peopleSchema, episodesSchema})
	})

	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rd := newRenderData(srv)
	titles := func(items []render.RelatedItem) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.Title)
		}
		return out
	}

	// A1: stored order, draft and missing skipped, repeat dropped, slug resolved.
	if got, want := titles(rd.Refs(e1Values)), []string{"Person B", "Person A", "Person S"}; !slices.Equal(got, want) {
		t.Fatalf("Refs = %v, want %v", got, want)
	}
	if got := rd.Failures(); got != 0 {
		t.Fatalf("failures = %d", got)
	}

	// A2: the entries pointing at an id, list or scalar.
	query := func(id uuid.UUID) []string {
		t.Helper()
		r := rd.Query(render.QuerySpec{
			Schema: episodesSlug, Limit: 12, Page: 1,
			Filters: []render.AttrFilter{{Attr: "guests", Op: "eq", Text: id.String()}},
		})
		got := titles(r.Items)
		slices.Sort(got)
		return got
	}
	if got, want := query(a), []string{"Episode 1", "Episode 2"}; !slices.Equal(got, want) {
		t.Errorf("query ref_to A = %v, want %v", got, want)
	}
	if got, want := query(b), []string{"Episode 1", "Episode 3"}; !slices.Equal(got, want) {
		t.Errorf("query ref_to B = %v, want %v", got, want)
	}

	// Missing-target warning: one line per value naming no entry; a draft is
	// quiet, an as-of source is quiet, the page stays cacheable.
	var logs bytes.Buffer
	srv.logger = slog.New(slog.NewTextHandler(&logs, nil))
	missing := uuid.New()
	if got := rd.Refs([]string{missing.String(), missing.String()}); got != nil {
		t.Errorf("Refs of a missing id = %v, want nil", got)
	}
	if got := strings.Count(logs.String(), "missing entry"); got != 1 || !strings.Contains(logs.String(), missing.String()) {
		t.Errorf("missing-entry lines = %d: %s", got, logs.String())
	}
	logs.Reset()
	if got := rd.Refs([]string{d.String()}); got != nil {
		t.Errorf("Refs of a draft = %v, want nil", got)
	}
	asOf := newRenderData(srv)
	asOf.src = liveStubSource{}
	asOf.Refs([]string{missing.String()})
	if logs.Len() != 0 {
		t.Errorf("unexpected log for a draft or as-of source: %s", logs.String())
	}
	if got := rd.Failures() + asOf.Failures(); got != 0 {
		t.Errorf("failures = %d", got)
	}
	srv.logger = slog.New(slog.NewTextHandler(io.Discard, nil))

	// A3: a cached page is dropped when a referenced entry is published.
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	path := "/" + peopleSlug + "/a-" + sfx
	if rec := get(path); rec.Code != 200 {
		t.Fatalf("render %s: %d %.300s", path, rec.Code, rec.Body.String())
	}
	key := cache.RenderedPageKey(srv.renderEngine.Version(), path)
	if _, err := srv.infra.Cache.Get(ctx, key); err != nil {
		t.Fatalf("page was not cached: %v", err)
	}
	if _, err := srv.entityService.UpdateEntityStatus(ctx, d, nil, entity.StatusPublished); err != nil {
		t.Fatal(err)
	}
	srv.hooks.Wait()
	if _, err := srv.infra.Cache.Get(ctx, key); err == nil {
		t.Error("cached page survived publishing a referenced entry")
	}
	if got, want := titles(rd.Refs(e1Values)), []string{"Person B", "Person A", "Person D", "Person S"}; !slices.Equal(got, want) {
		t.Errorf("Refs after publish = %v, want %v", got, want)
	}
}

// liveStubSource is an as-of marker that leaves every table live.
type liveStubSource struct{}

func (liveStubSource) At() (time.Time, bool)                                 { return time.Time{}, false }
func (liveStubSource) ReadOnly() bool                                        { return true }
func (liveStubSource) Relation(string) string                                { return "" }
func (liveStubSource) Tables() []string                                      { return nil }
func (liveStubSource) Memo(_ string, build func() (any, error)) (any, error) { return build() }
