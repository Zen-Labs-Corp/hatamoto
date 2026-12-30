package admin

import (
	"html/template"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestSchemaEditFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	c := newImpactRig(t)
	pseudoDefault(t, c.rig)
	c.a.deps.Comments = &fakeComments{settings: CommentSettings{Enabled: true}}
	c.ents.addEntity(15, c.recipe, "Soup", "soup", entity.StatusPublished, `{}`, t0)

	svc := c.do("GET", "/admin/settings/types/"+fid(1).String(), "owner-token", nil, nil).Body.String()
	wantAll(t, svc, "Entity type", "Basics", "Slug", "Fields", "What an editor fills in for this kind of content.", "Label",
		"Shown above the field in the editor.", "Field name", "Help text", "Choices (one per line)", "Links to",
		"Choose an entity type", "Each item holds", "Add a field", "Add field", "Required", "Move up", "Remove")
	wantAll(t, svc, "Addresses and search", "Address pattern", "Checking", "Press Save to check this pattern.", "Archive address",
		"Publish an RSS and Atom feed of this type", "Shared across languages", "Editor", "Form", "Post editor", "Structured data",
		"Structured data type (JSON-LD)", "Automatic", "Term set URL", "Modified from", "Author from", "WebPage node", "BreadcrumbList node",
		"Comments", "The default for new comments on entities of this type. An entity can override it.", "New comments",
		"Advanced: edit the JSON Schema directly", "JSON Schema", "Save JSON schema", "Cancel", "Save")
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
	if strings.Contains(svc, "Loading results") {
		t.Error("the Used by table chrome stayed English")
	}

	recipe := c.do("GET", "/admin/settings/types/"+fid(3).String(), "owner-token", nil, nil).Body.String()
	one := i18n.Format(i18ntest.Pseudo("{n} entity uses this type"), i18n.N(1))
	if !strings.Contains(recipe, one) {
		t.Errorf("missing the singular entity count %q", one)
	}

	wantAll(t, recipe, "Built-in address: /{slug}, or /blog/{slug} for posts.")

	page := c.do("GET", "/admin/settings/types/"+fid(2).String(), "owner-token", nil, nil).Body.String()
	wantAll(t, page, "Read-only", "This is a built-in entity type. It can be viewed, but not changed or deleted.")
	wantAll(t, page, "Comments", "The default for new comments on entities of this type.", "Comment defaults for built-in types are not available yet.")

	fresh := c.do("GET", "/admin/settings/types/new", "owner-token", nil, nil).Body.String()
	wantAll(t, fresh, "Create from JSON")

	rec := c.post("/admin/settings/types/"+fid(1).String(), schemaPost(c.contentRig, func(f url.Values) { dropRow(f, "r2") }))
	if rec.Code != 422 {
		t.Fatalf("breaking save = %d", rec.Code)
	}
	fp, err := entity.SchemaFingerprint("service", c.service.Schema)
	if err != nil {
		t.Fatal(err)
	}
	wantAll(t, rec.Body.String(), "Current fingerprint:", "Saving changes it, because the edit removes, renames or retypes a field, or makes one required:",
		"I understand that saving can break what is listed above")
	desc := template.HTMLEscapeString(i18n.Format(i18ntest.Pseudo("Fingerprint {fp}. It changes when a field is renamed, removed or retyped, or becomes required."), i18n.A("fp", fp)))
	if !strings.Contains(svc, desc) {
		t.Errorf("missing the Used by description %q", desc)
	}

	en := newImpactRig(t).do("GET", "/admin/settings/types/"+fid(1).String(), "owner-token", nil, nil).Body.String()
	if !strings.Contains(en, "Addresses and search") || !strings.Contains(en, "Sitemap: managed in SEO &gt; Sitemap") ||
		!strings.Contains(en, "Basics") || strings.Contains(en, i18ntest.Pseudo("Basics")) {
		t.Error("English page is not English")
	}
}
