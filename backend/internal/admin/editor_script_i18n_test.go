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
	"admin.js.ed_bold", "admin.js.ed_italic", "admin.js.ed_strike", "admin.js.ed_inline_code", "admin.js.ed_heading_n", "admin.js.ed_bullets", "admin.js.ed_lbl_list", "admin.js.ed_numbers", "admin.js.ed_lbl_numbered", "admin.js.ed_quote", "admin.js.ed_code_block", "admin.js.ed_lbl_code", "admin.js.ed_link", "admin.js.ed_insert_image", "admin.js.ed_lbl_image", "admin.js.ed_insert_table", "admin.js.ed_lbl_table", "admin.js.ed_rule", "admin.js.ed_lbl_rule", "admin.js.ed_undo", "admin.js.ed_redo", "admin.js.ed_rich_text", "admin.js.ed_formatting", "admin.js.ed_underline", "admin.js.ed_code_mark", "admin.js.ed_selection_formatting",
	"admin.js.ed_apply", "admin.common.cancel", "admin.js.ed_remove", "admin.js.close", "admin.js.ed_link_address", "admin.js.ed_add_link", "admin.js.ed_link_placeholder", "admin.js.ed_update_link", "admin.js.ed_caption", "admin.js.ed_caption_hint", "admin.js.ed_title", "admin.js.ed_title_hint", "admin.js.ed_alt_text", "admin.js.save", "admin.js.ed_describe_image", "admin.js.ed_alt_hint", "admin.js.ed_fig_edit_alt", "admin.js.ed_fig_add_alt", "admin.js.ed_fig_edit_caption", "admin.js.ed_fig_add_caption", "admin.js.ed_fig_edit_title", "admin.js.ed_fig_add_title", "admin.js.ed_choose_image", "admin.js.ed_visual_editor", "admin.js.ed_tab_code", "admin.js.ed_tab_visual", "admin.js.ed_tab_preview", "admin.js.ed_tab_fields", "admin.js.ed_html_how", "admin.js.ed_html_preview", "admin.js.ed_placeholder", "admin.js.ed_content",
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

	g := newRig(t)
	pseudoDefault(t, g)
	if body := g.do("GET", "/admin/", "owner-token", nil, nil).Body.String(); strings.Contains(body, "data-hm-editor-t") {
		t.Errorf("dashboard has the editor owner:\n%s", firstLines(body, 12))
	}
}
