package identity

import "hatamoto.dev/core/internal/i18n"

// Texts of the plain fallback page (RenderPage); resolved through PageData.Text.
var (
	idPageConfirmTitle     = i18n.M("core.comment_page.confirm_title", "Confirm your comment")
	idPageExpiredTitle     = i18n.M("core.comment_page.expired_title", "Link expired")
	idPageSignIn           = i18n.M("core.comment_page.sign_in", "Sign in")
	idPageSignInTitle      = i18n.M("core.comment_page.signin_title", "Sign in to comment")
	idPageConfirmHeading   = i18n.M("core.comment_page.confirm_heading", "Confirm your comment on {site}")
	idPageConfirming       = i18n.M("core.comment_page.confirming", `You are confirming your comment on "{title}".`)
	idPageConfirm          = i18n.M("core.comment_page.confirm", "Confirm")
	idPageExpiredText      = i18n.M("core.comment_page.expired_text", "This link has expired or was already used. If you still want to comment, post it again and we will send a new link.")
	idPageSignInHeading    = i18n.M("core.comment_page.signin_heading", "Sign in to comment on {site}")
	idPageSignInIntro      = i18n.M("core.comment_page.signin_intro", "Enter your email address and we will send you a sign-in link.")
	idPageEmailLabel       = i18n.M("core.comment_page.email_label", "Email address")
	idPageSendLink         = i18n.M("core.comment_page.send_link", "Send sign-in link")
	idPageSentTitle        = i18n.M("core.comment_page.sent_title", "Check your email")
	idPageSentText         = i18n.M("core.comment_page.sent_text", "If this address can be used, we sent a sign-in link to it. The link works once and expires in 24 hours.")
	idPageSignedInTitle    = i18n.M("core.comment_page.signed_in_title", "You are signed in")
	idPageSignedInText     = i18n.M("core.comment_page.signed_in_text", "You are signed in on this browser.")
	idPageSignOut          = i18n.M("core.comment_page.sign_out", "Sign out")
	idPageSignedOutTitle   = i18n.M("core.comment_page.signed_out_title", "You are signed out")
	idPageSignedOutText    = i18n.M("core.comment_page.signed_out_text", "You are signed out on this browser.")
	idPageLinkHeading      = i18n.M("core.comment_page.link_heading", "Sign in to {site}")
	idPageSignInExpiredTxt = i18n.M("core.comment_page.signin_expired_text", "This link has expired or was already used. Request a new sign-in link to comment.")
)
