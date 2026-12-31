package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestDefaultNavEnglishMatchesCatalog(t *testing.T) {
	for _, it := range defaultNav("/admin").all() {
		if it.LabelID != "" && adminEnglish().T(it.LabelID) != it.Label {
			t.Errorf("%s: label %q != catalog", it.ID, it.Label)
		}
		if it.GroupID != "" && adminEnglish().T(it.GroupID) != it.Group {
			t.Errorf("%s: group %q != catalog", it.ID, it.Group)
		}
	}
}

func TestLocalizeNav(t *testing.T) {
	pseudo := shippedLanguages(t).AdminLocalizer(t.Context(), i18ntest.PseudoTag, "")
	// A plugin item carries no ids and keeps its text.
	es := []NavEntry{
		{Label: "Content", Group: "Site", labelID: msgNavContent, groupID: msgNavSite},
		{Label: "Plugged", Group: "Site"},
	}
	localizeNav(es, pseudo)
	if es[0].Label != i18ntest.Pseudo("Content") || es[0].Group != i18ntest.Pseudo("Site") {
		t.Errorf("core entry = %+v", es[0])
	}
	if es[1].Label != "Plugged" || es[1].Group != "Site" {
		t.Errorf("plugin entry changed: %+v", es[1])
	}
}

func TestSidebarLocalized(t *testing.T) {
	body := pseudoRig(t).do("GET", "/admin/settings/general", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "<span>"+i18ntest.Pseudo("Content")+"</span>") {
		t.Error("sidebar Content label is not the pack text")
	}
}

func TestGroupNavSurvivesLocalization(t *testing.T) {
	pseudo := shippedLanguages(t).AdminLocalizer(t.Context(), i18ntest.PseudoTag, "")
	mk := func() []NavEntry {
		return []NavEntry{
			{Label: "Content", Group: "Site", labelID: msgNavContent, groupID: msgNavSite},
			{Label: "Media", Group: "Site", labelID: msgNavMedia, groupID: msgNavSite},
			{Label: "Theme", Group: "Customize", labelID: msgNavTheme, groupID: msgNavCustomize},
		}
	}
	en := mk()
	loc := mk()
	localizeNav(loc, pseudo)
	if len(GroupNav(loc)) != len(GroupNav(en)) {
		t.Errorf("groups: %d vs %d", len(GroupNav(loc)), len(GroupNav(en)))
	}
}
