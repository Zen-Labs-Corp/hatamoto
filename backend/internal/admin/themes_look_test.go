package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
)

func TestThemesPageOffersTheMatchedLook(t *testing.T) {
	g, _, f, u := lookRig(t)
	body := g.do("GET", "/admin/theme/themes", "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Apply matched look", `href="` + u["look"] + `"`, "matched from Astra"} {
		if !strings.Contains(body, want) {
			t.Errorf("themes page lacks %q", want)
		}
	}
	if issues := a11y.Check(normalizePage(body), a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}
	if body := g.do("GET", "/admin/theme/themes", "editor-token", nil, nil); strings.Contains(body.Body.String(), "Apply matched look") {
		t.Error("an editor never sees the callout")
	}

	// No profile, or no finished run with one: no callout.
	f.runs[fixedID(4)].Result.Design = nil
	if body := g.do("GET", "/admin/theme/themes", "owner-token", nil, nil).Body.String(); strings.Contains(body, "Apply matched look") {
		t.Error("the callout needs a profile")
	}

	// Without an import service the page is as before.
	none := newRig(t)
	none.a.deps.Growth.Packages = &fakePackages{}
	if body := none.do("GET", "/admin/theme/themes", "owner-token", nil, nil).Body.String(); strings.Contains(body, "Apply matched look") {
		t.Error("no import service, no callout")
	}
}
