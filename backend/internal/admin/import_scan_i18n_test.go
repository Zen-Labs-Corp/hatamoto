package admin

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/wpimport"
)

// scanRun adds a scanned run whose report is the fixture report changed by edit.
func scanRun(f *fakeImport, ids map[string]uuid.UUID, n byte, edit func(*wpimport.Report)) uuid.UUID {
	return addRun(f, f.runs[ids["scanned"]], n, func(r *importjob.Run) {
		rep := *r.Report
		edit(&rep)
		r.Report = &rep
	})
}

func lowNotes(n int) []wpimport.ItemNote {
	notes := make([]wpimport.ItemNote, n)
	for i := range notes {
		notes[i] = wpimport.ItemNote{ID: fmt.Sprint(i), Type: "page", Title: fmt.Sprint("Page ", i), Reason: "layout is not kept"}
	}
	return notes
}

func TestImportScanFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	sep := i18n.A("sep", ">")

	g, f, ids := pseudoImportRig(t)
	next := byte(0x30)
	get := func(edit func(*wpimport.Report)) string {
		next++
		id := scanRun(f, ids, next, edit)
		return g.do("GET", importSourcePath+"/"+id.String(), "owner-token", nil, nil).Body.String()
	}
	// row asserts a dt (already escaped) followed by its dd, value as printed.
	row := func(t *testing.T, body, dt, value string) {
		t.Helper()
		if !strings.Contains(body, "<dt>"+dt+"</dt><dd>"+value+"</dd>") {
			t.Errorf("missing row %q with value %q", dt, value)
		}
	}
	dd := func(t *testing.T, body, label, value string) {
		t.Helper()
		row(t, body, escaped(label), value)
	}

	body := g.do("GET", importSourcePath+"/"+ids["scanned"].String(), "owner-token", nil, nil).Body.String()
	atEsc(t, body, "<title>", "Scan report", " · Hatamoto</title>")
	atEsc(t, body, "<h1>", "Scan report", "</h1>")
	atEsc(t, body, `<p class="hm-muted">`, "What the old site at {url} holds and what will not survive the move.", "</p>", i18n.A("url", "https://old.example.com"))
	atEsc(t, body, `<ol class="hm-steps" aria-label="`, "Import progress", `"`)
	for _, step := range []string{"Source", "Options", "Run", "Report", "Pick your look"} {
		atEsc(t, body, `<span class="hm-steps__label">`, step, "")
	}
	atEsc(t, body, `aria-current="step"><span class="hm-steps__num" aria-hidden="true">2</span><span class="hm-steps__label">`, "Scan report", "</span>")
	atEsc(t, body, `<span>`, "Use another source", "</span>")
	atEsc(t, body, `<span>`, "Choose what to import", "</span>")

	// Mode card: empty site, stats, counts.
	atEsc(t, body, `id="mode-title">`, "This site is empty", "</h2>")
	atEsc(t, body, `<span class="hm-badge__dot" aria-hidden="true"></span>`, "Empty site", "</span>")
	atEsc(t, body, "<p>", "Your Hatamoto site has no content of its own yet (only the first-run home page and starter content), so the import can set the site up like the WordPress site: its permalink structure becomes your URL pattern for posts and pages, and the title, tagline, time zone, language and home page are copied. Most old addresses keep working without a redirect.", "</p>")
	for _, label := range []string{"Posts", "Pages", "Media files", "Categories and tags", "Authors", "Menus"} {
		atEsc(t, body, `<dt class="hm-statcard__label">`, label, "</dt>")
	}
	atEsc(t, body, `id="counts-title">`, "What is there", "</h2>")
	row(t, body, escaped("Custom type {type}", i18n.A("type", "portfolio")), "2")
	for _, row := range []struct{ label, value string }{{"Drafts", "2"}, {"Private posts", "1"}, {"Addresses in the old sitemap", "40"}} {
		dd(t, body, row.label, row.value)
	}

	// Plugins and builders card (fixture).
	atEsc(t, body, `id="plugins-title">`, "Plugins and builders", "</h2>")
	dd(t, body, "SEO plugin", escaped("{plugin}: titles, descriptions, canonical addresses and noindex are imported", i18n.A("plugin", "Yoast SEO")))
	dd(t, body, "Page builders", escaped("{builders}: each page is listed below with what happens to its layout", i18n.A("builders", "Elementor")))
	dd(t, body, "Forms", escaped("{plugins}: form markup is removed; recreate each form under Forms", i18n.A("plugins", "Contact Form 7")))
	dd(t, body, "Languages", escaped("{tags}: every language is imported and tagged. Only the site language ({tag}) is public until you add the others under Settings {sep} Locales",
		i18n.A("tags", "WPML"), i18n.A("tag", "en"), sep))
	dd(t, body, "Other plugins", escaped("{plugins}: not imported", i18n.A("plugins", "acme/v1")))
	dd(t, body, "Shortcodes converted", `<ul class="hm-badgelist"><li><span class="hm-badge hm-badge--neutral hm-badge--wrap hm-badge--mono">[caption] × 3</span></li><li><span class="hm-badge hm-badge--neutral hm-badge--wrap hm-badge--mono">[embed] × 1</span></li></ul><p class="hm-muted">`+escaped("These become blocks on import.")+"</p>")
	atEsc(t, body, "<dt>", "Shortcodes left in text", "</dt>")

	// Expected fidelity (fixture): sentence, bar, table.
	atEsc(t, body, `id="fidelity-title">`, "Expected fidelity", "</h2>")
	wantEsc(t, body, `<span class="hm-muted">`, pl.Plural("admin.import.fidelity_text", 18, i18n.A("high", "14")), "</span>")
	atEsc(t, body, `<figure class="hm-catbar" aria-label="`, "Items by expected fidelity", `"`)
	for _, seg := range []string{"Without changes", "Small losses", "Need a look"} {
		atEsc(t, body, `aria-hidden="true"></span>`, seg, ` <span class="hm-catbar__value">`)
	}
	atEsc(t, body, `<div class="hm-table__scroll" role="region" aria-label="`, "Content that needs a look", `" tabindex="0">`)
	atEsc(t, body, `<caption class="hm-visually-hidden">`, "Content that will not import without loss", "</caption>")
	atEsc(t, body, `<th scope="col">`, "Title", `</th><th scope="col">`+escaped("Why")+`</th>`)
	atEsc(t, body, `<td data-label="`, "Why", `">`)
	if strings.Contains(body, "And ") && strings.Contains(body, " more.</p>") {
		t.Errorf("fixture shows an And n more line")
	}

	// Modes.
	existing := g.do("GET", importSourcePath+"/"+ids["existing"].String(), "owner-token", nil, nil).Body.String()
	atEsc(t, existing, `id="mode-title">`, "This site already has content", "</h2>")
	atEsc(t, existing, `<span class="hm-badge__dot" aria-hidden="true"></span>`, "Site with content", "</span>")
	atEsc(t, existing, "<p>", "Your Hatamoto site already has published content, so the import changes nothing about how it works: your URL patterns, site settings and home page stay as they are. Imported pages and posts follow your patterns, and every old WordPress address that moves gets a permanent (301) redirect. If an imported item's address is already taken by one of your pages, your page keeps it and the import is renamed (about-2).", "</p>")
	for _, n := range []int{1, 3} {
		resync := get(func(r *wpimport.Report) { r.ImportedItems = n })
		atEsc(t, resync, `id="mode-title">`, "This is a re-sync of your earlier import", "</h2>")
		atEsc(t, resync, `<span class="hm-badge__dot" aria-hidden="true"></span>`, "Re-sync", "</span>")
		wantEsc(t, resync, "<p>", pl.Plural("admin.import.mode_text_resync", n), "</p>")
	}
	noPassword := get(func(r *wpimport.Report) { r.NoAppPassword = true })
	atEsc(t, noPassword, `<p class="hm-callout__title">`, "Menus will not be imported", "</p>")
	atEsc(t, noPassword, `<div class="hm-callout__body">`, "The scan read the site without an application password, so WordPress did not show its menus, drafts, private posts or settings. To bring them across, create an application password in WordPress under Users, Profile, Application Passwords, then start the import again with it.", "</div>")

	// Addresses: the four permalink branches and the trailing slash.
	atEsc(t, body, `id="permalinks-title">`, "Addresses", "</h2>")
	atEsc(t, body, "<dt>", "WordPress permalinks", "</dt><dd><code>/%year%/%monthnum%/%postname%/</code></dd>")
	atEsc(t, body, "<dt>", "As a URL pattern here", "</dt><dd><code>/{year}/{month}/{slug}</code></dd>")
	plain := get(func(r *wpimport.Report) { r.PlainPermalinks, r.Permalink, r.PermalinkPattern = true, "", "" })
	dd(t, plain, "WordPress permalinks", escaped("Plain")+" (<code>?p=12</code>)")
	dd(t, plain, "As a URL pattern here", escaped("None: pages, posts, categories and tags get this site's addresses, and their old")+
		" <code>?p=</code>, <code>?page_id=</code>, <code>?cat=</code> "+escaped("and")+" <code>?tag=</code> "+escaped("addresses forward to them"))
	notDetected := get(func(r *wpimport.Report) { r.Permalink, r.PermalinkPattern = "", "" })
	dd(t, notDetected, "WordPress permalinks", escaped("Plain")+" (<code>?p=12</code>) "+escaped("or not detected"))
	dd(t, notDetected, "As a URL pattern here", escaped("Cannot be a pattern: posts keep this site's pattern and every old address gets a 301 redirect"))
	slash := get(func(r *wpimport.Report) { r.TrailingSlash = true })
	dd(t, slash, "Trailing slash", escaped("On: your WordPress permalinks end in")+" <code>/</code>, "+escaped("so the import turns the setting on and URLs keep it"))

	// Plugins: SEO, builders, forms, languages, redirects, shop, shortcodes.
	seo := get(func(r *wpimport.Report) { r.SEOTitlesOnly = true })
	dd(t, seo, "SEO plugin", escaped("{plugin}: titles and descriptions are imported, canonical addresses and noindex are not (see below)", i18n.A("plugin", "Yoast SEO")))
	none := get(func(r *wpimport.Report) {
		r.SEOPlugin, r.PageBuilders, r.Forms, r.FormSources, r.Multilingual, r.UnsupportedPlugins = "", nil, nil, nil, nil, nil
		r.Shortcodes, r.ShortcodesConverted = nil, nil
	})
	for _, label := range []string{"SEO plugin", "Page builders", "Forms", "Other plugins"} {
		dd(t, none, label, escaped("None found"))
	}
	dd(t, none, "Languages", escaped("One language"))
	dd(t, none, "Shortcodes converted", escaped("None"))
	dd(t, none, "Shortcodes left in text", escaped("None"))
	noTag := get(func(r *wpimport.Report) { r.DefaultLang = "" })
	dd(t, noTag, "Languages", escaped("{tags}: every language is imported and tagged. Only the site language is public until you add the others under Settings {sep} Locales", i18n.A("tags", "WPML"), sep))
	extra := get(func(r *wpimport.Report) { r.Redirection, r.Shop = "38 rules", "WooCommerce" })
	dd(t, extra, "Redirects", escaped("Redirection: {summary}", i18n.A("summary", "38 rules")))
	dd(t, extra, "Shop", "WooCommerce")

	forms := get(func(r *wpimport.Report) {
		r.Forms = []string{"Other Forms"}
		r.FormSources = []wpimport.FormSource{
			{Plugin: wpimport.PluginCF7, Count: 1},
			{Plugin: wpimport.PluginGF, Count: 2, Via: wpimport.ViaExport},
			{Plugin: wpimport.PluginWPForms, Count: 3, Via: wpimport.ViaREST, Captcha: 1},
			{Plugin: wpimport.PluginNinja, Count: 2, Via: wpimport.ViaWXR, Captcha: 2},
			{Plugin: wpimport.PluginGF, Count: 1, Via: wpimport.ViaREST, Captcha: 1},
			{Plugin: wpimport.PluginGF, Count: 4, Via: wpimport.ViaREST, Captcha: 2},
		}
	})
	esc := func(s string) string { return escaped(s) }
	wantForms := strings.Join([]string{
		"Contact Form 7 (1): " + esc("add an application password, or include Contact Forms in the WordPress export"),
		"Gravity Forms (2): " + esc("needs an export file"),
		"WPForms (3): " + esc("read with the app password") + "; " + escapedPlural(pl, "admin.import.form_captcha_some", 1, sep),
		"Ninja Forms (2): " + esc("in the export file") + "; " + escapedPlural(pl, "admin.import.form_captcha", 2, sep),
		"Gravity Forms (1): " + esc("read with the app password") + "; " + escapedPlural(pl, "admin.import.form_captcha", 1, sep),
		"Gravity Forms (4): " + esc("read with the app password") + "; " + escapedPlural(pl, "admin.import.form_captcha_some", 2, sep),
		escaped("{plugins}: form markup is removed; recreate each form under Forms", i18n.A("plugins", "Other Forms")),
	}, "; ") + ". " + escaped("Forms are imported on the next step; add export files there for the plugins that need one")
	dd(t, forms, "Forms", wantForms)
	if strings.Contains(forms, "needs an export file") || strings.Contains(forms, "had a captcha") {
		t.Errorf("English form text left under the pack")
	}

	// Counts: comments, pingbacks, no menus.
	comments := get(func(r *wpimport.Report) { r.Comments, r.CommentPings, r.Menus = 4, 2, 0 })
	dd(t, comments, "Comments", "4")
	dd(t, comments, "Pingbacks and trackbacks (skipped)", "2")
	if strings.Contains(comments, `<dt class="hm-statcard__label">`+P("Menus")) {
		t.Errorf("Menus stat shown with no menus")
	}

	// Fidelity: empty, more rows, warnings.
	empty := get(func(r *wpimport.Report) { r.Fidelity = wpimport.Fidelity{} })
	atEsc(t, empty, `hm-empty__title">`, "Nothing to import", "</")
	for _, tc := range []struct{ notes, more int }{{201, 1}, {203, 3}} {
		low := get(func(r *wpimport.Report) { r.LowFidelity = lowNotes(tc.notes) })
		wantEsc(t, low, `<p class="hm-muted">`, pl.Plural("admin.import.more_low", tc.more), "</p>")
	}
	warn := get(func(r *wpimport.Report) { r.Warnings = []string{"w1"} })
	atEsc(t, warn, `id="warnings-title">`, "Warnings", "</h2>")

	// Nothing of the page's own words stays English under the pack.
	for _, english := range []string{"<h1>Scan report</h1>", ">What is there<", ">Expected fidelity<", ">Use another source<", ">Plugins and builders<"} {
		if strings.Contains(body, english) {
			t.Errorf("English left under the pack: %s", english)
		}
	}
}

