package admin

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/entitycsv"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
)

const (
	csvBase = "/settings/import/csv"
	// csvBodyLimit bounds the upload: the file and a little more. The other CSV forms are small.
	csvBodyLimit = entitycsv.MaxFileBytes + 1<<20
	csvFormLimit = 1 << 20
	csvRunWindow = 30 * time.Minute
)

// The CSV import wizard: its pages, replies and 413 texts.
var (
	msgImportCSVStepUpload         = i18n.AM("admin.import.csv_step_upload", "Upload")
	msgImportCSVStepMap            = i18n.AM("admin.import.csv_step_map", "Map columns")
	msgImportCSVStepDryRun         = i18n.AM("admin.import.csv_step_dry_run", "Dry run")
	msgImportCSVUnavailable        = i18n.AM("admin.import.csv_unavailable", "The CSV import is not available on this server.")
	msgImportCSVUploadNotFound     = i18n.AM("admin.import.csv_upload_not_found", "Upload not found")
	msgImportCSVUploadNotFoundBody = i18n.AM("admin.import.csv_upload_not_found_body", "That upload does not exist or was removed. Uploads are kept for a day.")
	msgImportCSVBack               = i18n.AM("admin.import.csv_back", "Back to the CSV import")
	msgImportCSVLoadFail           = i18n.AM("admin.import.csv_load_fail", "The upload could not be loaded.")
	msgImportCSVCrumb              = i18n.AM("admin.import.csv_crumb", "CSV import")
	msgImportCSVTypesFail          = i18n.AM("admin.import.csv_types_fail", "The content types could not be loaded.")
	msgImportCSVTitle              = i18n.AM("admin.import.csv_title", "Import a CSV file")
	msgImportCSVStoreFail          = i18n.AM("admin.import.csv_store_fail", "The upload could not be stored.")
	msgImportCSVReadFail           = i18n.AM("admin.import.csv_read_fail", "The upload could not be read.")
	msgImportCSVMapTitle           = i18n.AM("admin.import.csv_map_title", "Map the columns")
	msgImportCSVMappingFail        = i18n.AM("admin.import.csv_mapping_fail", "The mapping could not be stored.")
	msgImportCSVDryFail            = i18n.AM("admin.import.csv_dry_fail", "The dry run could not be stored.")
	msgImportCSVDryRun             = i18n.AM("admin.import.csv_dry_run", "Dry run")
	msgImportCSVReportTitle        = i18n.AM("admin.import.csv_report_title", "CSV import report")
	msgImportCSVFile               = i18n.AM("admin.import.csv_file", "CSV file")
	msgImportCSVType               = i18n.AM("admin.import.csv_type", "Content type")
	msgImportCSVTooLarge           = i18n.AM("admin.import.csv_too_large", "The file is larger than {mb} MiB. Split it and import the parts one after another.")
	msgImportCSVChooseType         = i18n.AM("admin.import.csv_choose_type", "Choose the content type the rows become.")
	msgImportCSVChooseFile         = i18n.AM("admin.import.csv_choose_file", "Choose a CSV file to upload.")
	msgImportCSVTargetAttr         = i18n.AM("admin.import.csv_target_attr", "Attribute: {path}")
	msgImportCSVTargetIgnore       = i18n.AM("admin.import.csv_target_ignore", "Ignore this column")
	msgImportCSVColumns            = i18n.AM("admin.import.csv_columns", "Columns")
	msgImportCSVRows               = i18n.AP("admin.import.csv_rows", "{n} rows", "one", "{n} row")
	msgImportCSVSummaryDone        = i18n.AM("admin.import.csv_summary_done", "{rows}: {created} created, {updated} updated, {failed} failed.")
	msgImportCSVSummaryDoneSame    = i18n.AM("admin.import.csv_summary_done_same", "{rows}: {created} created, {updated} updated, {unchanged} unchanged, {failed} failed.")
	msgImportCSVSummaryDry         = i18n.AM("admin.import.csv_summary_dry", "{rows}: {created} will be created, {updated} updated, {failed}.")
	msgImportCSVSummaryDrySame     = i18n.AM("admin.import.csv_summary_dry_same", "{rows}: {created} will be created, {updated} updated, {unchanged} unchanged, {failed}.")
	// {failed} of csv_summary_dry*: the count with its verb.
	msgImportCSVHaveErrors     = i18n.AP("admin.import.csv_have_errors", "{n} have errors", "one", "{n} have an error")
	msgImportCSVCheckFail      = i18n.AM("admin.import.csv_check_fail", "The file could not be checked")
	msgImportCSVBackMapping    = i18n.AM("admin.import.csv_back_mapping", "Back to the mapping")
	msgImportCSVStopped        = i18n.AM("admin.import.csv_stopped", "The import stopped")
	msgImportFormTooLargeShort = i18n.AM("admin.import.form_too_large_short", "That form is too large.")
)

