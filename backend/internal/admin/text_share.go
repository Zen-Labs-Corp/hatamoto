package admin

import "hatamoto.dev/core/internal/i18n"

// Share preview text read only by entities/share: no Go carrier, so these
// blank declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.share.description", "Anyone with the link can read the last saved draft, without signing in.")
	_ = i18n.AM("admin.share.published_title", "This page is already published")
	_ = i18n.AM("admin.share.published_body", "There is nothing to preview. Links made earlier stopped working when it was published.")
	_ = i18n.AM("admin.share.published_body_url", "There is nothing to preview. Links made earlier stopped working when it was published. The public page is at {url}.")
	_ = i18n.AM("admin.share.new_link", "Your new link")
	_ = i18n.AM("admin.share.copy_now", "Copy this link now")
	_ = i18n.AM("admin.share.copy_now_body", "It is shown once. Later you will only see the last four characters.")
	_ = i18n.AM("admin.share.link_label", "Preview link")
	_ = i18n.AM("admin.share.not_made", "The link was not made")
	_ = i18n.AM("admin.share.make_title", "Make a link")
	_ = i18n.AM("admin.share.make_body", "The page stays a draft. The link stops working when it ends, when you revoke it, and once the page is published, archived or deleted.")
	_ = i18n.AM("admin.share.lifetime_legend", "How long the link works")
	_ = i18n.AM("admin.share.create_link", "Create link")
)
