package admin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/wpimport"
)

// Refusals are fixed sentences: the file's content and name are never echoed.
// They travel as ids and are read where the page is built.
var (
	msgRedirImportRefused        = i18n.AM("admin.redirects.import_refused", "That is not a CSV of redirects. Use the columns from, to, code (or source, target, code), up to 1 MiB.")
	msgRedirImportTooMany        = i18n.AM("admin.redirects.import_too_many", "That has more than 5000 rules. Split it and import each part.")
	msgRedirImportEmpty          = i18n.AM("admin.redirects.import_empty", "Choose a CSV file or paste at least one row.")
	msgRedirImportOneFile        = i18n.AM("admin.redirects.import_one_file", "Choose one file.")
	msgRedirImportTitle          = i18n.AM("admin.redirects.import_title", "Import redirects")
	msgRedirImportCheckFail      = i18n.AM("admin.redirects.import_check_fail", "The existing redirects could not be checked.")
	msgRedirImportPreviewCaption = i18n.AM("admin.redirects.import_preview_caption", "Import preview. Row is the line in the file; a header is line 1.")
	msgRedirImportColRow         = i18n.AM("admin.redirects.import_col_row", "Row")
	msgRedirImportColResult      = i18n.AM("admin.redirects.import_col_result", "Result")
	msgRedirImportWillAdd        = i18n.AM("admin.redirects.import_will_add", "Will add")
	msgRedirImportSkipped        = i18n.AM("admin.redirects.import_skipped", "Skipped: {problem}")
	msgRedirImportLine           = i18n.AM("admin.redirects.import_line", "line {line}")
	msgRedirImportPreviewSummary = i18n.AP("admin.redirects.import_preview_summary", "{n} will be added, {skipped} will be skipped", "one", "{n} will be added, {skipped} will be skipped")
	msgRedirImportAndMore        = i18n.AP("admin.redirects.import_and_more", "The first {listed} are listed. And {n} more are not.", "one", "The first {listed} are listed. And {n} more are not.")
	msgRedirImportResultCaption  = i18n.AM("admin.redirects.import_result_caption", "Skipped rows. Row is the line in the file; a header is line 1.")
	msgRedirImportNotSaved       = i18n.AM("admin.redirects.import_not_saved", "Not saved: the request stopped")
	msgRedirImportSaveFailed     = i18n.AM("admin.redirects.import_save_failed", "Could not be saved")
	msgRedirImportResultSummary  = i18n.AP("admin.redirects.import_result_summary", "{n} redirects added, {skipped} skipped.", "one", "{n} redirects added, {skipped} skipped.")
	msgRedirSkipSelf             = i18n.AM("admin.redirects.skip_self", "Points to itself")
	msgRedirSkipDuplicate        = i18n.AM("admin.redirects.skip_duplicate", "Duplicate source in this file")
	msgRedirSkipQuery            = i18n.AM("admin.redirects.skip_query", "Leave out ? and what follows in From")
	msgRedirSkipShape            = i18n.AM("admin.redirects.skip_shape", "Could not read this line. Use from,to,code")
	msgRedirSkipRegex            = i18n.AM("admin.redirects.skip_regex", "Regular expression rules cannot be imported")
	msgRedirSkipMatch            = i18n.AM("admin.redirects.skip_match", "Only rules for every visitor can be imported")
	msgRedirSkipAction           = i18n.AM("admin.redirects.skip_action", "Not a redirect type. Use 301, 302, 307 or 308")
	msgRedirSkipOther            = i18n.AM("admin.redirects.skip_other", "Cannot be imported")
)

// redirectImportPage is the data of the import page in its three steps.
type redirectImportPage struct {
	Step     string // "form", "preview" or "result"
	Error    string
	Rows     string // the raw text, carried to the confirm step (preview only)
	FileUsed bool   // a file and pasted rows were both given; the file was used
	Summary  string
	Add      int
	Table    ui.Table
}

// importRow is one line of the import with its verdict: Problem is empty when
// the rule can be added.
type importRow struct {
	Line           int
	Source, Target string
	Code           int
	Enabled        bool
	Problem        string
}

