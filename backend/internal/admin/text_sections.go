package admin

import "hatamoto.dev/core/internal/i18n"

// Section template text used only by the Theme > Templates edit template: no Go
// carrier here, the template reads these ids through tr. The blank declarations
// keep the catalog extractor seeing them.
var (
	msgCommonDescription = i18n.AM("admin.common.description", "Description")

	_ = i18n.AM("admin.sections.template", "Section template")
	_ = i18n.AM("admin.sections.tags_help", "Separate tags with commas.")
	_ = i18n.AM("admin.sections.layout_kind", "Layout template from the builder")
	_ = i18n.AM("admin.sections.section_type", "Section type")
	_ = i18n.AM("admin.sections.rebuild_hint", "To change what it contains, build it on a page and save it as a template again.")
	_ = i18n.AM("admin.sections.save_template", "Save template")
	_ = i18n.AM("admin.sections.saved_content", "Saved content")
)
