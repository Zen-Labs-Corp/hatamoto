package identity

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func TestRenderPageDir(t *testing.T) {
	t.Parallel()
	text := func(lang string) i18n.Localizer {
		return i18n.NewResolver(i18n.Public(), i18n.Overrides{lang: {"core.comment_page.confirm": "[" + lang + "] Confirm"}}).For(lang)
	}
	for _, tc := range []struct {
		name string
		text i18n.Localizer
		want string
		dir  bool
	}{
		{"ar", text("ar"), `<html lang="ar" dir="rtl">`, true},
		{"nl", text("nl"), `<html lang="nl">`, false},
		{"zero", i18n.Localizer{}, `<html lang="en">`, false},
	} {
		out := render(t, PageData{SiteName: "S", EntityTitle: "T", Action: "/x", Text: tc.text})
		if !strings.Contains(out, tc.want) {
			t.Errorf("%s: want %q in %.120s", tc.name, tc.want, out)
		}
		if !tc.dir && strings.Contains(out, " dir=") {
			t.Errorf("%s: prints a dir attribute", tc.name)
		}
	}
}
