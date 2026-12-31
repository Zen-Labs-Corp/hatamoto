package admin

import "hatamoto.dev/core/internal/i18n"

// Admin text used only by the forms templates: no Go carrier, so these blank
// declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.forms.list_desc", "Build forms, see what comes in, and decide where it goes.")
	_ = i18n.AM("admin.forms.dialog_desc", "Pick a template to start from. The form starts paused, so nothing goes live until you set it to Active.")
	_ = i18n.AM("admin.forms.name_help", "Leave empty to use the template name.")
	_ = i18n.AM("admin.forms.slug_help", "Used in the form's address. Leave empty to make it from the name.")
	_ = i18n.AM("admin.forms.desc_help", "Only shown here, to you.")
	_ = i18n.AM("admin.forms.create_form", "Create form")
	_ = i18n.AM("admin.forms.design_h1", "Design {name}")
	_ = i18n.AM("admin.forms.sections", "Form sections")
	_ = i18n.AM("admin.forms.needs_js", "The form designer needs JavaScript.")
	_ = i18n.AM("admin.forms.action", "Action")
	_ = i18n.AM("admin.forms.add_field", "Add a field")
	_ = i18n.AM("admin.forms.view_mode", "View")
	_ = i18n.AM("admin.forms.try_it", "Try it")
	_ = i18n.AM("admin.forms.screen_size", "Screen size")
	_ = i18n.AM("admin.forms.desktop", "Desktop")
	_ = i18n.AM("admin.forms.phone", "Phone")
	_ = i18n.AM("admin.forms.field_settings", "Field settings")
)
