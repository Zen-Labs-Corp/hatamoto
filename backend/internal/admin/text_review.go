package admin

import "hatamoto.dev/core/internal/i18n"

// Review text used only by the review templates (and the shared words the
// review pages reuse): no Go carrier here, the templates read these ids through
// tr. The blank declarations keep the catalog extractor seeing them.
var (
	msgCommonPreview = i18n.AM("admin.common.preview", "Preview")
	msgCommonOpen    = i18n.AM("admin.common.open", "Open")

	_ = i18n.AM("admin.review.queue_intro", "Changes to published content that wait for a decision.")
	_ = i18n.AM("admin.review.preview_intro", "Your site with this change applied, as it would look once approved.")
	_ = i18n.AM("admin.review.isolated", "Isolated preview")
	_ = i18n.AM("admin.review.isolated_desc", "Drawn by core on a separate address, in a sandbox that runs no scripts.")
	_ = i18n.AM("admin.review.nothing_preview", "Nothing to preview")
	_ = i18n.AM("admin.review.nothing_preview_body", "This change has no page to show. Its differences are listed on the change page.")
	_ = i18n.AM("admin.review.badge_sandboxed", "Sandboxed frame, no scripts")
	_ = i18n.AM("admin.review.badge_no_login", "No admin login here")
)
