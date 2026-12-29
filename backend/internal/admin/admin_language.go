package admin

import (
	"context"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/i18n"
)

// Texts of the Admin language cards (Profile and Settings > Locales).
var (
	msgLangTitle    = i18n.AM("admin.language.title", "Admin language")
	msgLangLabel    = i18n.AM("admin.language.label", "Language")
	msgLangEnglish  = i18n.AM("admin.language.english", "English")
	msgLangSiteDef  = i18n.AM("admin.language.site_default", "Site default ({name})")
	msgLangProfile  = i18n.AM("admin.language.profile_help", "Applies to you only. Other users keep their own choice.")
	msgLangSiteHelp = i18n.AM("admin.language.site_help", "Default for users who have not chosen their own.")
	msgLangHint     = i18n.AM("admin.language.install_hint", "No other language offers admin text yet? Install a language pack that includes admin text.")
	msgLangPacks    = i18n.AM("admin.language.packs", "Language packs")
	msgLangSave     = i18n.AM("admin.language.save", "Save")
	msgLangSaved    = i18n.AM("admin.language.saved", "Admin language saved.")
	msgLangInvalid  = i18n.AM("admin.language.invalid", "Choose one of the listed languages.")
	msgLangGone     = i18n.AM("admin.language.gone", "{name} has no admin text now, so {used} is used.")
)

// adminLanguagesOn reports whether the cards can show and save.
func (a *Admin) adminLanguagesOn() bool {
	return a.deps.AdminLanguages != nil && a.deps.AdminLanguageSaver != nil
}

// offeredAdminLanguages are the pack locales with admin text, sorted; English
// is implicit.
func (a *Admin) offeredAdminLanguages(ctx context.Context) []string {
	if a.deps.AdminLanguages == nil {
		return nil
	}
	return a.deps.AdminLanguages.AdminLocales(ctx)
}

// adminLanguageChoice checks a posted choice: "" and "en" always pass, any
// other tag must be offered now. It returns the normalized tag.
func (a *Admin) adminLanguageChoice(ctx context.Context, raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "en" {
		return raw, true
	}
	norm, ok := i18n.NormalizeLocale(raw)
	if !ok {
		return "", false
	}
	if norm == "en" {
		return "en", true
	}
	return norm, slices.Contains(a.offeredAdminLanguages(ctx), norm)
}

// languageName is the English display name of tag (brief Q7); "en" uses the
// catalog.
func languageName(v *View, tag string) string {
	if tag == "" || tag == "en" {
		return v.T(msgLangEnglish)
	}
	return localeDisplayName(tag)
}

// adminLanguageGone is the notice for a stored tag that is no longer offered
// ("" = none). usedName is the language people actually get instead.
func (a *Admin) adminLanguageGone(ctx context.Context, v *View, stored, usedName string) string {
	if stored == "" || stored == "en" || slices.Contains(a.offeredAdminLanguages(ctx), stored) {
		return ""
	}
	return v.T(msgLangGone, i18n.A("name", localeDisplayName(stored)), i18n.A("used", usedName))
}
