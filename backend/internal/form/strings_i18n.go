package form

import "hatamoto.dev/core/internal/i18n"

// Public core strings of form validation, declared for the catalog (hatamoto
// i18n extract). Validation messages resolve through SubmitContext.Localizer;
// an editor's own rule message still wins.
var (
	idRequired     = i18n.M("core.form.required", "{label} is required")
	idChooseOne    = i18n.M("core.form.choose_one", "Choose one of the listed options for {label}")
	idChooseListed = i18n.M("core.form.choose_listed", "Choose only the listed options for {label}")
	idNotText      = i18n.M("core.form.not_text", "{label} must be text")
	idNotFile      = i18n.M("core.form.not_file", "{label} must be a file upload")
	idNotYesNo     = i18n.M("core.form.not_yes_no", "{label} must be yes or no")
	idNotNumber    = i18n.M("core.form.not_number", "{label} must be a number")
	idOutOfRange   = i18n.M("core.form.out_of_range", "{label} is out of range")
	idNotEmail     = i18n.M("core.form.not_email", "{label} must be a valid email address")
	idNotURL       = i18n.M("core.form.not_url", "{label} must be a web address starting with http:// or https://")
	idNotDate      = i18n.M("core.form.not_date", "{label} must be a date like 2026-01-31")
	idTooLong      = i18n.M("core.form.too_long", "{label} is too long")
	idTooShort     = i18n.P("core.form.too_short", "{label} must be at least {n} characters", "one", "{label} must be at least {n} characters")
	idBadFormat    = i18n.M("core.form.bad_format", "{label} is not in the expected format")
	idWorkEmail    = i18n.M("core.form.work_email", "{label} must be a work email address")
)
