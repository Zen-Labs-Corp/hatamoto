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
	_ = i18n.AM("admin.translations.copy_description", "Creates a linked copy in this language.")
	_ = i18n.AM("admin.translations.copy_slug_help", "The last part of the address. The same address as the original works: the language has its own address prefix.")
	_ = i18n.AM("admin.translations.copy_from_help", "Copies the last saved version of the page you pick. Save first to include your latest edits.")
	_ = i18n.AM("admin.translations.copy_parents", "Also create drafts of the missing parents")
	_ = i18n.AM("admin.translations.copy_parents_help", "Without a copy yet: {list}. Unticked, the copy sits at the top level.")
	_ = i18n.AM("admin.translations.copy_kept", "Stays the same as the original: featured image, author, categories and tags (a tag's copy when there is one).")
	_ = i18n.AM("admin.translations.copy_publish", "Publish now")
	_ = i18n.AM("admin.translations.copy_publish_help", "Off: the copy is a draft.")
)
