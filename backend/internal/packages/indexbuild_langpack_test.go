package packages

import (
	"maps"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestPackCompleteness(t *testing.T) {
	adm, err := i18n.NewAdminCatalog(
		i18n.Entry{ID: "admin.t.save", Text: "Save"},
		i18n.Entry{ID: "admin.t.cancel", Text: "Cancel"},
	)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := i18n.NewAdminCatalog()
	if err != nil {
		t.Fatal(err)
	}
	half := i18ntest.PackFile(adm, i18n.ScopeAdmin, i18ntest.PseudoTag, i18ntest.Pseudo)
	half.Entries = half.Entries[:1]
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)

	tests := []struct {
		name string
		lp   *LanguagePack
		adm  *i18n.Catalog
		want map[string]int
	}{
		{"admin only", &LanguagePack{Admin: &half}, adm, map[string]int{"admin": 50}},
		{"public and admin", &LanguagePack{Public: &pub, Admin: &half}, adm, map[string]int{"public": 100, "admin": 50}},
		{"empty admin catalog", &LanguagePack{Public: &pub, Admin: &half}, empty, map[string]int{"public": 100}},
		{"neither", &LanguagePack{}, adm, nil},
	}
	for _, tc := range tests {
		got := packCompleteness(tc.lp, i18n.Public(), tc.adm)
		if !maps.Equal(got, tc.want) || (tc.want == nil && got != nil) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
