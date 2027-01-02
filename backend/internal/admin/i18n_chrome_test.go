package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestChromeFollowsAdminLanguage(t *testing.T) {
	g := pseudoRig(t)
	body := g.do("GET", "/admin/settings/general", "owner-token", nil, nil).Body.String()
	for _, en := range []string{"Skip to content", "Home", "Sign out", "Switch theme", "Are you sure?", "Stand close. Serve well."} {
		if !strings.Contains(body, i18ntest.Pseudo(en)) {
			t.Errorf("missing pseudo %q", en)
		}
	}
	if page := g.do("GET", "/admin/theme/additional-css", "owner-token", nil, nil).Body.String(); !strings.Contains(page, `id="additional-css-card-title">Additional CSS</h2>`) {
		t.Error("an unconverted page string should still read English")
	}
}

func TestChromeEnglishWithoutPack(t *testing.T) {
	body := newRig(t).do("GET", "/admin/settings/general", "owner-token", nil, nil).Body.String()
	for _, en := range []string{"Skip to content", ">Home</a>", "Sign out", "Switch theme", "Are you sure?", "Stand close. Serve well."} {
		if !strings.Contains(body, en) {
			t.Errorf("missing %q", en)
		}
	}
}

func TestBareLayoutFollowsSiteDefault(t *testing.T) {
	g := newRig(t, func(d *Deps) {
		d.AdminLanguages = shippedLanguages(t)
		d.Site.(*fakeSite).cfg.AdminLanguage = i18ntest.PseudoTag
	})
	body := g.do("GET", "/admin/login", "", nil, nil).Body.String()
	if !strings.Contains(body, i18ntest.Pseudo("Skip to content")) {
		t.Error("bare layout skip link is not the pack text")
	}
}

// A core section page shows one section crumb in a pack: its title, translated
// like the nav label, and not the nav label as well.
func TestBreadcrumbSingleSectionCrumbInPack(t *testing.T) {
	g := newContentRigWith(t, func(d *Deps) { d.AdminLanguages = shippedLanguages(t) })
	g.owner.Language = ptr(i18ntest.PseudoTag)
	body := g.do("GET", "/admin/media", "owner-token", nil, nil).Body.String()
	i := strings.Index(body, `class="hm-topbar__crumbs"`)
	if i < 0 {
		t.Fatal("no breadcrumb")
	}
	crumbs := body[i : i+strings.Index(body[i:], "</nav>")]
	if n := strings.Count(crumbs, i18ntest.Pseudo("Media")); n != 1 || !strings.Contains(crumbs, `<li aria-current="page">`+i18ntest.Pseudo("Media")+`</li>`) {
		t.Errorf("want the title as the only Media crumb (%d):\n%s", n, crumbs)
	}
}
