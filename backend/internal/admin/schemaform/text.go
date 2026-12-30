package schemaform

import "hatamoto.dev/core/internal/i18n"

// Words of the schemaform templates, read through tr; blank declarations keep
// the catalog extractor seeing them.
var (
	_ = i18n.AP("admin.sf.item_count", "{n} items", "one", "{n} item")
	_ = i18n.AM("admin.sf.move_item_up", "Move {label} item {pos} up")
	_ = i18n.AM("admin.sf.move_item_down", "Move {label} item {pos} down")
	_ = i18n.AM("admin.sf.remove_item", "Remove {label} item {pos}")
	_ = i18n.AM("admin.sf.move_up", "Move up")
	_ = i18n.AM("admin.sf.move_down", "Move down")
	_ = i18n.AM("admin.sf.remove", "Remove")
	_ = i18n.AM("admin.sf.add_named", "Add {name}")
	_ = i18n.AM("admin.sf.add_item", "Add {label} item")
	_ = i18n.AM("admin.sf.required", "Required")
	_ = i18n.AM("admin.sf.choose_library", "Choose from library")
	_ = i18n.AM("admin.sf.separate_commas", "Separate with commas")
	_ = i18n.AM("admin.sf.entity_ids", "Entity IDs, separated by commas")
	_ = i18n.AM("admin.sf.type_to_search", "Type to search")
	_ = i18n.AM("admin.sf.secret_lost", "The stored value cannot be read (the server's secret changed). Enter it again to use this plugin.")
	_ = i18n.AM("admin.sf.clear_secret", "Clear the stored value")
)
