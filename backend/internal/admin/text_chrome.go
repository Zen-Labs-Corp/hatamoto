package admin

import "hatamoto.dev/core/internal/i18n"

// Admin text used only by the shared layouts and partials: no Go carrier here,
// the templates read these ids through tr. The blank declarations keep the
// catalog extractor seeing them.
var (
	msgCommonCancel  = i18n.AM("admin.common.cancel", "Cancel")
	_                = i18n.AM("admin.common.save", "Save")
	msgCommonDefault = i18n.AM("admin.common.default", "Default")
	msgCommonView    = i18n.AM("admin.common.view", "View")
	msgCommonBack    = i18n.AM("admin.common.back", "Back")
	_                = i18n.AM("admin.common.confirm", "Confirm")
	_                = i18n.AM("admin.common.continue", "Continue")
	_                = i18n.AM("admin.common.copy", "Copy")
	_                = i18n.AM("admin.common.email", "Email")
	_                = i18n.AM("admin.common.password", "Password")
	msgCommonSignIn  = i18n.AM("admin.common.sign_in", "Sign in")

	_ = i18n.AM("admin.common.close", "Close")
	_ = i18n.AM("admin.chrome.skip", "Skip to content")
	_ = i18n.AM("admin.chrome.toggle_sidebar", "Toggle sidebar")
	_ = i18n.AM("admin.chrome.breadcrumb", "Breadcrumb")
	_ = i18n.AM("admin.chrome.home", "Home")
	_ = i18n.AM("admin.chrome.access_mode", "Your site is in {mode} mode. Visitors cannot see it.")
	_ = i18n.AM("admin.chrome.site_access", "Site access")
	_ = i18n.AM("admin.chrome.setup_pending", "Setup is not finished.")
	_ = i18n.AM("admin.chrome.setup_continue", "Continue setting up your site")
	_ = i18n.AM("admin.chrome.no_address", "Set your site address so password-reset and invitation emails can be sent.")
	_ = i18n.AM("admin.chrome.open_site_settings", "Open site settings")
	_ = i18n.AM("admin.chrome.address_weak", "Your admin is at {path}, the first address bots try.")
	_ = i18n.AM("admin.chrome.address_choose", "Choose a private address")
	_ = i18n.AM("admin.chrome.hosting_link", "Hosting ›")
	_ = i18n.AM("admin.chrome.tagline", "Stand close. Serve well.")
	_ = i18n.AM("admin.chrome.logo_alt", "{name} logo")
	_ = i18n.AM("admin.chrome.confirm_title", "Are you sure?")
	_ = i18n.AM("admin.chrome.dismiss", "Dismiss notification")
	_ = i18n.AM("admin.chrome.nav_label", "Admin")
	_ = i18n.AM("admin.chrome.open_site", "Open site")
	_ = i18n.AM("admin.chrome.open_site_new", "Open site in a new window")
	_ = i18n.AM("admin.chrome.profile_named", "{name}, your profile")
	_ = i18n.AM("admin.chrome.profile", "Your profile")
	_ = i18n.AM("admin.chrome.theme_switch", "Switch theme")
	_ = i18n.AM("admin.chrome.theme_light", "Light theme")
	_ = i18n.AM("admin.chrome.theme_dark", "Dark theme")
	_ = i18n.AM("admin.chrome.sign_out", "Sign out")
	_ = i18n.AM("admin.chrome.more_actions", "More actions")
)