// csvStatusLabels names the statuses a new row may take.
var csvStatusLabels = map[entity.EntityStatus]string{
	entity.StatusDraft: msgEntitiesStatusDraft, entity.StatusPublished: msgEntitiesStatusPublished,
	entity.StatusScheduled: msgEntitiesStatusScheduled, entity.StatusArchived: msgEntitiesStatusArchived,
}

// csvTargetLabel names a mapping target in l: a fixed column as the export names it,
// an attribute by its path (data), "ignore" as such; anything else keeps the engine label.
func csvTargetLabel(l i18n.Localizer, t entitycsv.Target) string {
	if id, ok := exportColumnLabels[t.ID]; ok {
		return l.T(id)
	}
	if path, ok := strings.CutPrefix(t.ID, entitycsv.AttrPrefix); ok {
		return l.T(msgImportCSVTargetAttr, i18n.A("path", path))
	}
	if t.ID == entitycsv.IgnoreTarget {
		return l.T(msgImportCSVTargetIgnore)
	}
	return t.Label
}

var csvSteps = []string{msgImportCSVStepUpload, msgImportCSVStepMap, msgImportCSVStepDryRun, msgImportStepReport}

func csvStepList(l i18n.Localizer, current int) []ui.Step {
	out := make([]ui.Step, len(csvSteps))
	for i, id := range csvSteps {
		out[i] = ui.Step{Label: l.T(id), Current: i == current, Done: i < current}
	}
	return out
}

func (a *Admin) mountImportCSV(owner *httpx.Group) {
	owner.HandleFunc("GET "+csvBase, a.handleCSVUploadForm)
	owner.HandleFunc("POST "+csvBase, a.handleCSVUpload)
	owner.HandleFunc("GET "+csvBase+"/{id}", a.handleCSVMapForm)
	owner.HandleFunc("POST "+csvBase+"/{id}/map", a.handleCSVMap)
	owner.HandleFunc("GET "+csvBase+"/{id}/dry-run", a.handleCSVDryRun)
	owner.HandleFunc("POST "+csvBase+"/{id}/run", a.handleCSVRun)
	owner.HandleFunc("GET "+csvBase+"/{id}/report", a.handleCSVReport)
}

// csvReady answers the unavailable page itself when the import is not wired.
func (a *Admin) csvReady(w http.ResponseWriter, r *http.Request) (*entitycsv.Spool, bool) {
	c := a.deps.Content
	if c.EntityImport == nil || c.Entities == nil || c.CSVSpoolDir == "" {
		a.unavailableT(w, r, msgImportCSVUnavailable)
		return nil, false
	}
	spool := &entitycsv.Spool{Dir: c.CSVSpoolDir}
	spool.Sweep() // abandoned uploads go on the next wizard request, not only on the next upload
	return spool, true
}

func (a *Admin) csvURL(id uuid.UUID, tail string) string {
	return a.adminPath + csvBase + "/" + id.String() + tail
}

