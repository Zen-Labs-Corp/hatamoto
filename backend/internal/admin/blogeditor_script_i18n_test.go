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
