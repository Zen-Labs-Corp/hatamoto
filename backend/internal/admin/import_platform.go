package admin

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/platformimport"
)

const (
	platformUploadPath = "/settings/import/platforms"
	// platformBodyLimit bounds an upload of an export file and a little more.
	platformBodyLimit = platformimport.MaxFileBytes + 1<<20
	// platformFormLimit bounds the start and cancel forms.
	platformFormLimit = 64 << 10
)

// platformSourceDef is how an import source is named on screen.
type platformSourceDef struct{ Label string }

// platformSources are the sources the wizard takes, by importer name.
var platformSources = map[string]platformSourceDef{
	platformimport.SourceSubstack: {"Substack"},
	platformimport.SourceGhost:    {"Ghost"},
	platformimport.SourceFeed:     {"RSS or Atom feed"},
}

var platformSteps = []string{"Source", "Scan report", "Import", "URL check"}

func platformStepList(current int) []ui.Step {
	out := make([]ui.Step, len(platformSteps))
	for i, l := range platformSteps {
		out[i] = ui.Step{Label: l, Current: i == current, Done: i < current}
	}
	return out
}

// platformImportPath splits p (below the admin prefix) when it belongs to the
// platform import: the upload page gives source "" and rest ""; a registered
// source gives its name and what follows it ("", "/<id>", "/<id>/start", ...).
func platformImportPath(p, prefix string) (source, rest string, ok bool) {
	tail, found := strings.CutPrefix(p, prefix+"/settings/import/")
	if !found {
		return "", "", false
	}
	name, rest, _ := strings.Cut(tail, "/")
	if name == "platforms" {
		return "", rest, rest == ""
	}
	if _, reg := platformSources[name]; !reg {
		return "", "", false
	}
	if rest != "" {
		rest = "/" + rest
	}
	return name, rest, true
}

// platformRunsShown caps the earlier imports listed on the upload page.
const platformRunsShown = 20

// platformExts are the file extensions the upload takes.
var platformExts = map[string]bool{".zip": true, ".json": true, ".xml": true, ".rss": true, ".atom": true}

const platformUnknownFile = "This file is not a content export we can read. Upload the export zip, the JSON content export, or an RSS or Atom feed."

func (a *Admin) mountImportPlatforms(owner *httpx.Group) {
	owner.HandleFunc("GET "+platformUploadPath, a.handlePlatformSource)
	owner.HandleFunc("POST "+platformUploadPath, a.handlePlatformBegin)
	owner.HandleFunc("GET /settings/import/{source}", a.handlePlatformSource)
	owner.HandleFunc("GET /settings/import/{source}/{id}", a.handlePlatformRun)
	owner.HandleFunc("POST /settings/import/{source}/{id}/start", a.handlePlatformStart)
	owner.HandleFunc("GET /settings/import/{source}/{id}/report.json", a.handlePlatformReportJSON)
}

// platformRunURL is the address of a run of a platform importer.
func (a *Admin) platformRunURL(source string, id uuid.UUID) string {
	return a.adminPath + "/settings/import/" + source + "/" + id.String()
}

// memberFileText is the refusal of a member list: it names the members plugin
// when one is installed.
func (a *Admin) memberFileText() string {
	if pa := a.deps.Growth.Plugins; pa != nil {
		for _, p := range pa.Plugins() {
			if p.Name == "members" {
				return platformimport.MemberFileMessage(true)
			}
		}
	}
	return platformimport.MemberFileMessage(false)
}

type platformSourceData struct {
	Steps   []ui.Step
	Errors  map[string]string
	Summary []ui.FieldError
	Recent  []importRunRow
	Trend   ui.Tracker
	Accept  string
	MaxMB   int
}

