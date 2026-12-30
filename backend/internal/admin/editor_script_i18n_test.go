package admin

import (
	"regexp"
	"strings"
	"testing"
)

// Editor script strings (#792): the hidden element in layouts/toasts lists every id the
// shared editing surface (editor/ scripts) reads, on editor pages only.

var editorDataHMT = regexp.MustCompile(`data-hm-editor-t data-hm-t="([^"]*)"`)

var editorScriptIDs = []string{
	"admin.js.ed_link_empty", "admin.js.ed_link_spaces", "admin.js.ed_link_scheme_relative", "admin.js.ed_link_scheme", "admin.js.ed_link_bare",
	"admin.js.ed_start_typing", "admin.js.be_draft_failed",
	"admin.js.ed_bold", "admin.js.ed_italic", "admin.js.ed_strike", "admin.js.ed_inline_code", "admin.js.ed_heading_n", "admin.js.ed_bullets", "admin.js.ed_lbl_list", "admin.js.ed_numbers", "admin.js.ed_lbl_numbered", "admin.js.ed_quote", "admin.js.ed_code_block", "admin.js.ed_lbl_code", "admin.js.ed_link", "admin.js.ed_insert_fact", "admin.js.ed_lbl_fact", "admin.js.ed_insert_image", "admin.js.ed_lbl_image", "admin.js.ed_insert_table", "admin.js.ed_lbl_table", "admin.js.ed_rule", "admin.js.ed_lbl_rule", "admin.js.ed_undo", "admin.js.ed_redo", "admin.js.ed_rich_text", "admin.js.ed_formatting", "admin.js.ed_underline", "admin.js.ed_code_mark", "admin.js.ed_selection_formatting",
	"admin.js.ed_apply", "admin.common.cancel", "admin.js.ed_remove", "admin.js.close", "admin.js.ed_link_address", "admin.js.ed_add_link", "admin.js.ed_link_placeholder", "admin.js.ed_update_link", "admin.js.ed_caption", "admin.js.ed_caption_hint", "admin.js.ed_title", "admin.js.ed_title_hint", "admin.js.ed_alt_text", "admin.js.save", "admin.js.ed_describe_image", "admin.js.ed_alt_hint", "admin.js.ed_fig_edit_alt", "admin.js.ed_fig_add_alt", "admin.js.ed_fig_edit_caption", "admin.js.ed_fig_add_caption", "admin.js.ed_fig_edit_title", "admin.js.ed_fig_add_title", "admin.js.ed_choose_image", "admin.js.ed_visual_editor", "admin.js.ed_tab_code", "admin.js.ed_tab_visual", "admin.js.ed_tab_preview", "admin.js.ed_tab_fields", "admin.js.ed_html_how", "admin.js.ed_html_preview", "admin.js.ed_placeholder", "admin.js.ed_content",
	"admin.js.ed_cmd_text", "admin.js.ed_cmd_heading", "admin.js.ed_cmd_upload", "admin.js.ed_cmd_embed", "admin.js.ed_cmd_gallery", "admin.js.ed_cmd_audio", "admin.js.ed_cmd_file", "admin.js.ed_cmd_footnote", "admin.js.ed_cmd_pullquote", "admin.js.ed_cmd_divider", "admin.js.ed_cmd_cut", "admin.js.ed_cmd_callout", "admin.js.ed_cmd_faq", "admin.js.ed_cmd_html", "admin.js.ed_desc_text", "admin.js.ed_desc_h2", "admin.js.ed_desc_h3", "admin.js.ed_desc_h4", "admin.js.ed_desc_bullets", "admin.js.ed_desc_numbers", "admin.js.ed_desc_quote", "admin.js.ed_desc_code", "admin.js.ed_desc_table", "admin.js.ed_desc_image", "admin.js.ed_desc_upload", "admin.js.ed_desc_embed", "admin.js.ed_desc_gallery", "admin.js.ed_desc_library", "admin.js.ed_desc_footnote", "admin.js.ed_desc_pullquote", "admin.js.ed_desc_divider", "admin.js.ed_desc_cut", "admin.js.ed_desc_callout", "admin.js.ed_desc_faq", "admin.js.ed_desc_html", "admin.js.ed_group_basic", "admin.js.ed_group_media", "admin.js.ed_insert_block", "admin.js.ed_slash_choose", "admin.js.ed_slash_insert", "admin.js.ed_slash_close",
	"admin.js.cv_header_hint", "admin.js.cv_edit_menus", "admin.js.cv_footer_hint", "admin.js.cv_site_settings", "admin.js.cv_page_preview", "admin.js.cv_page_preview_loading", "admin.js.cv_dismiss_tip", "admin.js.cv_lbl_clear", "admin.js.cv_clear_formatting", "admin.js.cv_with_shortcut", "admin.js.cv_link_placeholder", "admin.js.cv_link_form", "admin.js.cv_open_new_tab", "admin.js.cv_remove_link", "admin.js.cv_text_formatting", "admin.js.cv_link_applied",
	"admin.js.cv_element_path", "admin.js.cv_page", "admin.js.cv_dims", "admin.js.cv_drag_to_move", "admin.js.cv_element_toolbar", "admin.js.cv_click_to_edit", "admin.js.cv_add_inside_empty", "admin.js.cv_add_after", "admin.js.cv_add_before", "admin.js.cv_parent", "admin.js.cv_parent_aria", "admin.js.cv_select_parent", "admin.js.cv_make_component", "admin.js.cv_move_up", "admin.js.cv_move_down", "admin.js.cv_duplicate", "admin.js.cv_show_device", "admin.js.cv_hide_device", "admin.js.cv_delete", "admin.js.cv_more_actions", "admin.js.cv_add_section", "admin.js.cv_add_section_top", "admin.js.cv_add_section_end", "admin.js.cv_add_section_after", "admin.js.cv_add_section_after_this", "admin.js.cv_pad_change_top", "admin.js.cv_pad_change_top_at", "admin.js.cv_pad_change_right", "admin.js.cv_pad_change_right_at", "admin.js.cv_pad_change_bottom", "admin.js.cv_pad_change_bottom_at", "admin.js.cv_pad_change_left", "admin.js.cv_pad_change_left_at", "admin.js.cv_pad_aria_top", "admin.js.cv_pad_aria_right", "admin.js.cv_pad_aria_bottom", "admin.js.cv_pad_aria_left",
	"admin.js.ed_fl_text", "admin.js.ed_fl_list_item", "admin.js.ed_fl_cell", "admin.js.ed_fl_column_heading", "admin.js.ed_fl_question", "admin.js.ed_fl_term", "admin.js.ed_fl_description", "admin.js.ed_fl_quote", "admin.js.ed_fl_source", "admin.js.ed_fl_button", "admin.js.ed_fl_label", "admin.js.ed_link_text", "admin.js.ed_fl_heading", "admin.js.ed_fl_title", "admin.js.ed_fl_subheading", "admin.js.ed_fl_links", "admin.js.ed_fl_item_n", "admin.js.ed_fl_numbered", "admin.js.ed_fl_url", "admin.js.ed_fl_image_url", "admin.js.ed_fl_body", "admin.js.ed_fields_reloaded", "admin.js.ed_cannot_be_empty", "admin.js.ed_no_editable_text", "admin.js.ed_label_count", "admin.js.ed_edit_html", "admin.js.ed_hide_html", "admin.js.ed_raw_html", "admin.js.ed_html_preview_of",
	"admin.js.ed_embed_card", "admin.js.ed_video", "admin.js.ed_html_block_label", "admin.js.ed_embed_handle", "admin.js.ed_embed_unknown", "admin.js.ed_images_per_row", "admin.js.ed_n_per_row", "admin.js.ed_gallery_img_alt", "admin.js.ed_gallery_img_noalt", "admin.js.ed_gallery_edit_alt", "admin.js.ed_remove_image_n", "admin.js.ed_add_an_image", "admin.js.ed_audio_card", "admin.js.ed_fn_placeholder", "admin.js.ed_fn_aria", "admin.js.ed_upload_failed_conn", "admin.js.ed_upload_cancelled", "admin.js.ed_upload_failed_status", "admin.js.ed_uploading_name", "admin.js.up_uploading",
	"admin.js.ed_fl_list", "admin.js.ed_fl_items",
	"admin.js.ed_fact_title", "admin.js.ed_fact_step", "admin.js.ed_fact_entry", "admin.js.ed_fact_field", "admin.js.ed_fact_search", "admin.js.ed_fact_none_found", "admin.js.ed_fact_preview", "admin.js.ed_fact_none", "admin.js.ed_fact_next", "admin.js.ed_fact_back", "admin.js.ed_fact_insert", "admin.js.ed_fact_cancel",
}

