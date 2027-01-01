package admin

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/wpimport"
)

func init() {
	areaPages["import"] = []string{"import/source", "import/scan", "import/options", "import/progress", "import/report", "import/look"}
}

// fakeImport is an ImportService over fixed runs.
type fakeImport struct {
	mu            sync.Mutex
	runs          map[uuid.UUID]*importjob.Run
	began         []importjob.Source
	started       []importjob.Options
	seoFiles      []*wpimport.SEOFile
	redirectFiles []*wpimport.RedirectsFile
	formUploads   [][]importjob.FormUpload
	resumed       []*importjob.Source
	retried       []uuid.UUID
	looks         [][]wpimport.LedgerEntry
	lookErr       error
	cancels       int
	err           error
}

func (f *fakeImport) Begin(_ context.Context, _ importjob.Actor, src importjob.Source) (uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return uuid.Nil, f.err
	}
	f.began = append(f.began, src)
	return fixedID(1), nil
}
func (f *fakeImport) Get(_ context.Context, id uuid.UUID) (*importjob.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Like the real Get, only a WordPress run (fixtures leave Source empty).
	if r, ok := f.runs[id]; ok && (r.Source == "" || r.Source == wpimport.SourceName) {
		c := *r
		return &c, nil
	}
	return nil, importjob.ErrNotFound
}
func (f *fakeImport) GetSource(_ context.Context, id uuid.UUID, source string) (*importjob.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r, ok := f.runs[id]; ok && r.Source == source {
		c := *r
		return &c, nil
	}
	return nil, importjob.ErrNotFound
}
func (f *fakeImport) RecentSource(_ context.Context, source string, _ int) ([]importjob.Run, error) {
	var out []importjob.Run
	for _, r := range f.runs {
		if r.Source == source {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID.String() < out[j].ID.String() })
	return out, nil
}
func (f *fakeImport) Recent(context.Context, int) ([]importjob.Run, error) {
	var out []importjob.Run
	for _, r := range f.runs {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID.String() < out[j].ID.String() })
	return out, nil
}
func (f *fakeImport) Start(_ context.Context, _ uuid.UUID, _ importjob.Actor, _ string, o importjob.Options, seo *wpimport.SEOFile, rules *wpimport.RedirectsFile, forms []importjob.FormUpload) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, o)
	f.seoFiles = append(f.seoFiles, seo)
	f.redirectFiles = append(f.redirectFiles, rules)
	f.formUploads = append(f.formUploads, forms)
	return nil
}
func (f *fakeImport) Resume(_ context.Context, _ uuid.UUID, _ importjob.Actor, _ string, c *importjob.Source) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resumed = append(f.resumed, c)
	return nil
}
func (f *fakeImport) Cancel(context.Context, uuid.UUID, importjob.Actor) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancels++
	return nil
}

func (f *fakeImport) RecordLook(_ context.Context, _ uuid.UUID, entries []wpimport.LedgerEntry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lookErr != nil {
		return f.lookErr
	}
	f.looks = append(f.looks, entries)
	return nil
}
func (f *fakeImport) RetryMedia(_ context.Context, id uuid.UUID, _ importjob.Actor) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	f.retried = append(f.retried, id)
	return 1, nil
}

func importReport(mode wpimport.SiteMode) *wpimport.Report {
	return &wpimport.Report{
		Source: "https://old.example.com", Site: wpimport.Site{URL: "https://old.example.com", Title: "Old"},
		Posts: 12, Pages: 5, CustomTypes: map[string]int{"portfolio": 2}, Drafts: 2, Private: 1, Media: 30, Terms: 8, Authors: 2, Menus: 2, OldURLs: 40,
		SiteMode: mode, Permalink: "/%year%/%monthnum%/%postname%/", PermalinkPattern: "/{year}/{month}/{slug}", PermalinkKept: true,
		SEOPlugin: "yoast", PageBuilders: []string{"Elementor"}, Forms: []string{"Contact Form 7"}, Multilingual: []string{"WPML"}, DefaultLang: "en",
		UnsupportedPlugins: []string{"acme/v1"}, Shortcodes: map[string]int{"acme_pricing": 2}, ShortcodesConverted: map[string]int{"caption": 3, "embed": 1},
		Fidelity:    wpimport.Fidelity{High: 14, Medium: 3, Low: 1, Percent: 78},
		LowFidelity: []wpimport.ItemNote{{ID: "77", Type: "page", Title: "Landing", Reason: "page builder (Elementor): layout is not kept, review the text"}},
	}
}

func importFixtures() (map[uuid.UUID]*importjob.Run, map[string]uuid.UUID) {
	stamp := time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC)
	ids := map[string]uuid.UUID{"scanning": fixedID(1), "scanned": fixedID(2), "running": fixedID(3), "done": fixedID(4), "failed": fixedID(5), "existing": fixedID(6), "interrupted": fixedID(7)}
	base := func(id uuid.UUID, status string) *importjob.Run {
		return &importjob.Run{ID: id, Status: status, Kind: importjob.KindREST, URL: "https://old.example.com", User: "admin", Started: stamp, Options: importjob.DefaultOptions()}
	}
	runs := map[uuid.UUID]*importjob.Run{}
	runs[ids["scanning"]] = base(ids["scanning"], importjob.StatusScanning)
	runs[ids["scanning"]].Phase = "read"
	sc := base(ids["scanned"], importjob.StatusScanned)
	sc.Report = importReport(wpimport.ModeEmpty)
	runs[ids["scanned"]] = sc
	ex := base(ids["existing"], importjob.StatusScanned)
	ex.Report = importReport(wpimport.ModeExisting)
	runs[ids["existing"]] = ex
	rn := base(ids["running"], importjob.StatusRunning)
	rn.Phase, rn.PhaseIndex, rn.Report = "content", 7, importReport(wpimport.ModeEmpty)
	rn.Progress = []string{"05:06:01 media: start", "05:06:09 content: start"}
	runs[ids["running"]] = rn
	dn := base(ids["done"], importjob.StatusCompleted)
	rep := importReport(wpimport.ModeEmpty)
	dn.Report = rep
	dn.Result = &wpimport.Result{RunID: ids["done"], Created: 19, Updated: 0, Terms: 8, Authors: 2, MediaImported: 29, MediaReused: 1, Menus: 2, Redirects: 2, LinksRewritten: 6,
		SiteMode: wpimport.ModeEmpty, Report: rep, Design: lookProfile(),
		Errors:       []wpimport.ItemError{{Kind: "media", ID: "9", Title: "https://old.example.com/wp-content/uploads/gone.jpg", Err: "HTTP 404"}},
		Warnings:     []string{"site title is Old here, Acme in WordPress"},
		URLConflicts: []wpimport.URLConflict{{URL: "/about", Target: "/about-2", Reason: "a live page answers at /about"}},
		Audit:        &wpimport.AuditResult{Checked: 40, OK: 30, Redirected: 8, Failures: []wpimport.AuditFailure{{URL: "/old/missing", Status: 404, Reason: "answers 404"}}},
		SEO: &wpimport.SEOResult{Plugin: "rankmath", Sources: []string{"live", "file:rankmath"},
			Applied: []wpimport.SEORow{{Key: "separator", Label: "Separator", Value: "–"}, {Key: "title.post", Label: "Posts title", Value: "%title% %sep% %sitename%"},
				{Key: "verify.google", Label: "Google verification code", Value: "abc123example"}},
			NotMapped: []string{"Local SEO module", "redirections (see Redirects)"}}}
	dn.EntityIDs = map[string]uuid.UUID{"77": fixedID(8)}
	dn.Redirects = []importjob.RedirectRow{{From: "/2024/05/hello", To: "/blog/hello", Code: 301}}
	runs[ids["done"]] = dn
	fl := base(ids["failed"], importjob.StatusFailed)
	fl.Error, fl.NeedsCredentials = "media: connection reset", true
	fl.Report = rep
	fl.Result = &wpimport.Result{RunID: ids["failed"], Created: 4, Failed: 1, SiteMode: wpimport.ModeEmpty, Report: rep}
	runs[ids["failed"]] = fl
	it := base(ids["interrupted"], importjob.StatusInterrupted)
	it.Report = rep
	runs[ids["interrupted"]] = it
	return runs, ids
}

