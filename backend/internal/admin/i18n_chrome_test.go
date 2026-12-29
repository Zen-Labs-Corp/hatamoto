package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestChromeFollowsAdminLanguage(t *testing.T) {
	body := pseudoRig(t).do("GET", "/admin/settings/general", "owner-token", nil, nil).Body.String()
	for _, en := range []string{"Skip to content", "Home", "Sign out", "Switch theme", "Are you sure?", "Stand close. Serve well."} {
		if !strings.Contains(body, i18ntest.Pseudo(en)) {
			t.Errorf("missing pseudo %q", en)
		}
	}
	if !strings.Contains(body, "General") {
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
