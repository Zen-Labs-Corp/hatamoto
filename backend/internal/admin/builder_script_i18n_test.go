package admin

import (
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

// Builder script strings (#792): the hidden element in partials/builder-strings lists every id the
// js/builder scripts read through tx, on the page builder (pages, blocks and parts).

var builderDataHMT = regexp.MustCompile(`data-hm-bs-t data-hm-t="([^"]*)"`)

var builderScriptIDs = []string{
	"admin.js.bs_preview_failed", "admin.js.bs_preview_behind", "admin.js.bs_draft_saved", "admin.js.bs_offline_not_saved", "admin.js.bs_session_ended_tab", "admin.js.bs_refused", "admin.js.bs_not_saved", "admin.js.bs_status_saved", "admin.js.bs_saved", "admin.js.bs_conflict_short", "admin.js.bs_retrying", "admin.js.bs_save_failed", "admin.js.bs_conflict", "admin.js.bs_saving_stopped", "admin.js.bs_saved_at", "admin.js.bs_conflict_reply", "admin.js.bs_session_ended", "admin.js.bs_field_guard", "admin.js.bs_where_hint", "admin.js.bs_where", "admin.js.saving", "admin.js.unsaved", "admin.js.bs_problem", "admin.js.bs_renamed", "admin.js.bs_name_removed", "admin.js.bs_cannot_split", "admin.js.bs_fmtbar_failed", "admin.js.bs_typing_plain", "admin.js.bs_drag_one", "admin.js.bs_text_limit", "admin.js.bs_typing_failed", "admin.js.bs_spot_moved", "admin.js.bs_insert_tab_failed", "admin.js.bs_pages_tab_failed", "admin.js.bs_components_tab_failed", "admin.js.bs_reuse_failed", "admin.js.bs_drag_failed", "admin.js.bs_update_unpublished", "admin.js.bs_update_unsaved", "admin.js.bs_conflict_reload", "admin.js.bs_inserted_at", "admin.js.bs_choose_section_at", "admin.js.bs_choose_element_at", "admin.js.bs_layout_failed", "admin.js.bs_inserted_to", "admin.js.bs_inserted", "admin.js.bs_moved_to", "admin.js.bs_position", "admin.js.bs_clip_failed", "admin.js.bs_deleted", "admin.js.bs_duplicated", "admin.js.bs_menu_failed", "admin.js.bs_style_clip_failed", "admin.js.bs_copied_style", "admin.js.bs_copy_style_first", "admin.js.bs_nothing_to_paste", "admin.js.bs_pasted_style_no_hover", "admin.js.bs_pasted_style", "admin.js.bs_restore_failed", "admin.js.bs_showhide_failed", "admin.js.bs_n_hidden_on", "admin.js.bs_n_shown_on", "admin.js.bs_hidden_on", "admin.js.bs_shown_on", "admin.js.bs_cannot_move", "admin.js.bs_moved_into", "admin.js.bs_sections_failed", "admin.js.bs_popup_blocked", "admin.js.bs_preview_save_first", "admin.js.bs_preview_open_failed", "admin.js.bs_undone", "admin.js.bs_redone", "admin.js.bs_history_failed", "admin.js.bs_cmdk_failed", "admin.js.bs_sheet_failed", "admin.js.bs_zoom_fit", "admin.js.bs_zoom_aria", "admin.js.bs_zoom_fit_said", "admin.js.bs_zoom_said", "admin.js.bs_site_styles_saved", "admin.js.bs_site_styles_failed", "admin.js.bs_seo_failed", "admin.js.bs_translations_failed", "admin.js.bs_editing_styles", "admin.js.bs_conflict_banner", "admin.js.bs_keep_mine", "admin.js.bs_load_theirs", "admin.js.bs_compare_versions", "admin.js.bs_recover_stale", "admin.js.bs_recover_kept", "admin.js.bs_recover_restore", "admin.js.bs_recover_discard", "admin.js.bs_dismiss_note", "admin.js.bs_restore_title", "admin.common.cancel", "admin.js.bs_restore_element", "admin.js.bs_restore_loading", "admin.js.bs_restore_same", "admin.js.bs_restore_refused", "admin.js.bs_restored_from", "admin.js.bs_restore_none", "admin.js.bs_restore_versions", "admin.js.bs_restore_load_failed", "admin.js.bs_preview_loading", "admin.js.bs_preview_unavailable", "admin.js.bs_try_again", "admin.js.bs_preview_bad", "admin.js.bs_start_title", "admin.js.bs_start_patterns", "admin.js.bs_start_first", "admin.js.bs_start_blank", "admin.js.bs_hint_select", "admin.js.bs_hint_type", "admin.js.bs_hint_spacing", "admin.js.bs_hint_insert", "admin.js.bs_hint_parent", "admin.js.bs_dismiss_hints", "admin.js.bs_enter_name",
	"admin.js.bs_keys_insert", "admin.js.bs_key_insert_section", "admin.js.bs_key_search", "admin.js.bs_key_enter_search", "admin.js.bs_key_insert_first", "admin.js.bs_key_shift_enter_search", "admin.js.bs_key_insert_keep", "admin.js.bs_key_clipboard", "admin.js.bs_key_duplicate", "admin.js.bs_keys_select", "admin.js.bs_key_prev_next", "admin.js.bs_key_parent", "admin.js.bs_key_collapse", "admin.js.bs_key_first_last", "admin.js.bs_key_siblings", "admin.js.bs_key_move", "admin.js.bs_key_outdent", "admin.js.bs_key_indent", "admin.js.bs_key_edit", "admin.js.bs_key_menu", "admin.js.bs_keys_edit", "admin.js.bs_key_enter_typing", "admin.js.bs_key_paragraph", "admin.js.bs_key_format_typing", "admin.js.bs_key_format", "admin.js.bs_key_rename", "admin.js.bs_key_delete", "admin.js.bs_key_backspace", "admin.js.bs_key_hide", "admin.js.bs_key_wrap", "admin.js.bs_key_unwrap", "admin.js.bs_key_copy_style", "admin.js.bs_key_paste_style", "admin.js.bs_key_save", "admin.js.bs_keys_view", "admin.js.bs_key_panes", "admin.js.bs_key_pane_edge", "admin.js.bs_key_resize", "admin.js.bs_key_widths", "admin.js.bs_key_help", "admin.js.bs_keys_history", "admin.js.bs_key_undo", "admin.js.bs_key_redo", "admin.js.bs_key_history", "admin.js.bs_sheet_close", "admin.js.bs_sheet_search_ph", "admin.js.bs_sheet_search", "admin.js.bs_sheet_list", "admin.js.bs_sheet_title", "admin.js.bs_sheet_none", "admin.js.bs_sheet_n",
	"admin.js.bs_ck_undo", "admin.js.bs_ck_redo", "admin.js.bs_ck_desktop", "admin.js.bs_ck_desktop_hint", "admin.js.bs_ck_tablet", "admin.js.bs_ck_tablet_hint", "admin.js.bs_ck_phone", "admin.js.bs_ck_phone_hint", "admin.js.bs_ck_toggle_nav", "admin.js.bs_ck_toggle_inspector", "admin.js.bs_ck_history", "admin.js.bs_ck_sheet", "admin.js.bs_make_component", "admin.js.bs_save_template", "admin.js.bs_ck_site_styles", "admin.js.bs_ck_site_styles_hint", "admin.js.bs_ck_preview", "admin.js.bs_ck_preview_hint", "admin.js.bs_ck_recent", "admin.js.bs_ck_patterns", "admin.js.bs_ck_elements", "admin.js.bs_ck_components", "admin.js.bs_ck_commands", "admin.js.bs_ck_search", "admin.js.bs_ck_search_ph", "admin.js.bs_ck_results", "admin.js.bs_ck_title", "admin.js.bs_ck_tip", "admin.js.bs_ck_none", "admin.js.bs_ck_n_results", "admin.js.bs_menu_edit", "admin.js.bs_menu_show", "admin.js.bs_menu_hide", "admin.js.bs_menu_copy", "admin.js.bs_menu_cut", "admin.js.bs_menu_paste_after", "admin.js.bs_menu_paste_inside", "admin.js.bs_menu_duplicate", "admin.js.bs_menu_insert_after", "admin.js.bs_menu_rename", "admin.js.bs_menu_wrap", "admin.js.bs_menu_unwrap", "admin.js.bs_menu_copy_style", "admin.js.bs_menu_paste_style", "admin.js.bs_menu_restore", "admin.js.bs_menu_delete_n", "admin.js.bs_menu_delete", "admin.js.bs_menu_aria", "admin.js.bs_hl_cut_n", "admin.js.bs_cut_n", "admin.js.bs_deleted_n", "admin.js.bs_duplicated_n", "admin.js.bs_copied_local_n", "admin.js.bs_copied_n", "admin.js.bs_paste_empty", "admin.js.bs_paste_cannot_hold", "admin.js.bs_paste_failed", "admin.js.bs_server_unreachable", "admin.js.bs_hl_paste_n_inside", "admin.js.bs_hl_paste_n", "admin.js.bs_pasted_missing", "admin.js.bs_n_elements", "admin.js.bs_pasted_n", "admin.js.bs_wrap_refused", "admin.js.bs_hl_wrap", "admin.js.bs_unwrap_refused", "admin.js.bs_hl_unwrap",
}

var builderPluralIDs = []string{"admin.js.bs_n_hidden_on", "admin.js.bs_n_shown_on", "admin.js.bs_sheet_n", "admin.js.bs_ck_n_results", "admin.js.bs_menu_delete_n", "admin.js.bs_hl_cut_n", "admin.js.bs_cut_n", "admin.js.bs_deleted_n", "admin.js.bs_duplicated_n", "admin.js.bs_copied_local_n", "admin.js.bs_copied_n", "admin.js.bs_hl_paste_n_inside", "admin.js.bs_hl_paste_n", "admin.js.bs_pasted_missing", "admin.js.bs_n_elements", "admin.js.bs_pasted_n"}

func TestBuilderScriptStrings(t *testing.T) {
	t.Parallel()

	e := newEditorRig(t)
	if body := builderPage(t, e, builderOnlyDoc); strings.Contains(body, "data-hm-bs-t ") {
		t.Errorf("english builder page has the builder owner:\n%s", firstLines(body, 12))
	}
	p := newEditorRig(t)
	pseudoDefault(t, p.rig)
	got := scriptStrings(t, builderPage(t, p, builderOnlyDoc), builderDataHMT)
	wantScriptStrings(t, got, builderScriptIDs...)
	for _, id := range builderPluralIDs {
		if _, ok := got[i18n.Key(id, "one")]; !ok {
			t.Errorf("%s:one missing", id)
		}
	}
}
