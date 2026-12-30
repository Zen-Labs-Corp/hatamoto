package admin

import (
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestTranslationsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	c, _ := groupedRig(t)
	pseudoDefault(t, c.rig)
	control := c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	body := c.get(t, "owner-token", translationsTab, "")
	wantOwn(t, body, control, "Fields by language", "Search title", "Make original", "Search engines see", "Languages", "Address", "Out of date", "(hidden)", "no copy, hidden",
		"Pick a page of the same type in a language this page does not have yet.", "Link page", "Link an existing page")
	name := i18n.A("name", "Alpha service")
	has(t, body,
		i18n.Format(P("Translations of {name}"), name),
		i18n.Format(P("Copies of {name} by language"), name),
		i18n.Format(P("Fields of {name} by language"), name),
		i18n.Format(P("What search engines see for {name}"), name),
		i18n.Format(P("{date} (older than original)"), i18n.A("date", fmtDateTime(t0.UTC()))),
		i18n.Format(P("{language} copy"), i18n.A("language", "French")))
	wantAt(t, body, ">", "Original", "<")
	wantAt(t, body, ">", "Live", "<")
	wantAt(t, body, ">", "Draft", "<")
	wantAt(t, body, ">", "Unlink", "<")
	lacks(t, body, "Out of date", "no copy, hidden", "(older than original)", "Make original")
}

func TestTranslationsEmptyStatesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	one, _ := translationsRig(t)
	pseudoDefault(t, one.rig)
	body := one.get(t, "owner-token", translationsTab, "")
	has(t, body, P("This site has one language"), P("Add a second language to keep translated copies of this page side by side."), P("Add a locale"))

	shared, _ := translationsRig(t, "en", "fr")
	pseudoDefault(t, shared.rig)
	shared.ents.ents[fid(11)].Locale = entity.LocaleShared
	body = shared.get(t, "owner-token", translationsTab, "")
	has(t, body, P("Shared by every locale"), P("This page is not tied to one language, so it has no translated copies."))
}
