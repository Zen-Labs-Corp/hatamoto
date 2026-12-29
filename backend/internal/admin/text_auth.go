package admin

import "hatamoto.dev/core/internal/i18n"

// Sign-in text. The refusal messages are one id each and take no argument, so
// no pack can word a refusal by its reason.
var (
	msgAuthLoginFailed      = i18n.AM("admin.auth.login_failed", "Invalid email or password.")
	msgAuthCodeFailed       = i18n.AM("admin.auth.code_failed", "That code did not work. Check it and try again.")
	msgAuthProviderFailed   = i18n.AM("admin.auth.provider_failed", "We could not sign you in with that provider. Try again.")
	msgAuthExpired          = i18n.AM("admin.auth.session_expired", "Your session expired. Sign in again.")
	msgAuthTwoStepTitle     = i18n.AM("admin.auth.two_step_title", "Two-step sign-in")
	msgAuthSignedIn         = i18n.AM("admin.auth.signed_in", "Signed in")
	msgAuthUnavailable      = i18n.AM("admin.auth.unavailable", "Sign-in unavailable")
	msgAuthNotReady         = i18n.AM("admin.auth.not_ready", "The server is not ready.")
	msgAuthTryLater         = i18n.AM("admin.auth.try_later", "We could not sign you in. Try again in a moment.")
	msgAuthSignedOutMCP     = i18n.AM("admin.auth.signed_out_mcp", "Signed out, but MCP clients are still connected")
	msgAuthSignedOutMCPBody = i18n.AM("admin.auth.signed_out_mcp_body", "Every session ended, but connected MCP clients could not be disconnected. Sign in and try again, or ask an owner.")
)

// Text read only by the sign-in templates.
var (
	_ = i18n.AM("admin.auth.demo_login", "Public demo login")
	_ = i18n.AM("admin.auth.sign_in_passkey", "Sign in with a passkey")
	_ = i18n.AM("admin.auth.continue_with", "Continue with {name}")
	_ = i18n.AM("admin.auth.forgot_link", "Forgot your password?")
	_ = i18n.AM("admin.auth.recovery_intro", "Enter one of your recovery codes. Each one works once.")
	_ = i18n.AM("admin.auth.code_intro", "Enter the 6-digit code from your authenticator app.")
	_ = i18n.AM("admin.auth.recovery_code", "Recovery code")
	_ = i18n.AM("admin.auth.code", "Code")
	_ = i18n.AM("admin.auth.verify", "Verify")
	_ = i18n.AM("admin.auth.use_passkey", "Use a passkey instead")
	_ = i18n.AM("admin.auth.use_app", "Use your authenticator app")
	_ = i18n.AM("admin.auth.use_recovery", "Use a recovery code")
	_ = i18n.AM("admin.auth.start_over", "Start over")
	_ = i18n.AM("admin.auth.continue_intro", "Taking you on. If nothing happens, use the button.")
)
