package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/i18n"
)

func TestCommentUnsubscribeDir(t *testing.T) {
	text := func(lang string) func(context.Context) i18n.Localizer {
		l := i18n.NewResolver(i18n.Public(), i18n.Overrides{lang: {"core.unsubscribe.ask_title": "[" + lang + "] Stop?"}}).For(lang)
		return func(context.Context) i18n.Localizer { return l }
	}
	tok := comment.UnsubscribeToken(unsubscribeTestKey, comment.UnsubscribeReplies, uuid.New())
	for _, tc := range []struct {
		name string
		text func(context.Context) i18n.Localizer
		want string
		dir  bool
	}{
		{"ar", text("ar"), `<html lang="ar" dir="rtl">`, true},
		{"nl", text("nl"), `<html lang="nl">`, false},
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
