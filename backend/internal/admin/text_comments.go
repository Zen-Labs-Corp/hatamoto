package admin

import "hatamoto.dev/core/internal/i18n"

// Admin text used only by the comment moderation templates: no Go carrier, so
// these blank declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.comments.edit_desc", "Change the text of this comment.")
	_ = i18n.AM("admin.comments.edit_label", "Comment text")
	_ = i18n.AM("admin.comments.edit_help", "The new text replaces the old one.")
	_ = i18n.AM("admin.comments.reply_desc", "Answer this comment as the site.")
	_ = i18n.AM("admin.comments.reply_card", "Your reply")
	_ = i18n.AM("admin.comments.reply_label", "Reply as the site")
	_ = i18n.AM("admin.comments.reply_help", "Your reply is published at once and shows an author badge.")
	_ = i18n.AM("admin.comments.post_reply", "Post reply")
	_ = i18n.AM("admin.comments.spam_desc", "This blocks the commenter and remembers the text.")
	_ = i18n.AM("admin.comments.spam_card", "This comment")
	_ = i18n.AM("admin.comments.spam_links", "Also block the link domains in this comment")
	_ = i18n.AM("admin.comments.spam_email", "Also block the commenter's email domain")
	_ = i18n.AM("admin.comments.new_comments", "New comments")
	_ = i18n.AM("admin.comments.spam_email_help", "Only for throwaway domains. Never for a large provider such as gmail.com: every future commenter with an address there would be blocked.")
)
