package packages

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/core/internal/form"
)

// KitFormsFeature is the core feature a kit with forms must require.
const KitFormsFeature = "kit.forms"

// KitPrefillFeature is the core feature a kit must require when one of its
// form fields carries prefill.
const KitPrefillFeature = "forms.prefill"

// KitAutocompleteFeature is the core feature a kit must require when one of
// its form fields carries an autocomplete token.
const KitAutocompleteFeature = "forms.autocomplete"

// maxKitFormNameRunes mirrors the form designer's name limit (internal/admin
// forms_definition.go, which does not export it); a longer name also overflows
// the name column when the kit is applied.
const maxKitFormNameRunes = 120

// KitForm is one kit.json forms[] entry: the form designer's own JSON.
type KitForm struct {
	Slug     string            `json:"slug"`
	Name     string            `json:"name"`
	Fields   []form.FormField  `json:"fields"`
	Settings form.FormSettings `json:"settings,omitzero"`
}

// validateForms holds every kit form to the rules the designer's save applies,
// plus the kit's own: the notification address and a same-site redirect.
func (k *Kit) validateForms() error {
	if len(k.Forms) == 0 {
		return nil
	}
	if len(k.Forms) > MaxKitForms {
		return refuse("forms: at most %d, got %d", MaxKitForms, len(k.Forms))
	}
	if !slices.Contains(k.Requires, KitFormsFeature) {
		return refuse("forms: the kit must list %q in requires", KitFormsFeature)
	}
	seen := map[string]bool{}
	for i := range k.Forms {
		kf := &k.Forms[i]
		f := "forms[" + strconv.Itoa(i) + "]"
		if !kitSlugRe.MatchString(kf.Slug) {
			return refuse("%s.slug: %q is invalid (want %s)", f, kf.Slug, kitSlugRe)
		}
		if seen[kf.Slug] {
			return refuse("%s.slug: %q is listed twice", f, kf.Slug)
		}
		seen[kf.Slug] = true
		f += " (" + kf.Slug + ")"
		if strings.TrimSpace(kf.Name) == "" {
			return refuse("%s.name is required", f)
		}
		if utf8.RuneCountInString(kf.Name) > maxKitFormNameRunes {
			return refuse("%s.name: use at most %d characters", f, maxKitFormNameRunes)
		}
		if len(kf.Fields) == 0 {
			return refuse("%s.fields: a form needs at least one field", f)
		}
		if kf.Settings.NotifyEmail != nil {
			return refuse("%s: settings.notify_email: a kit cannot set it; the form notifies the site's address", f)
		}
		if u := kf.Settings.SuccessRedirectURL; u != "" && !localMenuURL(u) {
			return refuse("%s: settings.success_redirect_url: %q is not a path on this site", f, u)
		}
		for _, fld := range kf.Fields {
			if fld.Autocomplete != "" && !slices.Contains(k.Requires, KitAutocompleteFeature) {
				return refuse("%s: %s: a field with autocomplete needs %q in requires", f, fld.ID, KitAutocompleteFeature)
			}
			if fld.Prefill != nil && !slices.Contains(k.Requires, KitPrefillFeature) {
				return refuse("%s: %s: a field with prefill needs %q in requires", f, fld.ID, KitPrefillFeature)
			}
		}
		errs := append(form.ValidateDefinitionStrict(kf.Fields), form.ValidateSettings(&kf.Settings)...)
		if len(errs) > 0 {
			e := errs[0]
			return refuse("%s: %s: %s", f, cmp.Or(e.FieldID, "fields"), e.Message)
		}
	}
	return nil
}
