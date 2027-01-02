package admin

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/localeconv"
)

// pseudoConvertRig is the Convert rig with the pseudo pack as the owner's and
// the site's admin language (the body cap answers before the user is known).
func pseudoConvertRig(t *testing.T) (*rig, *fakeConvert) {
	t.Helper()
	g, fc, _, _ := newConvertRig(t)
	pseudoDefault(t, g)
	g.owner.Language = ptr(i18ntest.PseudoTag)
	g.elevate("owner-token")
	return g, fc
}

// convertFlashOf reads the flash rec set, as the next page would.
func convertFlashOf(g *rig, rec *httptest.ResponseRecorder) string {
	r := httptest.NewRequest("GET", convertBase, nil)
	for _, c := range rec.Result().Cookies() {
		r.AddCookie(c)
	}
	if f := g.a.takeFlash(httptest.NewRecorder(), r); f != nil {
		return f.Message
	}
	return ""
}

func TestLocaleConvertPageFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g, fc := pseudoConvertRig(t)
	body := g.do("GET", convertBase, "owner-token", nil, nil).Body.String()
	w := func(parts ...string) { wantRaw(t, body, parts...) }
	w(`<title>`, escaped("Convert region pages"), ` · `)
	w(`<h1>`, escaped("Convert region pages"), `</h1></div><p class="hm-muted">`, escaped("Move region pages into real locales. Review a dry run before anything changes."), `</p>`)
	w(`<li aria-current="page">`, escaped("Convert regions"), `</li>`)
	w(`<span>`, escaped("Back to Locales"), `</span></a>`)
	w(`aria-hidden="true">`, escaped("Dry run"), `</button>`)
	w(`id="convert-plan-title">`, escaped("Step 1: Plan"), `</h2><p class="hm-muted">`,
		escaped("Turn the region pages of your site into locales. Suggest reads your pages and writes a plan you can edit, then the dry run shows what would change. Nothing is saved until step 3."), `</p>`)
	w(`for="plan">`, escaped("Plan (JSON)"), `</label>`)
	w(`id="plan-help">`, escaped("Up to 1 MiB. Leave it empty and press Suggest to start from your pages."), `</p>`)
	w(`<span>`, escaped("Suggest"), `</span></button>`)
	w(`<button type="submit" class="hm-btn hm-btn--primary"><span>`, escaped("Dry run"), `</span></button>`)
	w(`id="convert-history-card-title">`, escaped("History"), `</h2><p class="hm-muted">`,
		escaped("Conversions applied to this site. A conversion can be reverted until something else changes the same pages."), `</p>`)
	pl := pseudoL(t)
	w(`<p class="hm-setrow__name">`, escaped("Conversion #{id}", i18n.A("id", "3")), ` <span class="hm-badge hm-badge--success"><span class="hm-badge__dot" aria-hidden="true"></span>`, escaped("Applied"), `</span></p><p>`,
		escapedPlural(pl, msgLocaleConvHistoryDetail, 258, i18n.A("when", "31 Oct 2026 09:00"), i18n.A("by", "owner@example.com"), i18n.A("tags", "en-XX, en-ZZ"), i18n.A("n", "258")), `</p>`)
	w(`hm-badge--neutral"><span class="hm-badge__dot" aria-hidden="true"></span>`, escaped("Reverted"), `</span>`)
	w(`<a class="hm-btn hm-btn--secondary" href="`, convertBase, `/history/3/revert"><span>`, escaped("Revert"), `</span></a>`)

	t.Run("empty history", func(t *testing.T) {
		fc.history = nil
		body := g.do("GET", convertBase, "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `<p class="hm-empty__title">`, escaped("No conversions yet"))
		wantRaw(t, body, escaped("A conversion you apply shows up here, and can be reverted."))
	})
}

func TestLocaleConvertReportFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g, fc := pseudoConvertRig(t)
	body := g.do("POST", convertBase+"/report", "owner-token", url.Values{"plan": {convertPlanJSON}}, nil).Body.String()
	w := func(parts ...string) { wantRaw(t, body, parts...) }
	w(`<p class="hm-callout__title">`, escaped("Check these"), `</p>`)
	w(`id="convert-report-card-title">`, escaped("Step 2: Report"), `</h2><p class="hm-muted">`, escaped("What the conversion would do to your site."), `</p>`)
	w(`hm-badge--success"><span class="hm-badge__dot" aria-hidden="true"></span>`, escaped("OK to apply"), `</span>`)
	w(`<h3>`, escaped("Checks"), `</h3>`)
	w(`id="convert-apply-title">`, escaped("Step 3: Apply"), `</h2><p class="hm-muted">`, escaped("You confirm with your password and by typing a word. The conversion is recorded and can be reverted."), `</p>`)
	w(`<span>`, escaped("Review and apply"), `</span></a>`)

	// The locales table: caption, region label, heads, rows and the home cell.
	w(`aria-label="`, escaped("Pages by locale and type"), `" tabindex="0"><table class="hm-table"><caption class="hm-visually-hidden">`, escaped("Pages by locale and type"), `</caption>`)
	w(`<thead><tr><th scope="col">`, escaped("Locale"), `</th><th scope="col" class="hm-table__right">`, escaped("Home found"), `</th>`)
	w(`<th scope="col" class="hm-table__right">`, escaped("Total"), `</th></tr></thead>`)
	w(`<th scope="row" class="hm-table__rowhead">`, escaped("shared (und)"), `</th><td class="hm-table__right">`, escaped("none"), `</td>`)
	w(`<td class="hm-table__right">`, escaped("{text} (id {id})", i18n.A("text", "/xx"), i18n.A("id", "11111111")), `</td>`)

	// The checks table.
	w(`aria-label="`, escaped("Checks"), `" tabindex="0"><table class="hm-table"><caption class="hm-visually-hidden">`, escaped("Checks"), `</caption>`)
	w(`<thead><tr><th scope="col">`, escaped("Check"), `</th><th scope="col" class="hm-table__right">`, escaped("Count"), `</th><th scope="col" class="hm-table__right">`, escaped("Detail"), `</th></tr></thead>`)
	row := func(label string, cells ...string) {
		t.Helper()
		parts := []string{`<th scope="row" class="hm-table__rowhead">`, escaped(label), `</th>`}
		for _, c := range cells {
			parts = append(parts, `<td class="hm-table__right">`, c, `</td>`)
		}
		wantRaw(t, body, parts...)
	}
	row("Path changes", "0", escaped("none"))
	row("Renamed collisions", "1", escaped("{schema}: {old} to {new}", i18n.A("schema", "page"), i18n.A("old", "home"), i18n.A("new", "home-old-1")))
	row("Groups formed", "18", escaped("{singletons} singletons, {conflicts} conflicts", i18n.A("singletons", "2"), i18n.A("conflicts", "0")))
	row("Overrides updated (sitemap group dropped)", "2", "page, service")
	row("Sitemap file names", "legacy", escaped("the conversion removed per-locale sitemap groups; keeps the previous file names"))
	row("Redirects under segments", "44", escaped("for information; {sample}", i18n.A("sample", i18n.Format(i18ntest.Pseudo("{items}, and more"), i18n.A("items", "/xx/home")))))
	row("Unmatched values", "0", escaped("none"))

	t.Run("blocked", func(t *testing.T) {
		fc.dryRun = func(*localeconv.Plan) (*localeconv.Report, error) {
			r := convertReportFixture()
			r.OK = false
			r.Errors = []localeconv.Issue{{Code: localeconv.CodePathChanges, Message: "12 pages would change address"}}
			return r, &localeconv.BlockingError{Issues: r.Errors, Report: r}
		}
		body := g.do("POST", convertBase+"/report", "owner-token", url.Values{"plan": {convertPlanJSON}}, nil).Body.String()
		wantRaw(t, body, `hm-badge--danger"><span class="hm-badge__dot" aria-hidden="true"></span>`, escaped("Not OK to apply"), `</span>`)
		wantRaw(t, body, `<p class="hm-callout__title">`, escaped("This cannot be applied yet"), `</p>`)
		if strings.Contains(body, `convert-apply-title`) {
			t.Error("a blocked report offers Apply")
		}
	})
}

func TestLocaleConvertRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	plan := url.Values{"plan": {convertPlanJSON}}
	form := func(phrase string) url.Values {
		return url.Values{"plan": {convertPlanJSON}, "plan_sha256": {convertPlanSHA}, "data_fingerprint": {"fp-1"}, "confirm_phrase": {phrase}}
	}
	errorPage := func(t *testing.T, rec *httptest.ResponseRecorder, status int, heading, message string) {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("status %d, want %d", rec.Code, status)
		}
		wantRaw(t, rec.Body.String(), `<h1 class="hm-empty__title">`, escaped(heading), `</h1><p class="hm-muted">`, escaped(message), `</p>`)
	}
	planError := func(t *testing.T, rec *httptest.ResponseRecorder, status int, message string) {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("status %d, want %d", rec.Code, status)
		}
		body := rec.Body.String()
		wantRaw(t, body, `<a href="#plan">`, escaped("Plan"))
		wantRaw(t, body, `<p class="hm-field__error" id="plan-error">`, escaped(message), `</p>`)
	}

	t.Run("plan field errors", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoConvertRig(t)
		planError(t, g.do("POST", convertBase+"/report", "owner-token", url.Values{"plan": {""}}, nil), 422, "Paste a plan, or use Suggest to start from your pages")
		big := `{"x":"` + strings.Repeat("a", convertMaxPlan) + `"}`
		planError(t, g.do("POST", convertBase+"/report", "owner-token", url.Values{"plan": {big}}, nil), 413, "The plan is larger than 1 MiB")
		planError(t, convertMultipartDeclared(g, convertBase+"/report", map[string]string{"plan": strings.Repeat("a", convertBodyLimit+1)}, 1), 413, "The plan is larger than 1 MiB")
		req := httptest.NewRequest("POST", convertBase+"/report", strings.NewReader("--b\r\nContent-Disposition: form-data; name=\"plan\"\r\n\r\nno closing boundary"))
		req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
		req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
		g.addFetchMeta(req, "owner-token", nil)
		rec := httptest.NewRecorder()
		g.h.ServeHTTP(rec, req)
		planError(t, rec, 400, "The request could not be read")
		f := form("convert")
		f.Set("plan", "{bad")
		planError(t, g.do("POST", convertBase+"/apply", "owner-token", f, nil), 422, "The plan could not be read. Run the dry run again")
		f = form("convert")
		f.Set("plan", strings.Replace(convertPlanJSON, `"default":"en-XX"`, `"default":"en-ZZ"`, 1))
		planError(t, g.do("POST", convertBase+"/apply", "owner-token", f, nil), 422, "This plan is not the one that was reviewed. Run the dry run again")
	})

	t.Run("notice, no fingerprint and failures", func(t *testing.T) {
		t.Parallel()
		g, fc := pseudoConvertRig(t)
		fc.suggest = func() (*localeconv.Plan, []localeconv.Issue, error) { return nil, nil, localeconv.ErrNoRegionTree }
		rec := g.do("POST", convertBase+"/suggest", "owner-token", url.Values{}, nil)
		wantRaw(t, rec.Body.String(), `hm-callout--info`)
		wantRaw(t, rec.Body.String(), escaped("This site has no region pages to convert."))

		fc.suggest = func() (*localeconv.Plan, []localeconv.Issue, error) { return nil, nil, errBoom }
		errorPage(t, g.do("POST", convertBase+"/suggest", "owner-token", url.Values{}, nil), 500, "Something went wrong", "The conversion could not run. Nothing changed.")

		fc.dryRun = func(*localeconv.Plan) (*localeconv.Report, error) {
			r := convertReportFixture()
			r.DataFingerprint = ""
			return r, nil
		}
		body := g.do("POST", convertBase+"/report", "owner-token", plan, nil).Body.String()
		wantRaw(t, body, `<div class="hm-callout__body"><ul><li>`, escaped("The report has no data fingerprint, so the apply cannot be tied to it. Run the dry run again"), `</li>`)

		fc.dryRun = func(*localeconv.Plan) (*localeconv.Report, error) { return nil, localeconv.ErrNotImplemented }
		errorPage(t, g.do("POST", convertBase+"/report", "owner-token", plan, nil), 503, "Not available", "Converting region pages is not available on this server.")
		fc.dryRun = func(*localeconv.Plan) (*localeconv.Report, error) { return nil, errBoom }
		errorPage(t, g.do("POST", convertBase+"/report", "owner-token", plan, nil), 500, "Something went wrong", "The conversion could not run. Nothing changed.")
		errorPage(t, g.do("GET", convertBase+"/history/x/revert", "owner-token", nil, nil), 404, "Not found", "There is no such conversion.")
		errorPage(t, g.do("POST", convertBase+"/history/x/revert", "owner-token", url.Values{"confirm_phrase": {"revert"}}, nil), 404, "Not found", "There is no such conversion.")
		errorPage(t, convertMultipartDeclared(g, convertBase+"/apply", map[string]string{"plan": strings.Repeat("a", convertBodyLimit+1)}, 1), 413, "Too large", "The plan is larger than 1 MiB.")
		errorPage(t, convertMultipartDeclared(g, convertBase+"/history/3/revert", map[string]string{"plan": strings.Repeat("a", convertBodyLimit+1)}, 1), 413, "Too large", "The request is larger than 1 MiB.")

		gu := pseudoRig(t)
		errorPage(t, gu.do("GET", convertBase, "owner-token", nil, nil), 503, "Not available", "Converting region pages is not available on this server.")
	})

	t.Run("body cap", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoConvertRig(t)
		req := httptest.NewRequest("POST", convertBase+"/report", strings.NewReader("x"))
		req.ContentLength = convertBodyLimit + 1
		req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
		g.addFetchMeta(req, "owner-token", nil)
		rec := httptest.NewRecorder()
		g.h.ServeHTTP(rec, req)
		if rec.Code != 413 || !strings.Contains(rec.Body.String(), P("The plan is larger than 1 MiB. Split it into smaller plans.")) {
			t.Errorf("%d %q", rec.Code, rec.Body.String())
		}
	})

	t.Run("confirms", func(t *testing.T) {
		t.Parallel()
		g, fc := pseudoConvertRig(t)
		g.do("POST", convertBase+"/report", "owner-token", plan, nil)

		body := g.do("GET", convertBase+"/apply?plan="+convertPlanSHA, "owner-token", nil, nil).Body.String()
		w := func(parts ...string) { wantRaw(t, body, parts...) }
		w(`<title>`, escaped("Convert region pages"), ` · `)
		w(`<h1>`, escaped("Convert region pages"), `</h1></div><p class="hm-muted">`, escaped("Confirm this change to your region pages. You can revert it afterwards."), `</p>`)
		w(`<li><a href="`, convertBase, `">`, escaped("Convert regions"), `</a></li><li aria-current="page">`, escaped("Confirm"), `</li>`)
		w(`id="dc-convert-title">`, escaped("Convert region pages to locales"), `</h2>`)
		w(`<p>`, escaped("This retags your pages, groups translations, moves region children to the top level and saves the Locales settings, all at once. Public addresses stay the same."), `</p><p>`,
			escaped("Editors who save a page while it runs wait a few seconds. You can undo it from the history on the previous page. Servers running the old settings pick the change up within a minute."), `</p>`)
		w(`for="dc-convert-phrase">`, escaped("To convert, type {phrase} below.", i18n.A("phrase", "convert")), `</label>`)
		w(`<span>`, escaped("Cancel"), `</span></a><button type="submit" class="hm-btn hm-btn--primary" data-hm-danger-submit=""><span>`, escaped("Convert now"), `</span>`)
		w(`data-hm-danger-phrase="convert"`)

		body = g.do("GET", convertBase+"/history/3/revert", "owner-token", nil, nil).Body.String()
		w = func(parts ...string) { wantRaw(t, body, parts...) }
		w(`<h1>`, escaped("Revert conversion"), `</h1></div><p class="hm-muted">`, escaped("Confirm that you want to undo this conversion."), `</p>`)
		w(`id="dc-convert-revert-title">`, escaped("Revert conversion #{id}", i18n.A("id", "3")), `</h2>`)
		w(`<p>`, escaped("This puts back the locales, groups, parents, slugs and Locales settings the conversion recorded."), `</p>`)
		w(`for="dc-convert-revert-phrase">`, escaped("To revert, type {phrase} below.", i18n.A("phrase", "revert")), `</label>`)
		w(`data-hm-danger-submit=""><span>`, escaped("Revert conversion"), `</span>`)
		w(`data-hm-danger-phrase="revert"`)

		fc.revert = func(int64, bool) (*localeconv.RevertResult, error) {
			return nil, &localeconv.BlockingError{Issues: []localeconv.Issue{{Code: localeconv.CodeRevertConflict, Message: "edited"}}}
		}
		rec := g.do("POST", convertBase+"/history/3/revert", "owner-token", url.Values{"confirm_phrase": {"revert"}}, nil)
		body = rec.Body.String()
		if rec.Code != 409 {
			t.Fatalf("conflict: %d", rec.Code)
		}
		w(`<p class="hm-callout__title">`, escaped("This was refused"), `</p>`)
		w(`data-hm-danger-submit=""><span>`, escaped("Revert anyway"), `</span>`)
		w(`<p><strong>`, escaped("Pages changed since the conversion keep your later edits wherever they can; the ones listed above are overwritten."), `</strong></p>`)
	})

	t.Run("flashes and typed phrases", func(t *testing.T) {
		t.Parallel()
		g, fc := pseudoConvertRig(t)

		rec := g.do("GET", convertBase+"/apply?plan=unknown", "owner-token", nil, nil)
		if got := convertFlashOf(g, rec); got != P("That dry run is no longer available. Run it again.") {
			t.Errorf("dry-run-gone flash %q", got)
		}

		fc.apply = func(*localeconv.Plan, localeconv.ApplyOpts) (*localeconv.Record, *localeconv.Report, error) {
			return &localeconv.Record{ID: 7, Rows: 258}, &localeconv.Report{Warnings: []localeconv.Issue{{Message: "w"}, {Message: "w"}}}, nil
		}
		if rec := g.do("POST", convertBase+"/apply", "owner-token", form("Convert"), nil); rec.Code != 422 || len(fc.applied) != 0 {
			t.Fatalf("a wrong phrase: %d", rec.Code)
		}
		rec = g.do("POST", convertBase+"/apply", "owner-token", form("convert"), nil)
		if rec.Code != http.StatusSeeOther || len(fc.applied) != 1 {
			t.Fatalf("the English phrase did not apply under the pack: %d", rec.Code)
		}
		want := pl.Plural(msgLocaleConvConverted, 258, i18n.A("n", "258")) + " " + pl.Plural(msgLocaleConvConvertedWarnings, 2, i18n.A("n", "2"))
		if got := convertFlashOf(g, rec); got != want {
			t.Errorf("converted flash %q, want %q", got, want)
		}

		fc.revert = func(int64, bool) (*localeconv.RevertResult, error) {
			return &localeconv.RevertResult{ConversionID: 3, Restored: 250, Stranded: 2}, nil
		}
		rec = g.do("POST", convertBase+"/history/3/revert", "owner-token", url.Values{"confirm_phrase": {"revert"}}, nil)
		if rec.Code != http.StatusSeeOther || len(fc.reverted) != 1 {
			t.Fatalf("the English phrase did not revert under the pack: %d", rec.Code)
		}
		want = pl.Plural(msgLocaleConvReverted, 250, i18n.A("id", "3"), i18n.A("n", "250")) + " " + pl.Plural(msgLocaleConvStranded, 2, i18n.A("n", "2"))
		if got := convertFlashOf(g, rec); got != want {
			t.Errorf("reverted flash %q, want %q", got, want)
		}
	})

	t.Run("english control", func(t *testing.T) {
		t.Parallel()
		g, fc, _, _ := newConvertRig(t)
		g.elevate("owner-token")
		rec := g.do("POST", convertBase+"/apply", "owner-token", form("convert"), nil)
		if got := convertFlashOf(g, rec); got != "Converted 258 pages to locales." {
			t.Errorf("English converted flash %q", got)
		}
		fc.revert = func(int64, bool) (*localeconv.RevertResult, error) {
			return &localeconv.RevertResult{ConversionID: 3, Restored: 1}, nil
		}
		rec = g.do("POST", convertBase+"/history/3/revert", "owner-token", url.Values{"confirm_phrase": {"revert"}}, nil)
		if got := convertFlashOf(g, rec); got != "Reverted conversion #3: 1 pages restored." {
			t.Errorf("English reverted flash %q", got)
		}
		body := g.do("GET", convertBase+"/history/3/revert", "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `for="dc-convert-revert-phrase">To revert, type revert below.</label>`)
		if strings.Contains(body, P("Revert conversion")) {
			t.Error("pseudo text on the English page")
		}
	})
}

// The checks table reads its language from the localizer it is given.
func TestConvertChecksEnglishAndPseudo(t *testing.T) {
	t.Parallel()

	rep := convertReportFixture()
	labels := []string{"Path changes", "Renamed collisions", "Groups formed", "Overrides updated (sitemap group dropped)", "Sitemap file names", "Redirects under segments", "Unmatched values"}
	english := convertChecks(adminEnglish(), rep)
	pseudo := convertChecks(pseudoL(t), rep)
	if english.Caption != "Checks" || strings.Join(english.Columns, "|") != "Check|Count|Detail" {
		t.Errorf("English head %q %v", english.Caption, english.Columns)
	}
	if pseudo.Caption != i18ntest.Pseudo("Checks") || pseudo.L.Locale() != i18ntest.PseudoTag {
		t.Errorf("pseudo head %q", pseudo.Caption)
	}
	for i, label := range labels {
		if english.Rows[i].Label != label {
			t.Errorf("English row %d = %q, want %q", i, english.Rows[i].Label, label)
		}
		if pseudo.Rows[i].Label != i18ntest.Pseudo(label) {
			t.Errorf("pseudo row %d = %q", i, pseudo.Rows[i].Label)
		}
	}
}
