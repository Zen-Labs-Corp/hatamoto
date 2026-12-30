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

	_ = i18n.AM("admin.review.changes", "Changes")
	_ = i18n.AM("admin.review.changes_desc", "What the entry would look like after approval.")
	_ = i18n.AM("admin.review.caption", "What this change would do")
	_ = i18n.AM("admin.review.col_field", "Field")
	_ = i18n.AM("admin.review.col_live", "Live now")
	_ = i18n.AM("admin.review.col_after", "After approval")
	_ = i18n.AM("admin.review.col_change", "Change")
	_ = i18n.AM("admin.review.no_diff", "No differences")
	_ = i18n.AM("admin.review.no_diff_body", "This change leaves the entry as it is now.")
	_ = i18n.AM("admin.review.approve", "Approve and publish")
	_ = i18n.AM("admin.review.decision", "Your decision")
	_ = i18n.AM("admin.review.decision_desc", "Approve to publish this change, or send it back with a comment.")
	_ = i18n.AM("admin.review.comment", "Comment")
	_ = i18n.AM("admin.review.comment_help", "Required when you send it back.")
	_ = i18n.AM("admin.review.send_back", "Send back")
	_ = i18n.AM("admin.review.publish", "Publish")
	_ = i18n.AM("admin.review.retry_desc", "This change is approved but is not live yet.")
	_ = i18n.AM("admin.review.withdraw_title", "Withdraw this change")
	_ = i18n.AM("admin.review.discard_title", "Discard this change")
	_ = i18n.AM("admin.review.close_desc", "The change is thrown away. The entry stays as it is now.")
	_ = i18n.AM("admin.review.withdraw", "Withdraw")
	_ = i18n.AM("admin.review.discard", "Discard")
)
