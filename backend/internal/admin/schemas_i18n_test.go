package admin

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/schemaimpact"
)

func TestSchemaEditFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	c := newImpactRig(t)
	pseudoDefault(t, c.rig)
	c.a.deps.Comments = &fakeComments{settings: CommentSettings{Enabled: true}}
	c.ents.addEntity(15, c.recipe, "Soup", "soup", entity.StatusPublished, `{}`, t0)

	control := c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	svc := c.do("GET", "/admin/settings/types/"+fid(1).String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, svc, control, "Entity type", "Basics", "Fields", "What an editor fills in for this kind of content.", "Label",
		"Shown above the field in the editor.", "Field name", "Help text", "Choices (one per line)", "Links to",
		"Choose an entity type", "Each item holds", "Add a field", "Add field", "Used by", "Slug")
	wantAt(t, svc, `hm-visually-hidden">`, "Move up", "</span>")
	wantAt(t, svc, `hm-visually-hidden">`, "Move down", "</span>")
	wantAt(t, svc, `hm-visually-hidden">`, "Remove", "</span>")
	wantAt(t, svc, `hm-badge__dot" aria-hidden="true"></span>`, "Required", "</span></summary>")
	wantAt(t, svc, `value="true" checked><span>`, "Required", "</span></label>")
	wantOwn(t, svc, control, "Addresses and search", "Address pattern", "Checking", "Press Save to check this pattern.", "Archive address",
		"Publish an RSS and Atom feed of this type", "Shared across languages", "Editor", "Form", "Post editor", "Structured data",
		"Structured data type (JSON-LD)", "Automatic", "Term set URL", "Modified from", "Author from", "WebPage node", "BreadcrumbList node",
		"Comments", "The default for new comments on entities of this type. An entity can override it.", "New comments",
		"Advanced: edit the JSON Schema directly", "JSON Schema", "Save JSON schema")
	wantAt(t, svc, `name="op" value="save"><span>`, "Save", "</span></button>")
	wantAt(t, svc, `aria-hidden="true">`, "Save", "</button>")
	wantAt(t, svc, "<span>", "Cancel", "</span></a>")
	sitemap := template.HTMLEscapeString(i18n.Format(i18ntest.Pseudo("Sitemap: managed in SEO {sep} Sitemap"), i18n.A("sep", ">")))
	if !strings.Contains(svc, sitemap) {
		t.Errorf("missing the sitemap link %q", sitemap)
	}
	moveUp := i18n.Format(i18ntest.Pseudo("Move {name} up"), i18n.A("name", "Summary"))
	if !strings.Contains(svc, `aria-label="`+template.HTMLEscapeString(moveUp)+`"`) {
		t.Errorf("missing the named move-up label %q", moveUp)
	}
	if want := i18n.Format(i18ntest.Pseudo("{n} entities use this type"), i18n.N(3)); !strings.Contains(svc, want) {
		t.Errorf("missing the plural entity count %q", want)
	}

	// help texts, the Custom kind and the shell-free words of the addresses card
	wantOwn(t, svc, control, "Used in the data and the API. Renaming a field hides what was saved under the old name.",
		"Must start with / and end with {slug} or {path}. Other tokens: {parent}, {year}, {month}, {day}. Leave empty for the built-in address.",
		"The listing page of this type, for example /blog.", "Archive title", "Archive description", "Breadcrumb label",
		"Shown in the breadcrumb above an entry. Defaults to the archive title, then the content type name.",
		"Other slugs served by this pattern", "Comma separated.", "Entities named like the archive address become section pages",
		"Shared across languages", "New entries default to all languages (no locale) when the site has more than one language. Existing entries are not changed.",
		"Sitemap group", "The JSON-LD printed in the page head for entities of this type.", "How entities of this type appear on the site, in the sitemap and to search engines.",
		"For DefinedTerm: the page of the set the terms belong to, for example /glossary.",
		"Where the modified date comes from. It is never earlier than the published date.", "An entry can override this.",
		"The visible breadcrumb does not change. An entry can override this.",
		"For fields the builder cannot make, such as groups of fields. Saving this replaces the field list above.",
		"Custom (kept as it is; edit it in the JSON below)")
	// escaped text: an apostrophe, and the named labels
	author := template.HTMLEscapeString(i18ntest.Pseudo("A field holding a person's id or slug. Without a public person the author name is used."))
	if !strings.Contains(svc, author) {
		t.Errorf("missing the author help %q", author)
	}
	for _, l := range []string{"Move {name} down", "Remove {name}"} {
		want := template.HTMLEscapeString(i18n.Format(i18ntest.Pseudo(l), i18n.A("name", "Summary")))
		if !strings.Contains(svc, `aria-label="`+want+`"`) {
			t.Errorf("missing the aria-label %q", want)
		}
	}

	// kind names: the Add-a-field select, a row summary, the Each-item select
	wantAt(t, svc, `<option value="text">`, "Text (one line)", "</option>")
	wantAt(t, svc, `<option value="repeater">`, "Repeating group (list)", "</option>")
	wantAt(t, svc, `<option value="textarea">`, "Text", "</option>")
	wantAt(t, svc, `<span class="hm-muted">`, "Text (one line)", "</span>")
	wantAt(t, svc, `<span class="hm-muted">`, "Custom", "</span>")
	// the node switches and the attribute selects
	wantAt(t, svc, `<option value="" selected>`, "Default (not printed)", "</option>")
	wantAt(t, svc, `<option value="" selected>`, "Default (printed)", "</option>")
	wantAt(t, svc, `<option value="" selected>`, "None", "</option>")
	wantOwn(t, svc, control, "Print", "Do not print", "Set an archive address first. The feed is served at that address plus /feed.xml and /atom.xml.")
	// the red Delete button
	confirm := template.HTMLEscapeString(i18ntest.Pseudo("This entity type will be deleted. This only works while no entities use it."))
	if !strings.Contains(svc, `data-hm-confirm="`+confirm+`"`) {
		t.Errorf("missing the delete confirm text %q", confirm)
	}
	wantAt(t, svc, `data-hm-confirm-label="`, "Delete entity type", `"`)
	wantAt(t, svc, "<span>", "Delete", "</span>")

	recipe := c.do("GET", "/admin/settings/types/"+fid(3).String(), "owner-token", nil, nil).Body.String()
	one := i18n.Format(i18ntest.Pseudo("{n} entity uses this type"), i18n.N(1))
	if !strings.Contains(recipe, one) {
		t.Errorf("missing the singular entity count %q", one)
	}

	wantOwn(t, recipe, control, "Built-in address: /{slug}, or /blog/{slug} for posts.")

	page := c.do("GET", "/admin/settings/types/"+fid(2).String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, page, control, "Read-only", "This is a built-in entity type. It can be viewed, but not changed or deleted.")
	wantOwn(t, page, control, "Comments", "The default for new comments on entities of this type.", "Comment defaults for built-in types are not available yet.")

	fresh := c.do("GET", "/admin/settings/types/new", "owner-token", nil, nil).Body.String()
	wantAt(t, fresh, "<h1>", "New entity type", "</h1>")
	logs := c.ents.addSchema(62, "Log", "log", `{"type":"object","properties":{}}`, `{"url_pattern":"/log/{slug}","archive_path":"/log/","feed":true}`, false)
	feed := c.do("GET", "/admin/settings/types/"+logs.ID.String(), "owner-token", nil, nil).Body.String()
	if want := i18n.Format(i18ntest.Pseudo("Served at {path}/feed.xml and {path}/atom.xml."), i18n.A("path", "/log")); !strings.Contains(feed, want) {
		t.Errorf("missing the feed help %q", want)
	}
	preview := func(q string) string {
		return c.do("GET", "/admin/settings/types/preview-pattern?url_pattern="+url.QueryEscape(q), "owner-token", nil, nil).Body.String()
	}
	if got := preview(""); !strings.Contains(got, i18ntest.Pseudo("Built-in address: /{slug}, or /blog/{slug} for posts.")) {
		t.Errorf("built-in address line stayed English: %s", got)
	}
	if got := preview("/x/{slug}"); !strings.HasPrefix(got, template.HTMLEscapeString(i18ntest.Pseudo("Example:"))+" <code>/x/example-page</code>") {
		t.Errorf("example line = %s", got)
	}
	wantOwn(t, fresh, control, "Create from JSON", "No fields yet", "Add the first one below.",
		"Identifies the type in addresses and the API. It cannot be changed later. Leave it empty to make one from the name.")

	rec := c.post("/admin/settings/types/"+fid(1).String(), schemaPost(c.contentRig, func(f url.Values) { dropRow(f, "r2") }))
	if rec.Code != 422 {
		t.Fatalf("breaking save = %d", rec.Code)
	}
	fp, err := entity.SchemaFingerprint("service", c.service.Schema)
	if err != nil {
		t.Fatal(err)
	}
	wantOwn(t, rec.Body.String(), control, "Current fingerprint:", "Saving changes it, because the edit removes, renames or retypes a field, or makes one required:",
		"I understand that saving can break what is listed above")
	desc := template.HTMLEscapeString(i18n.Format(i18ntest.Pseudo("Fingerprint {fp}. It changes when a field is renamed, removed or retyped, or becomes required."), i18n.A("fp", fp)))
	if !strings.Contains(svc, desc) {
		t.Errorf("missing the Used by description %q", desc)
	}

	enRig := newImpactRig(t)
	if got := enRig.do("GET", "/admin/settings/types/preview-pattern?url_pattern="+url.QueryEscape("/x/{slug}"), "owner-token", nil, nil).Body.String(); !strings.HasPrefix(got, "Example: <code>") {
		t.Errorf("English preview = %s", got)
	}
	if got := enRig.do("GET", "/admin/settings/types/new", "owner-token", nil, nil).Body.String(); !strings.Contains(got, "<h1>New entity type</h1>") {
		t.Error("English new-type title changed")
	}
	en := enRig.do("GET", "/admin/settings/types/"+fid(1).String(), "owner-token", nil, nil).Body.String()
	if !strings.Contains(en, "Addresses and search") || !strings.Contains(en, "Sitemap: managed in SEO &gt; Sitemap") ||
		!strings.Contains(en, "Basics") || strings.Contains(en, i18ntest.Pseudo("Basics")) {
		t.Error("English page is not English")
	}
}

