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
	_ = i18n.AM("admin.redirects.import_desc", "Add many redirects from a CSV file or pasted text.")
	_ = i18n.AM("admin.redirects.import_file_used", "You gave a file and pasted rows. The file was used.")
	_ = i18n.AP("admin.redirects.import_add", "Add {n} redirects", "one", "Add {n} redirect")
	_ = i18n.AM("admin.redirects.import_back_rules", "Back to redirect rules")
	_ = i18n.AM("admin.redirects.import_csv_file", "CSV file")
	_ = i18n.AM("admin.redirects.import_columns_help", "Columns: from, to, code (code is optional, 301). Up to 1 MiB and 5000 rules.")
	_ = i18n.AM("admin.redirects.import_paste_rows", "Or paste rows")
	_ = i18n.AM("admin.redirects.import_exists_help", "Rules that already exist are skipped, not replaced.")
	_ = i18n.AM("admin.redirects.code_help", "301 and 308 are permanent: search engines move to the new address. 302 and 307 are temporary.")
)
