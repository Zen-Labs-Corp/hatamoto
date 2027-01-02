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

// Words Render builds in Go (placeholders and row previews).
var (
	msgSfItemN        = i18n.AM("admin.sf.item_n", "Item {n}")
	msgSfOnePerLine   = i18n.AM("admin.sf.one_per_line", "One item per line")
	msgSfSecretAgain  = i18n.AM("admin.sf.secret_again", "Enter this value again")
	msgSfSecretStored = i18n.AM("admin.sf.secret_stored", "Stored. Leave blank to keep it.")
	msgSfEnterLabel   = i18n.AM("admin.sf.enter_label", "Enter {label}")
	msgSfSelectLabel  = i18n.AM("admin.sf.select_label", "Select {label}")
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

// Messages of Validate. A labelled sentence and its "This field" twin are two
// whole ids; min and max length keep today's singular wording ("1 characters").
var (
	msgSfErrRequiredNamed = i18n.AM("admin.sf.err_required_named", "{label} is required")
	msgSfErrRequired      = i18n.AM("admin.sf.err_required", "This field is required")
	msgSfErrMinLength     = i18n.AP("admin.sf.err_min_length", "Use at least {n} characters", "one", "Use at least {n} characters")
	msgSfErrMaxLength     = i18n.AP("admin.sf.err_max_length", "Use at most {n} characters", "one", "Use at most {n} characters")
	msgSfErrPatternNamed  = i18n.AM("admin.sf.err_pattern_named", "{label} is not in the expected format")
	msgSfErrPattern       = i18n.AM("admin.sf.err_pattern", "This field is not in the expected format")
	msgSfErrEmail         = i18n.AM("admin.sf.err_email", "Enter a valid email address")
	msgSfErrURL           = i18n.AM("admin.sf.err_url", "Enter a valid URL")
	msgSfErrDate          = i18n.AM("admin.sf.err_date", "Enter a valid date")
	msgSfErrTime          = i18n.AM("admin.sf.err_time", "Enter a valid time")
	msgSfErrMinNumber     = i18n.AM("admin.sf.err_min_number", "Enter a number of at least {min}")
	msgSfErrMaxNumber     = i18n.AM("admin.sf.err_max_number", "Enter a number of at most {max}")
	msgSfErrYesNo         = i18n.AM("admin.sf.err_yes_no", "Choose yes or no")
	msgSfErrList          = i18n.AM("admin.sf.err_list", "Enter a list")
	msgSfErrObject        = i18n.AM("admin.sf.err_object", "Enter an object")
	msgSfErrValidValue    = i18n.AM("admin.sf.err_valid_value", "Enter a valid value")
	msgSfErrMinItems      = i18n.AP("admin.sf.err_min_items", "Add at least {n} items", "one", "Add at least {n} item")
	msgSfErrMaxItems      = i18n.AP("admin.sf.err_max_items", "Add at most {n}", "one", "Add at most {n}")
	msgSfErrInvalidNamed  = i18n.AM("admin.sf.err_invalid_named", "{label} is not valid")
	msgSfErrInvalid       = i18n.AM("admin.sf.err_invalid", "This field is not valid")

	// MsgEntitiesTimeMissing is the skipped-local-time message, shared with the
	// entity form: internal/admin reads it from here (an id is declared once).
	MsgEntitiesTimeMissing = i18n.AM("admin.entities.time_missing", "That time does not exist in {zone} (the clocks change then). Pick another")
)