// The states the main editor test does not reach: a built-in person type, a
// built-in post type, a row nobody named yet, and an impact check that failed.
func TestSchemaEditStatesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	c := newContentRigWith(t, func(d *Deps) {
		d.Content.SchemaImpact = func(context.Context, *entity.EntitySchema, jsontext.Value, map[string]string) (*schemaimpact.Report, error) {
			return nil, errors.New("scan failed")
		}
	})
	pseudoDefault(t, c.rig)
	control := c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	person := c.ents.addSchema(4, "Person", entity.PersonSchemaSlug, `{"type":"object","properties":{"job_title":{"type":"string","title":"Job title"},"nickname":{"type":"string","title":"Nickname"}}}`, `{}`, true)
	post := c.ents.addSchema(5, "Post", "post", `{"type":"object","properties":{}}`, `{}`, false)

	body := c.do("GET", "/admin/settings/types/"+person.ID.String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "Built-in type",
		"You can add fields and change its addresses and archive settings. Its own fields cannot be removed or changed, and the type cannot be deleted.",
		"Part of the built-in type: the name and kind cannot change.")
	body = c.do("GET", "/admin/settings/types/"+post.ID.String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "Post editor (built in)")

	rec := c.post("/admin/settings/types", url.Values{"name": {"X"}, "add_kind": {"text"}, "op": {"add"}})
	if rec.Code != 200 {
		t.Fatalf("add on a new type = %d", rec.Code)
	}
	body = rec.Body.String()
	wantOwn(t, body, control, "New field", "Move field up", "Move field down", "Remove field")

	rec = c.post("/admin/settings/types/"+fid(1).String(), schemaPost(c, func(f url.Values) { dropRow(f, "r2") }))
	if rec.Code != 422 {
		t.Fatalf("breaking save = %d", rec.Code)
	}
	body = rec.Body.String()
	wantOwn(t, body, control, "Could not check some packages")
	unchecked := i18n.Format(i18ntest.Pseudo("Could not check: {list}. Templates in them may use this type."), i18n.A("list", i18ntest.Pseudo("all packages")))
	if !strings.Contains(body, unchecked) {
		t.Errorf("missing the unchecked sentence %q", unchecked)
	}
}