func (a *Admin) renderPlatformSource(w http.ResponseWriter, r *http.Request, svc ImportService, status int, d platformSourceData) {
	d.Steps, d.MaxMB = platformStepList(0), platformimport.MaxFileBytes>>20
	d.Accept = ".zip,.json,.xml,.rss,.atom,application/zip,application/json,application/xml,application/rss+xml,application/atom+xml"
	var runs []importjob.Run
	for _, src := range platformimport.Sources() {
		if rs, err := svc.RecentSource(r.Context(), src, platformRunsShown); err == nil {
			runs = append(runs, rs...)
		}
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].Started.After(runs[j].Started) })
	runs = runs[:min(len(runs), platformRunsShown)]
	for _, run := range runs {
		d.Recent = append(d.Recent, importRunRow{Href: a.platformRunURL(run.Source, run.ID), Source: platformRunLabel(run), Started: fmtDateTime(run.Started.UTC()), Status: importStatusBadge(run.Status)})
	}
	d.Trend = importTrend(d.Recent, runs)
	v := a.NewView(w, r, "Import from another platform")
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, status, "import/platform-source", v)
}

// platformRunLabel names a run by its source and file.
func platformRunLabel(run importjob.Run) string {
	label := platformSources[run.Source].Label
	if run.File != "" {
		return label + ", " + run.File
	}
	return label
}

func (a *Admin) handlePlatformSource(w http.ResponseWriter, r *http.Request) {
	svc, ok := a.importService(w, r)
	if !ok {
		return
	}
	if name := r.PathValue("source"); name != "" {
		if _, reg := platformSources[name]; !reg {
			a.ErrorBack(w, r, http.StatusNotFound, "Import not found", "There is no import from that source.", a.adminPath+platformUploadPath, "Back to the import")
			return
		}
	}
	a.renderPlatformSource(w, r, svc, http.StatusOK, platformSourceData{})
}

func (a *Admin) platformFieldError(w http.ResponseWriter, r *http.Request, svc ImportService, msg string) {
	a.renderPlatformSource(w, r, svc, http.StatusUnprocessableEntity, platformSourceData{Errors: map[string]string{"export": msg},
		Summary: []ui.FieldError{{ID: "export", Label: "Export file", Message: msg}}})
}

func (a *Admin) handlePlatformBegin(w http.ResponseWriter, r *http.Request) {
	svc, ok := a.importService(w, r)
	if !ok {
		return
	}
	if err := parseImportUpload(w, r); err != nil {
		a.platformFieldError(w, r, svc, uploadErrorMessage(err))
		return
	}
	f, hdr, err := r.FormFile("export")
	if err != nil {
		a.platformFieldError(w, r, svc, "Choose the export file.")
		return
	}
	defer f.Close()
	detected, err := platformimport.Detect(f, hdr.Size, hdr.Filename)
	switch {
	case errors.Is(err, platformimport.ErrMemberFile):
		a.platformFieldError(w, r, svc, a.memberFileText())
		return
	case errors.Is(err, platformimport.ErrTooLarge):
		a.platformFieldError(w, r, svc, "The file is larger than the limit.")
		return
	case err != nil:
		a.platformFieldError(w, r, svc, platformUnknownFile)
		return
	}
	if !platformExts[strings.ToLower(path.Ext(hdr.Filename))] {
		a.platformFieldError(w, r, svc, platformUnknownFile)
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		a.platformFieldError(w, r, svc, uploadErrorMessage(err))
		return
	}
	id, err := svc.Begin(r.Context(), importActor(r), importjob.Source{Kind: importjob.KindFile, Platform: detected, WXR: f, WXRName: hdr.Filename})
	var verr *importjob.ValidationError
	if errors.As(err, &verr) {
		a.platformFieldError(w, r, svc, verr.Message)
		return
	}
	if err != nil {
		a.logger().Error("import: begin failed", "source", detected, "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The import could not be started.")
		return
	}
	http.Redirect(w, r, a.platformRunURL(detected, id), http.StatusSeeOther)
}

// loadPlatformRun reads the run named in the path of a platform route; it
// answers the error page itself.
func (a *Admin) loadPlatformRun(w http.ResponseWriter, r *http.Request) (ImportService, *importjob.Run, bool) {
	svc, ok := a.importService(w, r)
	if !ok {
		return nil, nil, false
	}
	source := r.PathValue("source")
	id, err := uuid.Parse(r.PathValue("id"))
	if _, reg := platformSources[source]; !reg || err != nil {
		a.platformNotFound(w, r)
		return nil, nil, false
	}
	run, err := svc.GetSource(r.Context(), id, source)
	if errors.Is(err, importjob.ErrNotFound) {
		a.platformNotFound(w, r)
		return nil, nil, false
	}
	if err != nil {
		a.logger().Error("import: load run failed", "source", source, "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The import could not be loaded.")
		return nil, nil, false
	}
	return svc, run, true
}

