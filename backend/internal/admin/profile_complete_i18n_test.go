package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestCompleteProfilePageFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g, _ := newProfileRig(t)
	g.a.deps.AdminLanguages = shippedLanguages(t)
	g.editor.Language = ptr(i18ntest.PseudoTag)
	body := g.do("GET", "/admin/profile/complete", "editor-token", nil, nil).Body.String()
	wantAll(t, body, "Complete your profile", "This is how you appear as an author on the site.", "Save and continue")
	// The shared profile fields stay English until step 8.
	if !strings.Contains(body, "Photo") {
		t.Error("profile fields lost their English label")
	}
}
