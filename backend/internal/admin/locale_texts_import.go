package admin

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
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
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read. Nothing was imported.")
		return
	}
	tag := r.PostFormValue("locale")
	fail := func(errs ...ui.FieldError) {
		a.renderLocaleTextsImport(w, r, http.StatusUnprocessableEntity, c, c.pick(tag), errs)
	}
	if !c.has(tag) {
		fail(ui.FieldError{ID: "import-locale", Label: "Locale", Message: "That locale is not configured on this site."})
		return
	}
	if len(r.MultipartForm.File["file"]) > 1 {
		fail(ui.FieldError{ID: "catalog-file", Label: "File", Message: "Choose one catalog file."})
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(ui.FieldError{ID: "catalog-file", Label: "File", Message: "Choose a catalog file."})
		return
	}
	defer func() { _ = file.Close() }()
	b, err := io.ReadAll(io.LimitReader(file, maxLocaleTextsImport+1))
	if err != nil {
		fail(ui.FieldError{ID: "catalog-file", Label: "File", Message: "The file could not be read. Try again."})
		return
	}
	if len(b) > maxLocaleTextsImport {
		fail(ui.FieldError{ID: "catalog-file", Label: "File", Message: "The file is larger than 4 MiB."})
		return
	}
	f, err := i18n.ParseFile(b)
	if err != nil {
		fail(ui.FieldError{ID: "catalog-file", Label: "File", Message: sentence(err.Error())})
		return
	}
	if f.Locale != "" {
		if fileTag, ok := i18n.NormalizeLocale(f.Locale); !ok || fileTag != tag {
			fail(ui.FieldError{ID: "catalog-file", Label: "File",
				Message: fmt.Sprintf("This file is for the locale %s. Choose that locale or change \"locale\" in the file.", f.Locale)})
			return
		}
	}
	rows, skipped, errs := c.cat.ImportRows(f)
	// Same rule as the texts page: a plural form the locale does not use has no row.
	forms := i18n.PluralForms(tag)
	for _, e := range f.Entries {
		for form := range e.Plural {
			if _, imported := rows[i18n.Key(e.ID, form)]; imported && !slices.Contains(forms, form) {
				errs = append(errs, fmt.Errorf("%s: plural form %q is not used by %s", e.ID, form, localeDisplayName(tag)))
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
		for i, l := range lines {
			if i == maxImportProblems {
				out = append(out, ui.FieldError{ID: "catalog-file", Label: "File",
					Message: fmt.Sprintf("And %d more problems.", len(lines)-maxImportProblems)})
				break
			}
			out = append(out, ui.FieldError{ID: "catalog-file", Label: "File", Message: l})
		}
		fail(out...)
		return
	}
	if err := c.store.Apply(r.Context(), tag, rows, nil); err != nil {
		a.logger().Error("language texts import", "err", logLine(err))
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The language texts could not be imported.")
		return
	}
	a.audit(r, "i18n.import", tag, map[string]any{"locale": tag, "set": len(rows), "skipped": skipped})
	a.invalidate(r.Context())
	msg := fmt.Sprintf("Imported %d %s for %s.", len(rows), plural(len(rows), "text", "texts"), localeDisplayName(tag))
	if skipped > 0 {
		msg += fmt.Sprintf(" %d empty or English %s kept the saved text.", skipped, plural(skipped, "text", "texts"))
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
	v := a.NewView(w, r, "Import catalog file")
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
