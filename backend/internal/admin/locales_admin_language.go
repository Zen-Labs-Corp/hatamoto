package admin

import (
	"cmp"
	"net/http"
	"slices"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/siteconfig"
)

// adminLanguageCard is the Admin language default card of Settings > Locales;
// every text is already translated.
type adminLanguageCard struct {
	Title, Help, Legend, Hint, PacksLabel, PacksHref, Save, Action, Notice string
	Summary                                                                []ui.FieldError
	Items                                                                  []ui.RadioCardItem // English and the offered languages, the current one checked
	// ShowHint is set while nothing beyond English is offered.
	ShowHint bool
}

// adminLanguageCard builds the card; nil when the language deps are not wired.
// invalid marks a refused choice on the 422 re-render.
func (a *Admin) adminLanguageCard(r *http.Request, v *View, cfg *siteconfig.Config, invalid bool) *adminLanguageCard {
	if !a.adminLanguagesOn() {
		return nil
	}
	ctx := r.Context()
	offered := a.offeredAdminLanguages(ctx)
	cur := cfg.AdminLanguage
	if !slices.Contains(offered, cur) {
		cur = "en"
	}
	items := []ui.RadioCardItem{{Value: "en", Title: languageName(v, "en"), Checked: cur == "en"}}
	for _, t := range offered {
		items = append(items, ui.RadioCardItem{Value: t, Title: localeDisplayName(t), Description: t, Checked: cur == t})
	}
	c := &adminLanguageCard{
		Title: v.T(msgLangTitle), Help: v.T(msgLangSiteHelp), Legend: v.T(msgLangLabel), Hint: v.T(msgLangHint),
		PacksLabel: v.T(msgLangPacks), PacksHref: a.url("settings", "locales") + "#language-packs", Save: v.T(msgLangSave),
		Action: a.url("settings", "locales", "admin-language"), Notice: a.adminLanguageGone(ctx, v, cfg.AdminLanguage, languageName(v, "en")),
		Items: items, ShowHint: len(offered) == 0,
	}
	if invalid {
		c.Summary = []ui.FieldError{{ID: "admin-language-choice", Label: v.T(msgLangLabel), Message: v.T(msgLangInvalid)}}
	}
	return c
}

// handleAdminLanguageDefault stores the site's default admin language. English
// is the unset default, so it is stored as "". A tag whose pack has no admin
// text is refused with 422.
func (a *Admin) handleAdminLanguageDefault(w http.ResponseWriter, r *http.Request) {
	if !a.adminLanguagesOn() {
		a.Error(w, r, http.StatusNotFound, "Page not found", "That address does not exist in the admin.")
		return
	}
	ctx := r.Context()
	cfg, err := a.loadSite(ctx)
	if err != nil {
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be loaded.")
		return
	}
	tag, ok := a.adminLanguageChoice(ctx, r.PostFormValue("admin_language"))
	if !ok {
		a.renderLocales(w, r, http.StatusUnprocessableEntity, cfg, a.newVisitorEntryForm(a.requestLocalizer(r), cfg.VisitorEntry.Enabled, cfg.VisitorEntry.KeepLocale, cfg.VisitorEntry.Paths, cfg.VisitorEntry.LegacyCookie, ""), true)
		return
	}
	if tag == "en" {
		tag = ""
	}
	if err := a.deps.AdminLanguageSaver.SetSiteAdminLanguage(ctx, tag); err != nil {
		a.logger().Error("save admin language default failed", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The settings could not be saved.")
		return
	}
	a.audit(r, AuditSettingsUpdated, "admin_language", map[string]any{"value": cmp.Or(tag, "en")})
	a.SetFlash(w, r, "success", a.deps.AdminLanguages.AdminLocalizer(ctx, userFrom(ctx).Language, tag).T(msgLangSaved))
	http.Redirect(w, r, a.url("settings", "locales")+"#admin-language", http.StatusSeeOther)
}