// csvUpload loads the upload named in the path with its state, answering the
// error page itself.
func (a *Admin) csvUpload(w http.ResponseWriter, r *http.Request) (*entitycsv.Spool, uuid.UUID, *entitycsv.State, bool) {
	spool, ok := a.csvReady(w, r)
	if !ok {
		return nil, uuid.Nil, nil, false
	}
	notFound := func() {
		a.errorBackT(w, r, http.StatusNotFound, msgImportCSVUploadNotFound, msgImportCSVUploadNotFoundBody, a.adminPath+csvBase, msgImportCSVBack)
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		notFound()
		return nil, uuid.Nil, nil, false
	}
	st, err := spool.LoadState(id)
	if errors.Is(err, entitycsv.ErrNoUpload) {
		notFound()
		return nil, uuid.Nil, nil, false
	}
	if err != nil {
		a.serverErrorT(w, r, msgImportCSVLoadFail, err)
		return nil, uuid.Nil, nil, false
	}
	return spool, id, st, true
}

// csvSchema finds the importable type with this slug.
func (a *Admin) csvSchema(r *http.Request, slug string) *entity.EntitySchema {
	return a.orderSchema(r, slug)
}

// ---- step 1: upload ----

type csvUploadData struct {
	Steps   []ui.Step
	Types   []ui.Option
	Errors  map[string]string
	Summary []ui.FieldError
	Action  string
	Back    string
	MaxMB   int
	MaxRows int
}

// csvCrumbs is Settings, Import & export, CSV import, then the step. The CSV
// wizard lives under the WordPress import tab's path but is not that page.
func (a *Admin) csvCrumbs(l i18n.Localizer, step string) []Crumb {
	trail := a.areaCrumbs("import")
	trail = trail[:len(trail)-1]
	if step == "" {
		return append(trail, Crumb{Label: l.T(msgImportCSVCrumb)})
	}
	return append(trail, Crumb{Label: l.T(msgImportCSVCrumb), Href: a.adminPath + csvBase}, Crumb{Label: step})
}

func (a *Admin) renderCSVUpload(w http.ResponseWriter, r *http.Request, status int, selected string, errs map[string]string, summary []ui.FieldError) {
	l := a.requestLocalizer(r)
	schemas, err := a.deps.Content.Entities.ListSchemas(r.Context())
	if err != nil {
		a.serverErrorT(w, r, msgImportCSVTypesFail, err)
		return
	}
	d := csvUploadData{Steps: csvStepList(l, 0), Errors: errs, Summary: summary, Action: a.adminPath + csvBase,
		Back: a.adminPath + "/settings/import", MaxMB: entitycsv.MaxFileBytes >> 20, MaxRows: entitycsv.MaxRows}
	for _, sc := range schemas {
		if !entity.IsReuseSchema(sc) {
			d.Types = append(d.Types, ui.Option{Value: sc.Slug, Label: sc.Name, Selected: sc.Slug == selected})
		}
	}
	v := a.NewView(w, r, l.T(msgImportCSVTitle))
	v.Crumbs = a.csvCrumbs(l, "")
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, status, "import/csv-upload", v)
}

func (a *Admin) handleCSVUploadForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.csvReady(w, r); !ok {
		return
	}
	a.renderCSVUpload(w, r, http.StatusOK, r.URL.Query().Get("type"), nil, nil)
}

func (a *Admin) handleCSVUpload(w http.ResponseWriter, r *http.Request) {
	spool, ok := a.csvReady(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	fail := func(field, labelID, msg string) {
		a.renderCSVUpload(w, r, http.StatusUnprocessableEntity, r.PostFormValue("type"),
			map[string]string{field: msg}, []ui.FieldError{{ID: field, Label: l.T(labelID), Message: msg}})
	}
	if err := parseImportUpload(w, r); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail("file", msgImportCSVFile, l.T(msgImportCSVTooLarge, i18n.A("mb", strconv.Itoa(entitycsv.MaxFileBytes>>20))))
			return
		}
		fail("file", msgImportCSVFile, l.T(msgImportUploadUnreadable))
		return
	}
	sc := a.csvSchema(r, r.PostFormValue("type"))
	if sc == nil {
		fail("type", msgImportCSVType, l.T(msgImportCSVChooseType))
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		fail("file", msgImportCSVFile, l.T(msgImportCSVChooseFile))
		return
	}
	defer f.Close()
	id, err := spool.Save(f, entitycsv.MaxFileBytes)
	switch {
	case errors.Is(err, entitycsv.ErrFileEmpty), errors.Is(err, entitycsv.ErrFileTooLarge):
		fail("file", msgImportCSVFile, sentence(err.Error()))
		return
	case err != nil:
		a.serverErrorT(w, r, msgImportCSVStoreFail, err)
		return
	}
	file, err := spool.Open(id)
	if err != nil {
		a.serverErrorT(w, r, msgImportCSVReadFail, err)
		return
	}
	header, sample, rows, err := entitycsv.Preview(file)
	file.Close()
	if err != nil {
		_ = spool.Remove(id)
		fail("file", msgImportCSVFile, sentence(err.Error()))
		return
	}
	st := &entitycsv.State{Type: sc.Slug, FileName: filepath.Base(hdr.Filename), Header: header, Sample: sample, Rows: rows}
	if err := spool.SaveState(id, st); err != nil {
		a.serverErrorT(w, r, msgImportCSVStoreFail, err)
		return
	}
	http.Redirect(w, r, a.csvURL(id, ""), http.StatusSeeOther)
}