// The Used by table is handed the view's language: with a load error its
// error page reads the pack. Nothing else on this page proves the hand-over.
func TestSchemaUsedByTableCarriesLanguage(t *testing.T) {
	t.Parallel()

	rg := newContentRig(t)
	pseudoDefault(t, rg.rig)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/admin/settings/types/x", nil)
	v := rg.a.NewView(rec, req, "T")
	v.Data = &schemaForm{ID: fid(1).String(), Errors: map[string]string{}, UsedBy: &impactView{Fingerprint: "fp",
		Table: ui.Table{ID: "schema-impact", Caption: "c", Error: "boom", BaseURL: "/x"}}}
	rg.a.Render(rec, req, http.StatusOK, "schemas/edit", v)
	if !strings.Contains(rec.Body.String(), i18ntest.Pseudo("Could not load the list")) {
		t.Errorf("the Used by table chrome stayed English:\n%s", firstLines(rec.Body.String(), 12))
	}
}

func TestSchemaListFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	pseudoDefault(t, c.rig)
	control := c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	body := c.do("GET", "/admin/settings/types", "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "Entity types", "Entities", "Default", "Built in", "View", "New entity type")
	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Entity types", "</caption>")
	wantAt(t, body, `<th scope="col" class="hm-col-title">`, "Name", "</th>")
	wantAt(t, body, `<th scope="col">`, "Slug", "</th>")
	wantAt(t, body, `<th scope="col">`, "Address pattern", "</th>")
	wantAt(t, body, `<th scope="col" class="hm-table__right">`, "Fields", "</th>")
	wantAt(t, body, `<th scope="col" class="hm-table__right">`, "Entities", "</th>")
	wantAt(t, body, `data-label="`+i18ntest.Pseudo("Address pattern")+`">`, "Default", "</td>")
	wantAt(t, body, `role="menuitem" href="/admin/settings/types/`+fid(1).String()+`">`, "Edit", "</a>")
	wantAt(t, body, `data-hm-danger>`, "Delete", "</a>")
	wantAt(t, body, `hm-table__actions"><span class="hm-visually-hidden">`, "Actions", "</span>")
	wantAt(t, body, `data-hm-confirm-label="`, "Delete entity type", `"`)
	confirm := template.HTMLEscapeString(i18n.Format(i18ntest.Pseudo("“{name}” will be deleted. This only works while no entities use it."), i18n.A("name", "Service")))
	if !strings.Contains(body, `data-hm-confirm="`+confirm+`"`) {
		t.Errorf("missing the delete confirm text %q", confirm)
	}
	if strings.Contains(body, `<span class="hm-table__mono">`+i18ntest.Pseudo("Default")) {
		t.Error("the Default address is printed as code")
	}

	empty := newContentRig(t)
	pseudoDefault(t, empty.rig)
	empty.ents.schemas = nil
	body = empty.do("GET", "/admin/settings/types", "owner-token", nil, nil).Body.String()
	wantOwn(t, body, control, "No entity types yet", "An entity type describes the fields of a kind of content.", "New entity type")

	del := c.do("GET", "/admin/settings/types/"+fid(2).String()+"/delete", "owner-token", nil, nil)
	if del.Code != 403 {
		t.Fatalf("built-in delete page = %d", del.Code)
	}
	wantOwn(t, del.Body.String(), control, "Built-in entity types cannot be deleted.", "Built-in type", "Back to entity types")

	del = c.do("GET", "/admin/settings/types/"+fid(1).String()+"/delete", "owner-token", nil, nil)
	title := template.HTMLEscapeString(i18n.Format(i18ntest.Pseudo("Delete “{name}”?"), i18n.A("name", "Service")))
	if !strings.Contains(del.Body.String(), title) {
		t.Errorf("missing the confirm title %q", title)
	}
	wantOwn(t, del.Body.String(), control, "The entity type is deleted. This only works while no entities use it.", "Delete entity type")

	missing := c.do("GET", "/admin/settings/types/"+fid(99).String(), "owner-token", nil, nil)
	if missing.Code != 404 {
		t.Fatalf("unknown type = %d", missing.Code)
	}
	wantOwn(t, missing.Body.String(), control, "Entity type not found", "That entity type does not exist or was deleted.", "Back to entity types")

	saved := c.post("/admin/settings/types/"+fid(1).String(), schemaPost(c, nil))
	if saved.Code != 303 {
		t.Fatalf("save = %d", saved.Code)
	}
	wantOwn(t, c.next(saved, "/admin/settings/types/"+fid(1).String()), control, "Entity type saved.")

	rec := c.post("/admin/settings/types", url.Values{"name": {""}})
	if rec.Code != 422 {
		t.Fatalf("empty name = %d", rec.Code)
	}
	wantOwn(t, rec.Body.String(), control, "Enter a name")

	en := newContentRig(t).do("GET", "/admin/settings/types", "owner-token", nil, nil).Body.String()
	for _, w := range []string{"Entity types", "Built in", "Default"} {
		if !strings.Contains(en, w) || strings.Contains(en, i18ntest.Pseudo(w)) {
			t.Errorf("English list page does not read %q", w)
		}
	}
}

func TestSchemaErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	pseudoDefault(t, c.rig)
	control := c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	path := "/admin/settings/types/" + fid(1).String()
	n := 0
	post := func(change func(url.Values)) string {
		t.Helper()
		n++
		rec := c.post(path, schemaPost(c, change))
		if rec.Code != 422 {
			t.Fatalf("status = %d, want 422 (post #%d)", rec.Code, n)
		}
		return rec.Body.String()
	}

	body := post(func(f url.Values) { f.Set("f.r0.name", "9x") })
	wantOwn(t, body, control, "Use letters, digits and underscores, starting with a letter", "Fix the fields marked below")
	if want := i18n.Format(i18ntest.Pseudo("Field {name}"), i18n.A("name", "9x")); !strings.Contains(body, want) {
		t.Errorf("missing the summary label %q", want)
	}
	body = post(func(f url.Values) { f.Set("f.r1.name", "summary") })
	wantOwn(t, body, control, "Two fields cannot share a name")
	archive := post(func(f url.Values) { f.Set("archive_path", "blog") })
	wantOwn(t, archive, control, "Start with a slash, for example /blog")
	wantAt(t, archive, `<a href="#archive_path">`, "Archive address", ": ")
	wantOwn(t, post(func(f url.Values) { f.Set("schema_org_type", "Nope") }), control, "Choose one of the listed types")
	wantOwn(t, post(func(f url.Values) { f.Set("editor", "tiptap") }), control, "Choose Form or Post editor")
	wantOwn(t, post(func(f url.Values) { f.Set("feed", "true") }), control, "Set an archive address before turning on the feed.", "Feed")
	wantOwn(t, post(func(f url.Values) { f.Set("op", "save_json"); f.Set("schema_json", "{") }), control, "This is not valid JSON")
	badJSON := post(func(f url.Values) { f.Set("op", "save_json"); f.Set("schema_json", "{") })
	wantAt(t, badJSON, `<a href="#schema_json">`, "JSON Schema", ": ")
	wantOwn(t, post(func(f url.Values) { f.Set("f.r2.kind", "") }), control, "Choose a field kind")
	wantOwn(t, post(func(f url.Values) { f.Set("f.r2.kind", "select"); f.Set("f.r2.options", "") }), control, "Add at least one choice, one per line")
	wantOwn(t, post(func(f url.Values) { f.Set("f.r2.kind", "reference"); f.Set("f.r2.ref", "") }), control, "Choose which entity type this links to")
	wantOwn(t, post(func(f url.Values) { f.Set("f.r2.kind", "repeater"); f.Set("f.r2.item", "") }), control, "Choose what each item holds")

	rec := c.post("/admin/settings/types", url.Values{"name": {"Other"}, "slug": {"service"}, "field": {"r0"}, "f.r0.name": {"quote"}, "f.r0.kind": {"text"}})
	if rec.Code != 422 {
		t.Fatalf("duplicate slug = %d", rec.Code)
	}
	wantOwn(t, rec.Body.String(), control, "Another entity type already uses that slug")

	// two feed errors only the store reports (the fake has no feed check)
	l := c.a.requestLocalizer(httptest.NewRequest("GET", "/admin", nil))
	for msg, en := range map[string]string{
		"settings.feed needs an archive_path other than /: the feed ...": "Use an archive address other than / for the feed.",
		"settings.feed must be true or false":                            "Turn the feed on or off.",
	} {
		if got := settingsMessage(l, &entity.SettingsError{Field: "feed", Msg: msg}); got != i18ntest.Pseudo(en) {
			t.Errorf("settingsMessage(%q) = %q, want the pseudo %q", msg, got, en)
		}
	}
}

func TestSchemaImpactFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	c := newImpactRig(t)
	pseudoDefault(t, c.rig)
	control := c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()

	svc := c.do("GET", "/admin/settings/types/"+fid(1).String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, svc, control, "Installed dependents")
	wantAt(t, svc, `<th scope="col" class="hm-col-title">`, "Source", "</th>")
	for _, col := range []string{"Where", "Field", "Match"} {
		wantAt(t, svc, `<th scope="col">`, col, "</th>")
	}
	wantAt(t, svc, `data-label="`+i18ntest.Pseudo("Match")+`">`, "uses", "</td>")
	wantAt(t, svc, `<span class="hm-badge__dot" aria-hidden="true"></span>`, "live", "</span>")
	if want := i18n.Format(i18ntest.Pseudo("Theme {name}"), i18n.A("name", "fancy")); !strings.Contains(svc, want) {
		t.Errorf("missing the Used by source %q", want)
	}

	// dropping featured breaks the theme that reads it
	rec := c.post("/admin/settings/types/"+fid(1).String(), schemaPost(c.contentRig, func(f url.Values) { dropRow(f, "r2") }))
	if rec.Code != 422 {
		t.Fatalf("breaking save = %d", rec.Code)
	}
	body := rec.Body.String()
	if want := i18n.Format(i18ntest.Pseudo("This change breaks {n} installed items"), i18n.N(2)); !strings.Contains(body, want) {
		t.Errorf("missing the headline %q", want)
	}
	if want := i18n.Format(i18ntest.Pseudo("Removed {field}"), i18n.A("field", "featured")); !strings.Contains(body, want) {
		t.Errorf("missing the change line %q", want)
	}
	if want := i18n.Format(i18ntest.Pseudo("Theme {name}"), i18n.A("name", "fancy")); !strings.Contains(body, want) {
		t.Errorf("missing the source %q", want)
	}
	wantOwn(t, body, control, "Tick the box to save", "Confirm the breaking change")
	// the refusal lists each dependent as "source: where, field (match)"
	wantAt(t, body, ", featured (", "uses", ")</li>")
	wantAt(t, body, ", featured (", "may use", ")</li>")
	// the table of a proposed change is captioned for it
	req := httptest.NewRequest("GET", "/admin/settings/types/"+fid(1).String(), nil)
	view := c.a.impactView(req, c.a.requestLocalizer(req), c.service, c.proposed(t, fieldRows(c.service.Schema)), nil)
	if view.Table.Caption != i18ntest.Pseudo("What this change can break") {
		t.Errorf("caption = %q", view.Table.Caption)
	}

	recipe := c.do("GET", "/admin/settings/types/"+fid(3).String(), "owner-token", nil, nil).Body.String()
	wantOwn(t, recipe, control, "Nothing installed uses this type")

	// nothing reads minutes: the change is breaking but breaks nothing installed
	rec = c.post("/admin/settings/types/"+fid(3).String(), url.Values{"name": {"Recipe"}, "field": {"r1"}, "f.r1.name": {"difficulty"}, "f.r1.orig": {"difficulty"}, "f.r1.kind": {"select"}, "f.r1.options": {"easy\nhard"}})
	if rec.Code != 422 {
		t.Fatalf("breaking recipe save = %d", rec.Code)
	}
	wantOwn(t, rec.Body.String(), control, "This change is not backward compatible",
		"Nothing installed uses this type, so installed themes and plugins are safe. Existing entries keep their old data, and apps that read this type may rely on it.")

	failing := newContentRigWith(t, func(d *Deps) {
		d.Content.SchemaImpact = func(context.Context, *entity.EntitySchema, jsontext.Value, map[string]string) (*schemaimpact.Report, error) {
			return nil, errors.New("scan failed")
		}
	})
	pseudoDefault(t, failing.rig)
	rec = failing.post("/admin/settings/types/"+fid(1).String(), schemaPost(failing, func(f url.Values) { dropRow(f, "r2") }))
	wantOwn(t, rec.Body.String(), control, "No installed items were found in what could be checked.")
	wantOwn(t, failing.do("GET", "/admin/settings/types/"+fid(1).String(), "owner-token", nil, nil).Body.String(), control, "No dependents found in what could be checked")

	// English: the one-item headline keeps its singular form
	one := &impactView{Dependents: []string{"x"}}
	if got := one.Headline(); got != "This change breaks 1 installed item" {
		t.Errorf("Headline = %q", got)
	}
}