func importRig(t *testing.T) (*rig, *fakeImport, map[string]uuid.UUID) {
	runs, ids := importFixtures()
	f := &fakeImport{runs: runs}
	return newRig(t, func(d *Deps) { d.Import = f }), f, ids
}

func TestImportWizardPagesGoldenAndA11y(t *testing.T) {
	g, f, ids := importRig(t)
	// A finished import into a site with content lists what would change. It
	// joins the fixtures just before its page, so the source page's history stays as is.
	existingDone := *f.runs[ids["done"]]
	existingDone.ID = fixedID(9)
	res := *existingDone.Result
	res.SiteMode = wpimport.ModeExisting
	res.SEO = &wpimport.SEOResult{Plugin: "rankmath", Would: []wpimport.SEORow{{Key: "separator", Label: "Separator", Current: "-", Value: "–"}}, NotMapped: []string{"Local SEO module"}}
	existingDone.Result = &res
	// A run with custom fields and forms joins the fixtures just before its page too.
	acfDone := *f.runs[ids["done"]]
	acfDone.ID = uuid.MustParse("00000000-0000-4000-8000-00000000000a") // fixedID stops at 9
	acfRes := *acfDone.Result
	acfRes.RunNumber = 2
	acfRes.ACF = &wpimport.ACFResult{Groups: 2, Fields: []wpimport.ACFFieldResult{
		{Group: "Listing", Label: "Price", Type: "number", Target: "listing", Status: "mapped"},
		{Group: "Listing", Label: "Phone", Type: "text", Target: "listing", Status: "mapped"},
		{Group: "Listing", Label: "Staff", Type: "repeater", Target: "listing", Status: "mapped", Rows: 41},
		{Group: "Listing", Label: "Related listings", Type: "relationship", Target: "listing", Status: "mapped", Links: 38},
		{Group: "Listing", Label: "Gallery", Type: "gallery", Target: "listing", Status: "mapped"},
		{Group: "Sections", Label: "Page sections", Type: "flexible_content", Target: "page", Status: "mapped", Items: 6, Rows: 14},
		{Group: "Sections", Label: "Nested blocks", Type: "flexible_content", Target: "page", Status: "partly",
			Note: "nested repeaters and flexible content inside rows are stored as text"},
		{Group: "Sections", Label: "Map", Type: "google_map", Target: "page", Status: "skipped", Note: "a property map of another type exists; field skipped"},
	}}
	acfRes.Forms = &wpimport.FormsResult{Found: 3, Created: 3, ShortcodesReplaced: 7, PagesWithShortcodes: 6, EntriesCreated: 14,
		Notes: []string{"Entries are only copied for Gravity Forms."}, Forms: []wpimport.FormResult{
			{Title: "Contact", Slug: "contact", Status: "imported", Fields: 5, Plugin: wpimport.PluginCF7, Via: wpimport.ViaREST, Notify: "site admin"},
			{Title: "Quote request", Slug: "quote-request", Status: "partly", Fields: 4, Plugin: wpimport.PluginGF, Via: wpimport.ViaExport, Notify: wpimport.NotifyRecipient, Rules: 2, Entries: 14,
				Dropped: []string{"1 conditional rule not carried"}},
			{Title: "Newsletter", Slug: "newsletter", Status: "imported", Fields: 2, Plugin: wpimport.PluginWPForms, Via: wpimport.ViaWXR, Notify: "site admin"},
		}}
	acfDone.Result = &acfRes
	// A scanned run that found three form plugins joins the fixtures before its page.
	formsScanned := *f.runs[ids["scanned"]]
	formsScanned.ID = uuid.MustParse("00000000-0000-4000-8000-00000000000b")
	formsRep := *formsScanned.Report
	formsRep.FormSources = []wpimport.FormSource{
		{Plugin: wpimport.PluginCF7, Count: 2, Via: wpimport.ViaREST},
		{Plugin: wpimport.PluginGF, Count: 2, Via: wpimport.ViaREST},
		{Plugin: wpimport.PluginWPForms, Count: 1, Via: wpimport.ViaExport},
	}
	formsScanned.Report = &formsRep
	f.runs[formsScanned.ID] = &formsScanned
	// A run that imported redirect rules and kept one page as a draft.
	redirDone := *f.runs[ids["done"]]
	redirDone.ID = uuid.MustParse("00000000-0000-4000-8000-00000000000c")
	redirRes := *redirDone.Result
	redirRes.RunNumber = 3
	redirRes.RedirectRules = &wpimport.RedirectRulesResult{Added: 42, Updated: 3, Unchanged: 120,
		ByOrigin:     map[string]int{"Redirection file": 165, wpimport.OriginOldSite: 3},
		External:     []wpimport.RedirectTarget{{Source: "/shop", Target: "https://shop.example.org/"}, {Source: "/docs", Target: "https://docs.example.net/start"}},
		OverLimit:    1240,
		UnknownShape: map[string]int{wpimport.OriginRankMath: 3},
		Skipped: []wpimport.RedirectSkip{{Source: "^/blog/(.*)$", Reason: "regex rule"}, {Source: "/gone", Reason: "410 action"},
			{Source: "/search", Reason: "query match"}, {Source: "/contact-us", Reason: wpimport.KeptOwner}, {Source: "/old", Reason: wpimport.KeptOwner}},
		KeptDrafts: []wpimport.KeptDraft{{Path: "/old-services", Target: "/services", EntityID: uuid.MustParse("00000000-0000-4000-8000-0000000000d1")}},
		Probe:      &wpimport.ProbeResult{Checked: 61, Added: 3, Unreachable: 2}}
	redirDone.Result = &redirRes
	// A run whose Menus card shows the headline, the table and a mega-menu note.
	menusDone := *f.runs[ids["done"]]
	menusDone.ID = uuid.MustParse("00000000-0000-4000-8000-00000000000d")
	menusRes := *menusDone.Result
	menusRes.Menus = 3
	menusRes.MenuReport = &wpimport.MenuResult{Menus: []wpimport.MenuPlacement{
		{Name: "Main", Location: "header", From: "top-menu", Items: 12},
		{Name: "Footer", Location: "footer", From: "footer", Items: 6},
		{Name: "Mega", Items: 30, Mega: []string{"Max Mega Menu"}, LayoutRemoved: []string{"Columns", "Row"}},
	}}
	menusDone.Result = &menusRes
	// A scan that failed before its report is shown on the source step.
	scanFailed := &importjob.Run{ID: uuid.MustParse("00000000-0000-4000-8000-00000000000e"), Status: importjob.StatusFailed, Kind: importjob.KindREST,
		URL: "https://old.example.com", User: "admin", Started: f.runs[ids["done"]].Started, Error: "WordPress refused the application password.", Options: importjob.DefaultOptions()}
	// A scan read without an application password: menus were not read.
	noPassword := *f.runs[ids["scanned"]]
	noPassword.ID = uuid.MustParse("00000000-0000-4000-8000-00000000000f")
	noPasswordRep := *noPassword.Report
	noPasswordRep.NoAppPassword = true
	noPassword.Report = &noPasswordRep
	pages := []struct{ name, path string }{
		{"source", "/admin/settings/import/wordpress"},
		{"source-resync", "/admin/settings/import/wordpress?from=" + ids["done"].String()},
		{"scanning", "/admin/settings/import/wordpress/" + ids["scanning"].String()},
		{"scan-empty", "/admin/settings/import/wordpress/" + ids["scanned"].String()},
		{"scan-existing", "/admin/settings/import/wordpress/" + ids["existing"].String()},
		{"options", "/admin/settings/import/wordpress/" + ids["scanned"].String() + "/options"},
		{"options-existing", "/admin/settings/import/wordpress/" + ids["existing"].String() + "/options"},
		{"options-forms", "/admin/settings/import/wordpress/" + formsScanned.ID.String() + "/options"},
		{"running", "/admin/settings/import/wordpress/" + ids["running"].String()},
		{"report", "/admin/settings/import/wordpress/" + ids["done"].String()},
		{"report-existing", "/admin/settings/import/wordpress/" + existingDone.ID.String()},
		{"report-failed", "/admin/settings/import/wordpress/" + ids["failed"].String()},
		{"report-interrupted", "/admin/settings/import/wordpress/" + ids["interrupted"].String()},
		{"report-acf", "/admin/settings/import/wordpress/" + acfDone.ID.String()},
		{"report-redirects", "/admin/settings/import/wordpress/" + redirDone.ID.String()},
		{"report-menus", "/admin/settings/import/wordpress/" + menusDone.ID.String()},
		{"source-scan-failed", "/admin/settings/import/wordpress/" + scanFailed.ID.String()},
		{"scan-no-password", "/admin/settings/import/wordpress/" + noPassword.ID.String()},
	}
	for _, p := range pages {
		if p.name == "report-existing" {
			f.runs[existingDone.ID] = &existingDone
		}
		if p.name == "report-acf" {
			f.runs[acfDone.ID] = &acfDone
		}
		if p.name == "report-redirects" {
			f.runs[redirDone.ID] = &redirDone
		}
		if p.name == "report-menus" {
			f.runs[menusDone.ID] = &menusDone
		}
		if p.name == "source-scan-failed" {
			f.runs[scanFailed.ID] = scanFailed
		}
		if p.name == "scan-no-password" {
			f.runs[noPassword.ID] = &noPassword
		}
		rec := g.do("GET", p.path, "owner-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", p.name, rec.Code, rec.Body.String())
		}
		body := normalizePage(rec.Body.String())
		if p.name == "report-redirects" && !strings.Contains(body, "/shop -&gt; https://shop.example.org/ (external)") {
			t.Error("report-redirects: an external line must name its source and target")
		}
		compareGolden(t, "pages/import-"+p.name+".html", body)
		if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
			t.Errorf("%s a11y: %s", p.name, strings.Join(issues, "; "))
		}
		if p.name == "report-menus" {
			start := strings.Index(body, `id="import-extra-0"`)
			if start < 0 {
				t.Fatalf("no Menus card in the report: %.300s", body)
			}
			card := body[start:]
			first := strings.Index(card, "<p")
			if first < 0 || !strings.HasPrefix(card[first:], "<p>3 menus imported, 2 placed in a theme location.</p>") {
				t.Errorf("the Menus card does not open with its summary: %.200s", card)
			}
			if !strings.Contains(card[strings.Index(card, "</table>"):], `<p class="hm-muted">Mega: 2 mega-menu layout items removed (Columns, Row); their links moved up</p>`) {
				t.Errorf("the layout-removed note is not shown after the table: %.600s", card)
			}
			if !strings.Contains(card, `<p class="hm-muted">This run: `) {
				t.Errorf("a run whose only card has a table lost the run headline: %.400s", card)
			}
		}
	}
}

