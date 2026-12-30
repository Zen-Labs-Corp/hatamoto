package admin

import "hatamoto.dev/core/internal/i18n"

// Words of the shared list and form chrome partials (hm/table, hm/filterbar,
// hm/pagination, hm/datatable, hm/field, ...), read through tr. The blank
// declarations keep the catalog extractor seeing them.
var (
	_ = i18n.AM("admin.table.apply_filters", "Apply filters")
	_ = i18n.AM("admin.table.loading", "Loading results")
	_ = i18n.AM("admin.table.bulk_hint", "Tick rows, then choose:")
	_ = i18n.AM("admin.table.columns", "Columns")
	_ = i18n.AM("admin.table.load_failed", "Could not load the list")
	_ = i18n.AM("admin.table.actions", "Actions")
	_ = i18n.AM("admin.table.select_all", "Select all rows in {caption}")
	_ = i18n.AM("admin.table.select_row", "Select {label}")
	_ = i18n.AM("admin.table.new_row", "(new)")
	_ = i18n.AM("admin.table.filters", "Filters")
	_ = i18n.AP("admin.table.filters_active", "active", "one", "active")
	_ = i18n.AM("admin.table.apply", "Apply")
	_ = i18n.AM("admin.table.clear_all", "Clear all")
	_ = i18n.AM("admin.table.active_filters", "Active filters")
	_ = i18n.AM("admin.table.remove_filter", "Remove filter: {label}")
	_ = i18n.AM("admin.table.actions_for", "Actions for {name}")

	_ = i18n.AM("admin.pagination.label", "Pagination")
	_ = i18n.AP("admin.pagination.showing", "Showing {from}–{to} of {n}", "one", "Showing {from}–{to} of {n}")
	_ = i18n.AM("admin.pagination.previous", "Previous")
	_ = i18n.AM("admin.pagination.next", "Next")
	_ = i18n.AM("admin.pagination.page", "Page")

	_ = i18n.AP("admin.datatable.rows", "{n} rows. Scroll inside the table to see them all.", "one", "{n} rows. Scroll inside the table to see them all.")
	_ = i18n.AM("admin.datatable.no_data", "No data in this range.")

	_ = i18n.AP("admin.form.problems", "There are {n} problems with this form", "one", "There is a problem with this form")
	_ = i18n.AM("admin.form.ss_results", "{label} results")
	_ = i18n.AM("admin.form.ss_help", "Type a name and pick a result.")
	_ = i18n.AM("admin.callout.dismiss", "Dismiss")
	_ = i18n.AM("admin.tabs.no_match", "No match")
)
