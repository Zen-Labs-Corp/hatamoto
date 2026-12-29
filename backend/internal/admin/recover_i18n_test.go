package admin

import (
	"net/http/httptest"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestRecoveryScreensFollowSiteDefault(t *testing.T) {
	t.Parallel()

	g := newAuthRig(t, true)
	pseudoDefault(t, g.rig)
	wantAll(t, g.do("GET", "/admin/forgot", "", nil, nil).Body.String(), "Reset your password", "Send reset link", "Back to sign in")
	wantAll(t, g.do("GET", "/admin/reset?token=bad", "", nil, nil).Body.String(), "This link no longer works", "Ask for a new link")
}

// The flash after a reset is worded in the language of the user who just signed in.
func TestSignInAfterUsesTheUsersLanguage(t *testing.T) {
	t.Parallel()

	g := newAuthRig(t, true)
	pseudoDefault(t, g.rig)
	u := g.tokens.user
	u.Language = ptr(i18ntest.MirroredTag)

	w := httptest.NewRecorder()
	g.a.signInAfter(w, httptest.NewRequest("POST", "/admin/reset", nil), u, SignInReset, msgAuthResetSignedIn)

	r2 := httptest.NewRequest("GET", "/admin", nil)
	for _, c := range w.Result().Cookies() {
		r2.AddCookie(c)
	}
	f := g.a.takeFlash(httptest.NewRecorder(), r2)
	if f == nil || f.Message != i18ntest.Mirrored("Password updated. You are signed in.") {
		t.Fatalf("flash = %+v", f)
	}
}
