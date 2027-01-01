package admin

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/wpimport"
)

func TestImportOptionsFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	sep := i18n.A("sep", ">")
	esc := template.HTMLEscapeString

	g, f, ids := pseudoImportRig(t)
	next := byte(0x60)
	options := func(id string) string {
		return g.do("GET", importSourcePath+"/"+id+"/options", "owner-token", nil, nil).Body.String()
	}
	get := func(edit func(*wpimport.Report)) string {
		next++
		return options(scanRun(f, ids, next, edit).String())
	}
	forms := []wpimport.FormSource{
		{Plugin: wpimport.PluginCF7, Count: 1},
		{Plugin: wpimport.PluginGF, Count: 3, Via: wpimport.ViaREST, Captcha: 1},
		{Plugin: wpimport.PluginNinja, Count: 2, Via: wpimport.ViaWXR, Captcha: 2},
	}
	body := get(func(r *wpimport.Report) {
		r.FormSources = forms
		r.CustomTypes = map[string]int{"book": 3}
	})

	atEsc(t, body, "<title>", "Import options", " · Hatamoto</title>")
	atEsc(t, body, "<h1>", "Import options", "</h1>")
	atEsc(t, body, `<p class="hm-muted">`, "Choose what comes across. You can run the import again later to pick up changes.", "</p>")
	atEsc(t, body, `<ol class="hm-steps" aria-label="`, "Import progress", `"`)
	atEsc(t, body, `aria-current="step"><span class="hm-steps__num" aria-hidden="true">3</span><span class="hm-steps__label">`, "Options", "</span>")
	for id, title := range map[string]string{"opt-content": "Content", "opt-forms": "Forms", "opt-files": "Files", "opt-urls": "URLs", "opt-seo": "SEO settings", "opt-redirects": "Redirects", "opt-reimport": "Re-import"} {
		atEsc(t, body, `id="`+id+`-title">`, title, "</h2>")
	}
	atEsc(t, body, `<legend class="hm-field__label">`, "What to import", "</legend>")

	// Type checkboxes with their counts.
	for _, label := range []string{
		escapedPlural(pl, "admin.import.opt_type_posts", 12),
		escapedPlural(pl, "admin.import.opt_type_pages", 5),
		escapedPlural(pl, "admin.import.opt_type_custom", 3, i18n.A("type", "book")),
		escapedPlural(pl, "admin.import.opt_forms_count", 6),
	} {
		if !strings.Contains(body, "<span>"+label+"</span></label>") {
			t.Errorf("missing checkbox label %q", label)
		}
	}
	noForms := get(func(r *wpimport.Report) { r.FormSources = nil })
	atEsc(t, noForms, `name="forms" value="1" checked><span>`, "Forms", "</span></label>")

	// Switch labels, and the help under the fields.
	for _, label := range []string{
		"Menus", "Drafts and private content", "Also import past entries", "Download images and files", "Read SEO settings from the live site",
		"Check broken internal links on the old site", "Keep my edits on re-import", "Bring back items I deleted",
	} {
		atEsc(t, body, `<span>`, label, "</span></label>")
	}
	for id, help := range map[string]string{
		"drafts":          "Imported as drafts, including password-protected items.",
		"form_entries":    "Gravity Forms, and Ninja Forms with its export file added, when the site is read with the application password. Copies names, emails and messages people sent, kept by your form retention setting.",
		"media":           "Off: no file is copied, and images and attachments are left out of the text.",
		"seo_live":        "Head tags, robots.txt and the sitemap of the old site.",
		"seo_file":        "The settings export of Rank Math, Yoast, All in One SEO, SEOPress or The SEO Framework. Up to 1 MiB. Only the values it maps are kept.",
		"seo_text":        "Yoast SEO shows its export as text: copy all of it and paste it here, no file needed.",
		"redirects_file":  "A Redirection, Rank Math or Yoast Premium export (.json or .csv), or Rank Math's .htaccess export. Up to 1 MiB, first 5000 rules.",
		"keep_edited":     "Pages and menus you edited here since the last import are left alone. Without this, a re-import overwrites such edits and lists them; a page you changed in the page builder is left alone either way.",
		"restore_deleted": "Off: pages, posts and redirects you deleted here after an import stay deleted on the next import. On: they are created again.",
	} {
		atEsc(t, body, `id="`+id+`-help">`, help, "</p>")
	}
	for field, label := range map[string]string{"seo_file": "Plugin settings file (optional)", "seo_text": "Or paste the settings text (optional)", "redirects_file": "Redirects file (optional)"} {
		atEsc(t, body, `for="`+field+`">`, label, "")
	}

	// Forms card.
	row := func(body, plugin, value string) {
		t.Helper()
		if !strings.Contains(body, "<dt>"+plugin+"</dt><dd>"+value+"</dd>") {
			t.Errorf("missing form row %q with %q", plugin, value)
		}
	}
	row(body, "Contact Form 7", escapedPlural(pl, "admin.import.form_count", 1)+", "+escaped("add an application password, or include Contact Forms in the WordPress export"))
	row(body, "Gravity Forms", escapedPlural(pl, "admin.import.form_count", 3)+", "+escaped("read with the app password")+"; "+escapedPlural(pl, "admin.import.form_captcha_some", 1, sep))
	row(body, "Ninja Forms", escapedPlural(pl, "admin.import.form_count", 2)+", "+escaped("in the export file")+"; "+escapedPlural(pl, "admin.import.form_captcha", 2, sep))
	atEsc(t, body, `id="form_files-label">`, "Add form exports (optional)", "</p>")
	atEsc(t, body, `id="form_files-help">`, "Gravity Forms, WPForms, Ninja Forms. Optional, up to 8 files of 1 MiB.", "</span>")
	atEsc(t, noForms, `<p class="hm-muted">`, "No form plugin seen. Add export files below if the old site had forms.", "</p>")

	// URL cards.
	atEsc(t, body, `<span class="hm-radiocard__title">`, "Use the WordPress URL structure", `</span><span class="hm-muted">`+escaped("Most old addresses keep working as they are.")+"</span>")
	atEsc(t, body, `<span class="hm-radiocard__title">`, "Keep this site's URL patterns", `</span><span class="hm-muted">`+escaped("Every moved address gets a 301 redirect.")+"</span>")
	atEsc(t, body, `<p class="hm-field__help">`, "WordPress permalinks become the pattern {pattern}.", "</p>", i18n.A("pattern", "/{year}/{month}/{slug}"))
	plain := get(func(r *wpimport.Report) { r.PermalinkPattern = "" })
	atEsc(t, plain, `<span class="hm-muted">`, "Pages and the blog page keep their addresses. Posts move, and their old addresses redirect.", "</span>")
	atEsc(t, plain, `<p class="hm-field__help">`, "The addresses of the WordPress posts cannot be copied as a pattern, so posts get new ones and the old ones redirect.", "</p>")
	existing := options(ids["existing"].String())
	atEsc(t, existing, `<div class="hm-callout__body">`, "This site already has content, so its URL patterns stay as they are and every old address that moves gets a 301 redirect.", "</div>")
	atEsc(t, existing, `<div class="hm-callout__body">`, "This site already has content. SEO settings are listed in the report, nothing is changed.", "</div>")

	// SEO card: the detected plugin with and without an export path, the paths, the probe.
	atEsc(t, body, `<p class="hm-muted">`, "Detected plugin: {plugin}. Its export: {where}", "</p>", i18n.A("plugin", "Yoast SEO"), i18n.A("where", pl.T("admin.import.seo_export_yoast", sep)))
	slim := get(func(r *wpimport.Report) { r.SEOPlugin = "slimseo" })
	atEsc(t, slim, `<p class="hm-muted">`, "Detected plugin: {plugin}", "</p>", i18n.A("plugin", "Slim SEO"))
	atEsc(t, body, `<summary>`, "Where to find the settings export", "</summary>")
	atEsc(t, body, `<summary>`, "Where to find the redirects export", "</summary>")
	for plugin, id := range map[string]string{
		"Rank Math": "admin.import.seo_export_rankmath", "Yoast SEO": "admin.import.seo_export_yoast", "All in One SEO": "admin.import.seo_export_aioseo",
		"SEOPress": "admin.import.seo_export_seopress", "The SEO Framework": "admin.import.seo_export_tsf",
		"Redirection": "admin.import.redirect_export_redirection", "Yoast SEO Premium": "admin.import.redirect_export_yoast",
	} {
		if !strings.Contains(body, "<li><strong>"+plugin+"</strong>: "+esc(pl.T(id, sep))+"</li>") {
			t.Errorf("missing export path of %s", plugin)
		}
	}
	if !strings.Contains(body, "<li><strong>Rank Math</strong>: "+esc(pl.T("admin.import.redirect_export_rankmath", sep))+"</li>") {
		t.Errorf("missing redirects export path of Rank Math")
	}
	atEsc(t, body, `id="probe_redirects-help">`, "Asks {host} (the scanned site) and adds a redirect when it answers 301 or 308.", "</p>", i18n.A("host", "https://old.example.com"))
	off := get(func(r *wpimport.Report) { r.Site.URL = "ftp://x" })
	atEsc(t, off, `id="probe_redirects-help">`, "The scanned site has no http(s) address, so this check is off and will be skipped.", "</p>")

	// Footer.
	atEsc(t, body, `<span>`, "Back to the scan report", "</span>")
	atEsc(t, body, `<span>`, "Start the import", "</span>")

	// Nothing of the page's own words stays English under the pack.
	for _, english := range []string{"<h1>Import options</h1>", ">What to import<", ">Start the import<", ">Back to the scan report<", ">Where to find the settings export<", ">Re-import</h2>"} {
		if strings.Contains(body, english) {
			t.Errorf("English left under the pack: %s", english)
		}
	}
}

func TestImportOptionsRefusalsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	esc := template.HTMLEscapeString

	g, f, ids := pseudoImportRig(t)
	flash := func(t *testing.T, body, english string) {
		t.Helper()
		atEsc(t, body, `<div class="hm-flash hm-flash--error" role="alert">`, english, "</div>")
	}

	t.Run("no content picked", func(t *testing.T) {
		id := scanRun(f, ids, 0x70, func(r *wpimport.Report) { r.Posts = 0 })
		rec := importStartFields(g, id, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status %d", rec.Code)
		}
		flash(t, rec.Body.String(), "Choose at least one kind of content to import.")
	})

	t.Run("settings and redirects files", func(t *testing.T) {
		rec := importStartFields(g, ids["scanned"], map[string]string{"seo_live": "1"},
			startUpload{"seo_file", "rank-math-settings.json", rankMathSettings},
			startUpload{"redirects_file", "redirects-notes.txt", "these are not redirect rules"})
		body := rec.Body.String()
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status %d", rec.Code)
		}
		flash(t, body, "A file was refused: see the marked field below.")
		atEsc(t, body, `id="redirects_file-error">`, "That is not a supported redirects file. Use a Redirection, Rank Math or Yoast Premium export (.json or .csv) or Rank Math's .htaccess export, up to 1 MiB.", "</p>")
		atEsc(t, body, `<span>`, "Keep {name}", "</span></label>", i18n.A("name", "rank-math-settings.json"))
		atEsc(t, body, `id="seo_file_kept-help">`, "You picked this file before another one was refused. Choose a new file above to replace it, or switch this off to import without it.", "</p>")

		rec = importStartFields(g, ids["scanned"], nil, startUpload{"seo_file", "s.txt", "nonsense"},
			startUpload{"redirects_file", "redirects.htaccess", "Redirect 301 /old /new\n"})
		body = rec.Body.String()
		atEsc(t, body, `id="seo_file-error">`, "That is not a supported settings file. Use a settings export of Rank Math, Yoast, All in One SEO, SEOPress or The SEO Framework, up to 1 MiB.", "</p>")
		atEsc(t, body, `<span>`, "Keep {name}", "</span></label>", i18n.A("name", "redirects.htaccess"))
	})

	t.Run("pasted settings", func(t *testing.T) {
		rec := importStartFields(g, ids["scanned"], map[string]string{"seo_text": rankMathSettings},
			startUpload{"redirects_file", "r.txt", "nope"})
		body := rec.Body.String()
		if !strings.Contains(body, "<span>"+esc(pl.T("admin.import.keep_file", i18n.A("name", pl.T("admin.import.pasted_settings"))))+"</span></label>") {
			t.Errorf("missing the kept switch of the pasted settings")
		}
	})

	t.Run("file and text", func(t *testing.T) {
		rec := importStartFields(g, ids["scanned"], map[string]string{"seo_text": "hello"}, startUpload{"seo_file", "s.json", rankMathSettings})
		atEsc(t, rec.Body.String(), `id="seo_text-error">`, "Choose the settings file or paste its text, not both.", "</p>")
	})

	t.Run("form exports", func(t *testing.T) {
		limits := []i18n.Arg{i18n.A("mb", "1"), i18n.A("max", "8")}
		rec := importStartFields(g, ids["scanned"], nil, startUpload{"form_files", "x.txt", "nope"})
		body := rec.Body.String()
		atEsc(t, body, `<p class="hm-field__error" role="alert">`, "That is not a supported form export. Use a Gravity Forms, WPForms or Ninja Forms export (.json or .nff), up to {mb} MiB each and at most {max} files.", "</p>", limits...)
		rec = importStartFields(g, ids["scanned"], nil, startUpload{"form_files", "x.json", `{"a":"` + strings.Repeat("x", 1<<20+10) + `"}`})
		atEsc(t, rec.Body.String(), `<p class="hm-field__error" role="alert">`, "That form export is larger than {mb} MiB, more than any Gravity Forms, WPForms or Ninja Forms export should be.", "</p>", limits[0])
	})

	// The oversized branch needs a body past the server's limit, which the
	// handler does not set; the unreadable branch is a cut-off multipart body.
	t.Run("unreadable upload", func(t *testing.T) {
		rec := importStartRaw(g, ids["scanned"], "multipart/form-data; boundary=xx", "--xx\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\ncut off")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status %d", rec.Code)
		}
		flash(t, rec.Body.String(), "The upload could not be read. Check the connection and try again.")
	})

	t.Run("scan first", func(t *testing.T) {
		id := addRun(f, f.runs[ids["scanned"]], 0x71, func(r *importjob.Run) { r.Report = nil })
		w := g.do("GET", importSourcePath+"/"+id.String()+"/options", "owner-token", nil, nil)
		if w.Code != http.StatusConflict {
			t.Fatalf("status %d", w.Code)
		}
		body := w.Body.String()
		wantErrorPage(t, body, "Scan first", "This import has no scan report yet.")
		atEsc(t, body, `<span>`, "Back to the import", "</span>")
	})

	t.Run("progress page stays English until its own step", func(t *testing.T) {
		body := g.do("GET", importSourcePath+"/"+ids["running"].String(), "owner-token", nil, nil).Body.String()
		if !strings.Contains(body, "This runs in the background: you can leave this page and come back to it from Import from WordPress.") {
			t.Errorf("progress page description is not English")
		}
	})
}

