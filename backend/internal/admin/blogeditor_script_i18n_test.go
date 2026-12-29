package admin

import (
	"regexp"
	"strings"
	"testing"
)

// Blog editor script strings (#792): the form the editor owns lists every id blogeditor.js reads.

var blogEditorDataHMT = regexp.MustCompile(`data-hm-blog-editor[^>]*data-hm-t="([^"]*)"`)

var blogEditorScriptIDs = []string{
	"admin.js.unsaved", "admin.js.saving", "admin.js.be_saved_at", "admin.js.be_retrying", "admin.js.be_not_scheduled",
	"admin.js.be_offline_not_saved", "admin.js.be_session_ended", "admin.js.be_draft_failed",
	"admin.js.be_published_review", "admin.js.be_published_update", "admin.js.be_linked_draft", "admin.js.be_linked_review", "admin.js.be_linked_update", "admin.js.be_overwrite", "admin.js.be_reload_theirs", "admin.js.be_conflict", "admin.js.be_copy_refused", "admin.js.be_recover_stale", "admin.js.be_recover_stale_undated", "admin.js.be_recover_kept", "admin.js.be_recover_kept_undated", "admin.js.be_words", "admin.js.be_min_read", "admin.js.be_press_review", "admin.js.be_press_update",
	"admin.js.be_categories", "admin.js.be_add_categories", "admin.js.be_tags", "admin.js.be_add_tags", "admin.js.be_add_terms", "admin.js.be_term_suggestions", "admin.js.remove_name", "admin.js.be_removed", "admin.js.be_create", "admin.js.be_suggestions_n", "admin.js.be_added", "admin.js.be_toolbar_shown", "admin.js.be_toolbar_hidden", "admin.js.be_focus_on", "admin.js.be_focus_off",
	"admin.js.be_links_unavailable", "admin.js.be_offline", "admin.js.be_links_looking", "admin.js.be_links_none", "admin.js.be_links_ready", "admin.js.be_link_blocked", "admin.js.be_insert", "admin.js.be_insert_link", "admin.js.be_inserting", "admin.js.be_not_inserted", "admin.js.be_not_linkable", "admin.js.be_linked", "admin.js.be_links_title", "admin.js.be_refresh", "admin.js.close",
	"admin.js.be_has_cut", "admin.js.be_footnote_text", "admin.js.be_add_footnote", "admin.js.be_write_note", "admin.js.be_embed_address", "admin.js.be_embed", "admin.js.be_body", "admin.js.be_placeholder", "admin.js.be_uploading_images", "admin.js.be_upload_finished", "admin.js.be_callout", "admin.js.be_faq_block", "admin.js.be_faq", "admin.js.be_cut_title", "admin.js.be_cut", "admin.js.be_upload_image", "admin.js.be_upload", "admin.js.be_suggest_title", "admin.js.be_suggest", "admin.js.be_preview_loading", "admin.js.be_preview_title", "admin.js.be_preview_failed",
}

func TestBlogEditorScriptStrings(t *testing.T) {
	t.Parallel()

	r := newBlogRig(t)
	if body := r.do("GET", r.path(), "owner-token", nil, nil).Body.String(); !strings.Contains(body, "data-hm-blog-editor") || strings.Contains(body, "data-hm-t=") {
		t.Errorf("english blog editor:\n%s", firstLines(body, 12))
	}
	pseudoDefault(t, r.rig)
	wantScriptStrings(t, scriptStrings(t, r.do("GET", r.path(), "owner-token", nil, nil).Body.String(), blogEditorDataHMT), blogEditorScriptIDs...)
}
