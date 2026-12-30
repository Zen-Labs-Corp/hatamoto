package admin

import (
	"errors"
	"html"
	"net/url"
	"strings"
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

func TestTranslationsPanelFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	// The builder drawer, on a published pt-BR copy of an English original.
	r := builderTranslationsRig(t, "en", "pt-BR")
	pseudoDefault(t, r.rig)
	r.ent.Locale = "pt-BR"
	r.ent.Status = entity.StatusPublished
	r.a.deps.Content.Groups.(*fakeGroups).setGroup(
		entity.Member{ID: fid(79), Group: fid(900), Locale: "en", Slug: "go", Name: "Go", Status: "published", Original: true, CreatedAt: t0, UpdatedAt: t0, ContentChangedAt: t0},
		entity.Member{ID: r.ent.ID, Group: fid(900), Locale: "pt-BR", Slug: "go-servers", Name: "Go servers", Status: "published", CreatedAt: t0, UpdatedAt: t0, ContentChangedAt: t0})
	rec := r.do("GET", r.path()[:strings.LastIndex(r.path(), "/")]+"/builder/translations", "owner-token", nil, htmxHdr)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	has(t, body,
		i18n.Format(P("You are editing the {tag} copy of the {original} original."), i18n.A("tag", "pt-BR"), i18n.A("original", "en")),
		i18n.Format(P("Search engines see: {list}"), i18n.A("list", "pt-BR, x-default")))
	wantAt(t, body, "<span>", "Compare copies", "</span>")
	wantAt(t, body, "<span>", "Link an existing page", "</span>")
	wantAt(t, body, ">", "Language", "<")

	// The blog editor aside, when the copies cannot be loaded.
	b, g := blogTranslationsRig(t, "en", "pt-BR")
	pseudoDefault(t, b.rig)
	g.err = errors.New("db down")
	body = b.get(t, "owner-token", b.path(), "")
	has(t, body, P("Translations unavailable"), P("The translations could not be loaded."))
	wantAt(t, body, `href="`+b.path()+`"><span>`, "Retry", "</span></a>")
}

func TestTranslationActionsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	c, _ := groupedRig(t)
	pseudoDefault(t, c.rig)

	rec := c.post(trBase+"/link", url.Values{})
	if rec.Code != 303 {
		t.Fatalf("link without a page: %d", rec.Code)
	}
	if f := saveFlashOf(t, rec); f.Kind != "error" || f.Message != P("Pick the page to link first.") {
		t.Errorf("link flash = %+v", f)
	}

	body := c.get(t, "owner-token", trBase+"/unlink?member="+fid(12).String(), "")
	has(t, body,
		i18n.Format(P("Unlink this copy of “{name}”?"), i18n.A("name", "Alpha service")),
		P("The page stays as it is, but it is no longer listed as a translation, and search engines stop seeing the link between them."))

	rec = c.post(trBase+"/unlink?member=nope", nil)
	if rec.Code != 404 {
		t.Fatalf("bad member: %d", rec.Code)
	}
	has(t, rec.Body.String(), P("Translation not found"), P("That translation does not exist or was deleted."), P("Back to translations"))

	rec = c.post(trBase+"/original", url.Values{"member": {fid(12).String()}})
	if rec.Code != 303 {
		t.Fatalf("original: %d", rec.Code)
	}
	if f := saveFlashOf(t, rec); f.Kind != "success" || f.Message != P("Changed the original.") {
		t.Errorf("original flash = %+v", f)
	}
}

// The Create copy form's refusals, flashes and error pages read the admin
// language. Copier warnings and entity layer text stay data (English).
func TestCopyErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	it := i18n.A("tag", "it")
	c, cp := copyRig(t)
	pseudoDefault(t, c.rig)
	form := func(name, slug, from string, extra ...string) url.Values {
		v := url.Values{"locale": {"it"}, "name": {name}, "slug": {slug}, "from": {from}}
		for i := 0; i+1 < len(extra); i += 2 {
			v.Set(extra[i], extra[i+1])
		}
		return v
	}

	rec := c.post(trBase+"/copy", form("", "alfa", "this"))
	if rec.Code != 422 {
		t.Fatalf("empty title = %d", rec.Code)
	}
	body := rec.Body.String()
	has(t, body, P("Enter a title."))
	wantAt(t, body, `<li><a href="#copy-it-name">`, "Title", ": ")
	rec = c.post(trBase+"/copy", form("A", "a", "bogus"))
	body = rec.Body.String()
	has(t, body, P("Pick what the copy starts from."))
	wantAt(t, body, `<li><a href="#copy-it-from">`, "Start from", ": ")
	rec = c.post(trBase+"/copy", form("A", "", "this"))
	body = rec.Body.String()
	has(t, body, P("Enter an address."))
	wantAt(t, body, `<li><a href="#copy-it-slug">`, "Address", ": ")

	cp.errFor[fid(11)] = entity.ErrSlugAlreadyExists
	rec = c.post(trBase+"/copy", form("Alfa", "alfa", "this"))
	has(t, rec.Body.String(), i18n.Format(P("That address is already used in {tag}. Pick another."), it))

	if f := saveFlashOf(t, c.post(trBase+"/copy", form("A", "a", "this", "locale", "zz"))); f.Kind != "error" || f.Message != P("Pick one of the site's languages.") {
		t.Errorf("unknown locale flash = %+v", f)
	}
	cp.errFor[fid(11)] = entity.ErrLocaleTaken
	if f := saveFlashOf(t, c.post(trBase+"/copy", form("A", "a", "this"))); f.Message != i18n.Format(P("This page already has a {tag} copy."), it) {
		t.Errorf("locale taken flash = %+v", f)
	}
	cp.errFor[fid(11)] = errors.New("boom")
	rec = c.post(trBase+"/copy", form("A", "a", "this"))
	if rec.Code != 500 {
		t.Fatalf("failure = %d", rec.Code)
	}
	has(t, rec.Body.String(), P("The copy could not be created."))
	delete(cp.errFor, fid(11))

	cp.warn = "Terms were not copied."
	rec = c.post(trBase+"/copy", form("Alfa", "alfa", "original", "publish", "true"))
	if f := saveFlashOf(t, rec); f.Kind != "success" || f.Message != i18n.Format(P("Created and published the {tag} copy."), it)+" Terms were not copied." {
		t.Errorf("published flash = %+v", f)
	}
	cp.publishFails = true
	rec = c.post(trBase+"/copy", form("Alfa", "alfa2", "this", "publish", "true"))
	if f := saveFlashOf(t, rec); !strings.HasPrefix(f.Message, i18n.Format(P("Created the {tag} copy."), it)) {
		t.Errorf("draft flash = %+v", f)
	}

	rec = c.do("GET", trBase+"/new?locale=zz", "owner-token", nil, nil)
	if rec.Code != 404 {
		t.Fatalf("unknown locale = %d", rec.Code)
	}
	has(t, rec.Body.String(), P("Locale not found"), P("That locale does not exist or was deleted."), P("Back to translations"))

	g, _ := groupedRig(t)
	pseudoDefault(t, g.rig)
	rec = g.do("GET", trBase+"/new?locale=it", "owner-token", nil, nil)
	if rec.Code != 404 {
		t.Fatalf("no copier = %d", rec.Code)
	}
	has(t, rec.Body.String(), P("Entity not found"))
}