// ---- step 2: map ----

type csvMapRow struct {
	ID      string
	Header  string
	Sample  []string
	Options []ui.Option
}

type csvMapData struct {
	Steps    []ui.Step
	Action   string
	Back     string
	Title    string
	Type     string
	FileName string
	Rows     int
	Lines    []csvMapRow
	Status   []ui.Option
	Summary  []ui.FieldError
}

func (a *Admin) renderCSVMap(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID, st *entitycsv.State, sc *entity.EntitySchema, chosen map[string]string, def entity.EntityStatus, summary []ui.FieldError) {
	l := a.requestLocalizer(r)
	attrs := entitycsv.AttributeColumns(sc.Schema)
	targets := entitycsv.Targets(attrs)
	d := csvMapData{Steps: csvStepList(l, 1), Action: a.csvURL(id, "/map"), Back: a.adminPath + csvBase + "?type=" + sc.Slug,
		Title: l.T(msgImportCSVMapTitle), Type: sc.Name, FileName: st.FileName, Rows: st.Rows, Summary: summary}
	for i, h := range st.Header {
		row := csvMapRow{ID: fmt.Sprintf("col-%d", i), Header: h}
		for _, s := range st.Sample {
			if i < len(s) {
				row.Sample = append(row.Sample, s[i])
			} else {
				row.Sample = append(row.Sample, "")
			}
		}
		for _, t := range targets {
			row.Options = append(row.Options, ui.Option{Value: t.ID, Label: csvTargetLabel(l, t), Selected: t.ID == chosen[h]})
		}
		d.Lines = append(d.Lines, row)
	}
	for _, s := range []entity.EntityStatus{entity.StatusDraft, entity.StatusPublished, entity.StatusScheduled, entity.StatusArchived} {
		d.Status = append(d.Status, ui.Option{Value: string(s), Label: l.T(csvStatusLabels[s]), Selected: s == def})
	}
	v := a.NewView(w, r, d.Title)
	v.Crumbs = a.csvCrumbs(l, d.Title)
	v.Data = d
	a.Render(w, r, status, "import/csv-map", v)
}

func (a *Admin) handleCSVMapForm(w http.ResponseWriter, r *http.Request) {
	_, id, st, ok := a.csvUpload(w, r)
	if !ok {
		return
	}
	sc := a.csvSchema(r, st.Type)
	if sc == nil {
		a.errorBackT(w, r, http.StatusNotFound, msgSchemasNotFound, msgSchemasNotFoundBody, a.adminPath+csvBase, msgImportCSVBack)
		return
	}
	chosen, def := entitycsv.Suggest(st.Header, entitycsv.AttributeColumns(sc.Schema)), entity.StatusDraft
	if st.Mapping != nil {
		chosen, def = st.Mapping.Cols, st.Mapping.Status
	}
	a.renderCSVMap(w, r, http.StatusOK, id, st, sc, chosen, def, nil)
}

