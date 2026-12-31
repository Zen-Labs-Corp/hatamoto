package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/wpimport"
)

// Refusals are fixed sentences: the file's content and name are never echoed.
const (
	redirectsImportRefused = "That is not a CSV of redirects. Use the columns from, to, code (or source, target, code), up to 1 MiB."
	redirectsImportTooMany = "That has more than 5000 rules. Split it and import each part."
	redirectsImportEmpty   = "Choose a CSV file or paste at least one row."
	redirectsImportOneFile = "Choose one file."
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
	v := a.NewView(w, r, "Import redirects")
	v.Crumbs = a.areaCrumbs("redirects", Crumb{Label: "Import redirects"})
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
	text, fileUsed, refusal := readRedirectImport(r)
	var rows []importRow
	more := 0
	if refusal == "" {
		rows, more, refusal = planRedirectImport(text, a.siteHost(r))
	}
	if refusal != "" {
		a.renderRedirectImport(w, r, http.StatusUnprocessableEntity, redirectImportPage{Step: "form", Error: refusal})
		return
	}
	if err := markExistingSources(r.Context(), rs, rows); err != nil {
		a.logger().Error("import preview lookup failed", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The existing redirects could not be checked.")
		return
	}
	add := 0
	t := ui.Table{
		ID: "import-preview", Caption: "Import preview. Row is the line in the file; a header is line 1.", BaseURL: a.adminPath + "/settings/redirects/import",
		Columns: []ui.Col{{Key: "row", Label: "Row", Role: "num"}, {Key: "from", Label: "From", Role: "title"}, {Key: "to", Label: "To"}, {Key: "code", Label: "Type"}, {Key: "result", Label: "Result"}},
	}
	for _, row := range rows {
		result := "Will add"
		if row.Problem != "" {
			result = "Skipped: " + row.Problem
		} else {
			add++
		}
		var code ui.Cell
		if row.Code != 0 && redirect.ValidStatusCode(row.Code) {
			code = ui.Cell{Badge: codeBadge(adminEnglish(), row.Code)}
		} else {
			code = ui.Cell{Text: strconv.Itoa(row.Code)}
		}
		t.Rows = append(t.Rows, ui.Row{ID: "line-" + strconv.Itoa(row.Line), Label: "line " + strconv.Itoa(row.Line), Cells: []ui.Cell{
			{Text: strconv.Itoa(row.Line)}, {Text: row.Source}, {Text: row.Target}, code, {Text: result},
		}})
	}
	a.renderRedirectImport(w, r, http.StatusOK, redirectImportPage{
		Step: "preview", Rows: text, FileUsed: fileUsed, Add: add, Table: t,
		Summary: fmt.Sprintf("%d will be added, %d will be skipped", add, len(rows)-add+more) + andMore(more),
	})
}

// markExistingSources flags the rows still to be added whose source already has
// a rule, with one lookup of all their sources. The confirm step checks each
// row again as it stores it.
func markExistingSources(ctx context.Context, rs RedirectStore, rows []importRow) error {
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
			rows[i].Problem = adminEnglish().T(msgRedirSourceExists)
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
	text := r.PostFormValue("rows")
	refusal := ""
	if len(text) > wpimport.MaxRedirectsFileBytes {
		refusal = redirectsImportRefused
	} else if strings.TrimSpace(text) == "" {
		refusal = redirectsImportEmpty
	}
	var rows []importRow
	more := 0
	if refusal == "" {
		rows, more, refusal = planRedirectImport(text, a.siteHost(r))
	}
	if refusal != "" {
		a.renderRedirectImport(w, r, http.StatusUnprocessableEntity, redirectImportPage{Step: "form", Error: refusal})
		return
	}
	ctx := r.Context()
	added := 0
	t := ui.Table{
		ID: "import-result", Caption: "Skipped rows. Row is the line in the file; a header is line 1.", BaseURL: a.adminPath + "/settings/redirects/import",
		Columns: []ui.Col{{Key: "row", Label: "Row", Role: "num"}, {Key: "from", Label: "From", Role: "title"}, {Key: "result", Label: "Result"}},
	}
	for _, row := range rows {
		if row.Problem == "" {
			if ctx.Err() != nil {
				row.Problem = "Not saved: the request stopped"
			} else {
				created, err := rs.CreateRedirect(ctx, &redirect.CreateRedirectInput{SourcePath: row.Source, TargetURL: row.Target, StatusCode: row.Code, Inactive: !row.Enabled})
				switch {
				case err == nil:
					added++
					a.audit(r, AuditRedirectCreated, created.ID.String(), redirectAuditDetail(row.Source, row.Target, row.Code, row.Enabled))
				default:
					if _, msg, ok := redirectErr(adminEnglish(), err); ok {
						row.Problem = msg
					} else {
						a.logger().Error("import redirect failed", "line", row.Line, "err", err)
						row.Problem = "Could not be saved"
					}
				}
			}
		}
		if row.Problem != "" {
			t.Rows = append(t.Rows, ui.Row{ID: "line-" + strconv.Itoa(row.Line), Label: "line " + strconv.Itoa(row.Line), Cells: []ui.Cell{
				{Text: strconv.Itoa(row.Line)}, {Text: row.Source}, {Text: "Skipped: " + row.Problem},
			}})
		}
	}
	if added > 0 {
		a.invalidate(context.WithoutCancel(ctx)) // the rules are saved even if the client left
	}
	a.renderRedirectImport(w, r, http.StatusOK, redirectImportPage{
		Step: "result", Table: t, Add: added,
		Summary: fmt.Sprintf("%d redirects added, %d skipped.", added, len(t.Rows)+more) + andMore(more),
	})
}

// readRedirectImport returns the text to import from the multipart file or the
// pasted rows. A file wins over pasted rows; fileUsed says both were given.
func readRedirectImport(r *http.Request) (text string, fileUsed bool, refusal string) {
	if err := r.ParseMultipartForm(wpimport.MaxRedirectsFileBytes); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return "", false, redirectsImportRefused
	}
	pasted := r.FormValue("rows")
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
		files := r.MultipartForm.File["file"]
		if len(files) > 1 {
			return "", false, redirectsImportOneFile
		}
		if len(files) == 1 {
			hdr := files[0]
			if hdr.Size > wpimport.MaxRedirectsFileBytes {
				return "", false, redirectsImportRefused
			}
			f, err := hdr.Open()
			if err != nil {
				return "", false, redirectsImportRefused
			}
			defer f.Close()
			data, err := io.ReadAll(io.LimitReader(f, wpimport.MaxRedirectsFileBytes+1))
			if err != nil || len(data) > wpimport.MaxRedirectsFileBytes || !utf8.Valid(data) {
				return "", false, redirectsImportRefused
			}
			if strings.TrimSpace(string(data)) == "" {
				return "", false, redirectsImportEmpty
			}
			return string(data), strings.TrimSpace(pasted) != "", ""
		}
	}
	switch {
	case len(pasted) > wpimport.MaxRedirectsFileBytes || !utf8.ValidString(pasted):
		return "", false, redirectsImportRefused
	case strings.TrimSpace(pasted) == "":
		return "", false, redirectsImportEmpty
	}
	return pasted, false, ""
}