func TestImportScanningCalloutShowsThePhase(t *testing.T) {
	g, _, ids := importRig(t)
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanning"].String(), "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "Now: Reading the source.") {
		t.Errorf("the scanning callout keeps the live phase: %s", body)
	}
}

func TestImportReadPathsNeedNoJavaScript(t *testing.T) {
	g, _, ids := importRig(t)
	// A running page reloads itself without JS (a <noscript> meta refresh) and
	// still has a plain link; with JS htmx polls the same address.
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["running"].String(), "owner-token", nil, nil).Body.String()
	for _, want := range []string{`<noscript><meta http-equiv="refresh" content="3"></noscript>`, `hx-trigger="every 3s"`, `hm-meter`, `hm-tracker`} {
		if !strings.Contains(body, want) {
			t.Errorf("running page lacks %q", want)
		}
	}
	if strings.Contains(body, "<progress") || strings.Contains(body, "This page refreshes") {
		t.Error("running page keeps the old progress bar or refresh line")
	}
	// Stop leads to a confirm page, and only its POST cancels.
	if !strings.Contains(body, `href="/admin/settings/import/wordpress/`+ids["running"].String()+`/cancel"`) || !strings.Contains(body, "hm-btn--danger") {
		t.Error("Stop the import is not a danger link to the confirm page")
	}
	if b := g.do("GET", "/admin/settings/import/wordpress/"+ids["running"].String()+"/cancel", "owner-token", nil, nil).Body.String(); !strings.Contains(b, "Stop the import?") || !strings.Contains(b, `<form method="post"`) {
		t.Error("cancel confirm page")
	}
	// Every mutation is a real form post (no JS needed).
	for _, p := range []string{"/admin/settings/import/wordpress", "/admin/settings/import/wordpress/" + ids["scanned"].String() + "/options", "/admin/settings/import/wordpress/" + ids["failed"].String()} {
		if b := g.do("GET", p, "owner-token", nil, nil).Body.String(); !strings.Contains(b, `<form method="post"`) {
			t.Errorf("%s has no form", p)
		}
	}
	// A page that is finished is not refreshed.
	if b := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String(); strings.Contains(b, "http-equiv") {
		t.Error("report page refreshes")
	}
	// A poll that finds the run in another state moves the whole page.
	rec := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String()+"?poll=running", "owner-token", nil, map[string]string{"HX-Request": "true", "HX-Target": "import-progress"})
	if rec.Header().Get("HX-Redirect") != "/admin/settings/import/wordpress/"+ids["done"].String() {
		t.Errorf("poll of a finished run: %d %v", rec.Code, rec.Header())
	}
	rec = g.do("GET", "/admin/settings/import/wordpress/"+ids["running"].String()+"?poll=running", "owner-token", nil, map[string]string{"HX-Request": "true", "HX-Target": "import-progress"})
	if rec.Code != 200 || rec.Header().Get("HX-Redirect") != "" || strings.Contains(rec.Body.String(), "<html") {
		t.Errorf("poll of a running run answers the fragment: %d", rec.Code)
	}
}

