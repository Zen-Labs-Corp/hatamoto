package admin

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"github.com/google/uuid"
	"hatamoto.dev/core/internal/user"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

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

	// the Go-built words
	wantOwn(t, body, control, "View on site", "Copy into a new draft", "No author", "Site organisation", "Automatic (first category)")
	wantAt(t, body, `<span class="hm-menu__text">`, "Duplicate", `<span class="hm-menu__hint">`)
	if want := i18n.Format(i18ntest.Pseudo("{type} · version {n}"), i18n.A("type", "Service"), i18n.N(1)); !strings.Contains(body, want) {
		t.Errorf("missing the subtitle %q", want)
	}
	for _, st := range []string{"Draft", "Published", "Scheduled", "Archived"} {
		if !regexp.MustCompile(`<option value="` + strings.ToLower(st) + `"[^>]*>` + regexp.QuoteMeta(i18ntest.Pseudo(st)) + `</option>`).MatchString(body) {
			t.Errorf("status option %q is not in the pack", st)
		}
	}
	wantAt(t, body, `aria-current="page">`, "Details", "</a>")
	wantAt(t, body, `/versions">`, "Versions", "</a>")
	wantAt(t, body, `<li><a href="/admin/entities">`, "Content", "</a></li>")
	if want := `data-hm-confirm="` + template.HTMLEscapeString(i18ntest.Pseudo("This entity and its version history will be deleted. This cannot be undone.")) + `"`; !strings.Contains(body, want) {
		t.Errorf("missing the Delete confirm %q", want)
	}

	// a draft offers the share link
	c.a.deps.Content.PreviewLinks = &fakeLinks{}
	draft := c.do("GET", "/admin/entities/"+fid(12).String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, draft, control, "Share preview", "Make a link to this draft")

	// a new entity
	fresh := c.do("GET", "/admin/entities/new?type=service", "owner-token", nil, nil).Body.String()
	if want := "<h1>" + i18n.Format(i18ntest.Pseudo("New {type}"), i18n.A("type", "service")) + "</h1>"; !strings.Contains(fresh, want) {
		t.Errorf("missing the new title %q", want)
	}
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
	if want := i18n.Format(i18ntest.Pseudo("Start a new {noun}"), i18n.A("noun", i18ntest.Pseudo("page"))); !strings.Contains(body, want) {
		t.Errorf("missing %q", want)
	}
	wantAt(t, body, `<li aria-current="page">`, "New", "</li>")
	wantAt(t, body, `<a class="hm-btn hm-btn--secondary" href="/admin/entities"><span>`, "Cancel", "</span></a>")

	rec := c.do("GET", "/admin/entities/"+fid(99).String(), "owner-token", nil, nil)
	if rec.Code != 404 {
		t.Fatalf("unknown entity = %d", rec.Code)
	}
	wantOwn(t, rec.Body.String(), control, "Entity not found", "That entity does not exist or was deleted.", "Back to entities")

	c.ents.schemas = nil
	body = c.do("GET", "/admin/entities/new", "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "No entity types yet", "An entity type describes the fields of a kind of content.", "Create an entity type")
}

func TestEntityTabsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	c, g := translationsRig(t, "en", "fr", "es")
	pseudoDefault(t, c.rig)
	g.setGroup(entity.Member{ID: fid(11), Group: fid(900), Locale: "en"}, entity.Member{ID: fid(12), Group: fid(900), Locale: "fr"})
	want := i18n.Format(i18ntest.Pseudo("Translations {have}/{total}"), i18n.A("have", "2"), i18n.A("total", "3"))
	for _, path := range []string{"", "/versions"} {
		body := c.do("GET", "/admin/entities/"+fid(11).String()+path, "owner-token", nil, nil).Body.String()
		if !strings.Contains(body, want) {
			t.Errorf("%q: missing the Translations tab %q", path, want)
		}
	}
	// a failed member lookup keeps the tab without its count
	g.err = errors.New("db down")
	body := c.do("GET", "/admin/entities/"+fid(11).String(), "owner-token", nil, nil).Body.String()
	wantAt(t, body, `/translations">`, "Translations", "</a>")
}

// updateClash refuses every update with a slug clash, the way the service
// does when a locale change meets another page's slug.
type updateClash struct{ EntityStore }

