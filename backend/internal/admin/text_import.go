package admin

import "hatamoto.dev/core/internal/i18n"

// Admin text used only by the import templates: no Go carrier, so these
// blank declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.import.steps_label", "Import progress")

	// The source step (source.html).
	_ = i18n.AM("admin.import.source_desc", "Copy your WordPress site here and keep every old address working. Nothing is written until you have seen the scan report.")
	_ = i18n.AM("admin.import.kind_legend", "Where is the site?")
	_ = i18n.AM("admin.import.url_help", "The address visitors use today.")
	_ = i18n.AM("admin.import.user_label", "WordPress username")
	_ = i18n.AM("admin.import.user_help", "Optional. With an application password the scan also sees drafts and private posts.")
	_ = i18n.AM("admin.import.scan_site", "Scan the site")
	_ = i18n.AM("admin.import.wxr_label", "Export file (.xml)")
	_ = i18n.AM("admin.import.wxr_help", "Up to {mb} MB. Images are downloaded from the addresses inside the file, so the old site must still be online.")
	_ = i18n.AM("admin.import.csv_instead", "Import a CSV file instead")
	_ = i18n.AM("admin.import.platforms_title", "Moving from another platform?")
	_ = i18n.AM("admin.import.platforms_body", "Import an export zip, a JSON content export or an RSS or Atom feed.")
	_ = i18n.AM("admin.import.platforms_button", "Import from another platform")
	_ = i18n.AM("admin.import.earlier_imports", "Earlier imports")
	_ = i18n.AM("admin.import.col_source", "Source")
	_ = i18n.AM("admin.import.col_started", "Started")
	_ = i18n.AM("admin.import.col_state", "State")

	// Pick your look (look.html).
	_ = i18n.AM("admin.import.look_desc", "Choose how your imported site looks. You can change the theme and its settings later.")
	_ = i18n.AM("admin.import.look_matched_theme", "We matched your old site ({theme})")
	_ = i18n.AM("admin.import.look_matched", "We matched your old site")
	_ = i18n.AM("admin.import.look_nothing_read", "No colours, fonts or layout could be read from the old site.")
	_ = i18n.AM("admin.import.look_legend", "Pick your look")
	_ = i18n.AM("admin.import.look_preview_note", "Preview opens your home page in that theme.")
	_ = i18n.AM("admin.import.look_keep", "Keep current theme")
)
