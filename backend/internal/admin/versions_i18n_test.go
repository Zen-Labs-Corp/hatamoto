package admin

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestOpIDCoversEveryOp(t *testing.T) {
	t.Parallel()

	for op, want := range map[string]string{
		builder.DiffAdded: "Added", builder.DiffRemoved: "Removed", builder.DiffMoved: "Moved",
		builder.DiffChanged: "Changed", "": "Changed", "unknown": "Changed",
	} {
		id := opID(op)
		if got := adminEnglish.T(id); got == id || got != want {
			t.Errorf("opID(%q) = %q reads %q, want %q", op, id, got, want)
		}
	}
}

// badgeDot opens the text of every hm/badge.
const badgeDot = `<span class="hm-badge__dot" aria-hidden="true"></span>`

func TestOpBadgesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	r := newVersionsRig(t)
	pseudoDefault(t, r.rig)
	body := r.compare(t, "2", "0")
	removed := i18n.Format(i18ntest.Pseudo("Removed ({n} nodes)"), i18n.N(3))
	if !strings.Contains(body, `hm-badge--danger">`+badgeDot+removed+"</span>") {
		t.Errorf("missing the removed subtree badge %q", removed)
	}
	for op, en := range map[string]string{"success": "Added", "info": "Moved", "warning": "Changed"} {
		wantAt(t, body, `hm-badge--`+op+`">`+badgeDot, en, "</span>")
	}
}

func TestOpBadgesOnTheFieldTable(t *testing.T) {
	t.Parallel()

	c, _ := pseudoEditorRig(t, nil)
	id := fid(11).String()
	c.post("/admin/entities/"+id, url.Values{"name": {"Alpha service"}, "slug": {"alpha"}, "status": {"published"}, "attr.summary": {"Second"}, "attr.featured": {"true"}, "_present.attr.featured": {"true"}})
	body := c.do("GET", "/admin/entities/"+id+"/versions/compare?from=1&to=0", "owner-token", nil, nil).Body.String()
	wantAt(t, body, `hm-badge--warning">`+badgeDot, "Changed", "</span>")
}

func TestBranchChangeBadgesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	view := &View{loc: pseudoL(t)}
	out, err := newPartialAdmin(t).RenderPartial("hm/branchchange", map[string]any{
		"V": view,
		"C": &branchItemView{Label: "Home", Mark: &ui.Badge{Label: "Edited"}, Open: true, Diff: &branchDiff{Rows: []diffRow{{Path: "title", Kind: "added"}, {Path: "body", Kind: "removed"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, en := range []string{"Added", "Removed"} {
		if !strings.Contains(s, badgeDot+i18ntest.Pseudo(en)+"</span>") {
			t.Errorf("missing pseudo %q badge in %s", en, s)
		}
	}
}
