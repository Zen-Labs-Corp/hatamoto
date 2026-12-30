package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/seopanel"
)

// TestSEOCheckNames pins the names: English equals seopanel's bytes, the pseudo
// pack words every one, and every ID seopanel emits has an entry.
func TestSEOCheckNames(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	faq := `<div class="faq"><div class="faq-item"><h3 class="faq-q">Is it?</h3><div class="faq-a"><p>Yes.</p></div></div></div>`
	inputs := []seoInput{
		{Title: "Go servers in production: a guide", MetaDescription: strings.Repeat("Ship Go servers with confidence. ", 4), Slug: "go-servers-guide", Keyword: "Go servers", InLLMs: true, Published: true,
			BaseURL: "https://example.test", Path: "/blog/x",
			Content: `<h2>What is it?</h2><p>` + strings.Repeat("Go servers are easy to ship. ", 12) + `</p><img src="a.png"><a href="/x">in</a><a href="https://other.example/">out</a><h2>Go servers</h2>` + faq + strings.Repeat("<p>More words to read here.</p>", 80)},
		{Title: "Go", Slug: "go", Content: "<p>short</p>"},
		{Keyword: "Go servers", Content: "<h2>One</h2><h4>Skipped</h4><p>Go servers</p>"},
	}
	seen := map[string]bool{}
	for _, in := range inputs {
		want := buildPanel(adminEnglish, in, "post")
		pseudo := buildPanel(pl, in, "post")
		raw := seopanel.Build(in)
		for _, set := range []struct{ raw, en, ps []seoCheck }{{raw.SEO, want.SEO, pseudo.SEO}, {raw.Answer, want.Answer, pseudo.Answer}} {
			for i, c := range set.raw {
				seen[c.ID] = true
				if _, ok := seoCheckNames[c.ID]; !ok {
					t.Errorf("check %q has no name id", c.ID)
				}
				if set.en[i].Name != c.Name {
					t.Errorf("%s: English name %q, seopanel %q", c.ID, set.en[i].Name, c.Name)
				}
				if set.ps[i].Name != P(c.Name) {
					t.Errorf("%s: pseudo name %q, want %q", c.ID, set.ps[i].Name, P(c.Name))
				}
			}
		}
	}
	if len(seen) != len(seoCheckNames) {
		t.Errorf("seopanel emitted %d check IDs here, seoCheckNames has %d", len(seen), len(seoCheckNames))
	}
}

func TestSEOPanelOptionsFollowLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	p := buildPanel(pl, seoInput{}, "x")
	if !strings.HasSuffix(p.TitleSuffix, P("Site name")) {
		t.Errorf("title suffix = %q", p.TitleSuffix)
	}
	sc := &entity.EntitySchema{Slug: "page", Schema: []byte(`{"type":"object"}`), Settings: []byte(`{"emit_webpage":"off"}`)}
	p.withSchemaFields(sc, seoInput{})
	if got, want := p.SchemaTypes[0].Label, i18n.Format(P("Use type default ({type})"), i18n.A("type", "WebPage")); got != want {
		t.Errorf("type default = %q, want %q", got, want)
	}
	if got := p.WebPageOptions; got[0].Label != P("Use schema default (Off)") || got[1].Label != P("On") || got[2].Label != P("Off") {
		t.Errorf("webpage options = %+v", got)
	}
	if got := p.BreadcrumbOptions[0].Label; got != P("Use schema default (Auto)") {
		t.Errorf("breadcrumb default = %q", got)
	}
	fixed := &entity.EntitySchema{Slug: "guide", Schema: []byte(`{"type":"object","x-schema-org-type":"Recipe"}`), Settings: []byte(`{}`)}
	p.withSchemaFields(fixed, seoInput{})
	if got := p.SchemaTypes[0].Label; got != P("Use type default (the type's schema)") {
		t.Errorf("fixed type default = %q", got)
	}
}

func TestSEOPanelTermFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	c, _ := pseudoEditorRig(t, nil)
	body := c.get(t, "owner-token", "/admin/settings/taxonomies/terms/"+fid(32).String(), "")
	if want := P("The public archive page adds its own structured data: a collection page and breadcrumbs."); !strings.Contains(body, want) {
		t.Errorf("missing the term structured-data note %q", want)
	}
}