func (updateClash) UpdateEntity(context.Context, uuid.UUID, *uuid.UUID, *entity.UpdateEntityInput) (*entity.Entity, error) {
	return nil, entity.ErrSlugAlreadyExists
}

func TestEntityErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	c, control := pseudoEditorRig(t, nil)
	future := func(d time.Duration) string { return time.Now().UTC().Add(d).Format(scheduleLayout) }
	post := func(change url.Values) string {
		t.Helper()
		rec := c.post(alphaURL, alphaForm(change))
		if rec.Code != 422 {
			t.Fatalf("status = %d, want 422 for %v", rec.Code, change)
		}
		return rec.Body.String()
	}
	long := func(n int) string { return strings.Repeat("x", n) }
	escaped := func(en string) string { return template.HTMLEscapeString(i18ntest.Pseudo(en)) }
	has := func(body, en string) {
		t.Helper()
		if !strings.Contains(body, escaped(en)) {
			t.Errorf("missing the pseudo text of %q", en)
		}
		if strings.Contains(control, escaped(en)) {
			t.Errorf("%q is on the control page too", en)
		}
	}

	body := post(url.Values{"name": {""}})
	has(body, "Enter a name")
	wantAt(t, body, `<a href="#name">`, "Name", ": ")
	has(post(url.Values{"name": {long(256)}}), "Use at most 255 characters")
	has(post(url.Values{"status": {"bogus"}}), "Choose a status")

	body = post(url.Values{"status": {"scheduled"}, "schedule": {""}})
	has(body, "Pick the date and time to publish")
	wantAt(t, body, `<a href="#schedule">`, "Publish date", ": ")
	has(post(url.Values{"status": {"scheduled"}, "schedule": {"nope"}}), "Enter a valid date and time")
	has(post(url.Values{"status": {"scheduled"}, "schedule": {future(-48 * time.Hour)}}), "Pick a time in the future")

	body = post(url.Values{"seo_canonical": {"ftp://x"}})
	has(body, "Use a full address starting with https:// or a path starting with /")
	wantAt(t, body, `<a href="#seo_canonical">`, "Canonical URL", ": ")
	body = post(url.Values{"_seo_robots": {"1"}, "seo_max_snippet": {"-5"}})
	has(body, "Enter a whole number, 0 or more, or -1 for no limit")
	wantAt(t, body, `<a href="#seo_max_snippet">`, "Max snippet", ": ")
	body = post(url.Values{"_seo_robots": {"1"}, "seo_max_image_preview": {"huge"}})
	has(body, "Choose one of the listed sizes")
	wantAt(t, body, `<a href="#seo_max_image_preview">`, "Max image preview", ": ")
	body = post(url.Values{"seo_schema_type": {"Nope"}})
	has(body, "Choose one of the listed schema types")
	wantAt(t, body, `<a href="#seo_schema_type">`, "Schema type", ": ")
	body = post(url.Values{"seo_jsonld_webpage": {"x"}})
	has(body, "Choose one of the listed options")
	if !strings.Contains(body, `<a href="#seo_jsonld_webpage">WebPage: `) {
		t.Error("the WebPage summary label is a schema.org name and stays as is")
	}
	has(post(url.Values{"seo_title_exact": {"true"}, "seo_title": {""}}), `"Use this title exactly" needs an SEO title; it was not saved.`)
	has(post(url.Values{"_seo_crumb": {"1"}, "seo_breadcrumb_title": {long(121)}}), "Use at most 120 characters")
	has(post(url.Values{"_seo_crumb": {"1"}, "seo_primary_term": {"not-a-uuid"}}), "Choose one of this entry's terms")

	has(post(url.Values{"unpublish_at": {""}, "unpublish_redirect": {"/x"}}), "Pick the date and time to unpublish first")
	has(post(url.Values{"unpublish_at": {future(48 * time.Hour)}, "unpublish_redirect": {"javascript:x"}}), "Use a path starting with / or a full https address")
	has(post(url.Values{"status": {"scheduled"}, "schedule": {future(72 * time.Hour)}, "unpublish_at": {future(48 * time.Hour)}}), "Pick a time after the publish time")
	has(post(url.Values{"unpublish_at": {"soon"}}), "Enter a valid date and time")

	// unknown type
	rec := c.post("/admin/entities", url.Values{"type": {"nope"}, "name": {"x"}})
	if rec.Code != 400 {
		t.Fatalf("unknown type = %d", rec.Code)
	}
	wantOwn(t, rec.Body.String(), control, "Unknown type", "Choose what kind of entity to create.")

	// a time the clocks skip
	c.a.deps.Site.(*fakeSite).cfg.Timezone = "America/New_York"
	var gap string
	for d := 1; d <= 31 && gap == ""; d++ {
		typed := time.Date(2099, time.March, d, 2, 30, 0, 0, time.UTC).Format(scheduleLayout)
		at, _ := time.ParseInLocation(scheduleLayout, typed, c.a.siteLocation(context.Background()))
		if at.Format(scheduleLayout) != typed {
			gap = typed
		}
	}
	if gap == "" {
		t.Fatal("no skipped hour found in March 2099")
	}
	want := i18n.Format(i18ntest.Pseudo("That time does not exist in {zone} (the clocks change then). Pick another"), i18n.A("zone", "America/New_York"))
	if body := post(url.Values{"status": {"scheduled"}, "schedule": {gap}}); !strings.Contains(body, want) {
		t.Errorf("missing the skipped-hour message %q", want)
	}
	if body := post(url.Values{"unpublish_at": {gap}}); !strings.Contains(body, want) {
		t.Errorf("missing the skipped-hour message for unpublish %q", want)
	}

	// slug clash on create
	slugs, _ := pseudoEditorRig(t, nil)
	slugs.a.deps.Content.Entities = clashEntities{slugs.a.deps.Content.Entities}
	rec = slugs.post("/admin/entities", url.Values{"type": {"service"}, "name": {"Gamma"}, "slug": {"gamma"}, "attr.summary": {"x"}})
	if rec.Code != 422 {
		t.Fatalf("slug clash = %d", rec.Code)
	}
	has(rec.Body.String(), "That slug is already used by another entity")
}

func TestEntityLocaleErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	c, g := translationsRig(t, "en", "fr", "es")
	pseudoDefault(t, c.rig)
	control := c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	c.ents.ents[fid(11)].Locale = "en"
	g.setGroup(entity.Member{ID: fid(11), Group: fid(900), Locale: "en"}, entity.Member{ID: fid(12), Group: fid(900), Locale: "fr"})
	post := func(tag string) string {
		t.Helper()
		rec := c.post(alphaURL, alphaForm(url.Values{"locale": {tag}}))
		if rec.Code != 422 {
			t.Fatalf("locale %q = %d", tag, rec.Code)
		}
		return rec.Body.String()
	}
	wantOwn(t, post("fr"), control, "Another copy of this page already uses that locale. Unlink it first.")
	wantOwn(t, post("xx"), control, "Choose one of the site languages.")
	g.err = errors.New("db down")
	wantOwn(t, post("es"), control, "The translations could not be checked, so the locale was not changed.")
	g.err = nil

	c.a.deps.Content.Entities = updateClash{c.a.deps.Content.Entities}
	wantOwn(t, post("es"), control, "A page in that locale already uses this slug. Change the slug first.")
}

func TestEntityReviewBannerFollowsUserLanguage(t *testing.T) {
	c, users, held := newReviewEditorRig(t, nil)
	pseudoDefault(t, c.rig)
	author := users[user.RoleAuthor]
	tok := c.freshToken(author.ID)
	control := c.do("GET", "/admin/profile", tok, nil, nil).Body.String()
	e := c.entityBy(author, entity.StatusPublished)
	path := "/admin/entities/" + e.ID.String()
	since := time.Date(2026, 11, 2, 10, 42, 0, 0, time.UTC)
	payload, _ := newPayload("Waiting title")
	rv := &fakeReviewFlow{pending: map[string]PendingEdit{e.ID.String(): {
		ID: 7, EntityID: e.ID.String(), Requester: author.ID.String(), RequesterName: "Author Sam", Since: since, Payload: payload,
	}}}
	c.a.deps.Review = rv
	page := func(token string) string { return c.do("GET", path, token, nil, nil).Body.String() }
	say := func(en string, args ...i18n.Arg) string {
		return template.HTMLEscapeString(i18n.Format(i18ntest.Pseudo(en), args...))
	}
	wantBanner := func(body, en string, args ...i18n.Arg) {
		t.Helper()
		if !strings.Contains(body, say(en, args...)) {
			t.Errorf("missing the banner %q", en)
		}
	}
	when := i18n.A("when", "2 Nov 2026 10:42")

	body := page(tok)
	wantBanner(body, "Waiting for review since {when}. Your change goes live when approved.", when)
	wantAt(t, body, `<a href="/admin/review/7">`, "Open the change", "</a>")
	wantBanner(page("owner-token"), "{name}'s change to this entry is waiting for review since {when}.", i18n.A("name", "Author Sam"), when)

	p := rv.pending[e.ID.String()]
	p.RequesterName = ""
	rv.pending[e.ID.String()] = p
	wantBanner(page("owner-token"), "Another change to this entry is waiting for review since {when}.", when)

	p.Rejected, p.Comment, p.Reviewer = true, "Fix the intro.", "Alex"
	rv.pending[e.ID.String()] = p
	wantBanner(page(tok), "Sent back by {name}: {comment}", i18n.A("name", "Alex"), i18n.A("comment", "Fix the intro."))
	p.Reviewer = ""
	rv.pending[e.ID.String()] = p
	wantBanner(page(tok), "Sent back: {comment}", i18n.A("comment", "Fix the intro."))

	p.Rejected, p.Stale = false, true
	rv.pending[e.ID.String()] = p
	wantOwn(t, page(tok), control, "Your request is out of date: the entry changed after you sent it. Send it again to put it up for review.")

	// the refusal of a held save
	rv.pending = nil
	rv.held = true
	*held = true
	pub := c.entityBy(author, entity.StatusPublished)
	hpath := "/admin/entities/" + pub.ID.String()
	form := parseForm(t, c.get(t, tok, hpath, ""))
	form.Set("name", "Typed by author")
	form.Set("status", "draft")
	rec := c.do("POST", hpath, tok, form, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("held save = %d, want 422", rec.Code)
	}
	wantBanner(rec.Body.String(), "A change to {what} cannot be sent for review yet. Put it back as it was to send your other changes; what you typed is kept below.", i18n.A("what", i18ntest.Pseudo("the status")))
}

