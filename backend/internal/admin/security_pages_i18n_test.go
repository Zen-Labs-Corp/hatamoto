package admin

import (
	"html/template"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestSecurityOverviewFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g := pseudoSecurityRig(t)
	g.tf.totpOn, g.tf.left = true, 7
	body := g.do("GET", "/admin/profile/security", "owner-token", nil, nil).Body.String()
	wantAll(t, body, "Authenticator app", "Get new codes", "Recovery codes", "Add a passkey")
	if want := i18n.Format(i18ntest.Pseudo("{left} of {total} left."), i18n.A("left", "7"), i18n.A("total", "10")); !strings.Contains(body, want) {
		t.Errorf("recovery count missing %q", want)
	}
}

func TestSecurityEnrolmentPageFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g := pseudoSecurityRig(t)
	g.grant()
	g.do("POST", "/admin/profile/security/totp/begin", "owner-token", url.Values{}, nil)
	body := g.do("GET", "/admin/profile/security/totp", "owner-token", nil, nil).Body.String()
	if want := template.HTMLEscapeString(i18ntest.Pseudo("Can't scan? Type this key into the app:")); !strings.Contains(body, want) {
		t.Errorf("enrolment prose missing %q", want)
	}
	wantAll(t, body, "Confirm the code", "Turn on")
}

func TestSecurityEnrolmentPageEnglishKeepsApostrophe(t *testing.T) {
	t.Parallel()

	g := newTwoFactorSecRig(t)
	g.grant()
	g.do("POST", "/admin/profile/security/totp/begin", "owner-token", url.Values{}, nil)
	body := g.do("GET", "/admin/profile/security/totp", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "Can't scan? Type this key") {
		t.Error("English apostrophe was escaped")
	}
}

func TestSecurityCodesAndPasskeyPagesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	g := pseudoSecurityRig(t)
	g.grant()
	codes := g.do("GET", "/admin/profile/security/codes?id=unknown", "owner-token", nil, nil).Body.String()
	wantAll(t, codes, "These codes were shown once and can no longer be displayed. Get new codes from the Security page.", "Back to two-step sign-in")
	add := g.do("GET", "/admin/profile/security/passkeys/add", "owner-token", nil, nil).Body.String()
	wantAll(t, add, "Name this passkey", "Add passkey")
}