func TestImportReportLinks(t *testing.T) {
	g, _, ids := importRig(t)
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	for _, want := range []string{
		`href="/admin/entities/` + fixedID(8).String() + `/edit"`, // low-fidelity page links to its edit screen
		`href="/old/missing"`, // an audit failure links to the address
		`href="/2024/05/hello"`,
		`/admin/settings/import/wordpress?from=` + ids["done"].String(), // re-sync
		"HTTP 404", "answers 404",
		`href="/admin/settings/import/wordpress/` + ids["done"].String() + `/look"`, // the look step
		"matched from Astra",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	// A run that did not finish never offers the look step.
	for _, id := range []uuid.UUID{ids["failed"], ids["interrupted"]} {
		if body := g.do("GET", "/admin/settings/import/wordpress/"+id.String(), "owner-token", nil, nil).Body.String(); strings.Contains(body, "/look") {
			t.Errorf("run %s offers the look step", id)
		}
	}
}

func TestImportReportAnalytics(t *testing.T) {
	g, f, ids := importRig(t)
	withAnalytics := func(a *wpimport.AnalyticsResult) uuid.UUID {
		run := *f.runs[ids["done"]]
		run.ID = uuid.New()
		res := *run.Result
		res.Analytics = a
		run.Result = &res
		f.runs[run.ID] = &run
		return run.ID
	}
	get := func(id uuid.UUID) string {
		return g.do("GET", "/admin/settings/import/wordpress/"+id.String(), "owner-token", nil, nil).Body.String()
	}
	found := get(withAnalytics(&wpimport.AnalyticsResult{Tags: []wpimport.AnalyticsTag{{Kind: "gtm", ID: "GTM-ABC123"}, {Kind: "ga4", ID: "G-ABC123XYZ9"}}}))
	for _, want := range []string{`id="analytics"`, "Google Tag Manager", "GTM-ABC123", "Google Analytics 4", "G-ABC123XYZ9", `href="/admin/settings/tracking"`} {
		if !strings.Contains(found, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if body := get(withAnalytics(&wpimport.AnalyticsResult{Unchecked: true})); !strings.Contains(body, "could not be checked") || !strings.Contains(body, `href="/admin/settings/tracking"`) {
		t.Error("unchecked run does not say the tags could not be checked")
	}
	if body := get(ids["done"]); strings.Contains(body, `id="analytics"`) {
		t.Error("a run without analytics shows the card")
	}
}

func TestImportIsOwnerOnlyAndNeedsAService(t *testing.T) {
	g, _, ids := importRig(t)
	for _, p := range []string{"/admin/settings/import/wordpress", "/admin/settings/import/wordpress/" + ids["done"].String(), "/admin/settings/import/wordpress/" + ids["scanned"].String() + "/options", "/admin/settings/import/wordpress/" + ids["done"].String() + "/look"} {
		if rec := g.do("GET", p, "editor-token", nil, nil); rec.Code != http.StatusForbidden {
			t.Errorf("editor GET %s = %d", p, rec.Code)
		}
		if rec := g.do("GET", p, "", nil, nil); rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/admin/login") {
			t.Errorf("signed out GET %s = %d", p, rec.Code)
		}
	}
	for _, p := range []string{"/admin/settings/import/wordpress", "/admin/settings/import/wordpress/" + ids["scanned"].String() + "/start", "/admin/settings/import/wordpress/" + ids["failed"].String() + "/resume", "/admin/settings/import/wordpress/" + ids["running"].String() + "/cancel", "/admin/settings/import/wordpress/" + ids["done"].String() + "/look"} {
		if rec := g.do("POST", p, "editor-token", url.Values{"kind": {"rest"}}, nil); rec.Code != http.StatusForbidden {
			t.Errorf("editor POST %s = %d", p, rec.Code)
		}
	}
	none := newRig(t)
	if rec := none.do("GET", "/admin/settings/import/wordpress", "owner-token", nil, nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("without a service: %d", rec.Code)
	}
	if rec := g.do("GET", "/admin/settings/import/wordpress/not-an-id", "owner-token", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("bad id: %d", rec.Code)
	}
}

func TestImportSourceNeverEchoesThePassword(t *testing.T) {
	g, f, _ := importRig(t)
	f.err = &importjob.ValidationError{Field: "url", Message: "Enter a web address such as https://old-site.example.com."}
	const pw = "abcd EFGH 1234 ijkl"
	rec := g.do("POST", "/admin/settings/import/wordpress", "owner-token", url.Values{"kind": {"rest"}, "url": {"nope"}, "user": {"admin"}, "password": {pw}}, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("code %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, pw) || strings.Contains(body, "EFGH") {
		t.Fatal("the password is in the response")
	}
	if !strings.Contains(body, "Enter a web address") || !strings.Contains(body, `value="admin"`) {
		t.Errorf("error or username missing")
	}
	f.err = nil
	rec = g.do("POST", "/admin/settings/import/wordpress", "owner-token", url.Values{"kind": {"rest"}, "url": {"https://old.example.com"}, "user": {"admin"}, "password": {pw}}, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/settings/import/wordpress/"+fixedID(1).String() {
		t.Fatalf("begin: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if len(f.began) != 1 || f.began[0].Password != pw || f.began[0].URL != "https://old.example.com" {
		t.Errorf("source: %+v", f.began)
	}
}

func TestImportPrivateHostOverrideIsNotOnTheWeb(t *testing.T) {
	// Neither what the form can send nor what the service takes names it.
	for _, v := range []any{importjob.Source{}, importjob.Options{}} {
		typ := reflect.TypeOf(v)
		for i := range typ.NumField() {
			n := strings.ToLower(typ.Field(i).Name)
			if strings.Contains(n, "private") || strings.Contains(n, "allow") || strings.Contains(n, "ssrf") {
				t.Errorf("%s.%s looks like the private-host override", typ.Name(), typ.Field(i).Name)
			}
		}
	}
	for _, m := range []string{"AllowPrivate", "AllowPrivateHosts"} {
		if _, ok := reflect.TypeOf((*ImportService)(nil)).Elem().MethodByName(m); ok {
			t.Errorf("ImportService has %s", m)
		}
	}
	g, f, ids := importRig(t)
	g.do("POST", "/admin/settings/import/wordpress", "owner-token", url.Values{"kind": {"rest"}, "url": {"http://127.0.0.1"}, "allow_private": {"1"}, "allow_private_hosts": {"true"}}, nil)
	g.do("POST", "/admin/settings/import/wordpress/"+ids["scanned"].String()+"/start", "owner-token", url.Values{"types": {"post"}, "allow_private": {"1"}}, nil)
	if len(f.began) != 1 || len(f.started) != 1 {
		t.Fatalf("began %d started %d", len(f.began), len(f.started))
	}
}

func TestImportStartOptions(t *testing.T) {
	g, f, ids := importRig(t)
	rec := g.do("POST", "/admin/settings/import/wordpress/"+ids["scanned"].String()+"/start", "owner-token",
		url.Values{"types": {"post", "page", "bogus"}, "menus": {"1"}, "media": {"1"}, "seo_live": {"1"}, "probe_redirects": {"1"}, "patterns": {"keep"}}, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start: %d", rec.Code)
	}
	want := importjob.Options{Types: []string{"post", "page"}, Menus: true, Media: true, KeepPatterns: true, NoForms: true}
	if len(f.started) != 1 || !reflect.DeepEqual(f.started[0], want) {
		t.Errorf("options %+v, want %+v", f.started, want)
	}
	// Forms on, entries on: only booleans reach the options.
	g.do("POST", "/admin/settings/import/wordpress/"+ids["scanned"].String()+"/start", "owner-token",
		url.Values{"types": {"post"}, "forms": {"1"}, "form_entries": {"1"}}, nil)
	if got := f.started[len(f.started)-1]; got.NoForms || !got.FormEntries || got.FormFiles != 0 {
		t.Errorf("forms options %+v", got)
	}
	// Bring back items I deleted reaches the options.
	g.do("POST", "/admin/settings/import/wordpress/"+ids["scanned"].String()+"/start", "owner-token",
		url.Values{"types": {"post"}, "restore_deleted": {"1"}}, nil)
	if got := f.started[len(f.started)-1]; !got.RestoreDeleted {
		t.Errorf("restore_deleted options %+v", got)
	}
	// Nothing chosen: the form comes back.
	rec = g.do("POST", "/admin/settings/import/wordpress/"+ids["scanned"].String()+"/start", "owner-token", url.Values{"menus": {"1"}}, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Choose at least one kind of content") {
		t.Errorf("empty choice: %d", rec.Code)
	}
	// A site with content never takes WordPress's structure, whatever is posted.
	g.do("POST", "/admin/settings/import/wordpress/"+ids["existing"].String()+"/start", "owner-token", url.Values{"types": {"post"}, "patterns": {"wordpress"}}, nil)
	if got := f.started[len(f.started)-1]; !got.KeepPatterns {
		t.Errorf("existing site options %+v", got)
	}
}

func TestImportResumeAndCancel(t *testing.T) {
	g, f, ids := importRig(t)
	if rec := g.do("POST", "/admin/settings/import/wordpress/"+ids["running"].String()+"/cancel", "owner-token", url.Values{}, nil); rec.Code != http.StatusSeeOther || f.cancels != 1 {
		t.Errorf("cancel: %d %d", rec.Code, f.cancels)
	}
	// Resume with a re-entered password (multipart, as the page posts it).
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrfValue) // first part, as the form's hidden field sends it
	_ = mw.WriteField("password", "new-secret-pass")
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/settings/import/wordpress/"+ids["failed"].String()+"/resume", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""}) // the token is the first body part
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || len(f.resumed) != 1 || f.resumed[0] == nil || f.resumed[0].Password != "new-secret-pass" {
		t.Errorf("resume: %d %+v", rec.Code, f.resumed)
	}
	// An oversized upload is refused before anything reads it.
	req = httptest.NewRequest("POST", "/admin/settings/import/wordpress", strings.NewReader("x"))
	req.ContentLength = importBodyLimit + 1
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	rec = httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized: %d", rec.Code)
	}
	// The options form takes only a small settings file: a WXR-sized body is refused too.
	req = httptest.NewRequest("POST", "/admin/settings/import/wordpress/"+ids["failed"].String()+"/start", strings.NewReader("x"))
	req.ContentLength = importFormLimit + 1
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	rec = httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "Settings files") {
		t.Errorf("oversized start: %d %s", rec.Code, rec.Body.String())
	}
	// Resume re-uploads the export, so it keeps the WXR cap: a body past the
	// settings cap still reaches the handler.
	req = httptest.NewRequest("POST", "/admin/settings/import/wordpress/"+ids["failed"].String()+"/resume", strings.NewReader("x"))
	req.ContentLength = importFormLimit + 1
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	rec = httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	if rec.Code == http.StatusRequestEntityTooLarge {
		t.Errorf("resume was capped like a settings form: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSetupContentCanChooseWordPress(t *testing.T) {
	t.Parallel()

	g := newSetupRig(t)
	g.count.n = 1
	body := g.do("GET", "/admin/setup/content", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `value="wordpress"`) || !strings.Contains(body, "Import from WordPress") {
		t.Fatalf("the onboarding choice is missing:\n%s", body)
	}
	rec := g.do("POST", "/admin/setup/content", "owner-token", url.Values{"content": {"wordpress"}}, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/settings/import/wordpress" || g.site.cfg.SetupCompletedAt == nil {
		t.Errorf("choice: %d %s done=%v", rec.Code, rec.Header().Get("Location"), g.site.cfg.SetupCompletedAt != nil)
	}
	if g.starter.opts.SiteName != "" {
		t.Error("starter content was installed")
	}
}

func TestImportIsReachableFromSettingsForOwnersOnly(t *testing.T) {
	g, _, _ := importRig(t)
	if b := g.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String(); !strings.Contains(b, `href="/admin/settings"`) {
		t.Error("owner sidebar lacks the Settings link")
	}
	if b := g.do("GET", "/admin/profile", "editor-token", nil, nil).Body.String(); strings.Contains(b, `/admin/settings/import/wordpress`) {
		t.Error("editor sidebar shows the import link")
	}
}

// Whatever the old site says is text: hostile strings never become markup or
// an off-site link on the scan and report pages.
func TestImportPagesEscapeHostileSourceStrings(t *testing.T) {
	g, f, ids := importRig(t)
	const evil = `<script>alert(1)</script>`
	for _, id := range []uuid.UUID{ids["scanned"], ids["done"]} {
		r := f.runs[id]
		rep := *r.Report
		rep.Site.Title = evil
		rep.UnsupportedPlugins = []string{evil}
		rep.Shortcodes = map[string]int{evil: 1}
		rep.ShortcodesConverted = map[string]int{evil: 1}
		rep.PageBuilders = []string{evil}
		rep.LowFidelity = []wpimport.ItemNote{{ID: "77", Type: evil, Title: evil, Reason: evil}}
		r.Report = &rep
		r.Error = evil
		if r.Result != nil {
			res := *r.Result
			res.Report = &rep
			res.Errors = []wpimport.ItemError{{Kind: evil, ID: "9", Title: evil, Err: evil}}
			res.URLConflicts = []wpimport.URLConflict{{URL: "javascript:alert(1)", Target: "//evil.example/x", Reason: evil}}
			res.Audit = &wpimport.AuditResult{Checked: 1, Failures: []wpimport.AuditFailure{{URL: "//evil.example/x", Status: 404, Reason: evil}}}
			res.SEO = &wpimport.SEOResult{Applied: []wpimport.SEORow{{Key: "k", Label: evil, Value: evil}}, Would: []wpimport.SEORow{{Key: "k", Label: evil, Current: evil, Value: evil}}, NotMapped: []string{evil}}
			r.Result = &res
		}
		body := g.do("GET", "/admin/settings/import/wordpress/"+id.String(), "owner-token", nil, nil).Body.String()
		if strings.Contains(body, evil) {
			t.Errorf("run %s: an unescaped <script> reached the page", id)
		}
		for _, bad := range []string{`href="javascript:`, `href="//evil`, `src="javascript:`} {
			if strings.Contains(body, bad) {
				t.Errorf("run %s: the page links to %s", id, bad)
			}
		}
	}
}

// A form plugin's record the import leaves out on purpose is not counted among
// the addresses that do not resolve: the report lists it apart.
func TestImportReportListsLeftOutAddresses(t *testing.T) {
	g, f, ids := importRig(t)
	r := f.runs[ids["done"]]
	res := *r.Result
	res.Audit = &wpimport.AuditResult{Checked: 3, OK: 2, LeftOut: []wpimport.AuditFailure{
		{URL: "/metform-form/tree-pruning-enquiry/", Status: 404, Reason: "MetForm form, not a page: left out on purpose"}}}
	r.Result = &res
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Left out on purpose", "<h3>Addresses left out on purpose</h3>",
		"<li>/metform-form/tree-pruning-enquiry/ <span class=\"hm-muted\">MetForm form, not a page: left out on purpose</span></li>"} {
		if !strings.Contains(body, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if strings.Contains(body, "Addresses that do not resolve") {
		t.Error("the left-out address is listed as not resolving")
	}
}

// The import wizard's multipart forms never take the CSRF token from the URL.
func TestImportWizardCSRFNeverFromQuery(t *testing.T) {
	g, _, ids := importRig(t)
	post := func(target string, tokenFirst bool) int {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		if tokenFirst {
			_ = mw.WriteField("_csrf", csrfValue)
		}
		_ = mw.WriteField("password", "new-secret-pass")
		_ = mw.Close()
		req := httptest.NewRequest("POST", target, &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
		g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
		rec := httptest.NewRecorder()
		g.h.ServeHTTP(rec, req)
		return rec.Code
	}
	resume := "/admin/settings/import/wordpress/" + ids["failed"].String() + "/resume"
	look := "/admin/settings/import/wordpress/" + ids["done"].String() + "/look"
	for _, target := range []string{resume, look} {
		if got := post(target+"?_csrf="+csrfValue, false); got != http.StatusForbidden {
			t.Errorf("token in the query string of %s: %d, want 403", target, got)
		}
	}
	if got := post(resume, true); got != http.StatusSeeOther {
		t.Errorf("token as the first part: %d, want 303", got)
	}
	body := g.do("GET", "/admin/settings/import/wordpress", "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "_csrf=") {
		t.Error("the import form puts the token in its action URL")
	}
}

func TestImportScanShowsStatsAndFidelityBar(t *testing.T) {
	g, _, ids := importRig(t)
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["existing"].String(), "owner-token", nil, nil).Body.String()
	for _, want := range []string{"hm-statgrid", "hm-catbar", "Expected fidelity", "Without changes", "Need a look"} {
		if !strings.Contains(body, want) {
			t.Errorf("scan page lacks %q", want)
		}
	}
	for _, want := range []string{"Shortcodes converted", "[caption] × 3", "These become blocks on import."} {
		if !strings.Contains(body, want) {
			t.Errorf("scan page lacks %q", want)
		}
	}
	if strings.Index(body, "Shortcodes converted") > strings.Index(body, "Shortcodes left in text") {
		t.Error("the converted row comes directly above the left-in-text row")
	}
	// The percent lives in the fidelity card, and no statcard sits inside a card.
	fid := body[strings.Index(body, `id="fidelity"`):]
	if strings.Contains(fid, "hm-ring") || strings.Contains(body, "hm-statcard--ring") {
		t.Error("the fidelity percent belongs in the fidelity card as text above the bar, not as a ring or in the stats row")
	}
	if i := strings.Index(body, `id="counts"`); i < strings.Index(body, "hm-statgrid") {
		t.Error("the stats row comes before, not inside, the counts card")
	}
	if scanFidelityText(adminEnglish(), wpimport.Fidelity{}) != "" {
		t.Error("an empty scan has no fidelity sentence, so no 0% is shown")
	}
	if bar := scanFidelity(adminEnglish(), wpimport.Fidelity{}); len(bar.Segs()) != 0 || len(bar.Segments) != 3 {
		t.Errorf("empty fidelity: %d segments on the bar, %d in the legend", len(bar.Segs()), len(bar.Segments))
	}
}

func TestImportScanShortcodesConvertedNone(t *testing.T) {
	g, f, ids := importRig(t)
	rep := *f.runs[ids["scanned"]].Report
	rep.ShortcodesConverted = nil
	f.runs[ids["scanned"]].Report = &rep
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String(), "owner-token", nil, nil).Body.String()
	i := strings.Index(body, "Shortcodes converted")
	if i < 0 {
		t.Fatal("scan page lacks the Shortcodes converted row")
	}
	if row := body[i:]; !strings.Contains(row[:min(len(row), 200)], "None") || strings.Contains(body, "These become blocks on import.") {
		t.Errorf("an empty converted row shows None and no note: %.200s", row)
	}
}

func TestImportReportLeadsWithStatsAndFailures(t *testing.T) {
	g, _, ids := importRig(t)
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	order := []string{"hm-statgrid", `id="errors"`, `id="audit"`, "hm-catbar", `id="redirects"`, `id="low"`, `id="summary"`}
	last := -1
	for _, want := range order {
		i := strings.Index(body, want)
		if i < 0 || i < last {
			t.Fatalf("%q out of order or missing (at %d, after %d)", want, i, last)
		}
		last = i
	}
	if strings.Contains(body, "answer directly,") {
		t.Error("the audit prose sentence is back")
	}
}

func TestImportSourceCardFootsAndTrend(t *testing.T) {
	g, _, _ := importRig(t)
	body := g.do("GET", "/admin/settings/import/wordpress", "owner-token", nil, nil).Body.String()
	if n := strings.Count(body, `<footer class="hm-card__foot`); n != 2 {
		t.Errorf("%d footers, want 2: one inside each source card, of which one shows", n)
	}
	for _, want := range []string{"hm-tracker", `id="kind-0"`, `id="kind-1"`, `id="rest"`, `id="wxr-card"`, "hm-import__source"} {
		if !strings.Contains(body, want) {
			t.Errorf("source page lacks %q", want)
		}
	}
	// Both cards are in the markup: with JS or :has() missing, nothing is hidden.
	if strings.Contains(body, "display: none") {
		t.Error("the page hides a card inline")
	}
}

func TestImportOptionsAreGroupedIntoCards(t *testing.T) {
	g, _, ids := importRig(t)
	for _, id := range []string{"scanned", "existing"} {
		body := g.do("GET", "/admin/settings/import/wordpress/"+ids[id].String()+"/options", "owner-token", nil, nil).Body.String()
		for _, title := range []string{"Content", "Files", "URLs", "Redirects", "Re-import"} {
			if !strings.Contains(body, `<h2 class="hm-card__title" id="opt-`) || !strings.Contains(body, ">"+title+"</h2>") {
				t.Errorf("%s: no %q card", id, title)
			}
		}
		if n := strings.Count(body, `<footer class="hm-card__foot`); n != 1 {
			t.Errorf("%s: %d footers, want 1", id, n)
		}
	}
}

// The Stop confirm only asks about a run that can be stopped, and asking
// never stops it.
func TestImportCancelConfirmChecksTheRun(t *testing.T) {
	g, f, ids := importRig(t)
	base := "/admin/settings/import/wordpress/"
	rec := g.do("GET", base+ids["running"].String()+"/cancel", "owner-token", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Stop the import?") {
		t.Errorf("running run: %d", rec.Code)
	}
	if f.cancels != 0 || f.runs[ids["running"]].Status != importjob.StatusRunning {
		t.Errorf("GET must leave the run running: cancels=%d status=%s", f.cancels, f.runs[ids["running"]].Status)
	}
	rec = g.do("GET", base+ids["done"].String()+"/cancel", "owner-token", nil, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != base+ids["done"].String() {
		t.Errorf("finished run: %d to %q, want a redirect to the run", rec.Code, rec.Header().Get("Location"))
	}
	if rec := g.do("GET", base+uuid.NewString()+"/cancel", "owner-token", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown run: %d, want 404", rec.Code)
	}
}

// importStartMultipart posts the options form as multipart: token first, then
// the fields, then an optional settings file.
func importStartMultipart(g *rig, id uuid.UUID, file string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrfValue)
	_ = mw.WriteField("types", "post")
	_ = mw.WriteField("seo_live", "1")
	if file != "" {
		part, _ := mw.CreateFormFile("seo_file", "settings.json")
		_, _ = part.Write([]byte(file))
	}
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/settings/import/wordpress/"+id.String()+"/start", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	return rec
}

// importStartRedirects posts the options form with a redirects file; probe
// adds the old-site check switch.
func importStartRedirects(g *rig, id uuid.UUID, file string, probe bool) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrfValue)
	_ = mw.WriteField("types", "post")
	if probe {
		_ = mw.WriteField("probe_redirects", "1")
	}
	if file != "" {
		part, _ := mw.CreateFormFile("redirects_file", "redirects.json")
		_, _ = part.Write([]byte(file))
	}
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/settings/import/wordpress/"+id.String()+"/start", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	return rec
}

func TestImportStartRedirectsFile(t *testing.T) {
	g, f, ids := importRig(t)
	good, err := os.ReadFile("../wpimport/testdata/redirects/redirection.json")
	if err != nil {
		t.Fatal(err)
	}
	if rec := importStartRedirects(g, ids["scanned"], string(good), true); rec.Code != http.StatusSeeOther {
		t.Fatalf("valid file: %d", rec.Code)
	}
	if len(f.started) != 1 || f.started[0].NoProbeRedirects || f.redirectFiles[0] == nil || len(f.redirectFiles[0].Rules) == 0 {
		t.Fatalf("started %+v file %+v", f.started, f.redirectFiles)
	}
	// No file and the switch off: no rules, no probe.
	if rec := importStartRedirects(g, ids["scanned"], "", false); rec.Code != http.StatusSeeOther || f.redirectFiles[1] != nil || !f.started[1].NoProbeRedirects {
		t.Fatalf("no file: %d %+v %+v", rec.Code, f.started, f.redirectFiles)
	}
	// Garbage and oversized files are refused before anything starts.
	for name, file := range map[string]string{"garbage": "not a redirects file", "oversized": `{"redirects":"` + strings.Repeat("a", wpimport.MaxRedirectsFileBytes) + `"}`} {
		rec := importStartRedirects(g, ids["scanned"], file, true)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not a supported redirects file") {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if len(f.started) != 2 {
		t.Errorf("refused files started a run: %d", len(f.started))
	}
}

func TestImportStartSEOFile(t *testing.T) {
	g, f, ids := importRig(t)
	rm := `{"modules":["x"],"settings":{"titles":{"title_separator":"-"}}}`
	if rec := importStartMultipart(g, ids["scanned"], rm); rec.Code != http.StatusSeeOther {
		t.Fatalf("multipart start: %d", rec.Code)
	}
	if len(f.started) != 1 || f.started[0].NoSEOLive || f.seoFiles[0] == nil || f.seoFiles[0].Plugin != "rankmath" {
		t.Fatalf("started %+v file %+v", f.started, f.seoFiles)
	}
	// No file: the run starts without one.
	if rec := importStartMultipart(g, ids["scanned"], ""); rec.Code != http.StatusSeeOther || f.seoFiles[1] != nil {
		t.Fatalf("no file: %d %+v", rec.Code, f.seoFiles)
	}
	// Switch off posts nothing: live read off.
	g.do("POST", "/admin/settings/import/wordpress/"+ids["scanned"].String()+"/start", "owner-token", url.Values{"types": {"post"}}, nil)
	if !f.started[2].NoSEOLive {
		t.Errorf("switch off: %+v", f.started[2])
	}
	// Garbage and oversized files are refused before anything starts.
	for name, file := range map[string]string{"garbage": "not a settings file", "oversized": `{"settings":"` + strings.Repeat("a", wpimport.MaxSEOFileBytes) + `"}`} {
		rec := importStartMultipart(g, ids["scanned"], file)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not a supported settings file") {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if len(f.started) != 3 {
		t.Errorf("a refused file still started a run: %d", len(f.started))
	}
}

// formUpload is one file of the options form's form_files input.
type formUpload struct{ name, body string }

// importStartForms posts the options form with form export files.
func importStartForms(g *rig, id uuid.UUID, files ...formUpload) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("_csrf", csrfValue)
	_ = mw.WriteField("types", "post")
	_ = mw.WriteField("forms", "1")
	for _, fu := range files {
		part, _ := mw.CreateFormFile("form_files", fu.name)
		_, _ = part.Write([]byte(fu.body))
	}
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/settings/import/wordpress/"+id.String()+"/start", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	g.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	return rec
}

