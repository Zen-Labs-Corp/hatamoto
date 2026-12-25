package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
)

func TestViewOnDateControl(t *testing.T) {
	t.Parallel()

	g := newRig(t, func(d *Deps) { d.AsOfLink = fakeAsOfLink })
	g.a.deps.Site.(*fakeSite).cfg.Timezone = "Europe/Paris"

	rec := g.do("GET", "/admin/profile", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("owner GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	for _, want := range []string{
		"View site on a date", `popovertarget="hm-viewondate"`, `aria-expanded="false"`, `action="/admin/history/view"`,
		`target="_blank"`, `name="date"`, `name="time"`, "Times are in Europe/Paris.", "Open in new tab",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("owner page lacks %q", want)
		}
	}
	compareGolden(t, "pages/shell-view-on-date.html", normalizePage(body))

	if body := g.do("GET", "/admin/profile", "editor-token", nil, nil).Body.String(); strings.Contains(body, "hm-viewondate") {
		t.Error("editor sees the control")
	}
	if body := newRig(t).do("GET", "/admin/profile", "owner-token", nil, nil).Body.String(); strings.Contains(body, "hm-viewondate") {
		t.Error("control shown without AsOfLink")
	}
}
