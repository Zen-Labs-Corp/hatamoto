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

// typeFeedITServer is archiveITServer that also returns the server and the
// schema id, so a test can publish through the entity service.
func typeFeedITServer(t *testing.T, settings string, sorts ...int) (get func(string) (int, string, http.Header), base string, srv *Server, schemaID uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping type feed integration test (needs a migrated Postgres)")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "archive-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Archive IT")
	t.Setenv("SMTP_FROM", "it@example.test")
	t.Setenv("SMTP_FROM_NAME", "Archive IT")
	t.Setenv("PUBLIC_BASE_URL", "https://archive-it.example.test")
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
	base = "/tfi-" + sfx
	schemaID = uuid.New()
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,'Archive Items',$2,'{"type":"object"}',$3)`,
		schemaID, "tfi-"+sfx, fmt.Sprintf(settings, base, base))
	for _, n := range sorts {
		exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes)
			VALUES ($1,$2,$3,$4,'published',now(),$5::jsonb)`,
			uuid.New(), schemaID, fmt.Sprintf("Item %d", n), fmt.Sprintf("e%d", n), fmt.Sprintf(`{"sort":%d}`, n))
	}
	var hadSite bool
	_ = db.Pool().QueryRow(ctx, `SELECT true FROM hatamoto_site_config`).Scan(&hadSite)
	if !hadSite {
		exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('Archive IT')`)
	}
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE schema_id=$1`, schemaID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entity_schemas WHERE id=$1`, schemaID)
		if !hadSite {
			_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_site_config`)
		}
	})
	srv = New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return func(path string) (int, string, http.Header) {
		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Code, rec.Body.String(), rec.Header()
	}, base, srv, schemaID
}

// A type with settings.feed serves RSS and Atom at its archive path, links
// them from its archive page only, and drops the cached feed on publish.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run TypeFeedIntegration
func TestTypeFeedIntegration(t *testing.T) {
	const settings = `{"url_pattern":"%s/{slug}","archive_path":"%s","archive_title":"Items","feed":true}`
	// 13 entries: the archive paginates by 12, so ?page=2 exists.
	get, base, srv, schemaID := typeFeedITServer(t, settings, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13)
	const site = "https://archive-it.example.test"
	// The site name is shared state (site_config wins over the env), so read
	// the one the server uses instead of assuming it.
	var siteName string
	if err := srv.db.Pool().QueryRow(context.Background(), `SELECT company_name FROM hatamoto_site_config LIMIT 1`).Scan(&siteName); err != nil {
		t.Fatal(err)
	}
	title := siteName + ": " + pluralLabel("Archive Items")

	// A1: RSS.
	code, body, h := get(base + "/feed.xml")
	if code != 200 || !strings.HasPrefix(h.Get("Content-Type"), "application/rss+xml") ||
		h.Get("Cache-Control") != "public, max-age=300, s-maxage=300" {
		t.Fatalf("rss = %d %v\n%s", code, h, body)
	}
	for _, want := range []string{"<title>" + title + "</title>", site + base + "/e1", site + base + "/e2"} {
		if !strings.Contains(body, want) {
			t.Errorf("rss misses %q\n%s", want, body)
		}
	}

	// A1: Atom, its id is the archive URL.
	code, body, h = get(base + "/atom.xml")
	if code != 200 || !strings.HasPrefix(h.Get("Content-Type"), "application/atom+xml") {
		t.Fatalf("atom = %d %v\n%s", code, h, body)
	}
	if !strings.Contains(body, "<id>"+site+base) || !strings.Contains(body, title) {
		t.Errorf("atom id or title wrong\n%s", body)
	}

	// Not served: another file name, a locale prefix.
	if code, _, _ = get(base + "/rss.xml"); code != 404 {
		t.Errorf("%s/rss.xml = %d, want 404", base, code)
	}
	if code, _, _ = get("/fr" + base + "/feed.xml"); code == 200 {
		t.Errorf("a locale-prefixed type feed answered 200")
	}
	// The site feed is not the type feed.
	if _, root, _ := get("/feed.xml"); strings.Contains(root, title) {
		t.Errorf("the site feed carries the type title")
	}

	// A2: the archive page (and its ?page=N) advertises both feeds; an entry does not.
	link := func(file string) string { return site + base + "/" + file }
	for _, p := range []string{base, base + "?page=2"} {
		code, page, _ := get(p)
		if code != 200 {
			t.Fatalf("GET %s = %d", p, code)
		}
		for _, f := range []string{"feed.xml", "atom.xml"} {
			if !strings.Contains(page, `rel="alternate"`) || !strings.Contains(page, link(f)) {
				t.Errorf("GET %s misses the %s alternate link", p, f)
			}
		}
	}
	if code, entry, _ := get(base + "/e1"); code != 200 || strings.Contains(entry, base+"/feed.xml") || strings.Contains(entry, base+"/atom.xml") {
		t.Errorf("entry page = %d, must not link the type feed", code)
	}

	// A4: publish through the service (events fire), the cached feed drops.
	ctx := context.Background()
	ent, err := srv.entityService.CreateEntity(ctx, nil, &entity.CreateEntityInput{
		SchemaID: schemaID, Name: "Fresh item", Slug: "fresh", Attributes: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.entityService.UpdateEntityStatus(ctx, ent.ID, nil, entity.StatusPublished); err != nil {
		t.Fatal(err)
	}
	if _, body, _ = get(base + "/feed.xml"); !strings.Contains(body, base+"/fresh") {
		t.Errorf("the feed does not list the entry published after it was cached\n%s", body)
	}
}