// The options template words the form file caps by hand; they must follow the real ones.
func TestImportOptionsFormFileCapsMatch(t *testing.T) {
	if wpimport.MaxFormFileBytes != 1<<20 || wpimport.MaxFormFiles != 8 {
		t.Fatalf("caps changed to %d bytes, %d files: update the options.html help and data-hm-max-mb", wpimport.MaxFormFileBytes, wpimport.MaxFormFiles)
	}
}

func TestImportStartFormFiles(t *testing.T) {
	g, f, ids := importRig(t)
	gf, err := os.ReadFile("../wpimport/testdata/forms/gf-export.json")
	if err != nil {
		t.Fatal(err)
	}
	if rec := importStartForms(g, ids["scanned"], formUpload{"contact.json", string(gf)}); rec.Code != http.StatusSeeOther {
		t.Fatalf("valid export: %d", rec.Code)
	}
	if len(f.started) != 1 || f.started[0].FormFiles != 1 || f.started[0].FormEntries || f.started[0].NoForms {
		t.Fatalf("options %+v", f.started)
	}
	if up := f.formUploads[0]; len(up) != 1 || up[0].Ext != ".json" || string(up[0].Data) != string(gf) {
		t.Errorf("uploads %+v", f.formUploads)
	}
	// No file: the run starts without any.
	if rec := importStartForms(g, ids["scanned"]); rec.Code != http.StatusSeeOther || len(f.formUploads[1]) != 0 {
		t.Fatalf("no files: %d", rec.Code)
	}
	secret := "<html>SECRET-BODY</html>"
	nine := make([]formUpload, wpimport.MaxFormFiles+1)
	for i := range nine {
		nine[i] = formUpload{"f.json", string(gf)}
	}
	refused := map[string][]formUpload{
		"html as json": {{"a.json", secret}},
		"wrong ext":    {{"a.txt", string(gf)}},
		"too many":     nine,
		"oversized":    {{"a.json", `{"x":"` + strings.Repeat("a", wpimport.MaxFormFileBytes) + `"}`}},
	}
	for name, files := range refused {
		rec := importStartForms(g, ids["scanned"], files...)
		body := rec.Body.String()
		want := "not a supported form export"
		if name == "oversized" {
			want = "larger than 1 MiB"
		}
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body, want) {
			t.Errorf("%s: %d", name, rec.Code)
		}
		if strings.Contains(body, "SECRET-BODY") {
			t.Errorf("%s: the page echoes the file", name)
		}
	}
	if len(f.started) != 2 {
		t.Errorf("a refused file still started a run: %d", len(f.started))
	}
}

