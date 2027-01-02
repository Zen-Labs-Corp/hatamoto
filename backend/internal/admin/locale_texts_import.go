package admin

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
)

const (
	localeTextsImportPath = localeTextsPath + "/import"
	// maxLocaleTextsImport is the size limit of a catalog file.
	maxLocaleTextsImport = 4 << 20
	// maxImportProblems caps the problems listed after a refused file.
	maxImportProblems = 20
)

type localeTextsImportData struct {
	Summary []ui.FieldError
	Locales []ui.Option
	Action  string
	Back    string
}

func (a *Admin) handleLocaleTextsImportForm(w http.ResponseWriter, r *http.Request) {
	c, ok := a.localeTextsContext(w, r)
	if !ok {
		return
	}
	a.renderLocaleTextsImport(w, r, http.StatusOK, c, c.pick(r.URL.Query().Get("locale")), nil)
}

func (a *Admin) handleLocaleTextsImport(w http.ResponseWriter, r *http.Request) {
	c, ok := a.localeTextsContext(w, r)
	if !ok {
		return
	}
	// The CSRF middleware may have parsed the form already.
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		a.errorT(w, r, http.StatusBadRequest, msgLocalesBadRequest, msgLocaleTextsImportUnreadable)
		return
	}
	l := a.requestLocalizer(r)
	tag := r.PostFormValue("locale")
	fail := func(errs ...ui.FieldError) {
		a.renderLocaleTextsImport(w, r, http.StatusUnprocessableEntity, c, c.pick(tag), errs)
	}
	if !c.has(tag) {
		fail(ui.FieldError{ID: "import-locale", Label: l.T(msgLocaleTextsLocale), Message: l.T(msgLocaleTextsLocaleUnknown)})
		return
	}
	if len(r.MultipartForm.File["file"]) > 1 {
		fail(ui.FieldError{ID: "catalog-file", Label: l.T(msgLocaleTextsFile), Message: l.T(msgLocaleTextsOneFile)})
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(ui.FieldError{ID: "catalog-file", Label: l.T(msgLocaleTextsFile), Message: l.T(msgLocaleTextsNoFile)})
		return
	}
	defer func() { _ = file.Close() }()
	b, err := io.ReadAll(io.LimitReader(file, maxLocaleTextsImport+1))
	if err != nil {
		fail(ui.FieldError{ID: "catalog-file", Label: l.T(msgLocaleTextsFile), Message: l.T(msgLocaleTextsFileUnreadable)})
		return
	}
	if len(b) > maxLocaleTextsImport {
		fail(ui.FieldError{ID: "catalog-file", Label: l.T(msgLocaleTextsFile), Message: l.T(msgLocaleTextsFileTooLarge)})
		return
	}
	f, err := i18n.ParseFile(b)
	if err != nil {
		fail(ui.FieldError{ID: "catalog-file", Label: l.T(msgLocaleTextsFile), Message: sentence(err.Error())})
		return
	}
	if f.Locale != "" {
		if fileTag, ok := i18n.NormalizeLocale(f.Locale); !ok || fileTag != tag {
			msg := l.T(msgLocaleTextsFileOtherLocale, i18n.A("tag", f.Locale))
			fail(ui.FieldError{ID: "catalog-file", Label: l.T(msgLocaleTextsFile), Message: msg})
			return
		}
	}
	rows, skipped, errs := c.cat.ImportRows(f)
	// Same rule as the texts page: a plural form the locale does not use has no row.
	forms := i18n.PluralForms(tag)
	for _, e := range f.Entries {
		for form := range e.Plural {
			if _, imported := rows[i18n.Key(e.ID, form)]; imported && !slices.Contains(forms, form) {
				errs = append(errs, errors.New(l.T(msgLocaleTextsPluralUnused, i18n.A("id", e.ID), i18n.A("form", strconv.Quote(form)), i18n.A("name", localeDisplayName(tag)))))
			}
		}
	}
	if len(errs) > 0 {
		lines := make([]string, len(errs))
		for i, e := range errs {
			lines[i] = importProblem(e.Error())
		}
		sort.Strings(lines)
		var out []ui.FieldError
		for i, line := range lines {
			if i == maxImportProblems {
				out = append(out, ui.FieldError{ID: "catalog-file", Label: l.T(msgLocaleTextsFile),
					Message: l.Plural(msgLocaleTextsMoreProblems, len(lines)-maxImportProblems)})
				break
			}
			out = append(out, ui.FieldError{ID: "catalog-file", Label: l.T(msgLocaleTextsFile), Message: line})
		}
		fail(out...)
		return
	}
	if err := c.store.Apply(r.Context(), tag, rows, nil); err != nil {
		a.logger().Error("language texts import", "err", logLine(err))
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgLocaleTextsImportFail)
		return
	}
	a.audit(r, "i18n.import", tag, map[string]any{"locale": tag, "set": len(rows), "skipped": skipped})
	a.invalidate(r.Context())
	msg := l.Plural(msgLocaleTextsImported, len(rows), i18n.A("name", localeDisplayName(tag)))
	if skipped > 0 {
		msg += " " + l.Plural(msgLocaleTextsImportSkipped, skipped)
	}
	a.SetFlash(w, r, "success", msg)
	http.Redirect(w, r, a.adminPath+localeTextsPath+"?locale="+url.QueryEscape(tag), http.StatusSeeOther)
}

func (a *Admin) renderLocaleTextsImport(w http.ResponseWriter, r *http.Request, status int, c *localeTextsCtx, tag string, errs []ui.FieldError) {
	d := localeTextsImportData{
		Summary: errs,
		Action:  a.adminPath + localeTextsImportPath,
		Back:    a.adminPath + localeTextsPath + "?locale=" + url.QueryEscape(tag),
	}
	for _, e := range c.entries {
		d.Locales = append(d.Locales, ui.Option{Value: e.Tag, Label: localeDisplayName(e.Tag), Selected: e.Tag == tag})
	}
	v := a.newViewT(w, r, msgLocaleTextsImportTitle)
	v.Section, v.Tab = "locales", "locale-texts"
	v.Data = d
	a.Render(w, r, status, "settings/locale-texts-import", v)
}

// importProblem ends a problem with a full stop. A problem that starts with a
// string ID ("core.x: ...") keeps it as written; the others start with a capital.
func importProblem(msg string) string {
	if first, _, _ := strings.Cut(msg, " "); strings.ContainsAny(first, ".:") {
		return fullStop(msg)
	}
	return sentence(msg)
}
