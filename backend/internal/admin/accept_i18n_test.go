package admin

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/user"
)

// pseudoShort is the pseudo form of the too-short sentence once {n} is filled
// (pseudo padding is computed before the argument).
func pseudoShort(t *testing.T, body string) {
	t.Helper()
	want := i18n.Format(i18ntest.Pseudo("Password must be at least {n} characters."), i18n.A("n", "12"))
	if !strings.Contains(body, want) {
		t.Errorf("missing %q", want)
	}
}

func TestAcceptFollowsSiteDefault(t *testing.T) {
	t.Parallel()

	g := newAuthRig(t, true)
	pseudoDefault(t, g.rig)
	g.tokens.invites["inv-1"] = &auth.Invite{Email: "new@example.com", Role: user.RoleEditor}
	wantAll(t, g.do("GET", "/admin/accept?token=bad", "", nil, nil).Body.String(), "This invitation no longer works", "Invitations work once and expire after seven days. Ask an owner to send a new one.", "Go to sign in")
	wantAll(t, g.do("GET", "/admin/accept?token=inv-1", "", nil, nil).Body.String(),
		"Accept your invitation", "You are joining as", "with", "Choose a password", "Repeat the password", "Create account", "At least 12 characters.")

	post := func(pw, confirm string) string {
		rec := g.do("POST", "/admin/accept", "", url.Values{"token": {"inv-1"}, "name": {"Nia"}, "password": {pw}, "confirm": {confirm}}, nil)
		if rec.Code != 422 {
			t.Fatalf("%q: %d", pw, rec.Code)
		}
		return rec.Body.String()
	}
	pseudoShort(t, post("short", "short"))
	wantAll(t, post("a-long-enough-pw-1", "other-long-enough-pw"), "The passwords do not match.")
}

func TestResetShortPasswordFollowsSiteDefault(t *testing.T) {
	t.Parallel()

	g := newAuthRig(t, true)
	pseudoDefault(t, g.rig)
	rec := g.do("POST", "/admin/reset", "", url.Values{"token": {"t"}, "password": {"short"}, "confirm": {"short"}}, nil)
	if rec.Code != 422 {
		t.Fatalf("status %d", rec.Code)
	}
	pseudoShort(t, rec.Body.String())
}

// The catalog sentence is the sentence the auth package words.
func TestPasswordShortMatchesAuth(t *testing.T) {
	t.Parallel()

	if got, want := adminEnglish().T(msgAuthPasswordShort, i18n.A("n", "12")), sentence(auth.ErrPasswordShort.Error()); got != want {
		t.Fatalf("%q != %q", got, want)
	}
}

// A user the store no longer knows still signs in; the flash uses the site default.
func TestSignInAfterWithUnknownUserStillSignsIn(t *testing.T) {
	t.Parallel()

	g := newAuthRig(t, true)
	pseudoDefault(t, g.rig)
	w := httptest.NewRecorder()
	g.a.signInAfter(w, httptest.NewRequest("POST", "/admin/reset", nil), g.tokens.user, SignInReset, msgAuthResetSignedIn)
	if w.Code != 302 && w.Code != 303 {
		t.Fatalf("status %d", w.Code)
	}
	if cookieNamed(w, auth.SessionCookieName) == nil {
		t.Fatal("no session cookie")
	}
	r2 := httptest.NewRequest("GET", "/admin", nil)
	for _, c := range w.Result().Cookies() {
		r2.AddCookie(c)
	}
	f := g.a.takeFlash(httptest.NewRecorder(), r2)
	if f == nil || f.Message != i18ntest.Pseudo("Password updated. You are signed in.") {
		t.Fatalf("flash = %+v", f)
	}
}
