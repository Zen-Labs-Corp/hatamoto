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
)
