//go:build integration

package app

import (
	"bytes"
	"encoding/json/jsontext"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/server"
	"hatamoto.dev/core/internal/wpimport"
)

// The two ways the importer treats its target (no WordPress needed):
//   - an empty site (first-boot or starter content only): the WordPress
//     permalinks, settings and home page are applied;
//   - a site with content: no URL pattern, setting or home page is changed,
//     the imported item gives way on a slug clash, and a live page always wins.

const modesSite = "https://old.example.test"

func modesDump() *wpimport.Dump {
	d0 := time.Date(2024, 5, 10, 9, 0, 0, 0, time.UTC)
	item := func(id, typ, slug, title, link string) wpimport.Item {
		return wpimport.Item{ID: id, Type: typ, Status: "publish", Slug: slug, Title: title, Content: "<p>" + title + " from WordPress</p>", Link: link, Date: d0, Modified: d0}
	}
	return &wpimport.Dump{
		Site: wpimport.Site{URL: modesSite, Title: "Old WP Site", Tagline: "WP tagline", Timezone: "Europe/Berlin", Language: "de-DE", Permalink: "/%year%/%monthnum%/%postname%/"},
		Items: []wpimport.Item{
			item("10", "post", "hello", "Hello", modesSite+"/2024/05/hello/"),
			item("11", "post", "other", "Other", modesSite+"/2024/05/other/"),
			item("20", "page", "about", "About WP", modesSite+"/about/"),
			item("21", "page", "team", "Team", modesSite+"/team/"),
		},
		OldURLs: []string{modesSite + "/2024/05/hello/", modesSite + "/about/", modesSite + "/team/"},
	}
}

func (r *wpRig) publish(schema, slug, name string, attrs map[string]any) {
	r.t.Helper()
	sc, err := r.deps.Entities.GetSchemaBySlug(r.ctx, schema)
	if err != nil {
		r.t.Fatal(err)
	}
	raw, _ := jsonx.Marshal(attrs)
	e, err := r.deps.Entities.CreateEntity(r.ctx, nil, &entity.CreateEntityInput{SchemaID: sc.ID, Name: name, Slug: slug, Attributes: raw})
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.deps.Entities.UpdateEntityStatus(r.ctx, e.ID, nil, entity.StatusPublished); err != nil {
		r.t.Fatal(err)
	}
}

func (r *wpRig) status(path string) (int, string) {
	r.t.Helper()
	h := server.New(r.cfg, r.db, quietLogger()).Handler()
	code, loc, _ := wpimport.HandlerProber{Handler: h, Host: "new-site.example.test"}.Probe(r.ctx, path)
	return code, loc
}

func (r *wpRig) setting(q string) string { return r.str(q) }