// escapedPlural is the pack's plural text for n, HTML-escaped as a page prints it.
func escapedPlural(l i18n.Localizer, id string, n int, args ...i18n.Arg) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&#34;", "'", "&#39;").Replace(l.Plural(id, n, args...))
}

func TestImportScanRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	g, f, ids := pseudoImportRig(t)
	id := addRun(f, f.runs[ids["scanned"]], 0x40, func(r *importjob.Run) { r.Report = nil })
	w := g.do("GET", importSourcePath+"/"+id.String(), "owner-token", nil, nil)
	if w.Code != 500 {
		t.Fatalf("scan without a report: %d, want 500", w.Code)
	}
	body := w.Body.String()
	wantErrorPage(t, body, "Scan report missing", "The scan finished without a report. Scan again.")
	atEsc(t, body, `<span>`, "Back to the import", "</span>")
	if strings.Contains(body, ">Scan report missing<") || strings.Contains(body, ">Back to the import<") {
		t.Errorf("English left under the pack:\n%s", firstLines(body, 8))
	}
}

func TestImportOptionsFormsLineStaysEnglish(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	g, f, ids := pseudoImportRig(t)
	id := scanRun(f, ids, 0x41, func(r *wpimport.Report) {
		r.FormSources = []wpimport.FormSource{{Plugin: wpimport.PluginGF, Count: 2, Via: wpimport.ViaREST, Captcha: 1}}
	})
	body := g.do("GET", importSourcePath+"/"+id.String()+"/options", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "read with the app password; 1 of them had a captcha, so its spam check") {
		t.Errorf("options page lost its English forms line")
	}
	if strings.Contains(body, P("read with the app password")) {
		t.Errorf("options page forms line is in the pack before its own step")
	}
}

