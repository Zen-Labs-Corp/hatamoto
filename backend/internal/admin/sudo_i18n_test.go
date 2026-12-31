package admin

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestSudoPageEnglishKeepsItsApostrophes(t *testing.T) {
	t.Parallel()

	body := newSudoRig(t).do("GET", "/admin/sudo", "owner-token", nil, nil).Body.String()
	for _, want := range []string{"<h1>Confirm it's you</h1>", "<p>You're about to change a security setting."} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestSudoPageFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g := newSudoRig(t, func(d *Deps) { d.AdminLanguages = shippedLanguages(t) })
	g.owner.Language = ptr(i18ntest.PseudoTag)
	body := g.do("GET", "/admin/sudo", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, template.HTMLEscapeString(i18ntest.Pseudo("Confirm it's you"))) || strings.Contains(body, "Confirm it's you") {
		t.Errorf("title not in the pack language, with the pack text escaped:\n%s", firstLines(body, 14))
	}
	wantAll(t, body, "Password", "Cancel", "Confirm")
}

// Every refusal reads the same in the pack language, whatever the reason.
func TestSudoRefusalUniformInPack(t *testing.T) {
	t.Parallel()

	strip := regexp.MustCompile(`(value|content|nonce)="[^"]*"`)
	newRigFor := func() *rig {
		g := newSudoRig(t, func(d *Deps) { d.AdminLanguages = shippedLanguages(t) })
		g.owner.Language = ptr(i18ntest.PseudoTag)
		// Every page shows the code field, so the bodies differ only by reason.
		g.a.SetSecondFactor(fakeFactor{has: true, code: "123456"})
		return g
	}
	form := func(pw, code string) url.Values { return url.Values{"password": {pw}, "code": {code}} }
	wrongPassword := newRigFor()
	wrongCode := newRigFor()
	locked := newRigFor()
	var bodies []string
	check := func(name string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", name, rec.Code)
		}
		wantAll(t, rec.Body.String(), "That did not work. Check your details and try again.")
		bodies = append(bodies, strip.ReplaceAllString(rec.Body.String(), `$1=""`))
	}
	rec := wrongPassword.do("POST", "/admin/sudo", "owner-token", form("nope", "000000"), nil)
	check("wrong password", rec)
	rec = wrongCode.do("POST", "/admin/sudo", "owner-token", form("correct-horse-battery", "000000"), nil)
	check("wrong code", rec)
	for range 4 {
		locked.do("POST", "/admin/sudo", "owner-token", form("nope", "000000"), nil)
	}
	rec = locked.do("POST", "/admin/sudo", "owner-token", form("correct-horse-battery", "123456"), nil)
	check("locked", rec)
	for i := 1; i < len(bodies); i++ {
		if bodies[i] != bodies[0] {
			t.Errorf("refusal %d differs from the wrong-password page", i)
		}
	}
}

func TestPasskeyRefusalFollowsSiteDefault(t *testing.T) {
	t.Parallel()

	g, _ := newPasskeyRig(t)
	pseudoDefault(t, g.rig)
	g.auth.verifiedErr = auth.ErrInvalidCredentials
	rec := g.passkeySignIn("", `{"id":"ok"}`)
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), i18ntest.Pseudo(adminEnglish().T(msgSudoFailed))) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
