package admin

import (
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// pseudoDefault gives a rig the pseudo pack as the site's admin default.
func pseudoDefault(t *testing.T, g *rig) {
	t.Helper()
	g.a.deps.AdminLanguages = shippedLanguages(t)
	g.a.deps.Site.(*fakeSite).cfg.AdminLanguage = i18ntest.PseudoTag
}

func wantAll(t *testing.T, body string, english ...string) {
	t.Helper()
	for _, en := range english {
		if !strings.Contains(body, i18ntest.Pseudo(en)) {
			t.Errorf("missing pseudo %q in:\n%s", en, firstLines(body, 12))
		}
	}
}

// wantOwn is wantAll for words that must come from the page under test: a
// word whose pseudo text is already on control (toasts JSON, shell, dialogs)
// proves nothing and fails the test, so it must be anchored with wantAt.
func wantOwn(t *testing.T, body, control string, english ...string) {
	t.Helper()
	for _, en := range english {
		p := i18ntest.Pseudo(en)
		if strings.Contains(control, p) {
			t.Errorf("pseudo %q is on the control page too: anchor it to its markup", en)
			continue
		}
		if !strings.Contains(body, p) {
			t.Errorf("missing pseudo %q in:\n%s", en, firstLines(body, 12))
		}
	}
}

// wantAt asserts before+Pseudo(en)+after, markup-anchored pseudo text.
func wantAt(t *testing.T, body, before, en, after string) {
	t.Helper()
	if !strings.Contains(body, before+i18ntest.Pseudo(en)+after) {
		t.Errorf("missing %q before and %q after pseudo %q", before, after, en)
	}
}

func TestSignInFollowsSiteDefault(t *testing.T) {
	t.Parallel()

	g := newAuthRig(t, true)
	pseudoDefault(t, g.rig)
	body := g.do("GET", "/admin/login", "", nil, nil).Body.String()
	if !strings.Contains(body, `<html lang="en-XA"`) || !strings.Contains(body, "<title>"+i18ntest.Pseudo("Sign in")+" · Hatamoto</title>") ||
		!strings.Contains(body, "<h1>"+i18ntest.Pseudo("Sign in")+"</h1>") {
		t.Errorf("sign-in page is not in the default language:\n%s", firstLines(body, 12))
	}
	wantAll(t, body, "Email", "Password", "Forgot your password?")
	wantAll(t, g.do("GET", "/admin/login?expired=1", "", nil, nil).Body.String(), "Your session expired. Sign in again.")
}

// A refusal reads the same for a known and an unknown address, in any language.
func TestSignInRefusalUniformInPack(t *testing.T) {
	t.Parallel()

	strip := regexp.MustCompile(`(value|content|nonce)="[^"]*"`)
	var bodies []string
	for _, email := range []string{"olga@example.com", "nobody@example.com"} {
		g := newAuthRig(t, true)
		pseudoDefault(t, g.rig)
		rec := g.do("POST", "/admin/login", "", loginAuditForm(email, loginAuditSecret), nil)
		if rec.Code != 422 {
			t.Fatalf("%s: %d", email, rec.Code)
		}
		wantAll(t, rec.Body.String(), "Invalid email or password.")
		bodies = append(bodies, strip.ReplaceAllString(rec.Body.String(), `$1=""`))
	}
	if bodies[0] != bodies[1] {
		t.Error("known and unknown address answer differently")
	}
}

func TestTwoStepFollowsSiteDefault(t *testing.T) {
	t.Parallel()

	g := newTwoStepRig(t)
	pseudoDefault(t, g.rig)
	p := g.password(t)
	body := g.withPending("GET", "/admin/login/2fa", p, nil).Body.String()
	wantAll(t, body, "Two-step sign-in", "Use a recovery code")
	rec := g.second(p, "000000", nil)
	wantAll(t, rec.Body.String(), "That code did not work. Check it and try again.")
}

func TestSignInEnglishWithoutPack(t *testing.T) {
	t.Parallel()

	body := newAuthRig(t, true).do("GET", "/admin/login", "", nil, nil).Body.String()
	if !strings.Contains(body, "<h1>Sign in</h1>") || !strings.Contains(body, "Forgot your password?") {
		t.Error("English sign-in changed")
	}
}
