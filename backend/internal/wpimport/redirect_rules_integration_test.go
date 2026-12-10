//go:build integration

package wpimport

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/redirect"
)

const redirectRulesWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Rules</title><link>https://wpr.example.test</link><language>en</language>
 <wp:base_site_url>https://wpr.example.test</wp:base_site_url>
 <item><title>Old services</title><link>https://wpr.example.test/wpr-old-services/</link><wp:post_id>1</wp:post_id><wp:post_name>wpr-old-services</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
 <item><title>Services</title><link>https://wpr.example.test/wpr-services/</link><wp:post_id>2</wp:post_id><wp:post_name>wpr-services</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
 <item><title>self</title><link>https://wpr.example.test/wpr-self/</link><wp:post_id>3</wp:post_id><wp:post_name>wpr-self</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
 <item><title>inactive</title><link>https://wpr.example.test/wpr-inactive/</link><wp:post_id>4</wp:post_id><wp:post_name>wpr-inactive</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
 <item><title>fail</title><link>https://wpr.example.test/wpr-fail/</link><wp:post_id>5</wp:post_id><wp:post_name>wpr-fail</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
 <item><title>Reen</title><link>https://wpr.example.test/wpr-reen/</link><wp:post_id>6</wp:post_id><wp:post_name>wpr-reen</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
 <item><title>Mine</title><link>https://wpr.example.test/wpr-mine/</link><wp:post_id>7</wp:post_id><wp:post_name>wpr-mine</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
