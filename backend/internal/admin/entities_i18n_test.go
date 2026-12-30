package admin

import (
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/siteconfig"
)

// pseudoEditorRig is a content rig whose admin language is the pseudo pack,
// with the pseudo text of /admin/profile as the control page.
func pseudoEditorRig(t *testing.T, prep func(*contentRig)) (*contentRig, string) {
	t.Helper()
	c := newContentRig(t)
	if prep != nil {
		prep(c)
	}
	pseudoDefault(t, c.rig)
	return c, c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
}

func TestEntityEditFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	c, control := pseudoEditorRig(t, nil)
	english := newContentRig(t).do("GET", "/admin/entities/"+fid(11).String(), "owner-token", nil, nil).Body.String()
	when := regexp.MustCompile(`Saved ([^<]+)<`).FindStringSubmatch(english)
	if when == nil {
		t.Fatal("the English page has no saved time")
	}
	for _, want := range []string{"Publishing and terms", "Unpublish at", ">Slug<"} {
		if !strings.Contains(english, want) {
			t.Errorf("English page misses %q", want)
		}
	}

	body := c.do("GET", "/admin/entities/"+fid(11).String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "Entity sections", "Fields", "Slug",
		"Used in the address. Leave it empty to make one from the name.", "Publishing and terms", "Publishing", "Status", "Publish at",
		"Author", "Or add a new author", "Type a name to create an author and use it for this entity.",
		"Terms", "Tags, categories and other taxonomies.", "New term", "Delete entity", "Unpublish at",
		"When it unpublishes, send visitors to", "A path such as /news, or a full https address. Leave blank: the page is gone.")
	for _, key := range []string{"Used when the status is Scheduled. Times are in {zone}.", "The page goes back to draft then. Times are in {zone}."} {
		if want := i18n.Format(i18ntest.Pseudo(key), i18n.A("zone", "UTC")); !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if want := i18n.Format(i18ntest.Pseudo("Saved {when}"), i18n.A("when", when[1])); !strings.Contains(body, want) {
		t.Errorf("missing the saved time %q", want)
	}
	// words shared with other pages are anchored to their markup
	wantAt(t, body, `aria-hidden="true">`, "Save", "</button>")
	wantAt(t, body, `for="name">`, "Name", ` <span class="hm-field__req">`)
	wantAt(t, body, `for="new_term_kind">`, "Kind", "</label>")
	wantAt(t, body, `<span>`, "Delete", `</span></a><span data-hm-ef-status>`)
	wantAt(t, body, `<a class="hm-btn hm-btn--secondary" href="/admin/entities"><span>`, "Cancel", "</span></a>")
	wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Save", "</span></button>")
}

// The parent picker, the person note, the shared-locale note and the empty
// terms card need their own fixtures.
func TestEntityEditSpecialCardsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	nested, control := pseudoEditorRig(t, func(c *contentRig) {
		c.service.Settings = []byte(`{"url_pattern":"/services/{path}"}`)
	})
	body := nested.do("GET", "/admin/entities/"+fid(11).String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "Parent", "Change", "Done", "Change parent", "Search for a parent", "Search entities by name",
		"Searching", "Where this page sits in the address.")

	person, control := pseudoEditorRig(t, nil)
	sch := person.ents.addSchema(40, "Person", "person", `{"type":"object"}`, `{"url_pattern":"/author/{slug}"}`, true)
	p := person.ents.addEntity(90, sch, "Grace Hopper", "grace", entity.StatusPublished, `{}`, t0)
	body = person.do("GET", "/admin/entities/"+p.ID.String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "This person is shown on your site when Public is switched on.")

	shared, control := pseudoEditorRig(t, nil)
	grp := newFakeGroups()
	shared.a.deps.Content.Groups = grp
	site := shared.a.deps.Site.(*fakeSite)
	for _, tag := range []string{"en", "fr"} {
		site.cfg.Locales = append(site.cfg.Locales, siteconfig.LocaleEntry{Tag: tag, Segment: tag})
	}
	shared.ents.ents[fid(11)].Locale = entity.LocaleShared
	body = shared.do("GET", "/admin/entities/"+fid(11).String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "Shared by every locale.")

	empty, control := pseudoEditorRig(t, func(c *contentRig) { c.terms.terms = nil })
	body = empty.do("GET", "/admin/entities/"+fid(11).String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "No terms yet", "Add one below.")
}

func TestEntityNewPagesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	c, control := pseudoEditorRig(t, nil)
	body := c.do("GET", "/admin/entities/new", "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "New entity", "Choose what kind of content to create.")

	body = c.do("GET", "/admin/entities/new?type=page", "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "A draft opens in the editor. Nothing is published.")
	if want := i18n.Format(i18ntest.Pseudo("Start a new {noun}"), i18n.A("noun", "page")); !strings.Contains(body, want) {
		t.Errorf("missing %q", want)
	}
	wantAt(t, body, `<a class="hm-btn hm-btn--secondary" href="/admin/entities"><span>`, "Cancel", "</span></a>")
}