func TestImportScanHelpersFollowLocalizer(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	en := adminEnglish()
	tail := " spam check is switched on here; it runs once captcha keys are set under Forms > Spam protection"

	for _, tc := range []struct {
		n, count int
		want     string
	}{
		{1, 2, "1 of them had a captcha, so its" + tail},
		{2, 4, "2 of them had a captcha, so their" + tail},
		{1, 1, "it had a captcha, so its" + tail},
		{3, 3, "they had a captcha, so their" + tail},
	} {
		if got := captchaFormsLine(en, tc.n, tc.count); got != tc.want {
			t.Errorf("captchaFormsLine(en, %d, %d) = %q, want %q", tc.n, tc.count, got, tc.want)
		}
		id := "admin.import.form_captcha"
		if tc.n < tc.count {
			id += "_some"
		}
		if got, want := captchaFormsLine(pl, tc.n, tc.count), pl.Plural(id, tc.n, i18n.A("sep", ">")); got != want {
			t.Errorf("captchaFormsLine(pack, %d, %d) = %q, want %q", tc.n, tc.count, got, want)
		}
	}
	for _, tc := range []struct {
		n    int
		want string
	}{{1, "(1 item)"}, {3, "(3 items)"}} {
		if got := importModeText(en, false, tc.n); !strings.Contains(got, tc.want) {
			t.Errorf("importModeText(en, false, %d) lacks %q", tc.n, tc.want)
		}
		if got, want := importModeText(pl, false, tc.n), pl.Plural("admin.import.mode_text_resync", tc.n); got != want {
			t.Errorf("importModeText(pack, false, %d) = %q, want %q", tc.n, got, want)
		}
	}
	if got := scanFidelityText(en, wpimport.Fidelity{High: 1}); got != "1 of 1 items import without changes" {
		t.Errorf("scanFidelityText(en) = %q", got)
	}
	if got := scanFidelityText(pl, wpimport.Fidelity{}); got != "" {
		t.Errorf("scanFidelityText of nothing = %q, want empty", got)
	}
	if got, want := scanFidelityText(pl, wpimport.Fidelity{High: 2, Low: 1}), pl.Plural("admin.import.fidelity_text", 3, i18n.A("high", "2")); got != want {
		t.Errorf("scanFidelityText(pack) = %q, want %q", got, want)
	}
}

// The addresses card prints "this site's" with a real apostrophe in English:
// the pattern texts are trText (unescaped), not tr (which would show &#39;).
func TestImportScanAddressesKeepApostropheInEnglish(t *testing.T) {
	t.Parallel()
	g, f, ids := importRig(t)
	get := func(n byte, edit func(*wpimport.Report)) string {
		id := scanRun(f, ids, n, edit)
		return g.do("GET", importSourcePath+"/"+id.String(), "owner-token", nil, nil).Body.String()
	}
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"plain permalinks", get(0x61, func(r *wpimport.Report) { r.PlainPermalinks, r.Permalink, r.PermalinkPattern = true, "", "" }),
			"get this site's addresses, and their old"},
		{"not detected", get(0x62, func(r *wpimport.Report) { r.Permalink, r.PermalinkPattern = "", "" }),
			"posts keep this site's pattern and every old address gets a 301 redirect"},
	} {
		if !strings.Contains(tc.body, tc.want) {
			t.Errorf("%s: missing %q", tc.name, tc.want)
		}
		if strings.Contains(tc.body, "site&#39;s") {
			t.Errorf("%s: apostrophe is escaped", tc.name)
		}
	}
}
