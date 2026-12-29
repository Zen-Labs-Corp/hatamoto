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
	"admin.js.bs_preview_failed", "admin.js.bs_preview_behind", "admin.js.bs_draft_saved", "admin.js.bs_offline_not_saved", "admin.js.bs_session_ended_tab", "admin.js.bs_refused", "admin.js.bs_not_saved", "admin.js.bs_status_saved", "admin.js.bs_saved", "admin.js.bs_conflict_short", "admin.js.bs_retrying", "admin.js.bs_save_failed", "admin.js.bs_conflict", "admin.js.bs_saving_stopped", "admin.js.bs_saved_at", "admin.js.bs_conflict_reply", "admin.js.bs_session_ended", "admin.js.bs_field_guard", "admin.js.bs_where_hint", "admin.js.bs_where", "admin.js.saving", "admin.js.unsaved",
}

var builderPluralIDs = []string{}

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
