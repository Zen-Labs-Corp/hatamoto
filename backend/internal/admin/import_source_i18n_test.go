package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/importjob"
)

// importGetBroken is the fake import service with an error knob on Get, for the
// run page's 500.
type importGetBroken struct {
	*fakeImport
	get error
}

func (f *importGetBroken) Get(ctx context.Context, id uuid.UUID) (*importjob.Run, error) {
	if f.get != nil {
		return nil, f.get
	}
	return f.fakeImport.Get(ctx, id)
}

const importSourcePath = "/admin/settings/import/wordpress"

// pseudoImportRig is the import rig whose admin language is the pseudo pack.
func pseudoImportRig(t *testing.T) (*rig, *fakeImport, map[string]uuid.UUID) {
	t.Helper()
	g, f, ids := importRig(t)
	pseudoDefault(t, g)
	return g, f, ids
}

// onlyRun leaves the run called name as the only one, so it is the newest.
func onlyRun(f *fakeImport, ids map[string]uuid.UUID, name string) {
	all := f.runs
	f.runs = map[uuid.UUID]*importjob.Run{ids[name]: all[ids[name]]}
}

func addRun(f *fakeImport, from *importjob.Run, n byte, edit func(*importjob.Run)) uuid.UUID {
	r := *from
	r.ID = uuid.MustParse("00000000-0000-4000-8000-0000000000" + string("0123456789abcdef"[n>>4]) + string("0123456789abcdef"[n&15]))
	edit(&r)
	f.runs[r.ID] = &r
	return r.ID
}

// atEsc asserts pseudo(english) with its arguments, escaped, between before and after.
func atEsc(t *testing.T, body, before, english, after string, args ...i18n.Arg) {
	t.Helper()
	if !strings.Contains(body, before+escaped(english, args...)+after) {
		t.Errorf("missing %q before and %q after pseudo %q", before, after, english)
	}
}

func TestImportSourceFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	g, f, ids := pseudoImportRig(t)
	done := f.runs[ids["done"]]
	incomplete := addRun(f, done, 9, func(r *importjob.Run) { r.Incomplete = true })
	body := g.do("GET", importSourcePath, "owner-token", nil, nil).Body.String()
	atEsc(t, body, "<title>", "Import from WordPress", " · Hatamoto</title>")
	atEsc(t, body, "<h1>", "Import from WordPress", "</h1>")
	atEsc(t, body, `<p class="hm-muted">`, "Copy your WordPress site here and keep every old address working. Nothing is written until you have seen the scan report.", "</p>")
	atEsc(t, body, `<ol class="hm-steps" aria-label="`, "Import progress", `"`)
	for _, step := range []string{"Source", "Scan report", "Options", "Run", "Report", "Pick your look"} {
		atEsc(t, body, `<span class="hm-steps__label">`, step, "</span>")
	}
	atEsc(t, body, `<legend class="hm-field__label">`, "Where is the site?", "</legend>")
	atEsc(t, body, `<span class="hm-radiocard__title">`, "From the site's address", ` <span class="hm-badge hm-badge--info hm-badge--sm"><span class="hm-badge__dot" aria-hidden="true"></span>`+escaped("Recommended")+"</span>")
	atEsc(t, body, `<span class="hm-muted">`, "Recommended. Includes menus, settings and, with an application password, drafts.", "</span>")
	atEsc(t, body, `<span class="hm-radiocard__title">`, "From an export file", "</span>")
	atEsc(t, body, `<span class="hm-muted">`, "A file from Tools, Export, All content in WordPress.", "</span>")
	atEsc(t, body, `id="rest-title">`, "From the site's address", "</h2>")
	atEsc(t, body, `id="wxr-card-title">`, "From an export file", "</h2>")
	atEsc(t, body, `<label class="hm-field__label" for="url">`, "Site address", "</label>")
	atEsc(t, body, `<p class="hm-field__help" id="url-help">`, "The address visitors use today.", "</p>")
	atEsc(t, body, `<label class="hm-field__label" for="user">`, "WordPress username", "</label>")
	atEsc(t, body, `<p class="hm-field__help" id="user-help">`, "Optional. With an application password the scan also sees drafts and private posts.", "</p>")
	atEsc(t, body, `<label class="hm-field__label" for="password">`, "Application password", "</label>")
	atEsc(t, body, `<p class="hm-field__help" id="password-help">`, "Create one under Users, Profile, Application Passwords in WordPress. It is used for this import only, kept encrypted until the import completes so it can be resumed, and never shown again.", "</p>")
	if n := strings.Count(body, "<span>"+escaped("Scan the site")+"</span>"); n != 2 {
		t.Errorf("%d Scan the site buttons in the pack, want 2", n)
	}
	atEsc(t, body, `<label class="hm-field__label" for="wxr">`, "Export file (.xml)", "</label>")
	atEsc(t, body, `<p class="hm-field__help" id="wxr-help">`, "Up to {mb} MB. Images are downloaded from the addresses inside the file, so the old site must still be online.", "</p>", i18n.A("mb", "256"))
	atEsc(t, body, `/settings/import/csv">`, "Import a CSV file instead", "</a>")
	atEsc(t, body, `id="platforms-title">`, "Moving from another platform?", "</h2>")
	atEsc(t, body, "<p>", "Import an export zip, a JSON content export or an RSS or Atom feed.", "</p>")
	atEsc(t, body, "<span>", "Import from another platform", "</span>")
	atEsc(t, body, `id="runs-title">`, "Earlier imports", "</h2>")
	atEsc(t, body, `<div class="hm-table__scroll" role="region" aria-label="`, "Earlier imports", `"`)
	atEsc(t, body, `<caption class="hm-visually-hidden">`, "Earlier imports", "</caption>")
	for _, col := range []string{"Source", "Started", "State"} {
		atEsc(t, body, `<th scope="col">`, col, "</th>")
	}
	for _, col := range []string{"Started", "State"} {
		atEsc(t, body, `<td data-label="`, col, `"`)
	}
	for _, status := range []string{"Scanning", "Scanned", "Importing", "Completed", "Incomplete", "Interrupted"} {
		atEsc(t, body, `<span class="hm-badge__dot" aria-hidden="true"></span>`, status, "</span>")
	}
	// The tracker: its label and one tip, status in the pack.
	started := fmtDateTime(f.runs[incomplete].Started.UTC())
	atEsc(t, body, `<ol class="hm-tracker" aria-label="`, "Earlier imports, oldest first", `"`)
	atEsc(t, body, `data-tooltip="`, "{source}, {started}: {status}", `"`,
		i18n.A("source", "https://old.example.com"), i18n.A("started", started), i18n.A("status", P("Incomplete")))
	// The stepper's and the page's own chrome is a later step; nothing here may stay English.
	for _, english := range []string{"<h1>Import from WordPress</h1>", ">Earlier imports<", ">Scan the site<", ">Where is the site?<"} {
		if strings.Contains(body, english) {
			t.Errorf("English left under the pack: %s", english)
		}
	}

	// Waiting callouts: the newest run decides.
	for _, tc := range []struct{ run, title, text, label string }{
		{"scanned", "Your scan is ready", "The scan of {source} is done. Read its report and choose what to import.", "Open the scan report"},
		{"scanning", "A scan is running", "The scan of {source} is still running.", "See the scan"},
		{"running", "An import is running", "The import from {source} is still running.", "See its progress"},
	} {
		g, f, ids := pseudoImportRig(t)
		onlyRun(f, ids, tc.run)
		body := g.do("GET", importSourcePath, "owner-token", nil, nil).Body.String()
		atEsc(t, body, `<p class="hm-callout__title">`, tc.title, "</p>")
		atEsc(t, body, `<div class="hm-callout__body"><p>`, tc.text, "</p>", i18n.A("source", "https://old.example.com"))
		atEsc(t, body, `<span>`, tc.label, "</span>")
	}

	// Re-sync: an export file with and without a name, an address with and without a user.
	wxrNamed := addRun(f, done, 0xe1, func(r *importjob.Run) { r.Kind, r.File, r.URL = importjob.KindWXR, "site.xml", "" })
	wxrBare := addRun(f, done, 0xe2, func(r *importjob.Run) { r.Kind, r.File, r.URL = importjob.KindWXR, "", "" })
	noUser := addRun(f, done, 0xe3, func(r *importjob.Run) { r.User = "" })
	const passwordHelp = "Create one under Users, Profile, Application Passwords in WordPress. It is used for this import only, kept encrypted until the import completes so it can be resumed, and never shown again."
	for _, tc := range []struct {
		from       uuid.UUID
		source     string
		text, help string
	}{
		{wxrNamed, pl.T(msgImportSourceFile, i18n.A("name", "site.xml")), "Choose the export file again: the file of the last import is not kept. Make a fresh one in WordPress under Tools, Export, All content, so it holds the latest changes.", passwordHelp},
		{wxrBare, pl.T(msgImportSourceExportFile), "Choose the export file again: the file of the last import is not kept. Make a fresh one in WordPress under Tools, Export, All content, so it holds the latest changes.", passwordHelp},
		{ids["done"], "https://old.example.com", "The address and username of the last import are filled in. Enter the application password again: it is kept only until an import completes, so it is not stored any more.",
			"Enter it again for this re-sync. If you no longer have it, create a new one under Users, Profile, Application Passwords in WordPress. It is used for this import only and never shown again."},
		{noUser, "https://old.example.com", "The address of the last import is filled in. Scan the site to see what changed.", passwordHelp},
	} {
		body := g.do("GET", importSourcePath+"?from="+tc.from.String(), "owner-token", nil, nil).Body.String()
		atEsc(t, body, `<p class="hm-callout__title">`, "Re-sync from {source}", "</p>", i18n.A("source", tc.source))
		atEsc(t, body, `<div class="hm-callout__body"><p>`, tc.text, "</p>")
		atEsc(t, body, `id="password-help">`, tc.help, "</p>")
	}

	// A scan that did not finish, and the three ways it ends.
	scanFailed := func(edit func(*importjob.Run)) uuid.UUID {
		return addRun(f, f.runs[ids["failed"]], byte(0xf0+len(f.runs)%16), func(r *importjob.Run) { r.Report = nil; edit(r) })
	}
	failedRest := scanFailed(func(r *importjob.Run) { r.Status, r.Error = importjob.StatusFailed, "engine said no" })
	stopped := scanFailed(func(r *importjob.Run) { r.Status = importjob.StatusCanceled })
	interrupted := scanFailed(func(r *importjob.Run) { r.Status = importjob.StatusInterrupted })
	failedWXR := scanFailed(func(r *importjob.Run) { r.Status, r.Kind, r.File = importjob.StatusFailed, importjob.KindWXR, "a.xml" })
	const restHint = "Check the site address and the username below, enter the application password again, then select Scan the site."
	for _, tc := range []struct {
		id          uuid.UUID
		title, hint string
	}{
		{failedRest, "The scan did not finish", restHint},
		{stopped, "The scan was stopped", restHint},
		{interrupted, "The scan stopped when the server restarted", restHint},
		{failedWXR, "The scan did not finish", "Choose the export file again below, then select Scan the site."},
	} {
		body := g.do("GET", importSourcePath+"/"+tc.id.String(), "owner-token", nil, nil).Body.String()
		atEsc(t, body, `<p class="hm-callout__title">`, tc.title, "</p>")
		atEsc(t, body, "<p>", tc.hint, "</p>")
	}
	if body := g.do("GET", importSourcePath+"/"+failedRest.String(), "owner-token", nil, nil).Body.String(); !strings.Contains(body, "<p>engine said no</p>") {
		t.Error("the engine's own error text stays as it is")
	}
}

func TestImportSourceRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	g, f, ids := pseudoImportRig(t)
	// A ValidationError names the field in the pack; the importjob sentence stays (it is English data).
	for field, label := range map[string]string{"url": "Site address", "user": "Username", "password": "Application password", "wxr": "Export file",
		"seo_file": "Plugin settings file", "redirects_file": "Redirects file", "kind": "Source", "other": "Source"} {
		f.err = &importjob.ValidationError{Field: field, Message: "Reason of " + field + "."}
		rec := g.do("POST", importSourcePath, "owner-token", url.Values{"kind": {"rest"}, "url": {"https://a.example"}}, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", field, rec.Code)
		}
		atEsc(t, rec.Body.String(), `<li><a href="#`+fieldID(field)+`">`, label, ": Reason of "+field+".</a></li>")
	}

	f.err = errors.New("boom")
	rec := g.do("POST", importSourcePath, "owner-token", url.Values{"kind": {"rest"}}, nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("begin 500: %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The import could not be started.")
	f.err = nil

	// The refusals of an upload are sentences of the pack.
	pl := pseudoL(t)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&http.MaxBytesError{Limit: 1}, "The file is larger than the limit. Export fewer content types, or import from the site's address instead."},
		{errors.New("x"), "The upload could not be read. Check the connection and try again."},
	} {
		if got := uploadErrorMessage(pl, tc.err); got != P(tc.want) {
			t.Errorf("upload refusal %q, want %q", got, P(tc.want))
		}
	}

	for name, path := range map[string]string{"bad id": importSourcePath + "/not-a-uuid", "unknown id": importSourcePath + "/" + fixedID(9).String()} {
		rec := g.do("GET", path, "owner-token", nil, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", name, rec.Code)
		}
		body := rec.Body.String()
		wantErrorPage(t, body, "Import not found", "There is no import with that address.")
		wantAt(t, body, `<span>`, "Back to the import", "</span>")
	}

	broken := &importGetBroken{fakeImport: f, get: errors.New("db")}
	g.a.deps.Import = broken
	rec = g.do("GET", importSourcePath+"/"+ids["done"].String(), "owner-token", nil, nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("run 500: %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The import could not be loaded.")

	g.a.deps.Import = nil
	rec = g.do("GET", importSourcePath, "owner-token", nil, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("service: %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Not available", "The WordPress import is not available on this server.")
}

func TestImportHelpersFollowLocalizer(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl, en := pseudoL(t), adminEnglish()

	steps := importStepList(pl, 2)
	for i, want := range []string{"Source", "Scan report", "Options", "Run", "Report", "Pick your look"} {
		if steps[i].Label != P(want) || importStepList(en, 2)[i].Label != want {
			t.Errorf("step %d: %q in the pack, %q in English", i, steps[i].Label, importStepList(en, 2)[i].Label)
		}
	}
	if !steps[2].Current || !steps[1].Done || steps[3].Done {
		t.Errorf("stepper state changed: %+v", steps)
	}

	for status, want := range map[string]string{
		importjob.StatusCompleted: "Completed", importjob.StatusFailed: "Failed", importjob.StatusCanceled: "Stopped", importjob.StatusInterrupted: "Interrupted",
		importjob.StatusRunning: "Importing", importjob.StatusScanning: "Scanning", importjob.StatusScanned: "Scanned",
	} {
		if got := importStatusBadge(pl, status); got.Label != P(want) || importStatusBadge(en, status).Label != want || got.Kind != importStatusBadge(en, status).Kind {
			t.Errorf("status %s: %+v", status, got)
		}
	}
	run := &importjob.Run{Status: importjob.StatusCompleted, Incomplete: true}
	if got := importRunBadge(pl, run); got.Label != P("Incomplete") || got.Kind != "warning" {
		t.Errorf("incomplete badge %+v", got)
	}

	for field, want := range map[string]string{"url": "Site address", "user": "Username", "password": "Application password", "wxr": "Export file",
		"seo_file": "Plugin settings file", "redirects_file": "Redirects file", "kind": "Source", "anything": "Source"} {
		if fieldLabel(pl, field) != P(want) || fieldLabel(en, field) != want {
			t.Errorf("field %s: %q / %q", field, fieldLabel(pl, field), fieldLabel(en, field))
		}
	}

	file := importjob.Run{Kind: importjob.KindWXR, File: "site.xml"}
	if got, want := runSource(pl, file), i18n.Format(P("File {name}"), i18n.A("name", "site.xml")); got != want || runSource(en, file) != "File site.xml" {
		t.Errorf("runSource %q, want %q", got, want)
	}
	if got := runSource(pl, importjob.Run{Kind: importjob.KindWXR}); got != P("Export file") {
		t.Errorf("runSource without a file %q", got)
	}
	if got := runSource(pl, importjob.Run{Kind: importjob.KindREST, URL: "https://old.example.com"}); got != "https://old.example.com" {
		t.Errorf("a URL is data: %q", got)
	}

	rows := []importRunRow{{Source: "https://old.example.com", Started: time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC).Format("2 Jan 2006 15:04"), Status: importStatusBadge(pl, importjob.StatusCompleted)}}
	tr := importTrend(pl, rows, []importjob.Run{{Status: importjob.StatusCompleted}})
	if tr.Label != P("Earlier imports, oldest first") || tr.Blocks[0].Tip != i18n.Format(P("{source}, {started}: {status}"), i18n.A("source", rows[0].Source), i18n.A("started", rows[0].Started), i18n.A("status", P("Completed"))) {
		t.Errorf("tracker %+v", tr)
	}
}
