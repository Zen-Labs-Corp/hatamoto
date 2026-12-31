package admin

import "hatamoto.dev/core/internal/i18n"

// Admin text used only by the taxonomy templates: no Go carrier, so these
// blank declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.taxonomies.kinds", "Kinds")
	_ = i18n.AM("admin.taxonomies.add_term", "Add term")
	_ = i18n.AM("admin.taxonomies.merge_desc", "Everything tagged “{name}” is tagged with the term you choose instead, then “{name}” is deleted. This cannot be undone.")
	_ = i18n.AM("admin.taxonomies.cannot_undo_title", "This cannot be undone")
	_ = i18n.AM("admin.taxonomies.merge_terms", "Merge terms")
	_ = i18n.AM("admin.taxonomies.slug_move_help", "Changing the slug or parent moves the term's page; the old address redirects.")
	_ = i18n.AM("admin.taxonomies.search_appearance", "Search appearance")
	_ = i18n.AM("admin.taxonomies.merge_other", "Merge into another term")
	_ = i18n.AM("admin.taxonomies.slug_help", "Used in the address. Leave it empty to make one from the name.")
	_ = i18n.AM("admin.taxonomies.parent_help", "Only for the kind chosen here.")
	_ = i18n.AM("admin.taxonomies.more_options", "More options")
	_ = i18n.AM("admin.taxonomies.new_kind_label", "Or start a new kind")
	_ = i18n.AM("admin.taxonomies.new_kind_help", "A short lower-case word such as genre. It exists as soon as its first term does.")
	_ = i18n.AM("admin.taxonomies.copy_desc_page", "Creates a linked copy of this term in this language.")
	_ = i18n.AM("admin.taxonomies.copy_desc", "Creates a linked copy of this term.")
	_ = i18n.AM("admin.taxonomies.languages", "Languages")
	_ = i18n.AM("admin.taxonomies.locale", "Locale")
	_ = i18n.AM("admin.taxonomies.locale_help", "The language this term is for.")
	_ = i18n.AM("admin.taxonomies.save_locale", "Save locale")
	_ = i18n.AM("admin.taxonomies.link_existing", "Link an existing term")
	_ = i18n.AM("admin.taxonomies.link_term", "Link term")
	_ = i18n.AM("admin.taxonomies.copies_help", "Used when a page is copied to another locale: the copy gets the term's copy in that locale, else this term.")
	_ = i18n.AM("admin.taxonomies.set_locale_hint", "Set a locale first to create copies in other languages.")
)