func TestViewEditorPage(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		modules []string
		want    bool
	}{
		{nil, false},
		{[]string{"@hm/content"}, false},
		{[]string{"@hm/editors"}, true},
		{[]string{"@hm/blogeditor", "@hm/editor/kit"}, true},
		{[]string{"@hm/builder/screen"}, true},
	} {
		if got := (&View{Modules: tc.modules}).EditorPage(); got != tc.want {
			t.Errorf("EditorPage(%v) = %v, want %v", tc.modules, got, tc.want)
		}
	}
}

func TestEditorScriptStrings(t *testing.T) {
	t.Parallel()

	r := newBlogRig(t)
	if body := r.do("GET", r.path(), "owner-token", nil, nil).Body.String(); strings.Contains(body, "data-hm-editor-t") {
		t.Errorf("english blog editor has the editor owner:\n%s", firstLines(body, 12))
	}
	pseudoDefault(t, r.rig)
	wantScriptStrings(t, scriptStrings(t, r.do("GET", r.path(), "owner-token", nil, nil).Body.String(), editorDataHMT), editorScriptIDs...)

	e := newEditorRig(t)
	pseudoDefault(t, e.rig)
	wantScriptStrings(t, scriptStrings(t, builderPage(t, e, builderOnlyDoc), editorDataHMT), editorScriptIDs...)

	c := newContentRig(t)
	pseudoDefault(t, c.rig)
	wantScriptStrings(t, scriptStrings(t, c.do("GET", "/admin/entities/"+fid(14).String(), "owner-token", nil, nil).Body.String(), editorDataHMT), editorScriptIDs...)

	g := newRig(t)
	pseudoDefault(t, g)
	if body := g.do("GET", "/admin/", "owner-token", nil, nil).Body.String(); strings.Contains(body, "data-hm-editor-t") {
		t.Errorf("dashboard has the editor owner:\n%s", firstLines(body, 12))
	}
}
