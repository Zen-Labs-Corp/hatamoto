package admin

import (
	"regexp"
	"strings"
	"testing"
)

// Forms designer script strings (#792): the hidden element in partials/formsdesigner-strings
// lists every id the js/forms scripts read, on both designer tabs that boot them.

var formsDataHMT = regexp.MustCompile(`data-hm-fd-t data-hm-t="([^"]*)"`)

var formsScriptIDs = []string{
	"admin.js.fd_another_field", "admin.js.fd_removed_field", "admin.js.fd_rule_filled", "admin.js.fd_rule_empty", "admin.js.fd_rule_is", "admin.js.fd_rule_is_not", "admin.js.fd_rule_contains", "admin.js.fd_rule_other", "admin.js.fd_required_tag", "admin.js.fd_move_up", "admin.js.fd_move_down", "admin.js.fd_duplicate", "admin.js.fd_delete", "admin.js.fd_heading_ph", "admin.js.fd_paragraph_ph", "admin.js.fd_choose", "admin.js.fd_choose_file", "admin.js.fd_or_drag", "admin.js.fd_hidden_note", "admin.js.fd_empty_title", "admin.js.fd_empty_body", "admin.js.fd_form_fields", "admin.js.fd_label_of", "admin.js.fd_row_aria", "admin.js.fd_check_email", "admin.js.fd_check_email_hint", "admin.js.fd_check_spam", "admin.js.fd_check_spam_hint", "admin.js.fd_check_notify", "admin.js.fd_check_notify_hint", "admin.js.fd_check_names", "admin.js.fd_check_names_hint", "admin.js.fd_check_replyto", "admin.js.fd_check_replyto_hint", "admin.js.fd_check_consent", "admin.js.fd_check_consent_hint", "admin.js.fd_check_done", "admin.js.fd_check_todo", "admin.js.fd_nothing_selected", "admin.js.fd_nothing_selected_hint", "admin.js.fd_form_check", "admin.js.fd_shortcuts", "admin.js.fd_field_type", "admin.js.fd_loading", "admin.js.fd_settings_failed", "admin.js.fd_op_filled", "admin.js.fd_op_empty", "admin.js.fd_op_is", "admin.js.fd_op_is_not", "admin.js.fd_op_contains", "admin.js.fd_src_static", "admin.js.fd_src_param", "admin.js.fd_src_page", "admin.js.fd_src_referrer", "admin.js.fd_label", "admin.js.fd_name", "admin.js.fd_name_help", "admin.js.fd_name_unlinked", "admin.js.fd_name_follow", "admin.js.fd_placeholder", "admin.js.fd_heading", "admin.js.fd_text", "admin.js.fd_terms_link", "admin.js.fd_terms_help", "admin.js.fd_divider_note", "admin.js.fd_help_text", "admin.js.fd_required", "admin.js.fd_sec_content", "admin.js.fd_opt_label", "admin.js.fd_opt_value", "admin.js.fd_opt_default", "admin.js.fd_opt_default_title", "admin.js.fd_opt_up", "admin.js.fd_opt_down", "admin.js.fd_opt_remove", "admin.js.fd_opt_group", "admin.js.fd_opt_add", "admin.js.fd_opt_paste_aria", "admin.js.fd_opt_use", "admin.js.fd_opt_paste_empty", "admin.js.fd_opt_paste", "admin.js.fd_opt_help", "admin.js.fd_sec_choices", "admin.js.fd_width_full", "admin.js.fd_width_half", "admin.js.fd_width_third", "admin.js.fd_sec_layout", "admin.js.fd_width", "admin.js.fd_always", "admin.js.fd_value", "admin.js.fd_in_email", "admin.js.fd_sec_rules", "admin.js.fd_show_when", "admin.js.fd_allowed_files", "admin.js.fd_allowed_files_help", "admin.js.fd_autocomplete", "admin.js.fd_autocomplete_help", "admin.js.fd_max_mb", "admin.js.fd_max_mb_help", "admin.js.fd_sec_advanced", "admin.js.fd_min_number", "admin.js.fd_max_number", "admin.js.fd_min_length", "admin.js.fd_max_length", "admin.js.fd_pattern", "admin.js.fd_pattern_message", "admin.js.fd_free_email", "admin.js.fd_value_from", "admin.js.fd_prefill", "admin.js.fd_parameter", "admin.js.fd_prefill_help", "admin.js.fd_group_fields", "admin.js.fd_group_choices", "admin.js.fd_group_layout", "admin.js.fd_group_advanced", "admin.js.fd_find_type", "admin.js.fd_new", "admin.js.fd_no_match", "admin.js.fd_consent_fallback", "admin.js.fd_try_form", "admin.js.fd_submit", "admin.js.fd_n_problems", "admin.js.fd_preview_ok", "admin.js.fd_save_attention", "admin.js.fd_save_failed", "admin.js.fd_save_conflict", "admin.js.unsaved", "admin.js.saving", "admin.js.fd_just_now", "admin.js.fd_min_ago", "admin.js.fd_h_ago", "admin.js.fd_days_ago", "admin.js.fd_saved_ago", "admin.js.fd_not_saved", "admin.js.fd_saving_off", "admin.js.fd_reload", "admin.js.fd_moved_to", "admin.js.fd_n_fields", "admin.js.fd_n_required", "admin.js.fd_n_conditional", "admin.js.fd_added", "admin.js.fd_already_first", "admin.js.fd_already_last", "admin.js.fd_field_deleted", "admin.js.fd_not_saved_reason", "admin.js.fd_leave_unsaved", "admin.js.fd_preview_failed", "admin.js.fd_rate_invalid", "admin.js.fd_value_invalid", "admin.js.fd_hook_off", "admin.js.fd_hook_delivered", "admin.js.fd_hook_failed", "admin.js.fd_hook_pending", "admin.js.fd_hook_none", "admin.js.fd_restore", "admin.js.fd_archive", "admin.js.fd_looks_like", "admin.js.fd_keys_fields", "admin.js.fd_key_move", "admin.js.fd_key_duplicate", "admin.js.fd_key_delete", "admin.js.fd_key_prev_next", "admin.js.fd_key_deselect", "admin.js.fd_keys_edit", "admin.js.fd_key_undo", "admin.js.fd_key_redo", "admin.js.fd_key_save", "admin.js.fd_key_help", "admin.js.fd_key_undo_redo", "admin.js.fd_key_select_field", "admin.js.fd_key_move_selected", "admin.js.fd_key_remove", "admin.js.fd_hint_text", "admin.js.fd_hint_email", "admin.js.fd_hint_phone", "admin.js.fd_hint_textarea", "admin.js.fd_hint_url", "admin.js.fd_hint_number", "admin.js.fd_hint_date", "admin.js.fd_hint_select", "admin.js.fd_hint_radio", "admin.js.fd_hint_checkbox", "admin.js.fd_hint_consent", "admin.js.fd_hint_heading", "admin.js.fd_hint_paragraph", "admin.js.fd_hint_divider", "admin.js.fd_hint_file", "admin.js.fd_hint_hidden", "admin.js.fd_type_text", "admin.js.fd_type_email", "admin.js.fd_type_phone", "admin.js.fd_type_textarea", "admin.js.fd_type_url", "admin.js.fd_type_number", "admin.js.fd_type_date", "admin.js.fd_type_select", "admin.js.fd_type_radio", "admin.js.fd_type_checkbox", "admin.js.fd_type_consent", "admin.js.fd_type_heading", "admin.js.fd_type_paragraph", "admin.js.fd_type_divider", "admin.js.fd_type_file", "admin.js.fd_type_hidden", "admin.js.fd_file_hint", "admin.js.fd_file_hint_none", "admin.js.bs_conflict_reply", "admin.js.bs_save_failed", "admin.js.bs_session_ended",
	"admin.js.bs_sheet_close", "admin.js.bs_sheet_search_ph", "admin.js.bs_sheet_search", "admin.js.bs_sheet_list", "admin.js.bs_sheet_title", "admin.js.bs_sheet_none", "admin.js.bs_sheet_n",
}

var formsPluralIDs = []string{"admin.js.fd_n_problems", "admin.js.fd_min_ago", "admin.js.fd_h_ago", "admin.js.fd_days_ago", "admin.js.fd_n_fields", "admin.js.fd_n_required", "admin.js.fd_n_conditional", "admin.js.bs_sheet_n"}

func TestFormsDesignerScriptStrings(t *testing.T) {
	t.Parallel()

	g, ff, _ := newFormRig(t)
	fm := ff.addForm("Contact", contactFields...)
	design := "/admin/forms/design/" + fm.ID.String()
	if body := g.do("GET", design, "owner-token", nil, nil).Body.String(); strings.Contains(body, "data-hm-fd-t ") {
		t.Errorf("english design page has the forms owner:\n%s", firstLines(body, 12))
	}
	pseudoDefault(t, g)
	for _, p := range []string{design, design + "/settings"} {
		got := scriptStrings(t, g.do("GET", p, "owner-token", nil, nil).Body.String(), formsDataHMT)
		wantScriptStrings(t, got, formsScriptIDs...)
		for _, id := range formsPluralIDs {
			if got[id+":one"] == "" {
				t.Errorf("%s: no %s:one in the script strings", p, id)
			}
		}
	}
}