func (a *Admin) handleCSVMap(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, csvFormLimit)
	spool, id, st, ok := a.csvUpload(w, r)
	if !ok {
		return
	}
	sc := a.csvSchema(r, st.Type)
	if sc == nil {
		a.errorBackT(w, r, http.StatusNotFound, msgSchemasNotFound, msgSchemasNotFoundBody, a.adminPath+csvBase, msgImportCSVBack)
		return
	}
	l := a.requestLocalizer(r)
	m := entitycsv.Mapping{Type: st.Type, Cols: map[string]string{}, Status: entity.EntityStatus(r.PostFormValue("status"))}
	if m.Status == "" {
		m.Status = entity.StatusDraft
	}
	for i, h := range st.Header {
		m.Cols[h] = r.PostFormValue(fmt.Sprintf("col-%d", i))
	}
	if err := m.Validate(st.Header, entitycsv.AttributeColumns(sc.Schema)); err != nil {
		a.renderCSVMap(w, r, http.StatusUnprocessableEntity, id, st, sc, m.Cols, m.Status,
			[]ui.FieldError{{ID: "col-0", Label: l.T(msgImportCSVColumns), Message: sentence(err.Error())}})
		return
	}
	st.Mapping, st.Dry, st.Done = &m, nil, nil
	if err := spool.SaveState(id, st); err != nil {
		a.serverErrorT(w, r, msgImportCSVMappingFail, err)
		return
	}
	http.Redirect(w, r, a.csvURL(id, "/dry-run"), http.StatusSeeOther)
}

// ---- step 3: dry run ----

type csvResultData struct {
	Steps      []ui.Step
	Title      string
	Type       string
	FileName   string
	Summary    string
	Errors     []entitycsv.RowError
	More       int
	Importable int
	Back       string
	Run        string
	List       string
	Done       bool
}

// csvSummary is the one-line result of a dry run or an import, in l.
func csvSummary(l i18n.Localizer, rep *entitycsv.Report, done bool) string {
	same := rep.Unchanged > 0
	args := []i18n.Arg{i18n.A("rows", l.Plural(msgImportCSVRows, rep.Rows)), i18n.A("created", strconv.Itoa(rep.Created)), i18n.A("updated", strconv.Itoa(rep.Updated))}
	if same {
		args = append(args, i18n.A("unchanged", strconv.Itoa(rep.Unchanged)))
	}
	id := msgImportCSVSummaryDry
	switch {
	case done && same:
		id = msgImportCSVSummaryDoneSame
	case done:
		id = msgImportCSVSummaryDone
	case same:
		id = msgImportCSVSummaryDrySame
	}
	if done {
		args = append(args, i18n.A("failed", strconv.Itoa(rep.Failed)))
	} else {
		args = append(args, i18n.A("failed", l.Plural(msgImportCSVHaveErrors, rep.Failed)))
	}
	return l.T(id, args...)
}

func (a *Admin) csvResult(l i18n.Localizer, id uuid.UUID, st *entitycsv.State, rep *entitycsv.Report, step int, done bool) csvResultData {
	d := csvResultData{Steps: csvStepList(l, step), Type: st.Type, FileName: st.FileName, Summary: csvSummary(l, rep, done),
		Errors: rep.Errors, More: rep.Failed - len(rep.Errors), Importable: rep.Created + rep.Updated, Done: done,
		Back: a.csvURL(id, ""), Run: a.csvURL(id, "/run"), List: a.adminPath + "/entities?type=" + st.Type}
	if done {
		d.Back = a.adminPath + csvBase + "?type=" + st.Type // the file is gone: start again
	}
	if d.More < 0 {
		d.More = 0
	}
	return d
}