</channel></rss>`

// A redirect rule that shadows a page keeps the page a draft, a re-run changes
// nothing, and rules the owner wrote, edited or deleted are never touched.
func TestRedirectRules_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	d := NewDeps(db, DepsConfig{MediaDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(d.Close)
	pool := db.Pool()

	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wpr test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'wpr test'`) })
	}

	const host = "wpr.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/wpr-%'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	dump, err := ParseWXR(strings.NewReader(redirectRulesWXR), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	file := &RedirectsFile{Rules: []RedirectRule{
		{Source: "/wpr-old-services", Target: "/wpr-services", Code: 301, Enabled: true, Origin: OriginRedirection},
		{Source: "/wpr-off", Target: "/wpr-services", Code: 302, Enabled: false, Origin: OriginRedirection},
		{Source: "/wpr-mine", Target: "/wpr-services", Code: 301, Enabled: true, Origin: OriginRedirection},
		{Source: "/wpr-ext", Target: "https://other.example.org/x", Code: 301, Enabled: true, Origin: OriginRedirection},
		// Rules that never get an active row must not leave their page a draft.
		{Source: "/wpr-self", Target: "https://www.wpr.example.test/wpr-self/", Code: 301, Enabled: true, Origin: OriginRedirection},
		{Source: "/wpr-inactive", Target: "/wpr-services", Code: 301, Enabled: true, Origin: OriginRedirection},
		{Source: "/wpr-fail", Target: "/wpr-services", Code: 999, Enabled: true, Origin: OriginRedirection},
	}}

	// An owner rule that exists before the first run.
	if _, err := d.Redirects.CreateRedirect(ctx, &redirect.CreateRedirectInput{SourcePath: "/wpr-mine", TargetURL: "/wpr-elsewhere", StatusCode: 301}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Redirects.CreateRedirect(ctx, &redirect.CreateRedirectInput{SourcePath: "/wpr-inactive", TargetURL: "/wpr-elsewhere", StatusCode: 301, Inactive: true}); err != nil {
		t.Fatal(err)
	}

	// run is one import over the phases that matter, without the settings step:
	// the shared test database keeps its own title, tagline and language.
	run := func(opts Options) *Result {
		t.Helper()
		r, err := NewRunner(d, NewStore(pool, "https://"+host), dump, opts)
		if err != nil {
			t.Fatal(err)
		}
		if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
			t.Fatal(err)
		}
		r.state = &SiteState{Mode: ModeExisting}
		for _, step := range []func(context.Context) error{r.prepareSchemas, r.importTerms, r.prepareRedirectRules, r.contentStep, r.linksStep, r.importRedirects, r.importRedirectRules} {
			if err := step(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if r.res.Failed != 0 || len(r.res.Errors) > 0 {
			t.Fatalf("failed=%d errors=%+v", r.res.Failed, r.res.Errors)
		}
		return r.res
	}
	count := func() int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_redirects WHERE source_path LIKE '/wpr-%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	status := func(wpID string) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, `SELECT status FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%' AND metadata->'wordpress'->>'id' = $1`, wpID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	rowOf := func(src string) *redirect.Redirect {
		t.Helper()
		var rd *redirect.Redirect
		list, _, err := d.Redirects.ListRedirects(ctx, redirect.RedirectListParams{Search: src, PerPage: 50})
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range list {
			if x.SourcePath == src {
				rd = x
			}
		}
		return rd
	}
	rules := func(res *Result) *RedirectRulesResult {
		t.Helper()
		if res.RedirectRules == nil {
			t.Fatal("no redirect rules result")
		}
		return res.RedirectRules
	}
	skipReasons := func(rr *RedirectRulesResult) map[string]int {
		m := map[string]int{}
		for _, s := range rr.Skipped {
			m[s.Reason]++
		}
		return m
	}

	// Run 1: two rules written, the owner's kept, the shadowed page held back.
	res1 := run(Options{RedirectsFile: file})
	rr := rules(res1)
	if rr.Added != 3 || rr.Unchanged != 0 || len(rr.External) != 1 || rr.External[0].Source != "/wpr-ext" || skipReasons(rr)[KeptOwner] != 1 || skipReasons(rr)[SkipPagePublished] != 1 {
		t.Fatalf("run 1: %+v", rr)
	}
	for _, id := range []string{"3", "4", "5"} {
		if got := status(id); got != "published" {
			t.Errorf("page %s has no active redirect at its path, status %q, want published", id, got)
		}
	}
	var warned bool
	for _, w := range res1.Warnings {
		warned = warned || strings.Contains(w, "/wpr-fail")
	}
	if !warned {
		t.Errorf("no warning for the page released at /wpr-fail: %v", res1.Warnings)
	}
	var tagged int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_redirects WHERE source_path IN ('/wpr-old-services','/wpr-off') AND source_tag = 'wp-import'`).Scan(&tagged)
	if tagged != 2 {
		t.Errorf("%d rows tagged wp-import, want 2", tagged)
	}
	if rd := rowOf("/wpr-off"); rd == nil || rd.IsActive || rd.StatusCode != 302 {
		t.Errorf("/wpr-off = %+v, want inactive 302", rd)
	}
	if rd := rowOf("/wpr-mine"); rd == nil || rd.TargetURL != "/wpr-elsewhere" {
		t.Errorf("owner rule changed: %+v", rd)
	}
	if got := status("1"); got != "draft" {
		t.Errorf("shadowed page status %q, want draft", got)
	}
	// An active owner rule answers at its path, so the page behind it stays a draft.
	if got := status("7"); got != "draft" {
		t.Errorf("page behind an active owner rule %q, want draft", got)
	}
	if got := status("2"); got != "published" {
		t.Errorf("other page status %q, want published", got)
	}
	// Both the imported rule's page and the page behind the owner's rule are listed.
	if len(rr.KeptDrafts) != 2 || rr.KeptDrafts[0].Path != "/wpr-mine" || rr.KeptDrafts[1].Path != "/wpr-old-services" || rr.KeptDrafts[1].Target != "/wpr-services" || rr.KeptDrafts[1].EntityID.String() == "" {
		t.Errorf("kept drafts %+v", rr.KeptDrafts)
	}
	rd := rowOf("/wpr-old-services")
	if rd == nil || rd.TargetURL != "/wpr-services" || rd.StatusCode != 301 || !rd.IsActive {
		t.Fatalf("/wpr-old-services = %+v", rd)
	}
	if hit := d.Redirects.Peek(ctx, "/wpr-old-services"); hit == nil || hit.TargetURL != "/wpr-services" || hit.StatusCode != 301 {
		t.Errorf("lookup of the old path = %+v", hit)
	}
	rows := count()

	// Run 2: nothing to do, and the page stays a draft.
	rr = rules(run(Options{RedirectsFile: file}))
	if rr.Added != 0 || rr.Updated != 0 || rr.Unchanged != 3 || count() != rows {
		t.Fatalf("run 2: %+v rows %d, want %d", rr, count(), rows)
	}
	if got := status("1"); got != "draft" {
		t.Errorf("page status after re-run %q, want draft", got)
	}

	// Run 3: the owner edits one rule and deletes another; neither comes back.
	off, old := rowOf("/wpr-off"), rowOf("/wpr-old-services")
	edited := "/wpr-edited"
	if _, err := d.Redirects.UpdateRedirect(ctx, off.ID, &redirect.UpdateRedirectInput{TargetURL: &edited}); err != nil {
		t.Fatal(err)
	}
	if err := d.Redirects.DeleteRedirect(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	rr = rules(run(Options{RedirectsFile: file}))
	reasons := skipReasons(rr)
	if rr.Added != 0 || rr.Updated != 0 || reasons[KeptEdited] != 1 || reasons[KeptDeleted] != 1 {
		t.Fatalf("run 3: %+v", rr)
	}
	if rd := rowOf("/wpr-off"); rd == nil || rd.TargetURL != edited {
		t.Errorf("edited rule overwritten: %+v", rd)
	}
	if rowOf("/wpr-old-services") != nil {
		t.Error("deleted rule was recreated")
	}
	// The deleted rule no longer holds the page, so the page goes live again.
	if got := status("1"); got != "published" {
		t.Errorf("page status after the rule was deleted %q, want published", got)
	}

	// Run 4: a resume without the file keeps holding for an active import row.
	if _, err := d.Redirects.CreateRedirect(ctx, &redirect.CreateRedirectInput{SourcePath: "/wpr-old-services", TargetURL: "/wpr-services", StatusCode: 301, SourceTag: redirect.ImportTag}); err != nil {
		t.Fatal(err)
	}
	var heldID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM hatamoto_redirects WHERE source_path = '/wpr-old-services'`).Scan(&heldID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_import_map (source, kind, source_id, target_id, hash) VALUES ($1, $2, '/wpr-old-services', $3::uuid, 'x')
		ON CONFLICT (source, kind, source_id) DO UPDATE SET target_id = EXCLUDED.target_id`, NewStore(pool, "https://"+host).Ref(), KindRedirectRule, heldID); err != nil {
		t.Fatal(err)
	}
	run(Options{})
	if got := status("1"); got != "draft" {
		t.Errorf("page status on a run without the file %q, want draft", got)
	}

	// Run 5: a rule imported switched off and enabled later takes its path
	// over, so the page there is held in the same run, not published behind it.
	reen := func(enabled bool) *RedirectsFile {
		return &RedirectsFile{Rules: []RedirectRule{{Source: "/wpr-reen", Target: "/wpr-services", Code: 301, Enabled: enabled, Origin: OriginRedirection}}}
	}
	run(Options{RedirectsFile: reen(false)})
	if got := status("6"); got != "published" {
		t.Errorf("page behind a switched-off rule %q, want published", got)
	}
	run(Options{RedirectsFile: reen(true)})
	if rd := rowOf("/wpr-reen"); rd == nil || !rd.IsActive {
		t.Fatalf("/wpr-reen = %+v, want active", rd)
	}
	if got := status("6"); got != "draft" {
		t.Errorf("page behind a re-enabled rule %q, want draft", got)
	}

	// Run 6: the owner moves the imported row to another source. It is theirs
	// now: not overwritten, not recreated, and the page at the old path is not held.
	moved := "/wpr-reen2"
	if _, err := d.Redirects.UpdateRedirect(ctx, rowOf("/wpr-reen").ID, &redirect.UpdateRedirectInput{SourcePath: &moved}); err != nil {
		t.Fatal(err)
	}
	other := reen(true)
	other.Rules[0].Target = "/wpr-other"
	rr = rules(run(Options{RedirectsFile: other}))
	if skipReasons(rr)[KeptEdited] != 1 || rr.Added+rr.Updated != 0 {
		t.Errorf("run 6: %+v", rr)
	}
	if rd := rowOf("/wpr-reen2"); rd == nil || rd.TargetURL != "/wpr-services" {
		t.Errorf("moved row overwritten: %+v", rd)
	}
	if rowOf("/wpr-reen") != nil {
		t.Error("a rule was recreated at the old source")
	}
	if got := status("6"); got != "published" {
		t.Errorf("page at the path the owner moved the rule away from %q, want published", got)
	}
}