func TestWordPressImportEmptySite_Integration(t *testing.T) {
	r := newWPRig(t, modesSite)
	// The setup wizard's starter content does not make the site "non-empty".
	r.publish("page", "about", "About", map[string]any{"starter": true, "content": "<p>Example About page</p>"})
	// Nor does a public person (the owner with an author page): people are not content.
	if sc, err := r.deps.Entities.GetSchemaBySlug(r.ctx, "person"); err != nil {
		t.Fatal(err)
	} else if e, err := r.deps.Entities.CreateEntity(r.ctx, nil, &entity.CreateEntityInput{SchemaID: sc.ID, Name: "Site Owner", Slug: "site-owner",
		Attributes: jsontext.Value(`{"public": true, "photo": "/media/owner.jpg"}`)}); err != nil {
		t.Fatal(err)
	} else if e.Status != entity.StatusPublished {
		t.Fatalf("a public person is %s, want published", e.Status)
	}
	st, err := wpimport.InspectSite(r.ctx, r.db.Pool(), wpimport.KeyPrefix(modesSite))
	if err != nil || st.Mode != wpimport.ModeEmpty || st.Starter != 2 || st.Existing != 0 {
		t.Fatalf("state = %+v, %v (want empty: first-boot home + starter About)", st, err)
	}

	res := r.run(modesDump(), true)
	if res.SiteMode != wpimport.ModeEmpty || res.Report.SiteMode != wpimport.ModeEmpty {
		t.Fatalf("mode = %q / %q", res.SiteMode, res.Report.SiteMode)
	}
	if res.Failed != 0 || len(res.Errors) != 0 {
		t.Fatalf("errors: %+v", res.Errors)
	}
	if got := r.setting(`SELECT settings->>'url_pattern' FROM hatamoto_entity_schemas WHERE slug='post'`); got != "/{year}/{month}/{slug}" {
		t.Errorf("post pattern = %q, want the WordPress permalinks", got)
	}
	if got := r.setting(`SELECT settings->>'url_pattern' FROM hatamoto_entity_schemas WHERE slug='page'`); got != "/{path}" {
		t.Errorf("page pattern = %q", got)
	}
	if got := r.setting(`SELECT company_name FROM hatamoto_site_config`); got != "Old WP Site" {
		t.Errorf("site title = %q, want the WordPress one", got)
	}
	// The WordPress permalinks end in /, so the import turned the trailing slash on.
	if code, loc := r.status("/2024/05/hello/"); code != 200 {
		t.Errorf("/2024/05/hello/ = %d %s", code, loc)
	}
	if code, loc := r.status("/2024/05/hello"); code != 301 || loc != "/2024/05/hello/" {
		t.Errorf("/2024/05/hello = %d %s, want 301 to the slash form", code, loc)
	}
	// The imported About gives way to the starter About, which stays live.
	if got := r.setting(`SELECT slug FROM hatamoto_entities WHERE metadata->>'import_key' = 'wp:old.example.test:20'`); got != "about-2" {
		t.Errorf("imported about slug = %q, want about-2", got)
	}
	if code, loc := r.status("/about/"); code != 200 {
		t.Errorf("/about/ = %d %s: the live page must stay", code, loc)
	}
	if len(res.URLConflicts) != 1 || res.URLConflicts[0].URL != "/about" || res.URLConflicts[0].Target != "/about-2" {
		t.Errorf("conflicts = %+v", res.URLConflicts)
	}
	if res.Audit == nil || len(res.Audit.Failures) != 0 || len(res.Audit.Unresolved) != 1 {
		t.Errorf("audit = %+v: want the clash listed as unresolved, nothing failed", res.Audit)
	}
}