// planRedirectImport parses the text and gives every line its verdict, with
// the same checks as the New redirect form.
func planRedirectImport(text, host string) (rows []importRow, more int, refusal string) {
	parsed, err := wpimport.ParseRedirectsCSV(strings.NewReader(text))
	if err != nil {
		return nil, 0, redirectsImportRefused
	}
	if parsed.OverLimit > 0 {
		return nil, 0, redirectsImportTooMany
	}
	if len(parsed.Rows) == 0 {
		return nil, 0, redirectsImportEmpty
	}
	rows = make([]importRow, 0, len(parsed.Rows))
	for _, p := range parsed.Rows {
		row := importRow{Line: p.Line, Source: p.Rule.Source, Target: p.Rule.Target, Code: p.Rule.Code, Enabled: p.Rule.Enabled}
		switch p.Reason {
		case "", wpimport.SkipUnsafeSource, wpimport.SkipUnsafeTarget, wpimport.SkipNoSource:
			row.Problem = importRowProblem(p.Rule, host)
			if row.Problem == "" && p.Reason != "" {
				row.Problem = importSkipSentence(p.Reason)
			}
		default:
			row.Problem = importSkipSentence(p.Reason)
		}
		rows = append(rows, row)
	}
	return rows, parsed.MoreSkipped, ""
}

func importSkipSentence(reason string) string {
	switch reason {
	case wpimport.SkipSelf:
		return "Points to itself"
	case wpimport.SkipDuplicate:
		return "Duplicate source in this file"
	case wpimport.SkipQuery:
		return "Leave out ? and what follows in From"
	case wpimport.SkipUnknownShape:
		return "Could not read this line. Use from,to,code"
	case wpimport.SkipRegex:
		return "Regular expression rules cannot be imported"
	}
	if strings.HasSuffix(reason, " match") {
		return "Only rules for every visitor can be imported"
	}
	if strings.HasSuffix(reason, " action") {
		return "Not a redirect type. Use 301, 302, 307 or 308"
	}
	return "Cannot be imported"
}

// importRowProblem runs the New redirect form's checks, then the wildcard
// rules the store enforces, and returns the first problem.
func importRowProblem(rule wpimport.RedirectRule, host string) string {
	f := redirectForm{Source: rule.Source, Target: rule.Target, Code: strconv.Itoa(rule.Code)}
	validateRedirect(adminEnglish(), &f, host)
	for _, k := range []string{"source", "target", "code"} {
		if m := f.Errors[k]; m != "" {
			return m
		}
	}
	if err := redirect.ValidatePatternRule(rule.Source, rule.Target); err != nil {
		if _, msg, ok := redirectErr(adminEnglish(), err); ok {
			return msg
		}
		return "Cannot be imported"
	}
	return ""
}

// andMore says how many skipped lines the table leaves out.
func andMore(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" The first %d are listed. And %d more are not.", wpimport.MaxRedirectFailures, n)
}
