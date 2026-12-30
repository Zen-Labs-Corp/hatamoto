package admin

import "hatamoto.dev/core/internal/i18n"

// Translations text read only by the translations templates: no Go carrier, so
// these blank declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.translations.languages", "Languages")
	_ = i18n.AM("admin.translations.fields_by_language", "Fields by language")
	_ = i18n.AM("admin.translations.link_description", "Pick a page of the same type in a language this page does not have yet.")
	_ = i18n.AM("admin.translations.page", "Page")
	_ = i18n.AM("admin.translations.link_page", "Link page")
	_ = i18n.AM("admin.translations.unavailable", "Translations unavailable")
	_ = i18n.AM("admin.translations.retry", "Retry")
	_ = i18n.AM("admin.translations.panel_hreflang", "Search engines see: {list}")
)