// The /new page reads the admin language: the form title, the Start from
// options and the crumbs.
func TestCopyFlowFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	c, _ := copyRig(t)
	pseudoDefault(t, c.rig)
	page := c.get(t, "owner-token", trBase+"/new?locale=it", "")
	has(t, page,
		i18n.Format(P("Create a {tag} copy of “{name}”"), i18n.A("tag", "it"), i18n.A("name", "Alpha service")),
		i18n.Format(P("Copy of this page ({tag})"), i18n.A("tag", "")), // the rig entity has no locale
		P("Empty page"))
	wantAt(t, page, `<li><a href="`+trBase+`">`, "Translations", "</a></li>")
	wantAt(t, page, `<li aria-current="page">`, "Create copy", "</li>")
}

// With no pack the note keeps its raw apostrophe: html/template would print
// &#39; for a plain tr.
func TestCopyFormEnglishKeepsApostrophe(t *testing.T) {
	t.Parallel()
	c, _ := copyRig(t)
	for name, body := range map[string]string{
		"tab":  c.get(t, "owner-token", translationsTab, ""),
		"page": c.get(t, "owner-token", trBase+"/new?locale=it", ""),
	} {
		has(t, body, `<p class="hm-muted">Stays the same as the original: featured image, author, categories and tags (a tag's copy when there is one).</p>`)
		if strings.Contains(body, "tag&#39;s") {
			t.Errorf("%s: the apostrophe is escaped", name)
		}
	}
}

// The Create copy dialog (tab, builder drawer) and the /new page share one
// form: its words read the admin language everywhere.
func TestCopyFormFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	c, cp := copyRig(t)
	pseudoDefault(t, c.rig)
	cp.missing = []entity.MissingParent{{ID: fid(20), Name: "Company", Slug: "company"}}
	c.ents.ents[fid(11)].ParentID = ptr(fid(14))
	c.ents.schemas[0].Settings = []byte(`{"url_pattern":"/services/{path}"}`)
	control := c.get(t, "owner-token", "/admin/profile", "")
	words := []string{
		"Creates a linked copy in this language.",
		"The last part of the address. The same address as the original works: the language has its own address prefix.",
		"Copies the last saved version of the page you pick. Save first to include your latest edits.",
		"Also create drafts of the missing parents",
		"Stays the same as the original: featured image, author, categories and tags (a tag's copy when there is one).",
		"Publish now",
		"Off: the copy is a draft.",
	}
	list := i18n.Format(P("Without a copy yet: {list}. Unticked, the copy sits at the top level."), i18n.A("list", "Company"))
	for name, body := range map[string]string{
		"tab":  c.get(t, "owner-token", translationsTab, ""),
		"page": c.get(t, "owner-token", trBase+"/new?locale=it", ""),
	} {
		wantOwn(t, body, control, words[0], words[2], words[3], words[5], words[6])
		// Pack text is html escaped like the rest (the apostrophe of the note).
		has(t, body, html.EscapeString(P(words[1])), html.EscapeString(P(words[4])), list)
		wantAt(t, body, `<legend class="hm-field__label">`, "Start from", "</legend>")
		if t.Failed() {
			t.Logf("in the %s", name)
		}
	}
	tab := c.get(t, "owner-token", translationsTab, "")
	wantAt(t, tab, `<span>`, "Create copy", `</span></button>`)
	page := c.get(t, "owner-token", trBase+"/new?locale=it", "")
	wantAt(t, page, `<span>`, "Create copy", `</span></button>`)

	// The builder drawer hands the view to the same dialogs.
	r := builderTranslationsRig(t, "en", "pt-BR")
	pseudoDefault(t, r.rig)
	rec := r.do("GET", r.path()[:strings.LastIndex(r.path(), "/")]+"/builder/translations", "owner-token", nil, htmxHdr)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	has(t, rec.Body.String(), P("Creates a linked copy in this language."), P("Publish now"))
}
