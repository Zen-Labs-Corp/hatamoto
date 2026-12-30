package admin

import "hatamoto.dev/core/internal/i18n"

// Versions text read only by the version templates: no Go carrier, so these
// blank declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.versions.change_in", "Change this in")
	_ = i18n.AM("admin.versions.settings_publishing", "Settings {sep} Publishing")
	_ = i18n.AM("admin.versions.history", "History")
	_ = i18n.AM("admin.versions.compare", "Compare")
	_ = i18n.AM("admin.versions.with", "with")
	_ = i18n.AM("admin.versions.compare_versions", "Compare versions")
)