// The option's label is named inside the scan sentences that lead to it, and
// so is the forms page where captcha keys are set: the English words must match.
func TestImportOptionLabelsMatchScanSentences(t *testing.T) {
	t.Parallel()
	en := adminEnglish()
	sep := i18n.A("sep", ">")

	for _, n := range []int{1, 3} {
		if !strings.Contains(en.Plural("admin.import.mode_text_resync", n), en.T("admin.import.keep_edited")) {
			t.Errorf("the re-import sentence (n=%d) does not name the option label", n)
		}
	}
	if !strings.Contains(en.T("admin.import.seo_export_tsf"), en.T("admin.import.seo_live")) {
		t.Errorf("the SEO Framework sentence does not name the option label")
	}
	path := en.T("admin.nav.forms") + " > " + en.T("admin.forms.spam_protection")
	for _, id := range []string{"admin.import.form_captcha", "admin.import.form_captcha_some"} {
		for _, n := range []int{1, 2} {
			if !strings.Contains(en.Plural(id, n, sep), path) {
				t.Errorf("%s (n=%d) does not name %q", id, n, path)
			}
		}
	}
}

// importStartRaw posts body to /start as the owner, with a valid CSRF header.
func importStartRaw(g *rig, id uuid.UUID, contentType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/admin/settings/import/wordpress/"+id.String()+"/start", strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", nil)
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	return rec
}

// A file named "." or "/" has no name to show: the fallback is the pack's
// "the file", not English. The handler path keeps the name the browser sent,
// so this is pinned at keptFileName.
func TestKeptFileNameFallbackFollowsLocalizer(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	for _, name := range []string{".", "/", "  "} {
		if got, want := keptFileName(pl, name), pl.T("admin.import.the_file"); got != want || got == "the file" {
			t.Errorf("keptFileName(%q) = %q, want %q", name, got, want)
		}
	}
	if got := keptFileName(adminEnglish(), "/"); got != "the file" {
		t.Errorf("English fallback = %q", got)
	}
}
