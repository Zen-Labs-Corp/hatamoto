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
