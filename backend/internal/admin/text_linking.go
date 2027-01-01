package admin

import "hatamoto.dev/core/internal/i18n"

// Admin text used only by the linking templates: no Go carrier, so these
// blank declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.linking.sections", "Internal linking sections")
	_ = i18n.AM("admin.linking.clean_up", "Clean up rules")
	_ = i18n.AM("admin.linking.delete_from_source", "Delete every rule from a source")

	// The rule form (rule.html).
	_ = i18n.AM("admin.linking.rule_title", "Linking rule")
	_ = i18n.AM("admin.linking.save_rule", "Save rule")
	_ = i18n.AM("admin.linking.phrase_help", "The words to look for in your content, for example: web design.")
	_ = i18n.AM("admin.linking.target_help", "The page the phrase links to.")
	_ = i18n.AM("admin.linking.anchor_label", "Link text (optional)")
	_ = i18n.AM("admin.linking.anchor_help", "Leave empty to use the phrase itself as the link text.")
	_ = i18n.AM("admin.linking.priority_label", "Priority (1 to 100)")
	_ = i18n.AM("admin.linking.priority_help", "Higher priority rules are offered first.")
	_ = i18n.AM("admin.linking.links_per_page_help", "How many times a page may link this phrase.")
	_ = i18n.AM("admin.linking.rule_is_on", "Rule is on")
	_ = i18n.AM("admin.linking.preview_matches", "Preview matches")
	_ = i18n.AM("admin.linking.preview_pages", "Pages that mention the phrase")
	_ = i18n.AM("admin.linking.preview_col_page", "Page")
	_ = i18n.AM("admin.linking.preview_col_type", "Type")
	_ = i18n.AM("admin.linking.preview_col_result", "What would happen")
	_ = i18n.AM("admin.linking.preview_empty", "No page mentions this phrase")

	// The bulk import page (import.html).
	_ = i18n.AP("admin.linking.import_skipped", "{n} lines were skipped: {lines}.", "one", "{n} line was skipped: {lines}.")
	_ = i18n.AM("admin.linking.import_field", "Rules")
	_ = i18n.AM("admin.linking.import_placeholder", "web design, services/web-design, 80")
	_ = i18n.AM("admin.linking.import_help", "One rule per line: phrase, page slug, priority (priority is optional, default 50). Lines starting with # are skipped.")
	_ = i18n.AM("admin.linking.import_button", "Import rules")

	// The suggestions page (suggestions.html).
	_ = i18n.AM("admin.linking.page_label", "Page")
	_ = i18n.AM("admin.linking.page_help", "Choose the page to look at.")
	_ = i18n.AM("admin.linking.find_suggestions", "Find suggestions")
	_ = i18n.AM("admin.linking.suggestions_for", "Suggestions for {page}")
	_ = i18n.AM("admin.linking.suggestions_summary", "{insertable} can be linked, {linked} already linked, {skipped} skipped. Inserting changes the page's saved content; edit the page to review it.")
	_ = i18n.AM("admin.linking.suggestions_caption", "Link suggestions for {page}")
	_ = i18n.AM("admin.linking.col_result", "Result")
	_ = i18n.AM("admin.linking.col_action", "Action")
	_ = i18n.AM("admin.linking.insert_link", "Insert link")
	_ = i18n.AM("admin.linking.insert_link_for", "for {phrase}")
	_ = i18n.AM("admin.linking.sugg_empty", "No rule applies to this page")
	_ = i18n.AM("admin.linking.sugg_empty_body", "Add rules on the Rules tab.")

	// Link equity and inbound links (equity.html, inbound.html).
	_ = i18n.AM("admin.linking.tier_mix", "Tier mix")
	_ = i18n.AP("admin.linking.inbound_summary", "{n} links to {page} in your content.", "one", "{n} link to {page} in your content.")
)