// updateRefuses refuses every update with err, the way the service does for a
// parent that no longer exists.
type updateRefuses struct {
	EntityStore
	err error
}

func (s updateRefuses) UpdateEntity(context.Context, uuid.UUID, *uuid.UUID, *entity.UpdateEntityInput) (*entity.Entity, error) {
	return nil, s.err
}

// profileControl is the pseudo text of /admin/profile: words that are on it prove
// nothing about the page under test.
func profileControl(c *contentRig, token string) string {
	return c.do("GET", "/admin/profile", token, nil, nil).Body.String()
}

// Call sites of the entity editor that the first pack tests did not reach: each
// assertion fails when its call site is reverted to English.
func TestEntityTestGapFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	t.Run("status help", func(t *testing.T) {
		t.Parallel()
		c, us := newRolesRig(t)
		pseudoDefault(t, c.rig)
		tok := c.freshToken(us[user.RoleContributor].ID)
		own := c.entityBy(us[user.RoleContributor], entity.StatusDraft)
		body := c.do("GET", "/admin/entities/"+own.ID.String(), tok, nil, nil).Body.String()
		wantOwn(t, body, profileControl(c, tok), "An editor or reviewer publishes drafts.")

		rc, rus, held := newReviewEditorRig(t, &fakeReviewFlow{held: true})
		pseudoDefault(t, rc.rig)
		*held = true
		author := rus[user.RoleAuthor]
		rtok := rc.freshToken(author.ID)
		e := rc.entityBy(author, entity.StatusDraft)
		body = rc.do("GET", "/admin/entities/"+e.ID.String(), rtok, nil, nil).Body.String()
		wantOwn(t, body, profileControl(rc, rtok), "Publishing sends this entry for review.")
	})

	t.Run("locale help and shared choice", func(t *testing.T) {
		t.Parallel()
		c, _ := translationsRig(t, "en", "fr", "es")
		pseudoDefault(t, c.rig)
		control := profileControl(c, "owner-token")
		c.ents.ents[fid(11)].Locale = "en"
		body := c.do("GET", alphaURL, "owner-token", nil, nil).Body.String()
		if want := template.HTMLEscapeString(P("Changing it moves this page to another locale's address space.")); !strings.Contains(body, want) {
			t.Errorf("missing the locale help %q", want)
		}
		c.recipe.Settings = jsontext.Value(`{"locale_neutral":true}`)
		fresh := c.do("GET", "/admin/entities/new?type=recipe", "owner-token", nil, nil).Body.String()
		wantOwn(t, fresh, control, "All languages (shared)", "Choose one language, or share the entry across all of them.")
	})

	t.Run("parent picker", func(t *testing.T) {
		t.Parallel()
		c, control := pseudoEditorRig(t, func(c *contentRig) {
			c.service.Settings = []byte(`{"url_pattern":"/services/{path}"}`)
			c.ents.ents[fid(12)].ParentID = ptr(fid(99)) // a parent that is gone
		})
		wantOwn(t, c.do("GET", "/admin/entities/"+fid(11).String(), "owner-token", nil, nil).Body.String(), control, "No parent (top level)")
		wantOwn(t, c.do("GET", "/admin/entities/"+fid(12).String(), "owner-token", nil, nil).Body.String(), control, "Current parent")
		frag := c.do("GET", "/admin/entities/parent-options?parent_q=x&parent="+fid(99).String(), "owner-token", nil, nil).Body.String()
		wantOwn(t, frag, control, "No parent (top level)", "Current parent")
	})

	t.Run("header and title", func(t *testing.T) {
		t.Parallel()
		r := newEditorRig(t)
		r.ent.Attributes = jsontext.Value(builderOnlyDoc)
		pseudoDefault(t, r.rig)
		control := profileControl(r.contentRig, "owner-token")
		wantOwn(t, r.do("GET", r.path(), "owner-token", nil, nil).Body.String(), control, "Visual editor")

		c, control := pseudoEditorRig(t, func(c *contentRig) {
			c.ents.addEntity(15, c.service, "", "nameless", entity.StatusDraft, `{}`, t0)
		})
		body := c.do("GET", "/admin/entities/"+fid(15).String(), "owner-token", nil, nil).Body.String()
		wantAt(t, body, "<title>", "Edit entity", " · ")
		wantAt(t, body, "<h1>", "Edit entity", "</h1>")
		if strings.Contains(control, "<h1>"+P("Edit entity")) {
			t.Error("the control page has the title too")
		}
	})

	t.Run("summary labels and savestate", func(t *testing.T) {
		t.Parallel()
		c, _ := translationsRig(t, "en", "fr", "es")
		pseudoDefault(t, c.rig)
		c.ents.ents[fid(11)].Locale = "en"
		c.ents.addSchema(60, "Meta", "meta", `{"type":"object","properties":{"meta_title":{"type":"string","maxLength":3},"meta_description":{"type":"string","maxLength":3},"og_image":{"type":"string","maxLength":3},"og_title":{"type":"string","maxLength":3},"og_description":{"type":"string","maxLength":3}}}`, `{}`, false)
		anchored := func(body, id, label string) {
			t.Helper()
			wantAt(t, body, `<a href="#`+id+`">`, label, ": ")
		}
		post := func(path string, form url.Values) string {
			t.Helper()
			rec := c.post(path, form)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("POST %s %v = %d, want 422\n%s", path, form, rec.Code, rec.Body.String())
			}
			return rec.Body.String()
		}

		body := post(alphaURL, alphaForm(url.Values{"status": {"bogus"}}))
		anchored(body, "status", "Status")
		wantAt(t, body, `hm-savestate__text">`, "Unsaved changes", "<")
		anchored(post(alphaURL, alphaForm(url.Values{"locale": {"xx"}})), "locale", "Locale")
		anchored(post(alphaURL, alphaForm(url.Values{"seo_title_exact": {"true"}, "seo_title": {""}})), "seo_title_exact", "Exact title")
		anchored(post(alphaURL, alphaForm(url.Values{"seo_custom_jsonld": {"{nope"}})), "seo_custom_jsonld", "Custom JSON-LD")

		body = post("/admin/entities", url.Values{"type": {"meta"}, "name": {"Meta one"}, "slug": {"meta-one"}, "seo_title": {"too long"}, "seo_description": {"too long"},
			"seo_og_image": {"too long"}, "seo_og_title": {"too long"}, "seo_og_description": {"too long"}})
		for id, label := range map[string]string{"seo_title": "SEO title", "seo_description": "SEO description", "seo_og_image": "Social image",
			"seo_og_title": "Social title", "seo_og_description": "Social description"} {
			anchored(body, id, label)
		}

		c.a.deps.Content.Entities = updateClash{c.a.deps.Content.Entities}
		anchored(post(alphaURL, alphaForm(nil)), "slug", "Slug")
		c.a.deps.Content.Entities = updateRefuses{EntityStore: c.a.deps.Content.Entities, err: entity.ErrParentNotFound}
		anchored(post(alphaURL, alphaForm(nil)), "parent", "Parent")
	})

	t.Run("unpublish clear", func(t *testing.T) {
		t.Parallel()
		c, control := pseudoEditorRig(t, nil)
		at := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Minute)
		if err := c.unpub.SetUnpublish(context.Background(), fid(11), at, ""); err != nil {
			t.Fatal(err)
		}
		wantOwn(t, c.do("GET", alphaURL, "owner-token", nil, nil).Body.String(), control, "Remove the scheduled unpublish")
	})

	t.Run("held save names what it cannot carry", func(t *testing.T) {
		c, users, held := newReviewEditorRig(t, &fakeReviewFlow{held: true})
		pseudoDefault(t, c.rig)
		*held = true
		author := users[user.RoleAuthor]
		tok := c.freshToken(author.ID)
		e := c.entityBy(author, entity.StatusScheduled)
		soon := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Minute)
		e.PublishedAt = &soon
		path := "/admin/entities/" + e.ID.String()
		form := parseForm(t, c.get(t, tok, path, ""))
		form.Set("name", "Typed by author")
		form.Set("status", "scheduled")
		form.Set("schedule", soon.Add(48*time.Hour).Format(scheduleLayout))
		form.Set("unpublish_at", soon.Add(96*time.Hour).Format(scheduleLayout))
		form.Set("_terms", "1")
		form.Add("term", fid(31).String())
		rec := c.do("POST", path, tok, form, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("held save = %d, want 422\n%s", rec.Code, rec.Body.String())
		}
		what := P("the publish date") + ", " + P("the scheduled unpublish") + ", " + P("the terms")
		want := template.HTMLEscapeString(i18n.Format(P("A change to {what} cannot be sent for review yet. Put it back as it was to send your other changes; what you typed is kept below."), i18n.A("what", what)))
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("missing the refusal %q", want)
		}
	})

	t.Run("draft nouns", func(t *testing.T) {
		t.Parallel()
		c, control := pseudoEditorRig(t, func(c *contentRig) {
			c.ents.addSchema(61, "Post", "post", `{"type":"object"}`, `{}`, false)
		})
		body := c.do("GET", "/admin/entities/new?type=post", "owner-token", nil, nil).Body.String()
		want := i18n.Format(P("Start a new {noun}"), i18n.A("noun", P("post")))
		if !strings.Contains(body, want) || strings.Contains(control, want) {
			t.Errorf("missing %q on the post start page", want)
		}
		// The block type is made under Theme, so the start page never offers it:
		// its noun is checked on the function.
		block := &entity.EntitySchema{Slug: entity.BlockSchemaSlug, IsBuiltin: true}
		if got := draftNounT(c.a.ctxLocalizer(context.Background()), block); got != P("block") {
			t.Errorf("block noun = %q, want %q", got, P("block"))
		}
	})
}

func TestEntityFieldErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	c, control := pseudoEditorRig(t, nil)
	escaped := func(en string, args ...i18n.Arg) string {
		return template.HTMLEscapeString(i18n.Format(i18ntest.Pseudo(en), args...))
	}
	has := func(body, want string) {
		t.Helper()
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
		if strings.Contains(control, want) {
			t.Errorf("%q is on the control page too", want)
		}
	}
	// Decode: a text where a number belongs (a new recipe).
	rec := c.post("/admin/entities", url.Values{"type": {"recipe"}, "name": {"Soup"}, "slug": {"soup"}, "status": {"draft"}, "attr.minutes": {"soon"}})
	if rec.Code != 422 {
		t.Fatalf("bad number = %d", rec.Code)
	}
	has(rec.Body.String(), escaped("Enter a number"))
	// Validate: a value past maxLength, and a required one left empty.
	post := func(summary string) string {
		t.Helper()
		rec := c.post(alphaURL, alphaForm(url.Values{"attr.summary": {summary}}))
		if rec.Code != 422 {
			t.Fatalf("summary %q: status = %d", summary, rec.Code)
		}
		return rec.Body.String()
	}
	has(post(strings.Repeat("x", 121)), escaped("Use at most {n} characters", i18n.N(120)))
	has(post(""), escaped("{label} is required", i18n.A("label", "Summary")))
}