func TestImportOptionsShowTheDetectedPlugin(t *testing.T) {
	g, f, ids := importRig(t)
	rep := *f.runs[ids["scanned"]].Report
	rep.SEOPlugin = "rankmath"
	f.runs[ids["scanned"]].Report = &rep
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String()+"/options", "owner-token", nil, nil).Body.String()
	for _, want := range []string{`enctype="multipart/form-data"`, `id="seo_live"`, `name="seo_file"`, "Detected plugin: Rank Math"} {
		if !strings.Contains(body, want) {
			t.Errorf("options page lacks %q", want)
		}
	}
}

func TestImportTypesPluginTypeUncheckedByDefault(t *testing.T) {
	g, f, ids := importRig(t)
	run := f.runs[ids["scanned"]]
	rep := *run.Report
	rep.CustomTypes = map[string]int{"portfolio": 2, "3d-flip-book": 12, "venue": 3}
	rep.OffTypes = []string{"venue"}
	run.Report = &rep
	run.Options.Types = nil
	base := "/admin/settings/import/wordpress/" + ids["scanned"].String()
	body := g.do("GET", base+"/options", "owner-token", nil, nil).Body.String()
	tag := func(id string) string {
		i := strings.Index(body, `id="`+id+`"`)
		if i < 0 {
			t.Fatalf("no input %s", id)
		}
		j := strings.Index(body[i:], ">")
		return body[i : i+j]
	}
	if strings.Contains(tag("type-3d-flip-book"), "checked") {
		t.Errorf("flip book starts checked: %s", tag("type-3d-flip-book"))
	}
	if !strings.Contains(tag("type-portfolio"), "checked") {
		t.Errorf("portfolio starts unchecked: %s", tag("type-portfolio"))
	}
	// Ticking it posts the slug as any other type.
	g.do("POST", base+"/start", "owner-token", url.Values{"types": {"post", "3d-flip-book"}}, nil)
	if got := f.started[len(f.started)-1]; !slices.Contains(got.Types, "3d-flip-book") {
		t.Errorf("ticked type lost: %+v", got)
	}
}

