package admin

import "hatamoto.dev/core/internal/i18n"

// Settings > Locales: the Add a locale page and the locale form fields (the
// Locales tab's other words come in the next row).
var (
	msgLocalesAddTitle  = i18n.AM("admin.locales.add_title", "Add a locale")
	msgLocalesAddSubmit = i18n.AM("admin.locales.add_submit", "Add locale")
	_                   = i18n.AM("admin.locales.new_desc", "Nothing is public until you switch it on.")
	_                   = i18n.AM("admin.locales.tag", "Language and region")
	_                   = i18n.AM("admin.locales.tag_help", "A language code like fr covers every region. Add a region, like fr-CA, for one country. Pick a suggestion or type your own.")
	_                   = i18n.AM("admin.locales.segment", "Address prefix")
	_                   = i18n.AM("admin.locales.segment_help", "Lowercase letters, digits and hyphens, like fr. Empty uses the full code, like fr-ca for fr-CA.")
	_                   = i18n.AM("admin.locales.name", "Display name")
	_                   = i18n.AM("admin.locales.name_help", "Shown in the admin. Themes can use it later.")
	_                   = i18n.AM("admin.locales.public", "Public")
	_                   = i18n.AM("admin.locales.public_help", "Off: the address answers not found and the locale is left out of sitemaps and hreflang links until you are ready.")
	_                   = i18n.AM("admin.locales.start", "Start with")
	_                   = i18n.AM("admin.locales.start_help", "Draft copies of your home page and the pages in your header menu are made in the new language. Nothing is published.")
	_                   = i18n.AM("admin.locales.start_none", "Nothing")
	_                   = i18n.AM("admin.locales.start_copies", "Draft copies of the home page and header menu pages")
)
