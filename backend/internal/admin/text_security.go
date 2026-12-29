package admin

import "hatamoto.dev/core/internal/i18n"

// Two-step settings text used only by the profile/security templates: no Go
// carrier here, the templates read these ids through tr. The blank
// declarations keep the catalog extractor seeing them.
var (
	_ = i18n.AM("admin.security.intro", "Ask for a second proof after your password.")
	_ = i18n.AM("admin.security.required_title", "Required on this site")
	_ = i18n.AM("admin.security.required_body", "Your site asks for two-step sign-in. Keep at least one method.")
	_ = i18n.AM("admin.security.app_title", "Authenticator app")
	_ = i18n.AM("admin.security.app_desc", "A 6-digit code from an app on your phone.")
	_ = i18n.AM("admin.security.status", "Status:")
	_ = i18n.AM("admin.security.on", "On")
	_ = i18n.AM("admin.security.off", "Off")
	_ = i18n.AM("admin.security.set_up", "Set up")
	_ = i18n.AM("admin.security.codes_card", "Recovery codes")
	_ = i18n.AM("admin.security.codes_desc", "One-time codes for when you lose your device.")
	_ = i18n.AM("admin.security.codes_left", "{left} of {total} left.")
	_ = i18n.AM("admin.security.codes_none", "Recovery codes are made when you set up a method.")
	_ = i18n.AM("admin.security.codes_new", "Get new codes")
	_ = i18n.AM("admin.security.add_passkey", "Add a passkey")

	_ = i18n.AM("admin.security.scan_desc", "Scan the code with an authenticator app, then enter the 6-digit code it shows.")
	_ = i18n.AM("admin.security.scan_title", "Scan or type the key")
	_ = i18n.AM("admin.security.cant_scan", "Can't scan? Type this key into the app:")
	_ = i18n.AM("admin.security.confirm_code", "Confirm the code")
	_ = i18n.AM("admin.security.code", "Code")
	_ = i18n.AM("admin.security.turn_on", "Turn on")

	_ = i18n.AM("admin.security.codes_gone", "These codes were shown once and can no longer be displayed. Get new codes from the Security page.")
	_ = i18n.AM("admin.security.codes_save_title", "Save these codes now")
	_ = i18n.AM("admin.security.codes_save_desc", "Each code works once. They will not be shown again.")
	_ = i18n.AM("admin.security.codes_saved", "I saved them")
	_ = i18n.AM("admin.security.codes_back", "Back to two-step sign-in")

	_ = i18n.AM("admin.security.passkey_desc", "Use your device's fingerprint, face or screen lock, or a security key.")
	_ = i18n.AM("admin.security.passkey_name_title", "Name this passkey")
	_ = i18n.AM("admin.security.passkey_name_help", "For example the device it lives on.")
	_ = i18n.AM("admin.security.passkey_needs_js", "Adding a passkey needs JavaScript and a browser that supports passkeys.")
	_ = i18n.AM("admin.security.passkey_add_button", "Add passkey")
)
