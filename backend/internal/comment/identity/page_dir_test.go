package identity

import (
	"html/template"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestRenderPageDir(t *testing.T) {
	t.Parallel()
	text := func(lang string) i18n.Localizer {
		return i18n.NewResolver(i18n.Public(), i18n.Overrides{lang: {"core.comment_page.confirm": "[" + lang + "] Confirm"}}).For(lang)
	}
	mirrored := func() i18n.Localizer {
		pf := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.MirroredTag, i18ntest.Mirrored)
		return i18n.NewPackResolver(i18n.Public(), nil, i18n.CompilePacks(i18n.Public(), nil, []*i18n.PackFile{&pf})).For(i18ntest.MirroredTag)
	}
	confirm, _ := i18n.Public().Lookup("core.comment_page.confirm")
	for _, tc := range []struct {
		name string
		text i18n.Localizer
		want string
		dir  bool
	}{
		{"ar", text("ar"), `<html lang="ar" dir="rtl">`, true},
		{"nl", text("nl"), `<html lang="nl">`, false},
		{"mirrored pack", mirrored(), `<html lang="en-Arab-XB" dir="rtl">`, true},
		{"zero", i18n.Localizer{}, `<html lang="en">`, false},
	} {
		out := render(t, PageData{SiteName: "S", EntityTitle: "T", Action: "/x", Text: tc.text})
		if !strings.Contains(out, tc.want) {
			t.Errorf("%s: want %q in %.120s", tc.name, tc.want, out)
		}
		if tc.name == "mirrored pack" {
			if want := template.HTMLEscapeString(i18ntest.Mirrored(confirm.Text)); !strings.Contains(out, want) {
				t.Errorf("%s: want pack text %q in %s", tc.name, want, out)
			}
		}
		if !tc.dir && strings.Contains(out, " dir=") {
			t.Errorf("%s: prints a dir attribute", tc.name)
		}
	}
}
