package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/render"
)

func TestCommentUnsubscribeDir(t *testing.T) {
	text := func(lang string) func(context.Context) i18n.Localizer {
		l := i18n.NewResolver(i18n.Public(), i18n.Overrides{lang: {"core.unsubscribe.ask_title": "[" + lang + "] Stop?"}}).For(lang)
		return func(context.Context) i18n.Localizer { return l }
	}
	pack := func(cat *i18n.Catalog) func(context.Context) i18n.Localizer {
		fileCat := cat
		if fileCat == nil {
			fileCat = i18n.Public()
		}
		pf := i18ntest.PackFile(fileCat, i18n.ScopePublic, i18ntest.MirroredTag, i18ntest.Mirrored)
		l := i18n.NewPackResolver(i18n.Public(), nil, i18n.CompilePacks(i18n.Public(), cat, []*i18n.PackFile{&pf})).For(i18ntest.MirroredTag)
		return func(context.Context) i18n.Localizer { return l }
	}
	themeCat, err := i18n.ThemeCatalog(render.BuiltinStrings())
	if err != nil {
		t.Fatal(err)
	}
	tok := comment.UnsubscribeToken(unsubscribeTestKey, comment.UnsubscribeReplies, uuid.New())
	if themeOnly := pack(themeCat)(context.Background()); themeOnly.Localized() {
		t.Fatal("theme-only pack localizes core text")
	} else if exact, _ := themeOnly.ThemePack(); len(exact) == 0 {
		t.Fatal("localizer does not hold the theme-only pack")
	}
	for _, tc := range []struct {
		name string
		text func(context.Context) i18n.Localizer
		want string
		dir  bool
	}{
		{"ar", text("ar"), `<html lang="ar" dir="rtl">`, true},
		{"nl", text("nl"), `<html lang="nl">`, false},
		{"mirrored pack", pack(nil), `<html lang="en-Arab-XB" dir="rtl">`, true},
		// A pack with only theme text leaves the core-only standalone page in
		// English, so it stays lang="en" (Localizer.Localized).
		{"theme-only pack", pack(themeCat), `<html lang="en">`, false},
		{"nil hook", nil, `<html lang="en">`, false},
	} {
		body := unsubscribeServeText(&fakeUnsubscriber{}, "Site", tc.text, http.MethodGet, tok, "").Body.String()
		if !strings.Contains(body, tc.want) {
			t.Errorf("%s: want %q in %.120s", tc.name, tc.want, body)
		}
		if !tc.dir && strings.Contains(body, " dir=") {
			t.Errorf("%s: prints a dir attribute", tc.name)
		}
	}
}