func TestWordPressImportSiteWithContent_Integration(t *testing.T) {
	r := newWPRig(t, modesSite)
	r.publish("page", "about", "About us", map[string]any{"content": "<p>Our own About page</p>"})
	r.publish("post", "my-post", "My post", map[string]any{"content": "<p>Written here</p>"})
	if _, err := r.db.Pool().Exec(r.ctx, `UPDATE hatamoto_site_config SET company_name='Mine', tagline='Our tagline', timezone='UTC'`); err != nil {
		t.Fatal(err)
	}
	// A redirect the owner made for one of the old URLs.
	if _, err := r.deps.Redirects.CreateRedirect(r.ctx, &redirect.CreateRedirectInput{SourcePath: "/2024/05/other", TargetURL: "/somewhere-else", StatusCode: 301}); err != nil {
		t.Fatal(err)
	}
	patternsBefore := r.str(`SELECT string_agg(slug || '=' || settings::text, ';' ORDER BY slug) FROM hatamoto_entity_schemas WHERE NOT (is_builtin AND slug IN ('block','theme_part'))`)
	homeBefore := r.str(`SELECT COALESCE(homepage_entity_id::text,'') FROM hatamoto_site_config`)

	st, err := wpimport.InspectSite(r.ctx, r.db.Pool(), wpimport.KeyPrefix(modesSite))
	if err != nil || st.Mode != wpimport.ModeExisting || st.Existing != 2 {
		t.Fatalf("state = %+v, %v", st, err)
	}
	rep := wpimport.Scan(modesDump(), modesSite)
	rep.ApplySiteState(st)
	if !strings.Contains(rep.Summary(), "already has 2 published items") {
		t.Errorf("scan summary does not show the mode:\n%s", rep.Summary())
	}

	dump := modesDump()
	res := r.run(dump, true)
	if res.SiteMode != wpimport.ModeExisting || res.Failed != 0 || len(res.Errors) != 0 {
		t.Fatalf("mode=%q failed=%d errors=%+v", res.SiteMode, res.Failed, res.Errors)
	}
	// Nothing site-wide changed. The built-in reuse schemas (block, theme_part) may be
	// ensured at boot by the import run and are not site settings.
	if got := r.str(`SELECT string_agg(slug || '=' || settings::text, ';' ORDER BY slug) FROM hatamoto_entity_schemas WHERE NOT (is_builtin AND slug IN ('block','theme_part'))`); got != patternsBefore {
		t.Errorf("schema settings changed:\n before %s\n after  %s", patternsBefore, got)
	}
	if got := r.str(`SELECT company_name || '|' || tagline || '|' || timezone FROM hatamoto_site_config`); got != "Mine|Our tagline|UTC" {
		t.Errorf("site settings = %q", got)
	}
	if got := r.str(`SELECT COALESCE(homepage_entity_id::text,'') FROM hatamoto_site_config`); got != homeBefore {
		t.Errorf("home page changed")
	}
	warnings := strings.Join(res.Warnings, "\n")
	for _, want := range []string{"site settings kept: site title is \"Mine\" here, \"Old WP Site\" in WordPress", "URL patterns were not changed"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("warnings lack %q:\n%s", want, warnings)
		}
	}
	// Imported posts take the existing pattern; old URLs redirect there.
	if code, _ := r.status("/blog/hello"); code != 200 {
		t.Errorf("/blog/hello = %d", code)
	}
	if code, loc := r.status("/2024/05/hello"); code != 301 || !strings.HasSuffix(loc, "/blog/hello") {
		t.Errorf("/2024/05/hello = %d %s", code, loc)
	}
	if code, _ := r.status("/team"); code != 200 {
		t.Errorf("/team = %d", code)
	}
	// about/about: the imported page is renamed, the live page keeps /about, nothing redirects it.
	if got := r.str(`SELECT slug FROM hatamoto_entities WHERE metadata->>'import_key' = 'wp:old.example.test:20'`); got != "about-2" {
		t.Errorf("imported about slug = %q", got)
	}
	if code, loc := r.status("/about"); code != 200 {
		t.Errorf("/about = %d %s", code, loc)
	}
	if got := r.str(`SELECT name FROM hatamoto_entities WHERE slug='about'`); got != "About us" {
		t.Errorf("the live about page was changed: %q", got)
	}
	if n := r.str(`SELECT count(*)::text FROM hatamoto_redirects WHERE source_path='/about'`); n != "0" {
		t.Errorf("a redirect shadows the live /about page")
	}
	// The owner's own redirect was not overwritten.
	if got := r.str(`SELECT target_url FROM hatamoto_redirects WHERE source_path='/2024/05/other'`); got != "/somewhere-else" {
		t.Errorf("owner redirect target = %q", got)
	}
	urls := map[string]bool{}
	for _, c := range res.URLConflicts {
		urls[c.URL] = true
	}
	if len(res.URLConflicts) != 2 || !urls["/about"] || !urls["/2024/05/other"] {
		t.Errorf("conflicts = %+v, want /about and /2024/05/other", res.URLConflicts)
	}
	if res.Audit == nil || len(res.Audit.Unresolved) != 2 {
		t.Errorf("audit = %+v", res.Audit)
	}

	// Re-run: nothing new, nothing reported as an owner edit.
	before := countRows(t, r.ctx, r.db)
	again := r.run(dump, false)
	after := countRows(t, r.ctx, r.db)
	before.Versions, after.Versions = 0, 0
	if again.Created != 0 || before != after || len(again.OverwrittenEdits) != 0 {
		t.Errorf("re-run created=%d edits=%v\n before %+v\n after  %+v", again.Created, again.OverwrittenEdits, before, after)
	}

	// An edit made in Hatamoto is listed when a re-run overwrites it, and kept with KeepEdited.
	edit := func() {
		if _, err := r.db.Pool().Exec(r.ctx, `UPDATE hatamoto_entities SET name='Hello (edited here)', updated_at = now() WHERE metadata->>'import_key' = 'wp:old.example.test:10'`); err != nil {
			t.Fatal(err)
		}
	}
	edit()
	r.keepEdited = true
	kept := r.run(dump, false)
	if len(kept.KeptEdits) != 1 || len(kept.OverwrittenEdits) != 0 {
		t.Fatalf("kept=%v overwritten=%v", kept.KeptEdits, kept.OverwrittenEdits)
	}
	if got := r.str(`SELECT name FROM hatamoto_entities WHERE metadata->>'import_key' = 'wp:old.example.test:10'`); got != "Hello (edited here)" {
		t.Errorf("KeepEdited overwrote the edit: %q", got)
	}
	r.keepEdited = false
	over := r.run(dump, false)
	if len(over.OverwrittenEdits) != 1 || !strings.Contains(over.OverwrittenEdits[0], "Hello") {
		t.Fatalf("overwritten = %v", over.OverwrittenEdits)
	}
	if got := r.str(`SELECT name FROM hatamoto_entities WHERE metadata->>'import_key' = 'wp:old.example.test:10'`); got != "Hello" {
		t.Errorf("edit not overwritten: %q", got)
	}
	if more := r.run(dump, false); len(more.OverwrittenEdits) != 0 {
		t.Errorf("a clean re-run reports edits: %v", more.OverwrittenEdits)
	}

	// Stale redirect: once the old URL is the live one (the site now serves it),
	// the redirect of the earlier run must go.
	if n := r.str(`SELECT count(*)::text FROM hatamoto_redirects WHERE source_path='/2024/05/hello'`); n != "1" {
		t.Fatalf("redirect missing before the re-sync: %s", n)
	}
	dump.Items[0].Link = modesSite + "/blog/hello/"
	final := r.run(dump, false)
	if final.RedirectsRemoved != 1 {
		t.Errorf("redirects removed = %d", final.RedirectsRemoved)
	}
	if n := r.str(`SELECT count(*)::text FROM hatamoto_redirects WHERE source_path='/2024/05/hello'`); n != "0" {
		t.Errorf("stale redirect left")
	}
	if code, _ := r.status("/blog/hello"); code != http.StatusOK {
		t.Errorf("/blog/hello = %d", code)
	}
}