func TestImportOptionsFormsCard(t *testing.T) {
	g, f, ids := importRig(t)
	rep := *f.runs[ids["scanned"]].Report
	rep.FormSources = []wpimport.FormSource{{Plugin: wpimport.PluginGF, Count: 2, Via: wpimport.ViaExport}}
	f.runs[ids["scanned"]].Report = &rep
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String()+"/options", "owner-token", nil, nil).Body.String()
	for _, want := range []string{`id="opt-forms"`, "Forms (2)", "Gravity Forms", "needs an export file", `name="form_files"`, "Add form exports (optional)", `aria-labelledby="form_files-label form_files-text"`, `name="form_entries"`, "Also import past entries", "<span>Start the import</span>", "data-hm-dropzone>"} {
		if !strings.Contains(body, want) {
			t.Errorf("options page lacks %q", want)
		}
	}
	if strings.Contains(body, `id="form_entries" name="form_entries" value="1" checked`) {
		t.Error("past entries are on by default")
	}
}

func TestEveryImportPhaseHasALabel(t *testing.T) {
	for _, p := range importjob.Phases {
		if phaseLabels[p] == "" {
			t.Errorf("phase %q has no label", p)
		}
	}
}

func TestImportScanListsUnsupportedFormPluginsAndCF7Hint(t *testing.T) {
	g, f, ids := importRig(t)
	rep := *f.runs[ids["scanned"]].Report
	rep.Forms = []string{"Contact Form 7", "Formidable"}
	rep.FormSources = []wpimport.FormSource{{Plugin: wpimport.PluginCF7, Count: 1, Via: wpimport.ViaExport}}
	f.runs[ids["scanned"]].Report = &rep
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String(), "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Formidable: form markup is removed", "add an application password"} {
		if !strings.Contains(body, want) {
			t.Errorf("scan page lacks %q", want)
		}
	}
	if strings.Contains(body, "Contact Form 7 (1): needs an export file") || strings.Contains(body, "Contact Form 7: form markup is removed") {
		t.Error("Contact Form 7 is a form source, not an unsupported plugin, and has no export upload")
	}
}

// The scan's Forms row says which forms had a captcha and that their spam
// check needs keys here.
func TestImportScanSaysWhichFormsHadACaptcha(t *testing.T) {
	g, f, ids := importRig(t)
	rep := *f.runs[ids["scanned"]].Report
	rep.FormSources = []wpimport.FormSource{{Plugin: wpimport.PluginCF7, Count: 2, Via: wpimport.ViaREST, Captcha: 2},
		{Plugin: wpimport.PluginWPForms, Count: 3, Via: wpimport.ViaREST, Captcha: 1}}
	f.runs[ids["scanned"]].Report = &rep
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String(), "owner-token", nil, nil).Body.String()
	for _, want := range []string{
		"Contact Form 7 (2): read with the app password; they had a captcha, so their spam check is switched on here; it runs once captcha keys are set under Forms &gt; Spam protection",
		"WPForms (3): read with the app password; 1 of them had a captcha, so its spam check is switched on here",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("scan page lacks %q", want)
		}
	}
	if got := captchaFormsLine(adminEnglish(), 1, 1); !strings.HasPrefix(got, "it had a captcha, so its spam check") {
		t.Errorf("one form: %q", got)
	}
}

func TestNewExtraSectionsNoteKeepsLabel(t *testing.T) {
	a := &Admin{}
	got := a.newExtraSections(adminEnglish(), []wpimport.ReportSection{{Title: "Device-only rows", Lines: []wpimport.ReportLine{
		{Status: wpimport.LineNote, Label: "/about/", Detail: "2 rows"},
		{Status: wpimport.LineNote, Detail: "and 3 more"},
	}}})
	want := []string{"/about/ · 2 rows", "and 3 more"}
	if len(got) != 1 || len(got[0].Notes) != 2 || got[0].Notes[0] != want[0] || got[0].Notes[1] != want[1] {
		t.Fatalf("notes = %q, want %q", got[0].Notes, want)
	}
}