func (a *Admin) handleCSVDryRun(w http.ResponseWriter, r *http.Request) {
	spool, id, st, ok := a.csvUpload(w, r)
	if !ok {
		return
	}
	if st.Done != nil {
		http.Redirect(w, r, a.csvURL(id, "/report"), http.StatusSeeOther)
		return
	}
	sc := a.csvSchema(r, st.Type)
	if st.Mapping == nil || sc == nil {
		http.Redirect(w, r, a.csvURL(id, ""), http.StatusSeeOther)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(csvRunWindow))
	f, err := spool.Open(id)
	if err != nil {
		a.serverErrorT(w, r, msgImportCSVReadFail, err)
		return
	}
	defer f.Close()
	rep, err := entitycsv.Run(r.Context(), a.deps.Content.EntityImport, a.csvActor(r), sc, *st.Mapping, f, true)
	if err != nil {
		a.csvRunFailed(w, r, id, msgImportCSVCheckFail, err)
		return
	}
	st.Dry = rep
	if err := spool.SaveState(id, st); err != nil {
		a.serverErrorT(w, r, msgImportCSVDryFail, err)
		return
	}
	l := a.requestLocalizer(r)
	v := a.NewView(w, r, l.T(msgImportCSVDryRun))
	v.Crumbs = a.csvCrumbs(l, v.Title)
	v.Data = a.csvResult(l, id, st, rep, 2, false)
	v.Width = "narrow"
	a.Render(w, r, http.StatusOK, "import/csv-dryrun", v)
}

func (a *Admin) csvActor(r *http.Request) *uuid.UUID {
	if u := userFrom(r.Context()); u != nil {
		if id, err := uuid.Parse(u.ID); err == nil {
			return &id
		}
	}
	return nil
}

// csvRunFailed shows why a run stopped and links back to the mapping. What a
// real run already stored stays; running it again updates those rows.
func (a *Admin) csvRunFailed(w http.ResponseWriter, r *http.Request, id uuid.UUID, headingID string, err error) {
	a.logger().Error(adminEnglish().T(headingID), "err", err)
	l := a.requestLocalizer(r)
	a.ErrorBack(w, r, http.StatusUnprocessableEntity, l.T(headingID), sentence(err.Error()), a.csvURL(id, ""), l.T(msgImportCSVBackMapping))
}

// ---- step 4: import and report ----

func (a *Admin) handleCSVRun(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, csvFormLimit)
	spool, id, st, ok := a.csvUpload(w, r)
	if !ok {
		return
	}
	if st.Done != nil {
		http.Redirect(w, r, a.csvURL(id, "/report"), http.StatusSeeOther)
		return
	}
	sc := a.csvSchema(r, st.Type)
	if st.Mapping == nil || sc == nil {
		http.Redirect(w, r, a.csvURL(id, ""), http.StatusSeeOther)
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(csvRunWindow))
	_ = rc.SetReadDeadline(time.Now().Add(csvRunWindow))
	f, err := spool.Open(id)
	if err != nil {
		a.serverErrorT(w, r, msgImportCSVReadFail, err)
		return
	}
	rep, err := entitycsv.Run(r.Context(), a.deps.Content.EntityImport, a.csvActor(r), sc, *st.Mapping, f, false)
	f.Close()
	if err != nil {
		a.csvRunFailed(w, r, id, msgImportCSVStopped, err)
		return
	}
	st.Done = rep
	if err := spool.SaveState(id, st); err != nil {
		a.logger().Error("csv import: report not stored", "err", err)
	}
	_ = spool.Remove(id)
	a.audit(r, "entity.import_csv", st.Type, map[string]any{
		"created": rep.Created, "updated": rep.Updated, "unchanged": rep.Unchanged, "failed": rep.Failed, "rows": rep.Rows, "file": st.FileName,
	})
	http.Redirect(w, r, a.csvURL(id, "/report"), http.StatusSeeOther)
}

func (a *Admin) handleCSVReport(w http.ResponseWriter, r *http.Request) {
	_, id, st, ok := a.csvUpload(w, r)
	if !ok {
		return
	}
	if st.Done == nil {
		http.Redirect(w, r, a.csvURL(id, ""), http.StatusSeeOther)
		return
	}
	l := a.requestLocalizer(r)
	v := a.NewView(w, r, l.T(msgImportCSVReportTitle))
	v.Crumbs = a.csvCrumbs(l, v.Title)
	v.Data = a.csvResult(l, id, st, st.Done, 3, true)
	v.Width = "narrow"
	a.Render(w, r, http.StatusOK, "import/csv-report", v)
}
