package admin

import "hatamoto.dev/core/internal/i18n"

// History text used only by the history page and the top bar's "View site on a
// date" popover templates: no Go carrier here, the templates read these ids
// through tr. The blank declarations keep the catalog extractor seeing them.
var (
	_ = i18n.AM("admin.history.intro", "Every published change to the site, newest first. Open the site as it was at any of them.")
	_ = i18n.AM("admin.history.newest", "Newest")
	_ = i18n.AM("admin.history.older", "Older")
	_ = i18n.AM("admin.history.starts_on", "History starts on {date}. Earlier changes were not recorded.")
	_ = i18n.AM("admin.history.view_on_date", "View site on a date")
	_ = i18n.AM("admin.history.view_on_date_title", "View the public site as it was on")
	_ = i18n.AM("admin.history.date", "Date")
	_ = i18n.AM("admin.history.time", "Time")
	_ = i18n.AM("admin.history.times_in", "Times are in {zone}. Leave empty for the end of the day.")
	_ = i18n.AM("admin.history.open_new_tab", "Open in new tab")
)
