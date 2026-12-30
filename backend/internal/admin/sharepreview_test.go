package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
)

func TestSharePreviewControl(t *testing.T) {
	t.Parallel()

	g, _ := sitesRig(t, &fakeSites{})
	body := g.do("GET", "/admin/profile", "editor-token", nil, nil).Body.String()
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	for _, want := range []string{
		"Share a preview site", `popovertarget="hm-sharepreview"`, `method="post" action="/admin/preview-sites"`, `name="_csrf"`,
		`name="name"`, `name="lifetime"`, `name="password"`, `name="include_drafts"`, "See all preview sites", "Create link",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("editor page lacks %q", want)
		}
	}
	if strings.Contains(body, "hm-viewondate") {
		t.Error("editor sees the view-on-date control")
	}
	compareGolden(t, "pages/shell-share-preview.html", normalizePage(body))

	// Both controls share one wrapper.
	both := newRig(t, func(d *Deps) { d.AsOfLink = fakeAsOfLink; d.PreviewSites = &fakeSites{} })
	page := both.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	if strings.Count(page, `class="hm-topbar__actions"`) != 1 || !strings.Contains(page, "hm-viewondate") || !strings.Contains(page, "hm-sharepreview") {
		t.Error("owner should see both controls in one wrapper")
	}

	// No store: no control, even for an owner. No wrapper either.
	if p := newRig(t).do("GET", "/admin/profile", "owner-token", nil, nil).Body.String(); strings.Contains(p, "hm-sharepreview") || strings.Contains(p, "hm-topbar__actions") {
		t.Error("control shown without a store")
	}
}
