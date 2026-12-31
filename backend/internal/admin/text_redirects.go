package admin

import "hatamoto.dev/core/internal/i18n"

// Admin text used only by the redirects templates: no Go carrier, so these
// blank declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.redirects.tools", "Redirect tools")
	_ = i18n.AM("admin.redirects.test_url", "Test a URL")
	_ = i18n.AM("admin.redirects.test", "Test")
	_ = i18n.AM("admin.redirects.testing", "Testing")
	_ = i18n.AM("admin.redirects.test_help", "Shows which rule matches and where the visitor ends up.")
	_ = i18n.AM("admin.redirects.redirect", "Redirect")
	_ = i18n.AM("admin.redirects.is_on", "Redirect is on")
	_ = i18n.AM("admin.redirects.save_redirect", "Save redirect")
	_ = i18n.AM("admin.redirects.from_help", "The address visitors ask for. Use * for one segment or a trailing ** for the rest, for example /blog/**. Exact rules win over wildcard rules.")
	_ = i18n.AM("admin.redirects.to_help", "A path or a full address. A wildcard rule can use $1, $2 for what the wildcards matched.")
	_ = i18n.AM("admin.redirects.log_top_title", "Most requested missing pages")
	_ = i18n.AM("admin.redirects.log_top_desc", "Select an address to create a redirect for it.")
	_ = i18n.AM("admin.redirects.code_help", "301 and 308 are permanent: search engines move to the new address. 302 and 307 are temporary.")
)
