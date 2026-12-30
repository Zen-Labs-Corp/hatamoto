package admin

import "hatamoto.dev/core/internal/i18n"

// Words of the Overview templates, read through tr; blank declarations keep the
// catalog extractor seeing them.
var (
	_ = i18n.AM("admin.dashboard.view_tabs", "Overview view")
	_ = i18n.AM("admin.dashboard.site_health", "Site health")
	_ = i18n.AM("admin.dashboard.health_failed", "Site health could not be checked")
	_ = i18n.AM("admin.dashboard.health_all_pass", "Every check passes")
	_ = i18n.AP("admin.dashboard.checks_pass", "{ok} of {n} checks pass", "one", "{ok} of {n} checks pass")
	_ = i18n.AM("admin.dashboard.health_error", "Couldn't run the health checks.")
	_ = i18n.AM("admin.dashboard.health_error_body", "Reload the page to try again.")
	_ = i18n.AM("admin.dashboard.badge_ok", "OK")
	_ = i18n.AM("admin.dashboard.badge_check", "Check")
	_ = i18n.AM("admin.dashboard.badge_problem", "Problem")

	_ = i18n.AM("admin.dashboard.items_error", "Some items could not be loaded.")
	_ = i18n.AM("admin.dashboard.items_error_body", "Reload to try again.")
	_ = i18n.AM("admin.dashboard.all_tended", "Everything is tended")
	_ = i18n.AP("admin.dashboard.tended", "{done} of {n} tended", "one", "{done} of {n} tended")
	_ = i18n.AM("admin.dashboard.intro", "Each bud is something to look at. Tick it off, or fix the check, and it flowers.")
	_ = i18n.AM("admin.dashboard.decide", "Needs a decision")
	_ = i18n.AM("admin.dashboard.minute", "When you have a minute")
	_ = i18n.AM("admin.dashboard.nothing_shown", "Nothing could be shown")
	_ = i18n.AM("admin.dashboard.nothing_to_tend", "Nothing to tend")

	_ = i18n.AM("admin.garden.reopen_item", "Reopen: {title}")
	_ = i18n.AM("admin.garden.mark_done_item", "Mark done: {title}")
	_ = i18n.AM("admin.garden.urgent", "Urgent")
	_ = i18n.AM("admin.garden.this_week", "This week")
	_ = i18n.AM("admin.garden.more_for", "More for {title}")
	_ = i18n.AM("admin.garden.dismiss", "Dismiss 90 days")
	_ = i18n.AM("admin.garden.turn_off", "Turn off for me")
)
