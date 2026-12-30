package admin

import "hatamoto.dev/core/internal/i18n"

// Versions text read only by the version templates: no Go carrier, so these
// blank declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.versions.change_in", "Change this in")
	_ = i18n.AM("admin.versions.settings_publishing", "Settings {sep} Publishing")
	_ = i18n.AM("admin.versions.history", "History")
	_ = i18n.AM("admin.versions.with", "with")
	_ = i18n.AM("admin.versions.compare_versions", "Compare versions")
	_ = i18n.AM("admin.versions.version_heading", "Version {label}")
	_ = i18n.AM("admin.versions.content_aria", "Content of this version")
	_ = i18n.AM("admin.versions.content_caption", "Content of {label}")
	_ = i18n.AM("admin.versions.empty_version_title", "No content in this version")
	_ = i18n.AM("admin.versions.empty_version_body", "Nothing was saved in this version.")
	_ = i18n.AM("admin.versions.comparing", "Comparing {from} → {to}")
	_ = i18n.AM("admin.versions.layout_changes", "Layout changes")
	_ = i18n.AM("admin.versions.layout_caption", "Layout changes between {from} and {to}")
	_ = i18n.AM("admin.versions.col_details", "Details")
	_ = i18n.AP("admin.versions.more", "and {n} more changes.", "one", "and {n} more change.")
	_ = i18n.AM("admin.versions.identical_title", "No differences")
	_ = i18n.AM("admin.versions.identical_body", "These two versions have the same content.")
	_ = i18n.AM("admin.versions.differences", "Differences")
	_ = i18n.AM("admin.versions.differences_caption", "Differences between {from} and {to}")
	_ = i18n.AP("admin.versions.same", "{n} unchanged fields are not shown.", "one", "{n} unchanged field is not shown.")
)