// The old-site check names the host it asks, or says it is off when the scan
// found no address the probe would accept.
func TestImportOptionsNameTheProbeHost(t *testing.T) {
	g, f, ids := importRig(t)
	get := func() string {
		return g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String()+"/options", "owner-token", nil, nil).Body.String()
	}
	probeChecked := func(body string) bool {
		i := strings.Index(body, `name="probe_redirects"`)
		if i < 0 {
			t.Fatal("no probe switch on the options page")
		}
		tag := body[strings.LastIndex(body[:i], "<input"):]
		return strings.Contains(tag[:strings.Index(tag, ">")], "checked")
	}
	if body := get(); !strings.Contains(body, "Asks https://old.example.com (the scanned site)") || !probeChecked(body) {
		t.Error("options page does not name the scanned site or the switch is off")
	}
	for _, u := range []string{"", "ftp://x.example"} {
		rep := *f.runs[ids["scanned"]].Report
		rep.Site.URL = u
		f.runs[ids["scanned"]].Report = &rep
		body := get()
		if !strings.Contains(body, "has no http(s) address, so this check is off") {
			t.Errorf("site URL %q: no check-is-off help", u)
		}
		if probeChecked(body) {
			t.Errorf("site URL %q: the probe switch is on while its help says it is off", u)
		}
	}
}

func TestImportScanShowsRedirectionRow(t *testing.T) {
	g, f, ids := importRig(t)
	rep := *f.runs[ids["scanned"]].Report
	rep.Redirection = "2 rules read with the app password; they are imported as redirects"
	f.runs[ids["scanned"]].Report = &rep
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String(), "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "<dt>Redirects</dt><dd>Redirection: 2 rules read with the app password") {
		t.Error("scan page lacks the Redirection row")
	}
	rep.Redirection = ""
	body = g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String(), "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "<dt>Redirects</dt>") {
		t.Error("Redirects row shown for a site without the Redirection plugin")
	}
}

// A run that wrote no redirect of its own but added redirect rules counts them
// and does not say none were needed.
func TestImportReportCountsRuleRedirects(t *testing.T) {
	g, f, ids := importRig(t)
	run := f.runs[ids["done"]]
	res := *run.Result
	res.Redirects = 0
	res.RedirectRules = &wpimport.RedirectRulesResult{Added: 2, ByOrigin: map[string]int{wpimport.OriginRankMath: 2}}
	run.Result = &res
	run.Redirects = nil
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "None were needed") {
		t.Error("report says no redirects were needed although rules were added")
	}
	if !strings.Contains(body, "The redirect rules this import added (2) are listed under Redirects below.") {
		t.Error("report lacks the rule redirects line")
	}
	if !strings.Contains(body, `<dt class="hm-statcard__label">Redirects</dt><dd class="hm-statcard__value">2</dd>`) {
		t.Error("Redirects tile does not count the rules")
	}
}

// A site with WooCommerce gets a Shop row that says plainly what does not come
// across; a site without one shows none.
func TestImportScanShowsShopRow(t *testing.T) {
	g, f, ids := importRig(t)
	plain := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String(), "owner-token", nil, nil).Body.String()
	if strings.Contains(plain, "<dt>Shop</dt>") {
		t.Error("Shop row shown for a site without a shop")
	}
	rep := *f.runs[ids["scanned"]].Report
	rep.Shop = "WooCommerce: shop functions do not come across, Hatamoto has no shop."
	f.runs[ids["scanned"]].Report = &rep
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String(), "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "<dt>Shop</dt><dd>WooCommerce: shop functions do not come across, Hatamoto has no shop.</dd>") {
		t.Error("scan page lacks the Shop row")
	}
}

func TestImportRetryFailedMedia(t *testing.T) {
	g, f, ids := importRig(t)
	runURL := "/admin/settings/import/wordpress/" + ids["done"].String()
	post := func(token string) *httptest.ResponseRecorder {
		return g.do("POST", runURL+"/resume", token, url.Values{"action": {"retry-media"}}, nil)
	}
	// What the redirect target shows: the flash the handler set.
	landed := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != runURL {
			t.Fatalf("POST: %d to %q", rec.Code, rec.Header().Get("Location"))
		}
		return g.do("GET", runURL, "", nil, map[string]string{"Cookie": "hatamoto_session=owner-token; " + flashPair(rec)}).Body.String()
	}

	body := landed(post("owner-token"))
	if len(f.retried) != 1 || f.retried[0] != ids["done"] || len(f.resumed) != 0 {
		t.Fatalf("retried %v, resumed %v", f.retried, f.resumed)
	}
	if !strings.Contains(body, "Retrying 1 failed media file. Imported pages are left as they are.") {
		t.Errorf("no retry flash:\n%s", body)
	}

	f.err = importjob.ErrState
	if body := landed(post("owner-token")); !strings.Contains(body, "already moved on") {
		t.Errorf("no state flash:\n%s", body)
	}
	f.err = &importjob.ValidationError{Message: "No media files failed in this import."}
	if body := landed(post("owner-token")); !strings.Contains(body, "No media files failed in this import.") {
		t.Errorf("no validation flash:\n%s", body)
	}
	f.err = nil

	if rec := post("editor-token"); rec.Code != http.StatusForbidden {
		t.Errorf("editor retry: %d", rec.Code)
	}
	if len(f.retried) != 1 {
		t.Errorf("retried %v", f.retried)
	}

	// A plain resume still resumes.
	if rec := g.do("POST", "/admin/settings/import/wordpress/"+ids["failed"].String()+"/resume", "owner-token", url.Values{}, nil); rec.Code != http.StatusSeeOther || len(f.resumed) != 1 || len(f.retried) != 1 {
		t.Errorf("resume: %d resumed %d retried %d", rec.Code, len(f.resumed), len(f.retried))
	}
}

func TestImportRetryMediaPages(t *testing.T) {
	g, f, ids := importRig(t)
	get := func(id uuid.UUID) string {
		t.Helper()
		rec := g.do("GET", "/admin/settings/import/wordpress/"+id.String(), "owner-token", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET: %d", rec.Code)
		}
		return rec.Body.String()
	}
	done := get(ids["done"])
	for _, want := range []string{"Retry failed media", `name="action" value="retry-media"`, "Media: 30 imported, 1 not imported."} {
		if !strings.Contains(done, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	// A run that stopped keeps the failed media in its table but offers no retry.
	failed := *f.runs[ids["failed"]]
	failed.Result = &wpimport.Result{RunID: failed.ID, Report: failed.Report, Errors: []wpimport.ItemError{{Kind: "media", ID: "9", Title: "https://old.example.com/a.pdf", Err: "HTTP 404"}}}
	f.runs[failed.ID] = &failed
	if body := get(ids["failed"]); strings.Contains(body, "Retry failed media") || strings.Contains(body, "Media: ") {
		t.Error("a run that did not complete offers a retry")
	}
	// A retry in progress shows its own callout, not the import's steps.
	retrying := *f.runs[ids["done"]]
	retrying.ID = uuid.MustParse("00000000-0000-4000-8000-0000000000e1")
	retrying.Status, retrying.Phase = importjob.StatusRunning, importjob.PhaseRetryMedia
	f.runs[retrying.ID] = &retrying
	body := get(retrying.ID)
	if !strings.Contains(body, "Only the media files that failed are fetched again.") {
		t.Errorf("no retry callout:\n%s", body)
	}
	if !strings.Contains(body, "Stop retrying") || strings.Contains(body, "Stop the import") || strings.Contains(body, "resume later") {
		t.Errorf("the retry page offers to stop the import:\n%s", body)
	}
	if b := g.do("GET", "/admin/settings/import/wordpress/"+retrying.ID.String()+"/cancel", "owner-token", nil, nil).Body.String(); !strings.Contains(b, "Stop retrying?") {
		t.Errorf("the retry confirm page says Stop the import:\n%s", b)
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
}