// A file past the cap writes the first MaxRedirectRules rules and reports the
// rest as over the limit.
func TestRedirectRulesCap_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	d := NewDeps(db, DepsConfig{MediaDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(d.Close)
	pool := db.Pool()

	const host = "wpr.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/wpr-%'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	var csv strings.Builder
	csv.WriteString("source,target\n")
	for i := 0; i < MaxRedirectRules+1; i++ {
		fmt.Fprintf(&csv, "/wpr-cap-%d,/wpr-services\n", i)
	}
	file, err := ParseRedirectsFile(strings.NewReader(csv.String()))
	if err != nil {
		t.Fatal(err)
	}
	dump, err := ParseWXR(strings.NewReader(redirectRulesWXR), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := NewRunner(d, NewStore(pool, "https://"+host), dump, Options{RedirectsFile: file})
	if err != nil {
		t.Fatal(err)
	}
	if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
		t.Fatal(err)
	}
	r.state = &SiteState{Mode: ModeExisting}
	for _, step := range []func(context.Context) error{r.prepareRedirectRules, r.importRedirectRules} {
		if err := step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rr := r.res.RedirectRules
	if rr == nil || rr.Added != MaxRedirectRules || rr.OverLimit != 1 {
		t.Fatalf("result %+v, want Added %d and OverLimit 1", rr, MaxRedirectRules)
	}
}
