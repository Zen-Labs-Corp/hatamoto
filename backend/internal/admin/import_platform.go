package admin

import (
	"errors"
	"io"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/importjob"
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
