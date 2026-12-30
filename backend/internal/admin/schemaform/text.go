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

// Messages of Decode and Validate (field errors), read through the form's
// Localizer.
var (
	msgSfErrChooseOption = i18n.AM("admin.sf.err_choose_option", "Choose one of the options")
	msgSfErrWholeNumber  = i18n.AM("admin.sf.err_whole_number", "Enter a whole number")
	msgSfErrNumber       = i18n.AM("admin.sf.err_number", "Enter a number")
	msgSfErrEntityIDs    = i18n.AM("admin.sf.err_entity_ids", "Enter valid entity IDs")
	msgSfErrOnlyOne      = i18n.AM("admin.sf.err_only_one", "Choose only one")
	msgSfErrMaxList      = i18n.AP("admin.sf.err_max_list", "Add at most {n} items", "one", "Add at most {n} item")
)

// msgEntitiesTimeMissing is declared in internal/admin (entity_edit.go); an id
// is declared once, so this refers to it by its string.
const msgEntitiesTimeMissing = "admin.entities.time_missing"
