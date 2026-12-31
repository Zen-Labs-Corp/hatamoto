package admin

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/twofactor"
)

func pseudoSecurityRig(t *testing.T) *twoFactorSecRig {
	t.Helper()
	g := newTwoFactorSecRig(t)
	g.a.deps.AdminLanguages = shippedLanguages(t)
	g.owner.Language = ptr(i18ntest.PseudoTag)
	return g
}

// flashAfter reads the flash a response set.
func flashAfter(g *twoFactorSecRig, rec *httptest.ResponseRecorder) *Flash {
	r := httptest.NewRequest("GET", "/admin", nil)
	for _, c := range rec.Result().Cookies() {
		r.AddCookie(c)
	}
	return g.a.takeFlash(httptest.NewRecorder(), r)
}

func TestSecurityPageFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g := pseudoSecurityRig(t)
	g.tf.keys = []twofactor.Passkey{}
	body := g.do("GET", "/admin/profile/security", "owner-token", nil, nil).Body.String()
	wantAll(t, body, "Two-step sign-in", "No passkeys", "Add one to sign in without a password.")
	if want := "<title>" + i18ntest.Pseudo("Two-step sign-in") + " · Hatamoto</title>"; !strings.Contains(body, want) {
		t.Errorf("title missing %q", want)
	}
}

func TestSecurityRefusedRemovalFlashFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g := pseudoSecurityRig(t)
	g.setPolicy(siteconfig.TwoFactorEveryone)
	g.tf.totpOn = true
	g.grant()
	rec := g.do("POST", "/admin/profile/security/totp/remove", "owner-token", url.Values{}, nil)
	f := flashAfter(g, rec)
	want := i18ntest.Pseudo("Your site requires two-step sign-in. Add another method before removing this one.")
	if f == nil || f.Message != want {
		t.Fatalf("flash = %+v, want %q", f, want)
	}
}

func TestTwoFactorGateFlashFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g := pseudoSecurityRig(t)
	g.setPolicy(siteconfig.TwoFactorEveryone)
	rec := g.do("GET", "/admin/", "owner-token", nil, nil)
	if rec.Code != 303 {
		t.Fatalf("status %d", rec.Code)
	}
	f := flashAfter(g, rec)
	if want := i18ntest.Pseudo("Set up two-step sign-in to continue."); f == nil || f.Message != want {
		t.Fatalf("flash = %+v, want %q", f, want)
	}
}

// The added-passkey flash prints the name as %q did.
func TestPasskeyAddedTextKeepsQuoting(t *testing.T) {
	t.Parallel()

	got := adminEnglish().T(msgSecPasskeyAdded, i18n.A("name", strconv.Quote("My key")))
	if want := fmt.Sprintf("Passkey %q added.", "My key"); got != want {
		t.Fatalf("%q != %q", got, want)
	}
}
