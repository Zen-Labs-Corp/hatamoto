package server

import "hatamoto.dev/core/internal/i18n"

// Public core strings of the visitor-facing server text: the spam-check
// refusals and upload messages of a form submit, and the comment-email
// unsubscribe page, the plain error bodies of the public comment and age-gate
// routes and the staff author name. Declared for the catalog (hatamoto i18n extract).
var (
	idFormCaptchaRequired = i18n.M("core.form.captcha_required", "Please complete the spam check and try again.")
	idFormNotAccepted     = i18n.M("core.form.not_accepted", "Your message could not be accepted.")
	idFileType            = i18n.M("core.form.file_type", "{label} is not an accepted file type. Allowed: {types}.")
	idFileSize            = i18n.M("core.form.file_size", "{label} must be smaller than {n} MB.")
	idFileBusy            = i18n.M("core.form.file_busy", "{label} can't be accepted right now. Try again later.")
	idFileKind            = i18n.M("core.form.file_kind", "{label} does not look like a {kind} file.")

	idUnsubTitle        = i18n.M("core.unsubscribe.title", "Comment emails")
	idUnsubInvalidTitle = i18n.M("core.unsubscribe.invalid_title", "Link not valid")
	idUnsubInvalidText  = i18n.M("core.unsubscribe.invalid_text", "This link is not valid.")
	idUnsubDoneTitle    = i18n.M("core.unsubscribe.done_title", "You are unsubscribed")
	idUnsubDoneText     = i18n.M("core.unsubscribe.done_text", "You will not get these emails from {site} any more.")
	idUnsubResubscribe  = i18n.M("core.unsubscribe.resubscribe", "Turn them back on")
	idUnsubAskTitle     = i18n.M("core.unsubscribe.ask_title", "Stop these emails?")
	idUnsubAskText      = i18n.M("core.unsubscribe.ask_text", "{site} sends you comment emails. Confirm to stop them.")
	idUnsubStop         = i18n.M("core.unsubscribe.stop", "Stop these emails")
)

var (
	idErrInternal   = i18n.M("core.error.internal", "Something went wrong")
	idErrMethod     = i18n.M("core.error.method", "Method not allowed")
	idErrForbidden  = i18n.M("core.error.forbidden", "Forbidden")
	idErrBadRequest = i18n.M("core.error.bad_request", "Bad request")
	idErrTooLarge   = i18n.M("core.error.too_large", "Request too large")
	idErrTooMany    = i18n.M("core.error.too_many", "Too many attempts")

	idAccessWrongPassword = i18n.M("core.access.wrong_password", "That password is not right. Try again.")

	idCommentSiteTeam       = i18n.M("core.comment.site_team", "Site team")
	idCommentSignInBadEmail = i18n.M("core.comment.signin_bad_email", "Please enter an email address we can send to.")
)
