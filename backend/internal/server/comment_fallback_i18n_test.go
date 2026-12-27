package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/comment/identity"
	"hatamoto.dev/core/internal/render"
)

func TestCommentFallbackPageEnglish(t *testing.T) {
	t.Parallel()
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/-/comments/confirm/tok", nil)
	cases := map[string]struct {
		write func(http.ResponseWriter, identity.PageData)
		data  identity.PageData
	}{
		"confirm": {func(w http.ResponseWriter, d identity.PageData) {
			s.writeCommentConfirm(w, req, http.StatusNotFound, &render.CommentConfirmView{Invalid: true}, d)
		}, identity.PageData{State: identity.PageInvalid}},
		"sign-in": {func(w http.ResponseWriter, d identity.PageData) {
			s.writeCommentSignIn(w, req, http.StatusOK, &render.CommentSignInView{}, d)
		}, identity.PageData{State: identity.PageSignInForm, Action: "/-/comments/signin"}},
	}
	for name, c := range cases {
		rec := httptest.NewRecorder()
		c.write(rec, c.data)
		var want strings.Builder
		if err := identity.RenderPage(&want, c.data); err != nil {
			t.Fatal(err)
		}
		if got := rec.Body.String(); got != want.String() || !strings.Contains(got, `<html lang="en">`) {
			t.Errorf("%s: body differs from the English page:\n%s", name, got)
		}
	}
}
