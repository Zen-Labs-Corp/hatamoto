//go:build integration

package server

import (
	"context"
	"fmt"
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

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/jsonx"
)

// The public content API's ?as_of against a migrated Postgres: the switches, the retention
// cap, which entries exist at T, and the cache validators. T is read from the database
// clock between the statements, never from the test process.
//
//	HATAMOTO_TEST_DB_URL=... go test -tags integration ./internal/server -run PublicContentAsOf
func TestPublicContentAsOf_Integration(t *testing.T) {
	dsn := scratchMigratedDB(t, budgetDBURL(t))
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("JWT_SECRET", strings.Repeat("a", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "pub-asof-it")
	t.Setenv("HATAMOTO_SITE_NAME", "Public AsOf IT")
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("MEDIA_UPLOAD_DIR", t.TempDir())
	t.Setenv("HATAMOTO_WORKER", "off")
	t.Setenv("PUBLIC_BASE_URL", "https://pub-asof-it.example.test")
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

	// State before T: a routed schema and entries in every state.
	exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('Public AsOf IT') ON CONFLICT (id) DO NOTHING`)
	schemaID := uuid.New()
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,'pol','pol','{"type":"object"}',
		'{"url_pattern":"/pol/{slug}","archive_path":"/pol"}')`, schemaID)
	entry := func(slug, name, status, attrs string) {
		t.Helper()
		exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,status,published_at,attributes)
			VALUES ($1,$2,$3,$4,$5::text,CASE WHEN $5::text = 'draft' THEN NULL ELSE now() - interval '1 hour' END,$6::jsonb)`,
			uuid.New(), schemaID, name, slug, status, attrs)
	}
	entry("pricing", "Old", "published", `{}`)
	entry("unpub", "Unpublished Later", "published", `{}`)
	entry("optout", "Opted Out", "published", `{"seo":{"include_in_llms_txt":false}}`)
	entry("noidx", "No Index", "published", `{"seo":{"robots":"noindex"}}`)
	entry("draft", "Draft Then Live", "draft", `{}`)
	entry("stays", "Stays", "published", `{}`)

	var tAt time.Time
	if err := db.Pool().QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&tAt); err != nil {
		t.Fatal(err)
	}
	asOf := url.QueryEscape(tAt.UTC().Format(time.RFC3339Nano))
	// A second time before any further write: no history change lies in (tAt, tAt2].
	time.Sleep(5 * time.Millisecond)
	var tAt2 time.Time
	if err := db.Pool().QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&tAt2); err != nil {
		t.Fatal(err)
	}

	// Changes after T.
	exec(`UPDATE hatamoto_entities SET name='New' WHERE slug='pricing'`)
	exec(`UPDATE hatamoto_entities SET status='archived' WHERE slug='unpub'`)
	exec(`UPDATE hatamoto_entities SET status='published', published_at=now() - interval '1 minute' WHERE slug='draft'`)
	entry("later", "Born After", "published", `{}`)
	var tAfter time.Time // every change after T is at or before this
	if err := db.Pool().QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&tAfter); err != nil {
		t.Fatal(err)
	}

	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { srv.stopProbes() })
	calls := 0
	do := func(path string, hdr map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		calls++ // a new client address per call keeps the rate limit out of the way
		req := httptest.NewRequest(http.MethodGet, "/api/v1/public"+path, nil)
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:5000", calls%250+1)
		if calls > 250 {
			req.RemoteAddr = fmt.Sprintf("203.0.113.%d:5000", calls%250+1)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, req)
		return rec
	}
	titles := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		var l struct {
			Data []map[string]any `json:"data"`
		}
		if err := jsonx.Unmarshal(rec.Body.Bytes(), &l); err != nil {
			t.Fatalf("decode: %v\n%s", err, rec.Body)
		}
		var out []string
		for _, it := range l.Data {
			out = append(out, it["title"].(string))
		}
		return strings.Join(out, ",")
	}
	itemTitle := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		var o struct {
			Data map[string]any `json:"data"`
		}
		if err := jsonx.Unmarshal(rec.Body.Bytes(), &o); err != nil {
			t.Fatalf("decode: %v\n%s", err, rec.Body)
		}
		s, _ := o.Data["title"].(string)
		return s
	}
	item, list := "/content/pol/pricing", "/content/pol"
	unknown := do("/content/pol/nope", nil)

	// A2: both switches off, then only the API switch on: ?as_of reads as an unknown route.
	if rec := do(item+"?as_of="+asOf, nil); rec.Code != 404 {
		t.Fatalf("api off + as_of = %d, want 404", rec.Code)
	}
	if err := srv.siteConfig.SetPublicContentAPI(ctx, true); err != nil {
		t.Fatal(err)
	}
	rec := do(item+"?as_of="+asOf, nil)
	if rec.Code != 404 || rec.Body.String() != unknown.Body.String() {
		t.Fatalf("as_of switch off = %d %q, want the unknown-route answer %q", rec.Code, rec.Body, unknown.Body)
	}
	if rec := do(item, nil); rec.Code != 200 || itemTitle(rec) != "New" {
		t.Fatalf("live = %d %q, want 200 New", rec.Code, itemTitle(rec))
	}
	if err := srv.siteConfig.SetPublicContentAPIAsOf(ctx, true); err != nil {
		t.Fatal(err)
	}
	rec = do(item+"?as_of="+asOf, nil)
	if rec.Code != 200 || itemTitle(rec) != "Old" || rec.Header().Get(publicAsOfHeader) == "" {
		t.Fatalf("as_of item = %d %q header=%q, want 200 Old with the header", rec.Code, itemTitle(rec), rec.Header().Get(publicAsOfHeader))
	}

	// A2 (perf): two times between the same two changes share one cached source; a time
	// after a later change does not.
	srcA, errA := srv.publicAsOfSource(ctx, tAt)
	srcB, errB := srv.publicAsOfSource(ctx, tAt2)
	if errA != nil || errB != nil {
		t.Fatalf("public as-of sources: %v, %v", errA, errB)
	}
	if srcA != srcB {
		t.Errorf("as_of %s and %s built two sources", tAt.Format(time.RFC3339Nano), tAt2.Format(time.RFC3339Nano))
	}
	if srcC, err := srv.publicAsOfSource(ctx, tAfter); err != nil || srcC == srcA {
		t.Errorf("as_of after a change shares the source of before it (err %v)", err)
	}
	// The header carries the requested time, never the snapped instant.
	rec2 := do(item+"?as_of="+url.QueryEscape(tAt2.UTC().Format(time.RFC3339Nano)), nil)
	shown, perr := time.Parse(time.RFC3339Nano, rec2.Header().Get(publicAsOfHeader))
	if rec2.Code != 200 || itemTitle(rec2) != "Old" || perr != nil || !shown.Truncate(time.Microsecond).Equal(tAt2.Truncate(time.Microsecond)) {
		t.Errorf("as_of tAt2 = %d %q header=%q (%v), want 200 Old at %s", rec2.Code, itemTitle(rec2), rec2.Header().Get(publicAsOfHeader), perr, tAt2.Format(time.RFC3339Nano))
	}

	// A percent-encoded parameter name is the same parameter.
	encoded := do(item+"?as%5Fof="+asOf, nil)
	if encoded.Code != 200 || itemTitle(encoded) != "Old" || encoded.Header().Get(publicAsOfHeader) == "" {
		t.Errorf("as%%5Fof item = %d %q header=%q, want 200 Old with the header", encoded.Code, itemTitle(encoded), encoded.Header().Get(publicAsOfHeader))
	}
	if got, want := titles(do(list+"?as%5Fof="+asOf, nil)), titles(do(list+"?as_of="+asOf, nil)); got != want {
		t.Errorf("as%%5Fof list = %q, as_of list = %q, want the same", got, want)
	}

	// A3: what exists at T.
	if got := titles(do(list+"?as_of="+asOf, nil)); !sameSet(got, "Old", "Stays", "Unpublished Later") {
		t.Errorf("list at T = %q, want Old, Stays, Unpublished Later", got)
	}
	if got := titles(do(list, nil)); sameSet(got, "Old") || !sameSet(got, "New", "Stays", "Draft Then Live", "Born After") {
		t.Errorf("live list = %q", got)
	}
	for _, slug := range []string{"draft", "later", "optout", "noidx"} {
		if rec := do("/content/pol/"+slug+"?as_of="+asOf, nil); rec.Code != 404 {
			t.Errorf("%s at T = %d, want 404", slug, rec.Code)
		}
	}
	if rec := do("/content/pol/unpub?as_of="+asOf, nil); rec.Code != 200 {
		t.Errorf("unpublished-after-T entry at T = %d, want 200", rec.Code)
	}

	// Cache headers match the live ones and the validator answers 304.
	live := do(list, nil)
	past := do(list+"?as_of="+asOf, nil)
	if past.Header().Get("Cache-Control") != live.Header().Get("Cache-Control") || !strings.HasPrefix(past.Header().Get("ETag"), `W/"`) {
		t.Errorf("as_of headers = %v, live = %v", past.Header(), live.Header())
	}
	if again := do(list+"?as_of="+asOf, map[string]string{"If-None-Match": past.Header().Get("ETag")}); again.Code != 304 || again.Body.Len() != 0 {
		t.Errorf("revalidate = %d body=%q, want 304", again.Code, again.Body)
	}

	// A2 410: a capped history refuses a time before the cap; kept forever, the request is
	// clamped to where history starts.
	longAgo := url.QueryEscape(time.Now().UTC().AddDate(-2, 0, 0).Format("2006-01-02"))
	one := 1
	if err := srv.siteConfig.SetHistoryRetentionYears(ctx, &one); err != nil {
		t.Fatal(err)
	}
	if rec := do(list+"?as_of="+longAgo, nil); rec.Code != 410 {
		t.Errorf("two years ago with a one-year cap = %d, want 410", rec.Code)
	}
	if err := srv.siteConfig.SetHistoryRetentionYears(ctx, nil); err != nil {
		t.Fatal(err)
	}
	rec = do("/content/page?as_of="+longAgo, nil) // the test schema did not exist at the start
	start, ok, err := history.NewStore(db).Earliest(ctx)
	if err != nil || !ok {
		t.Fatalf("earliest: %v %v", ok, err)
	}
	got, perr := time.Parse(time.RFC3339Nano, rec.Header().Get(publicAsOfHeader))
	if rec.Code != 200 || perr != nil || !got.Equal(start) {
		t.Errorf("two years ago, kept forever = %d header=%q (%v), want 200 at %s", rec.Code, rec.Header().Get(publicAsOfHeader), perr, start.Format(time.RFC3339Nano))
	}
}

// sameSet reports whether the comma-joined titles in got are exactly want, in any order.
func sameSet(got string, want ...string) bool {
	parts := strings.Split(got, ",")
	if got == "" || len(parts) != len(want) {
		return false
	}
	seen := map[string]bool{}
	for _, p := range parts {
		seen[p] = true
	}
	for _, w := range want {
		if !seen[w] {
			return false
		}
	}
	return true
}
