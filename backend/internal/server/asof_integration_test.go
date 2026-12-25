//go:build integration

package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/cache"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// TestAsOfRender_Integration is the past view end to end on a real database: a site is seeded,
// the clock is read from the database, and the content is changed afterwards. The server is
// built after the changes, so its live caches hold today's state while as-of requests must show
// the state at T.
//
//	HATAMOTO_TEST_DB_URL=... go test -tags integration ./internal/server -run AsOfRender
func TestAsOfRender_Integration(t *testing.T) {
	base := budgetDBURL(t)
	dsn := scratchMigratedDB(t, base)
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("JWT_SECRET", strings.Repeat("a", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "asof-it")
	t.Setenv("HATAMOTO_SITE_NAME", "AsOf IT")
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("MEDIA_UPLOAD_DIR", t.TempDir())
	t.Setenv("HATAMOTO_WORKER", "off")
	t.Setenv("PUBLIC_BASE_URL", "https://asof-it.example.test")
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
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Pool().Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	insertPage := func(schema, name, slug, status string) {
		t.Helper()
		exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes,origin)
			SELECT $1,id,$3,$4,$5,'2026-01-01T00:00:00Z','{"content":"<p>Body.</p>"}'::jsonb,'test'
			FROM hatamoto_entity_schemas WHERE slug=$2`, uuid.New(), schema, name, slug, status)
	}

	// State before T.
	exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('AsOf IT') ON CONFLICT (id) DO NOTHING`)
	exec(`UPDATE hatamoto_site_config SET tagline = 'Old tagline'`)
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,'blog','blog','{"type":"object"}','{}')`, uuid.New())
	insertPage("page", "Home", "home", "published")
	insertPage("page", "Old About", "about", "published")
	insertPage("page", "Soon Gone", "soon-gone", "published")
	insertPage("blog", "Old Post", "post-1", "published")
	exec(`DELETE FROM hatamoto_menu_items`)
	exec(`DELETE FROM hatamoto_menus WHERE location IN ('header','footer')`)
	menuID := uuid.New()
	exec(`INSERT INTO hatamoto_menus (id,name,slug,location) VALUES ($1,'Main','main-asof','header')`, menuID)
	exec(`INSERT INTO hatamoto_menu_items (id,menu_id,label,link_type,url,position) VALUES ($1,$2,'Old menu label','custom','/about',0)`, uuid.New(), menuID)
	exec(`DELETE FROM hatamoto_redirects`)
	exec(`INSERT INTO hatamoto_redirects (source_path,target_url,status_code) VALUES ('/moved','/about',301)`)

	var tAt time.Time
	if err := db.Pool().QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&tAt); err != nil {
		t.Fatal(err)
	}
	tAt = tAt.UTC()

	// Changes after T.
	exec(`UPDATE hatamoto_entities SET name='New About' WHERE slug='about'`)
	exec(`UPDATE hatamoto_entities SET name='New Post' WHERE slug='post-1'`)
	exec(`UPDATE hatamoto_menu_items SET label='New menu label'`)
	exec(`UPDATE hatamoto_site_config SET tagline='New tagline'`)
	insertPage("page", "Fresh Page", "fresh", "published")
	insertPage("page", "Zebrafoxglove Guide", "zebra", "published")
	exec(`UPDATE hatamoto_entities SET status='draft' WHERE slug='soon-gone'`)
	exec(`INSERT INTO hatamoto_redirects (source_path,target_url,status_code) VALUES ('/new-promo','/about',301)`)

	s := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if s.renderErr != nil {
		t.Fatal(s.renderErr)
	}
	t.Cleanup(func() { s.stopProbes() })
	if s.asOf == nil {
		t.Fatal("as-of gate is not wired")
	}
	ownerID := uuid.New()
	s.asOf.validate = func(_ context.Context, tok string) (*auth.Claims, error) {
		switch tok {
		case "owner":
			return &auth.Claims{UserID: ownerID, Role: "owner"}, nil
		case "editor":
			return &auth.Claims{UserID: ownerID, Role: "editor"}, nil
		}
		return nil, auth.ErrInvalidToken
	}
	h := s.Handler()

	mintCookie := func(at time.Time) *http.Cookie {
		return &http.Cookie{Name: asOfCookie, Value: s.asOf.sign(at, ownerID, time.Now().Add(time.Hour))}
	}
	session := func(tok string) *http.Cookie { return &http.Cookie{Name: auth.SessionCookieName, Value: tok} }
	asOf := []*http.Cookie{mintCookie(tAt), session("owner")}
	do := func(method, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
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
	expect := func(t *testing.T, rec *httptest.ResponseRecorder, code int, has []string, hasNot ...string) {
		t.Helper()
		body := rec.Body.String()
		if rec.Code != code {
			t.Errorf("status = %d, want %d: %.300s", rec.Code, code, body)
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

	t.Run("A3_poisoning_guard", func(t *testing.T) { // first: nothing live is warm yet
		key := cache.RenderedPageKey(s.renderEngine.Version(), "/about")
		expect(t, do("GET", "/about", asOf...), 200, []string{"Old About", "hm-asof-bar"}, "New About")
		if _, err := s.infra.Cache.Get(ctx, key); err == nil {
			t.Error("an as-of render reached the page cache")
		}
		live := do("GET", "/about")
		expect(t, live, 200, []string{"New About", "New menu label", "New tagline"}, "Old About", "hm-asof-bar")
		if cc := live.Header().Get("Cache-Control"); strings.Contains(cc, "no-store") || live.Header().Get("X-Robots-Tag") != "" {
			t.Errorf("live response headers: %v", live.Header())
		}
		cached, err := s.infra.Cache.Get(ctx, key)
		if err != nil {
			t.Fatalf("the live page was not cached: %v", err)
		}
		if c := string(cached); !strings.Contains(c, "New About") || strings.Contains(c, "Old About") || strings.Contains(c, "hm-asof-bar") {
			t.Error("the cached entry is not the live body")
		}
		if tag := s.siteConfig.Cached().Tagline; tag != "New tagline" {
			t.Errorf("site config cache = %q after an as-of request", tag)
		}
		expect(t, do("GET", "/new-promo"), 301, nil)
		expect(t, do("GET", "/fresh"), 200, []string{"Fresh Page"})
	})

	t.Run("A1_old_values", func(t *testing.T) {
		old := []string{"Old menu label", "Old tagline"}
		oldNot := []string{"New menu label", "New tagline"}
		expect(t, do("GET", "/about", asOf...), 200, append([]string{"Old About"}, old...), append(oldNot, "New About")...)
		expect(t, do("GET", "/blog", asOf...), 200, append([]string{"Old Post"}, old...), append(oldNot, "New Post")...)
		expect(t, do("GET", "/", asOf...), 200, old, oldNot...)
		expect(t, do("GET", "/blog"), 200, []string{"New Post", "New menu label", "New tagline"}, "Old Post", "Old menu label", "Old tagline")
		expect(t, do("GET", "/"), 200, []string{"New menu label", "New tagline"}, "Old menu label", "Old tagline")
	})

	t.Run("A2_existence", func(t *testing.T) {
		expect(t, do("GET", "/fresh", asOf...), 404, nil, "Fresh Page")
		expect(t, do("GET", "/fresh"), 200, []string{"Fresh Page"})
		expect(t, do("GET", "/soon-gone", asOf...), 200, []string{"Soon Gone"})
		expect(t, do("GET", "/soon-gone"), 404, nil)
		past := do("GET", "/new-promo", asOf...)
		expect(t, past, 404, nil)
		if past.Header().Get("Location") != "" {
			t.Error("a redirect created after T was followed in the past view")
		}
		live := do("GET", "/new-promo")
		if live.Code != 301 {
			t.Errorf("live redirect = %d", live.Code)
		}
	})

	t.Run("A3_not_an_owner_view", func(t *testing.T) {
		cookie := mintCookie(tAt)
		for name, cs := range map[string][]*http.Cookie{
			"anonymous":    {cookie},
			"editor":       {cookie, session("editor")},
			"bad session":  {cookie, session("nope")},
			"forged":       {{Name: asOfCookie, Value: "MQ.AAAA"}, session("owner")},
			"other future": {{Name: asOfCookie, Value: s.asOf.sign(time.Now().Add(time.Hour), ownerID, time.Now().Add(2*time.Hour))}, session("owner")},
		} {
			rec := do("GET", "/about", cs...)
			if rec.Code != 200 || strings.Contains(rec.Body.String(), "hm-asof-bar") || !strings.Contains(rec.Body.String(), "New About") {
				t.Errorf("%s: status %d, not the live page", name, rec.Code)
			}
			if rec.Header().Get("X-Robots-Tag") != "" {
				t.Errorf("%s: as-of headers on a live response", name)
			}
		}
		// Another user's cookie with the owner session is live too.
		other := &http.Cookie{Name: asOfCookie, Value: s.asOf.sign(tAt, uuid.New(), time.Now().Add(time.Hour))}
		expect(t, do("GET", "/about", other, session("owner")), 200, []string{"New About"}, "hm-asof-bar")
	})

	t.Run("entry_endpoint", func(t *testing.T) {
		q := url.Values{"when": {tAt.Format(time.RFC3339Nano)}, "next": {"/about"}}
		if rec := do("GET", "/-/as-of?"+q.Encode()); rec.Code != 404 {
			t.Errorf("entry without a session = %d, want 404", rec.Code)
		}
		rec := do("GET", "/-/as-of?"+q.Encode(), session("owner"))
		if rec.Code != 303 || rec.Header().Get("Location") != "/about" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("entry = %d %v", rec.Code, rec.Header())
		}
		var got *http.Cookie
		for _, c := range rec.Result().Cookies() {
			if c.Name == asOfCookie {
				got = c
			}
		}
		if got == nil || got.Value == "" {
			t.Fatal("no as-of cookie set")
		}
		expect(t, do("GET", "/about", got, session("owner")), 200, []string{"Old About", "hm-asof-bar"})
		if rec := do("GET", "/-/as-of?when="+url.QueryEscape(time.Now().Add(time.Hour).Format(time.RFC3339)), session("owner")); rec.Code != 400 {
			t.Errorf("future time = %d, want 400", rec.Code)
		}
	})

	t.Run("A4_headers_forms_redirects", func(t *testing.T) {
		rec := do("GET", "/about", asOf...)
		if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Robots-Tag") != "noindex" {
			t.Errorf("headers = %v", rec.Header())
		}
		rec = do("GET", "/search?q=anything", asOf...)
		expect(t, rec, 200, []string{"<form inert"})
		if rec := do("POST", "/forms/contact/submit", asOf...); rec.Code != 409 {
			t.Errorf("form submit in the past view = %d, want 409", rec.Code)
		}
		if rec := do("POST", "/forms/contact/submit"); rec.Code == 409 {
			t.Error("a visitor's form submit was refused as a past view")
		}
		mv := do("GET", "/moved", asOf...)
		if mv.Code != 302 || mv.Header().Get("Cache-Control") != "no-store" || mv.Header().Get("Location") == "" {
			t.Errorf("redirect valid at T = %d %v", mv.Code, mv.Header())
		}
		if live := do("GET", "/moved"); live.Code != 301 {
			t.Errorf("live redirect = %d", live.Code)
		}
	})

	t.Run("side_effects", func(t *testing.T) {
		count := func(q string, args ...any) int {
			t.Helper()
			var n int
			if err := db.Pool().QueryRow(ctx, q, args...).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		do("GET", "/nope-in-the-past", asOf...)
		do("GET", "/nope-live")
		deadline := time.Now().Add(5 * time.Second)
		for count(`SELECT count(*) FROM hatamoto_404_log WHERE path='/nope-live'`) == 0 && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if count(`SELECT count(*) FROM hatamoto_404_log WHERE path='/nope-live'`) == 0 {
			t.Fatal("a live 404 was not logged: the check below proves nothing")
		}
		if n := count(`SELECT count(*) FROM hatamoto_404_log WHERE path='/nope-in-the-past'`); n != 0 {
			t.Errorf("an as-of 404 wrote %d log rows", n)
		}

		hits := func() int { return count(`SELECT hit_count FROM hatamoto_redirects WHERE source_path='/moved'`) }
		waitHits := func(want int) {
			t.Helper()
			deadline := time.Now().Add(5 * time.Second)
			for hits() < want && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
			if n := hits(); n != want {
				t.Fatalf("hit_count = %d, want %d", n, want)
			}
		}
		waitHits(1) // the live hit of the previous subtest
		do("GET", "/moved", asOf...)
		do("GET", "/moved")
		waitHits(2) // the as-of hit counted nothing

		rec := do("GET", "/search?q=zebrafoxglove", asOf...)
		expect(t, rec, 200, []string{"Zebrafoxglove Guide", "Search shows today's results"})
	})

	t.Run("Q2_before_history_starts", func(t *testing.T) {
		early := mintCookie(time.Now().Add(-1000 * time.Hour))
		rec := do("GET", "/about", early, session("owner"))
		expect(t, rec, rec.Code, []string{"History starts on", "hm-asof-bar"})
		if rec.Code != 200 && rec.Code != 404 {
			t.Errorf("status = %d", rec.Code)
		}
	})
}