// A plugin that reads the type shows in the impact table, in the page language.
func TestSchemaImpactPluginRow(t *testing.T) {
	t.Parallel()

	rig := func() *contentRig {
		return newContentRigWith(t, func(d *Deps) {
			d.Content.SchemaImpact = func(_ context.Context, cur *entity.EntitySchema, proposed jsontext.Value, renames map[string]string) (*schemaimpact.Report, error) {
				rep, err := schemaimpact.Build(cur, proposed, renames, themeRefs)
				if rep != nil {
					rep.Plugins = append(rep.Plugins,
						schemaimpact.PluginUse{Name: "shop", Via: "uses_types", Declared: "abc", MatchesCurrent: false},
						schemaimpact.PluginUse{Name: "feeds", Via: "entity_schema", Fields: []string{"featured"}})
				}
				return rep, err
			}
		})
	}
	path := "/admin/settings/types/" + fid(1).String()

	en := rig().do("GET", path, "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Plugin shop", "Plugin feeds", ">manifest<", "built against service@abc", "out of date"} {
		if !strings.Contains(en, want) {
			t.Errorf("English page misses %q", want)
		}
	}

	c := rig()
	pseudoDefault(t, c.rig)
	body := c.do("GET", path, "owner-token", nil, nil).Body.String()
	for _, want := range []string{
		i18n.Format(i18ntest.Pseudo("Plugin {name}"), i18n.A("name", "shop")),
		i18n.Format(i18ntest.Pseudo("built against {type}@{version}"), i18n.A("type", "service"), i18n.A("version", "abc")),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("pseudo page misses %q", want)
		}
	}
	wantOwn(t, body, c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String(), "out of date", "manifest")
	wantAt(t, body, `data-label="`+i18ntest.Pseudo("Where")+`"><span class="hm-table__mono">`, "manifest", "</span></td>")
}