func (a *Admin) platformNotFound(w http.ResponseWriter, r *http.Request) {
	a.ErrorBack(w, r, http.StatusNotFound, "Import not found", "There is no import with that address.", a.adminPath+platformUploadPath, "Back to the import")
}

// platformActionFailed answers a Start error; it reports whether it did.
func (a *Admin) platformActionFailed(w http.ResponseWriter, r *http.Request, run *importjob.Run, err error) bool {
	back := a.platformRunURL(run.Source, run.ID)
	switch {
	case err == nil:
		return false
	case errors.Is(err, importjob.ErrBusy), errors.Is(err, importjob.ErrState):
		a.SetFlash(w, r, "info", "That import has already moved on. This is where it is now.")
		http.Redirect(w, r, back, http.StatusSeeOther)
	case errors.Is(err, importjob.ErrImportRunning):
		a.SetFlash(w, r, "error", "Another import is running. Wait for it to finish, then try again.")
		http.Redirect(w, r, back, http.StatusSeeOther)
	case errors.Is(err, importjob.ErrNotFound):
		a.platformNotFound(w, r)
	default:
		var verr *importjob.ValidationError
		if errors.As(err, &verr) {
			a.SetFlash(w, r, "error", verr.Message)
			http.Redirect(w, r, back, http.StatusSeeOther)
			return true
		}
		a.logger().Error("import: action failed", "run", run.ID, "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The import could not be changed.")
	}
	return true
}

// handlePlatformRun shows a run by where it is: the scan report once scanned.
func (a *Admin) handlePlatformRun(w http.ResponseWriter, r *http.Request) {
	_, run, ok := a.loadPlatformRun(w, r)
	if !ok {
		return
	}
	if run.Platform == nil {
		http.Redirect(w, r, a.adminPath+platformUploadPath, http.StatusSeeOther)
		return
	}
	a.renderPlatformScan(w, r, http.StatusOK, run, platformScanForm{Drafts: true})
}

// ---- step 2: scan report ----

// platformRow is one line of the scan report.
type platformRow struct{ Label, Value string }

// platformScanForm is what the scan page shows back after a refused post.
type platformScanForm struct {
	Author, Error string
	Drafts        bool
}

type platformScanData struct {
	Steps       []ui.Step
	Run         *importjob.Run
	File        string
	Rows        []platformRow
	Warnings    []string
	Count       int
	ImportLabel string
	StartURL    string
	ReportURL   string
	Error       string
	Drafts      bool
	// ShowAuthor is set when the file names no authors and the site can list people.
	ShowAuthor    bool
	AuthorOptions []ui.Option
}