func (a *Admin) handleRedirectsImportForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.redirectStore(w, r); !ok {
		return
	}
	a.renderRedirectImport(w, r, http.StatusOK, redirectImportPage{Step: "form"})
}

func (a *Admin) renderRedirectImport(w http.ResponseWriter, r *http.Request, status int, p redirectImportPage) {
	l := a.requestLocalizer(r)
	v := a.NewView(w, r, l.T(msgRedirImportTitle))
	v.Crumbs = a.areaCrumbs("redirects", Crumb{Label: l.T(msgRedirImportTitle)})
	v.Data = p
	a.Render(w, r, status, "redirects/import", v)
}

// handleRedirectsImportPreview parses the file or pasted rows and shows what
// would happen. Nothing is stored.
func (a *Admin) handleRedirectsImportPreview(w http.ResponseWriter, r *http.Request) {
	rs, ok := a.redirectStore(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	text, fileUsed, refusal := readRedirectImport(r)
	var rows []importRow
	more := 0
	if refusal == "" {
		rows, more, refusal = planRedirectImport(l, text, a.siteHost(r))
	}
	if refusal != "" {
		a.renderRedirectImport(w, r, http.StatusUnprocessableEntity, redirectImportPage{Step: "form", Error: l.T(refusal)})
		return
	}
	if err := markExistingSources(r.Context(), l, rs, rows); err != nil {
		a.logger().Error("import preview lookup failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRedirImportCheckFail)
		return
	}
	add := 0
	t := ui.Table{
		ID: "import-preview", Caption: l.T(msgRedirImportPreviewCaption), BaseURL: a.adminPath + "/settings/redirects/import",
		Columns: []ui.Col{{Key: "row", Label: l.T(msgRedirImportColRow), Role: "num"}, {Key: "from", Label: l.T(msgRedirFrom), Role: "title"}, {Key: "to", Label: l.T(msgRedirTo)}, {Key: "code", Label: l.T(msgRedirType)}, {Key: "result", Label: l.T(msgRedirImportColResult)}},
	}
	for _, row := range rows {
		result := l.T(msgRedirImportWillAdd)
		if row.Problem != "" {
			result = l.T(msgRedirImportSkipped, i18n.A("problem", row.Problem))
		} else {
			add++
		}
		var code ui.Cell
		if row.Code != 0 && redirect.ValidStatusCode(row.Code) {
			code = ui.Cell{Badge: codeBadge(l, row.Code)}
		} else {
			code = ui.Cell{Text: strconv.Itoa(row.Code)}
		}
		t.Rows = append(t.Rows, ui.Row{ID: "line-" + strconv.Itoa(row.Line), Label: l.T(msgRedirImportLine, i18n.A("line", strconv.Itoa(row.Line))), Cells: []ui.Cell{
			{Text: strconv.Itoa(row.Line)}, {Text: row.Source}, {Text: row.Target}, code, {Text: result},
		}})
	}
	a.renderRedirectImport(w, r, http.StatusOK, redirectImportPage{
		Step: "preview", Rows: text, FileUsed: fileUsed, Add: add, Table: t,
		Summary: l.Plural(msgRedirImportPreviewSummary, add, i18n.A("skipped", strconv.Itoa(len(rows)-add+more))) + andMore(l, more),
	})
}

// markExistingSources flags the rows still to be added whose source already has
// a rule, with one lookup of all their sources. The confirm step checks each
// row again as it stores it.
func markExistingSources(ctx context.Context, l i18n.Localizer, rs RedirectStore, rows []importRow) error {
	var sources []string
	for _, row := range rows {
		if row.Problem == "" {
			sources = append(sources, row.Source)
		}
	}
	existing, err := rs.ExistingSourcePaths(ctx, sources)
	if err != nil {
		return err
	}
	have := make(map[string]bool, len(existing))
	for _, p := range existing {
		have[p] = true
	}
	for i := range rows {
		if rows[i].Problem == "" && have[rows[i].Source] {
			rows[i].Problem = l.T(msgRedirSourceExists)
		}
	}
	return nil
}

// handleRedirectsImportConfirm re-reads the text the preview carried (the
// client's idea of the rules is never trusted), then adds each valid rule
// through the store, one by one: a failing row never blocks the others.
func (a *Admin) handleRedirectsImportConfirm(w http.ResponseWriter, r *http.Request) {
	rs, ok := a.redirectStore(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	text := r.PostFormValue("rows")
	refusal := ""
	if len(text) > wpimport.MaxRedirectsFileBytes {
		refusal = msgRedirImportRefused
	} else if strings.TrimSpace(text) == "" {
		refusal = msgRedirImportEmpty
	}
	var rows []importRow
	more := 0
	if refusal == "" {
		rows, more, refusal = planRedirectImport(l, text, a.siteHost(r))
	}
	if refusal != "" {
		a.renderRedirectImport(w, r, http.StatusUnprocessableEntity, redirectImportPage{Step: "form", Error: l.T(refusal)})
		return
	}
	ctx := r.Context()
	added := 0
	t := ui.Table{
		ID: "import-result", Caption: l.T(msgRedirImportResultCaption), BaseURL: a.adminPath + "/settings/redirects/import",
		Columns: []ui.Col{{Key: "row", Label: l.T(msgRedirImportColRow), Role: "num"}, {Key: "from", Label: l.T(msgRedirFrom), Role: "title"}, {Key: "result", Label: l.T(msgRedirImportColResult)}},
	}
	for _, row := range rows {
		if row.Problem == "" {
			if ctx.Err() != nil {
				row.Problem = l.T(msgRedirImportNotSaved)
			} else {
				created, err := rs.CreateRedirect(ctx, &redirect.CreateRedirectInput{SourcePath: row.Source, TargetURL: row.Target, StatusCode: row.Code, Inactive: !row.Enabled})
				switch {
				case err == nil:
					added++
					a.audit(r, AuditRedirectCreated, created.ID.String(), redirectAuditDetail(row.Source, row.Target, row.Code, row.Enabled))
				default:
					if _, msg, ok := redirectErr(l, err); ok {
						row.Problem = msg
					} else {
						a.logger().Error("import redirect failed", "line", row.Line, "err", err)
						row.Problem = l.T(msgRedirImportSaveFailed)
					}
				}
			}
		}
		if row.Problem != "" {
			t.Rows = append(t.Rows, ui.Row{ID: "line-" + strconv.Itoa(row.Line), Label: l.T(msgRedirImportLine, i18n.A("line", strconv.Itoa(row.Line))), Cells: []ui.Cell{
				{Text: strconv.Itoa(row.Line)}, {Text: row.Source}, {Text: l.T(msgRedirImportSkipped, i18n.A("problem", row.Problem))},
			}})
		}
	}
	if added > 0 {
		a.invalidate(context.WithoutCancel(ctx)) // the rules are saved even if the client left
	}
	a.renderRedirectImport(w, r, http.StatusOK, redirectImportPage{
		Step: "result", Table: t, Add: added,
		Summary: l.Plural(msgRedirImportResultSummary, added, i18n.A("skipped", strconv.Itoa(len(t.Rows)+more))) + andMore(l, more),
	})
}

// readRedirectImport returns the text to import from the multipart file or the
// pasted rows. A file wins over pasted rows; fileUsed says both were given.
func readRedirectImport(r *http.Request) (text string, fileUsed bool, refusal string) {
	if err := r.ParseMultipartForm(wpimport.MaxRedirectsFileBytes); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return "", false, msgRedirImportRefused
	}
	pasted := r.FormValue("rows")
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
		files := r.MultipartForm.File["file"]
		if len(files) > 1 {
			return "", false, msgRedirImportOneFile
		}
		if len(files) == 1 {
			hdr := files[0]
			if hdr.Size > wpimport.MaxRedirectsFileBytes {
				return "", false, msgRedirImportRefused
			}
			f, err := hdr.Open()
			if err != nil {
				return "", false, msgRedirImportRefused
			}
			defer f.Close()
			data, err := io.ReadAll(io.LimitReader(f, wpimport.MaxRedirectsFileBytes+1))
			if err != nil || len(data) > wpimport.MaxRedirectsFileBytes || !utf8.Valid(data) {
				return "", false, msgRedirImportRefused
			}
			if strings.TrimSpace(string(data)) == "" {
				return "", false, msgRedirImportEmpty
			}
			return string(data), strings.TrimSpace(pasted) != "", ""
		}
	}
	switch {
	case len(pasted) > wpimport.MaxRedirectsFileBytes || !utf8.ValidString(pasted):
		return "", false, msgRedirImportRefused
	case strings.TrimSpace(pasted) == "":
		return "", false, msgRedirImportEmpty
	}
	return pasted, false, ""
}

// planRedirectImport parses the text and gives every line its verdict, with
// the same checks as the New redirect form.
func planRedirectImport(l i18n.Localizer, text, host string) (rows []importRow, more int, refusal string) {
	parsed, err := wpimport.ParseRedirectsCSV(strings.NewReader(text))
	if err != nil {
		return nil, 0, msgRedirImportRefused
	}
	if parsed.OverLimit > 0 {
		return nil, 0, msgRedirImportTooMany
	}
	if len(parsed.Rows) == 0 {
		return nil, 0, msgRedirImportEmpty
	}
	rows = make([]importRow, 0, len(parsed.Rows))
	for _, p := range parsed.Rows {
		row := importRow{Line: p.Line, Source: p.Rule.Source, Target: p.Rule.Target, Code: p.Rule.Code, Enabled: p.Rule.Enabled}
		switch p.Reason {
		case "", wpimport.SkipUnsafeSource, wpimport.SkipUnsafeTarget, wpimport.SkipNoSource:
			row.Problem = importRowProblem(l, p.Rule, host)
			if row.Problem == "" && p.Reason != "" {
				row.Problem = importSkipSentence(l, p.Reason)
			}
		default:
			row.Problem = importSkipSentence(l, p.Reason)
		}
		rows = append(rows, row)
	}
	return rows, parsed.MoreSkipped, ""
}

func importSkipSentence(l i18n.Localizer, reason string) string {
	switch reason {
	case wpimport.SkipSelf:
		return l.T(msgRedirSkipSelf)
	case wpimport.SkipDuplicate:
		return l.T(msgRedirSkipDuplicate)
	case wpimport.SkipQuery:
		return l.T(msgRedirSkipQuery)
	case wpimport.SkipUnknownShape:
		return l.T(msgRedirSkipShape)
	case wpimport.SkipRegex:
		return l.T(msgRedirSkipRegex)
	}
	if strings.HasSuffix(reason, " match") {
		return l.T(msgRedirSkipMatch)
	}
	if strings.HasSuffix(reason, " action") {
		return l.T(msgRedirSkipAction)
	}
	return l.T(msgRedirSkipOther)
}

// importRowProblem runs the New redirect form's checks, then the wildcard
// rules the store enforces, and returns the first problem.
func importRowProblem(l i18n.Localizer, rule wpimport.RedirectRule, host string) string {
	f := redirectForm{Source: rule.Source, Target: rule.Target, Code: strconv.Itoa(rule.Code)}
	validateRedirect(l, &f, host)
	for _, k := range []string{"source", "target", "code"} {
		if m := f.Errors[k]; m != "" {
			return m
		}
	}
	if err := redirect.ValidatePatternRule(rule.Source, rule.Target); err != nil {
		if _, msg, ok := redirectErr(l, err); ok {
			return msg
		}
		return l.T(msgRedirSkipOther)
	}
	return ""
}

// andMore says how many skipped lines the table leaves out.
func andMore(l i18n.Localizer, n int) string {
	if n == 0 {
		return ""
	}
	return " " + l.Plural(msgRedirImportAndMore, n, i18n.A("listed", strconv.Itoa(wpimport.MaxRedirectFailures)))
}