func TestWordPressResumeOfAnotherSourceFails_Integration(t *testing.T) {
	r := newWPRig(t, modesSite)
	first := r.run(modesDump(), false)
	other := modesDump()
	other.Site.URL = "https://other.example.test"
	st := wpimport.NewStore(r.db.Pool(), other.Site.URL)
	runner, err := wpimport.NewRunner(r.deps, st, other, wpimport.Options{AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := runner.Run(r.ctx, first.RunID); err == nil || res != nil {
		t.Fatalf("resume across sources: res=%v err=%v", res, err)
	}
}

// runSEO runs an import that carries an SEO settings file and skips the live read.
func (r *wpRig) runSEO(dump *wpimport.Dump, file *wpimport.SEOFile) *wpimport.Result {
	r.t.Helper()
	st := wpimport.NewStore(r.db.Pool(), strings.TrimRight(dump.Site.URL, "/"))
	runner, err := wpimport.NewRunner(r.deps, st, dump, wpimport.Options{AllowPrivate: true, NoSEOLive: true, SEOFile: file})
	if err != nil {
		r.t.Fatal(err)
	}
	res, err := runner.Run(r.ctx, uuid.Nil)
	if err != nil {
		r.t.Fatalf("run: %v", err)
	}
	return res
}

func seoTestFile(t *testing.T) *wpimport.SEOFile {
	t.Helper()
	f, err := wpimport.ParseSEOFile(strings.NewReader(`{"modules":[],"settings":{"general":{"google_verify":"abc123"},"titles":{
		"title_separator":"–","pt_post_title":"%title% %sep% %sitename%","tax_category_custom_robots":"on","tax_category_robots":["noindex"],"twitter_author_names":"exampleuser"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestWordPressImportSEOEmptySite_Integration(t *testing.T) {
	r := newWPRig(t, modesSite)
	res := r.runSEO(modesDump(), seoTestFile(t))
	if res.Failed != 0 || len(res.Errors) != 0 {
		t.Fatalf("errors: %+v", res.Errors)
	}
	if res.SEO == nil || res.SEO.Plugin != "rankmath" || len(res.SEO.Applied) == 0 || len(res.SEO.Would) != 0 {
		t.Fatalf("seo = %+v", res.SEO)
	}
	got := r.str(`SELECT settings->>'separator' || '|' || (settings->'social'->>'twitter_site') || '|' || (settings->'verification'->>'google') || '|' || (settings->'index'->'noindex_taxonomy'->>'category') FROM hatamoto_seo_settings`)
	if got != "–|@exampleuser|abc123|true" {
		t.Errorf("stored settings = %q", got)
	}
	// The per-type template needs the schemas phase to have run first.
	if title := r.str(`SELECT COALESCE(settings->'types'->'post'->>'title', '') FROM hatamoto_seo_settings`); title == "" {
		t.Errorf("types.post.title not imported (seo phase ran before schemas?)")
	}
	// Re-running keeps the same settings.
	again := r.runSEO(modesDump(), seoTestFile(t))
	if again.SEO == nil || len(again.SEO.Applied) != len(res.SEO.Applied) {
		t.Errorf("re-run seo = %+v", again.SEO)
	}
}

func TestWordPressImportSEOSiteWithContentWritesNothing_Integration(t *testing.T) {
	r := newWPRig(t, modesSite)
	r.publish("page", "about", "About us", map[string]any{"content": "<p>Our own About page</p>"})
	r.publish("post", "my-post", "My post", map[string]any{"content": "<p>Written here</p>"})
	if _, err := r.db.Pool().Exec(r.ctx, `INSERT INTO hatamoto_seo_settings (id, settings) VALUES (TRUE, '{"separator":"-","verification":{"google":"mine"}}') ON CONFLICT (id) DO UPDATE SET settings = EXCLUDED.settings`); err != nil {
		t.Fatal(err)
	}
	before := r.str(`SELECT settings::text FROM hatamoto_seo_settings`)
	res := r.runSEO(modesDump(), seoTestFile(t))
	if res.SiteMode != wpimport.ModeExisting || res.Failed != 0 {
		t.Fatalf("mode=%q failed=%d", res.SiteMode, res.Failed)
	}
	if after := r.str(`SELECT settings::text FROM hatamoto_seo_settings`); after != before {
		t.Errorf("SEO settings changed:\n before %s\n after  %s", before, after)
	}
	if res.SEO == nil || len(res.SEO.Applied) != 0 || len(res.SEO.Would) == 0 {
		t.Fatalf("seo = %+v", res.SEO)
	}
	for _, row := range res.SEO.Would {
		if row.Key == "verification.google" && (row.Current != "mine" || row.Value != "abc123") {
			t.Errorf("google row = %+v", row)
		}
	}
}

// printImportResult shows the SEO rows of a site with content, so the CLI user sees
// what would change although nothing was written.
func TestWordPressImportSEOCLIText_Integration(t *testing.T) {
	r := newWPRig(t, modesSite)
	r.publish("post", "my-post", "My post", map[string]any{"content": "<p>Written here</p>"})
	res := r.runSEO(modesDump(), seoTestFile(t))
	var out bytes.Buffer
	printImportResult(&out, res, time.Second, false)
	text := out.String()
	for _, want := range []string{"SEO settings: applied 0, would change ", "would change: Google verification: \"\" -> \"abc123\""} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}
}

// A second run of the same source is a re-sync, and the report says so in
// words an owner reads: the scan names the earlier import instead of "the
// target site is empty", the line about edited items names the wizard's
// switch instead of JSON keys, and a wp-content address left in the text comes
// with the title of its page, not only an id.
func TestWordPressResyncSaysWhatItIs_Integration(t *testing.T) {
	r := newWPRig(t, modesSite)
	dump := modesDump()
	const chart = modesSite + "/wp-content/uploads/2026/12/downpipe-chart.pdf"
	dump.Items[3].Content = "<p>Our printed size chart is at " + chart + " if you want a copy.</p>"
	dump.Items[3].Excerpt = "Our printed size chart is at " + chart + " if you want a copy." // a public read's teaser repeats it

	first := r.run(dump, false)
	if first.Report.ImportedItems != 0 || strings.Contains(first.Report.ModeNote, "earlier imports") {
		t.Errorf("first run: %d imported before, note %q", first.Report.ImportedItems, first.Report.ModeNote)
	}
	if len(first.WPContentLeftIn) != 1 || first.WPContentLeftIn[0].Title != "Team" || first.WPContentLeftIn[0].URL != chart ||
		first.WPContentLeftIn[0].EntityID == uuid.Nil {
		t.Errorf("wp-content left with titles = %+v, want the Team page and the chart", first.WPContentLeftIn)
	}
	if len(first.WPContentLeft) != 1 || !strings.HasSuffix(first.WPContentLeft[0], ": "+chart) {
		t.Errorf("wp-content left = %q, want the id line kept for the command's JSON", first.WPContentLeft)
	}

	// The owner edits the Hello post here.
	id := uuid.MustParse(r.str(`SELECT id::text FROM hatamoto_entities WHERE metadata->>'import_key' = 'wp:old.example.test:10'`))
	name := "Hello, edited here"
	if _, err := r.deps.Entities.UpdateEntity(r.ctx, id, nil, &entity.UpdateEntityInput{Name: &name}); err != nil {
		t.Fatal(err)
	}
	second := r.run(dump, false)
	if second.SiteMode != wpimport.ModeEmpty || second.Report.ImportedItems != 4 ||
		!strings.Contains(second.Report.ModeNote, "holds only what earlier imports of this WordPress site brought in (4 items)") {
		t.Errorf("re-sync: mode %q, %d imported before, note %q", second.SiteMode, second.Report.ImportedItems, second.Report.ModeNote)
	}
	var edits string
	for _, w := range second.Warnings {
		if strings.Contains(w, "since the last import") {
			edits = w
		}
	}
	if edits == "" || strings.Contains(edits, "overwritten_edits") || !strings.Contains(edits, "1 item you edited here since the last import was overwritten") ||
		!strings.Contains(edits, "Keep my edits on re-import") {
		t.Errorf("edits line %q, want one in the owner's words that names the wizard switch", edits)
	}
}

// What was deleted in WordPress between two imports stays, and the report says so.
func TestWordPressImportNamesItemsGoneAtSource_Integration(t *testing.T) {
	r := newWPRig(t, modesSite)
	if res := r.run(modesDump(), false); len(res.GoneAtSource) != 0 {
		t.Fatalf("first import: %q", res.GoneAtSource)
	}
	d := modesDump()
	d.Items = append(d.Items[:1:1], d.Items[2:]...) // the post "Other" is gone
	d.Items[2].Status = "trash"                     // the page "Team" is in the bin
	res := r.run(d, false)
	if want := []string{`post "Other" (11)`, `page "Team" (21)`}; !slices.Equal(res.GoneAtSource, want) {
		t.Errorf("gone = %q, want %q", res.GoneAtSource, want)
	}
	if got := r.str(`SELECT status FROM hatamoto_entities WHERE slug='other'`); got != "published" {
		t.Errorf("other is %s: the import must not touch it", got)
	}
	d.Items = d.Items[:1] // an export of posts only says nothing about pages
	if res = r.run(d, false); !slices.Equal(res.GoneAtSource, []string{`post "Other" (11)`}) {
		t.Errorf("posts only: gone = %q", res.GoneAtSource)
	}
}

// A site moved with one export file for the pages and one for the posts ends up
// with the settings of both, whichever comes first, and what the owner changed
// in between stays.
func TestWordPressImportSplitExports_Integration(t *testing.T) {
	part := func(typ string) *wpimport.Dump {
		d := modesDump()
		d.Items = slices.DeleteFunc(d.Items, func(it wpimport.Item) bool { return it.Type != typ })
		d.OldURLs = nil
		if typ == "page" {
			d.Site.Permalink, d.Site.ShowOnFront, d.Site.FrontPageID = "", "page", 21
		}
		return d
	}
	const pattern = `SELECT coalesce(settings->>'url_pattern', '') FROM hatamoto_entity_schemas WHERE slug='post'`
	const home = `SELECT coalesce((SELECT e.name FROM hatamoto_entities e WHERE e.id = c.homepage_entity_id), '') FROM hatamoto_site_config c`
	for _, order := range [][2]string{{"page", "post"}, {"post", "page"}} {
		r := newWPRig(t, modesSite)
		r.run(part(order[0]), false)
		res := r.run(part(order[1]), false)
		if got := r.str(pattern); got != "/{year}/{month}/{slug}" {
			t.Errorf("%v: post pattern %q, want the WordPress one; kept %+v", order, got, res.KeptSettings)
		}
		if got := r.str(home); got != "Team" {
			t.Errorf("%v: home page %q, want Team; kept %+v", order, got, res.KeptSettings)
		}
	}
	r := newWPRig(t, modesSite)
	r.run(part("page"), false)
	if _, err := r.db.Pool().Exec(r.ctx, `UPDATE hatamoto_entity_schemas SET settings = settings || '{"url_pattern":"/stories/{slug}"}' WHERE slug='post'`); err != nil {
		t.Fatal(err)
	}
	r.deps.Entities.URLRegistry().Invalidate()
	if res := r.run(part("post"), false); r.str(pattern) != "/stories/{slug}" || len(res.KeptSettings) == 0 {
		t.Errorf("the owner's pattern became %q, kept %+v", r.str(pattern), res.KeptSettings)
	}
}
