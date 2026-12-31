package admin

import "hatamoto.dev/core/internal/i18n"

// Admin text used only by the linking templates: no Go carrier, so these
// blank declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.linking.sections", "Internal linking sections")
	_ = i18n.AM("admin.linking.clean_up", "Clean up rules")
	_ = i18n.AM("admin.linking.delete_from_source", "Delete every rule from a source")
	_ = i18n.AM("admin.linking.delete_these", "Delete these rules")
)
