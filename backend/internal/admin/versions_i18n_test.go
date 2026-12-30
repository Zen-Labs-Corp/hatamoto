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

func TestVersionsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	two := 2
	c, control := pseudoEditorRig(t, func(c *contentRig) {
		c.a.deps.VersionRetention = &fakeVersionRetention{keep: 50, years: &two}
	})
	id := fid(11).String()
	for _, s := range []string{"Second summary", "Third summary"} {
		c.post("/admin/entities/"+id, url.Values{"name": {"Alpha service"}, "slug": {"alpha"}, "status": {"published"}, "attr.summary": {s}, "attr.featured": {"true"}, "_present.attr.featured": {"true"}})
	}
	body := c.do("GET", "/admin/entities/"+id+"/versions", "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "Versions, oldest first", "Compare versions", "Live content", "Compare with current", "Back to details", "Summary", "Change this in")
	for en, args := range map[string][]i18n.Arg{
		"Versions of {name}":   {i18n.A("name", "Alpha service")},
		"v{version} (current)": {i18n.A("version", "3")},
		"The content becomes version {version} again. The current content is kept as a new version, so nothing is lost.": {i18n.A("version", "1")},
		"Settings {sep} Publishing": {i18n.A("sep", ">")},
		"version {version}":         {i18n.A("version", "2")},
	} {
		if want := strings.ReplaceAll(i18n.Format(i18ntest.Pseudo(en), args...), ">", "&gt;"); !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if want := i18n.Format(i18ntest.Pseudo("Keeps the last {n} draft versions of each item."), i18n.N(50)); !strings.Contains(body, want) {
		t.Errorf("missing the rule %q", want)
	}
	// the crumb and the words other pages share are anchored to their markup
	wantAt(t, body, `<li><a href="/admin/entities">`, "Content", `</a></li><li><a href="/admin/entities/`+id+`">`)
	if want := `<option value="0">` + i18n.Format(i18ntest.Pseudo("v{version} (current)"), i18n.A("version", "3")) + "</option>"; !strings.Contains(body, want) {
		t.Errorf("missing the compare option %q", want)
	}
}

func TestVersionsRuleFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	l := pseudoL(t)
	one, many := 1, 2
	keep := func(n int) string {
		return i18n.Format(i18ntest.Pseudo("Keeps the last {n} draft versions of each item."), i18n.N(n))
	}
	for _, c := range []struct {
		keep  int
		years *int
		want  string
	}{
		{1, &one, keep(1) + " " + i18n.Format(i18ntest.Pseudo("Versions that were live are kept for {n} year."), i18n.N(1))},
		{50, &many, keep(50) + " " + i18n.Format(i18ntest.Pseudo("Versions that were live are kept for {n} years."), i18n.N(2))},
		{50, nil, keep(50) + " " + i18ntest.Pseudo("Versions that were live are kept forever.")},
	} {
		if got := versionsRule(l, c.keep, c.years); got != c.want {
			t.Errorf("versionsRule(%d, %v) = %q, want %q", c.keep, c.years, got, c.want)
		}
	}
}