func platformCount(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// platformScanRows are the rows of the scan report, as the blueprint shows them.
func platformScanRows(rep *platformimport.Report) []platformRow {
	posts, pages := rep.Posts, rep.Pages
	total := posts.Total + pages.Total
	parts := []string{
		fmt.Sprintf("%s paid", fmtNum(int64(posts.Paid+pages.Paid))),
		fmt.Sprintf("%s members-only", fmtNum(int64(posts.Members+pages.Members))),
	}
	if n := posts.Tiers + pages.Tiers; n > 0 {
		parts = append(parts, fmt.Sprintf("%s for tiers", fmtNum(int64(n))))
	}
	parts = append(parts, fmt.Sprintf("%s drafts", fmtNum(int64(posts.Drafts+pages.Drafts))))
	if n := posts.Scheduled + pages.Scheduled; n > 0 {
		parts = append(parts, fmt.Sprintf("%s scheduled", fmtNum(int64(n))))
	}
	postsText := fmtNum(int64(total)) + " (" + strings.Join(parts, ", ") + ")"
	if pages.Total > 0 {
		postsText += ", including " + platformCount(pages.Total, "page", "pages")
	}
	authors := "None named in the file"
	switch {
	case rep.NeedsAuthor:
		authors = "None in the file: you pick the author below"
	case rep.Authors > 0:
		authors = platformCount(rep.Authors, "person", "people") + ", bylines kept"
	}
	addresses := platformCount(rep.OldAddresses, "redirect", "redirects")
	if rep.AddressExample != "" {
		addresses += ", " + rep.AddressExample + " to your site's addresses"
	}
	var notImported []string
	for _, n := range rep.NotImported {
		if n.Count > 0 {
			notImported = append(notImported, fmt.Sprintf("%s (%d)", n.What, n.Count))
		} else {
			notImported = append(notImported, n.What)
		}
	}
	return []platformRow{
		{"Posts", postsText},
		{"Authors", authors},
		{"Tags", fmtNum(int64(rep.Tags))},
		{"Images", fmtNum(int64(rep.Images)) + " to copy to your media library"},
		{"Old addresses", addresses},
		{"Kept as is", strings.Join(rep.KeptAsIs, ", ")},
		{"Not imported", strings.Join(notImported, ", ")},
	}
}

func (a *Admin) renderPlatformScan(w http.ResponseWriter, r *http.Request, status int, run *importjob.Run, form platformScanForm) {
	rep := run.Platform
	d := platformScanData{Steps: platformStepList(1), Run: run, File: rep.File, Rows: platformScanRows(rep), Warnings: rep.Warnings,
		Count: rep.Posts.Total + rep.Pages.Total, StartURL: a.platformRunURL(run.Source, run.ID) + "/start",
		ReportURL: a.platformRunURL(run.Source, run.ID) + "/report.json", Error: form.Error, Drafts: form.Drafts}
	if d.File == "" {
		d.File = run.File
	}
	d.ImportLabel = "Import " + platformCount(d.Count, "post", "posts")
	if rep.NeedsAuthor && a.deps.Content.Authors != nil {
		if list, err := a.deps.Content.Authors.List(r.Context()); err == nil {
			d.ShowAuthor = true
			d.AuthorOptions = []ui.Option{{Value: "", Label: "No author", Selected: form.Author == ""}}
			for _, p := range list {
				d.AuthorOptions = append(d.AuthorOptions, ui.Option{Value: p.ID.String(), Label: p.Name, Selected: form.Author == p.ID.String()})
			}
		}
	}
	v := a.NewView(w, r, "Scan report")
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, status, "import/platform-scan", v)
}

func (a *Admin) handlePlatformStart(w http.ResponseWriter, r *http.Request) {
	svc, run, ok := a.loadPlatformRun(w, r)
	if !ok {
		return
	}
	if run.Platform == nil {
		http.Redirect(w, r, a.adminPath+platformUploadPath, http.StatusSeeOther)
		return
	}
	form := platformScanForm{Author: strings.TrimSpace(r.PostFormValue("author")), Drafts: r.PostFormValue("drafts") != ""}
	// The posted person must be one the picker offers.
	if form.Author != "" {
		known := false
		if id, err := uuid.Parse(form.Author); err == nil && a.deps.Content.Authors != nil {
			if list, err := a.deps.Content.Authors.List(r.Context()); err == nil {
				for _, p := range list {
					known = known || p.ID == id
				}
			}
		}
		if !known {
			form.Author, form.Error = "", "Choose an author from the list."
			a.renderPlatformScan(w, r, http.StatusUnprocessableEntity, run, form)
			return
		}
	}
	o := importjob.Options{Drafts: form.Drafts, Media: true, Author: form.Author}
	err := svc.Start(r.Context(), run.ID, importActor(r), r.Host, o, nil, nil)
	if a.platformActionFailed(w, r, run, err) {
		return
	}
	http.Redirect(w, r, a.platformRunURL(run.Source, run.ID), http.StatusSeeOther)
}

// handlePlatformReportJSON downloads the scan report, or the result of a run that has one.
func (a *Admin) handlePlatformReportJSON(w http.ResponseWriter, r *http.Request) {
	_, run, ok := a.loadPlatformRun(w, r)
	if !ok {
		return
	}
	var v any
	switch {
	case run.PlatformResult != nil:
		v = run.PlatformResult
	case run.Platform != nil:
		v = run.Platform
	default:
		a.platformNotFound(w, r)
		return
	}
	body, err := jsonx.Indent(v)
	if err != nil {
		a.logger().Error("import: report encoding failed", "run", run.ID, "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The report could not be created.")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Content-Disposition", `attachment; filename="import-report.json"`)
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}
