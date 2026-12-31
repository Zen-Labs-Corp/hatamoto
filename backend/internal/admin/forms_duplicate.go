package admin

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n"
)

const (
	formNameMaxRunes = 120
	formSlugTries    = 20
)

// Admin text of the form duplicate answers.
var (
	msgFormsDupSlugInvalid = i18n.AM("admin.forms.dup_slug_invalid", "The identifier can use lower-case letters, digits and dashes, up to 90 characters. Nothing was duplicated.")
	msgFormsDupFail        = i18n.AM("admin.forms.dup_fail", "The form could not be duplicated.")
	msgFormsDupSlugTaken   = i18n.AM("admin.forms.dup_slug_taken", "Another form already uses the identifier {slug}. Nothing was duplicated.")
	msgFormsDupTitle       = i18n.AM("admin.forms.dup_title", "Could not duplicate")
	msgFormsDupNoSlug      = i18n.AM("admin.forms.dup_no_slug", "No free identifier was found for the copy. Rename a form and try again.")
	msgFormsDupPauseFail   = i18n.AM("admin.forms.dup_pause_fail", "The copy was made but could not be paused.")
	msgFormsDuplicated     = i18n.AM("admin.forms.duplicated", "Form duplicated. The copy is paused.")
)

// handleFormDuplicate copies a form's fields and settings into a new paused
// form named "Copy of ...", and opens the copy's Settings tab. Submissions are not copied.
// The posted slug, when given, is the copy's identifier (themes and the [form]
// shortcode find a form by it); otherwise one is made from the name.
func (a *Admin) handleFormDuplicate(w http.ResponseWriter, r *http.Request) {
	cur, ok := a.loadForm(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	name := []rune("Copy of " + cur.Name)
	if len(name) > formNameMaxRunes {
		name = name[:formNameMaxRunes]
	}
	settingsTab := a.adminPath + "/forms/design/" + cur.ID.String() + "/settings"
	tries := formSlugTries
	base := slugifyName(string(name))
	if want := strings.TrimSpace(r.FormValue("slug")); want != "" {
		if slugifyName(want) != want || len(want) > 90 {
			a.SetFlash(w, r, "error", l.T(msgFormsDupSlugInvalid))
			Redirect(w, r, settingsTab)
			return
		}
		base, tries = want, 1
	}
	if base == "" {
		base = "copy"
	}
	if len(base) > 90 {
		base = base[:90]
	}
	var copied *form.Form
	for i := 1; i <= tries && copied == nil; i++ {
		slug := base
		if i > 1 {
			slug = fmt.Sprintf("%s-%d", base, i)
		}
		f, err := a.deps.Growth.Forms.CreateForm(r.Context(), &form.CreateFormInput{
			Name: string(name), Slug: slug, Description: cur.Description, Fields: append([]form.FormField{}, cur.Fields...), Settings: cur.Settings,
		})
		switch {
		case err == nil:
			copied = f
		case errors.Is(err, form.ErrSlugAlreadyExists):
		default:
			a.logger().Error("duplicate form failed", "err", err)
			a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgFormsDupFail)
			return
		}
	}
	if copied == nil && tries == 1 {
		a.SetFlash(w, r, "error", l.T(msgFormsDupSlugTaken, i18n.A("slug", base)))
		Redirect(w, r, settingsTab)
		return
	}
	if copied == nil {
		a.errorT(w, r, http.StatusConflict, msgFormsDupTitle, msgFormsDupNoSlug)
		return
	}
	paused := form.StatusInactive
	if _, err := a.deps.Growth.Forms.UpdateForm(r.Context(), copied.ID, &form.UpdateFormInput{Status: &paused}); err != nil {
		a.logger().Error("pause duplicated form failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgFormsDupPauseFail)
		return
	}
	a.invalidate(r.Context())
	a.SetFlash(w, r, "success", l.T(msgFormsDuplicated))
	Redirect(w, r, a.adminPath+"/forms/design/"+copied.ID.String()+"/settings")
}
