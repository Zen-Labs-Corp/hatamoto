package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestBlogEditorFollowUpsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	r := newBlogRig(t)
	pseudoDefault(t, r.rig)
	f := r.form(t)
	f.Set("_op", "publish")
	rec := r.post(r.path(), f)
	if rec.Code != 303 || r.stored().Status != entity.StatusPublished {
		t.Fatalf("publish: %d %s", rec.Code, r.stored().Status)
	}
	if got := flashText(t, rec); got != P("Saved and published.") {
		t.Errorf("publish flash = %q", got)
	}

	f = r.form(t)
	f.Set("content", "<p>Edited</p>")
	f.Set("_op", "save")
	rec = r.post(r.path(), f)
	if rec.Code != 303 {
		t.Fatalf("update: %d", rec.Code)
	}
	if got := flashText(t, rec); got != P("Updated.") {
		t.Errorf("update flash = %q", got)
	}

	body := r.get(t, "owner-token", r.path(), "")
	if want := `data-hm-confirm-label="` + escaped("Delete entity") + `"`; !strings.Contains(body, want) {
		t.Errorf("missing %q", want)
	}
	wantAt(t, body, `data-hm-danger>`, "Delete", `</a>`)
}
