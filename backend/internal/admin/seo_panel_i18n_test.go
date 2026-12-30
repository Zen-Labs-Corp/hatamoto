package admin

import (
	"html"
	"regexp"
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
	if want := escaped("Ask search engines not to list this {noun}", i18n.A("noun", P("term"))); !strings.Contains(body, want) {
		t.Errorf("missing %q", want)
	}
	wantAt(t, body, "data-hm-seo-panel-h>", "Search", "</h4>")
}

func TestSEOPanelFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	c, control := pseudoEditorRig(t, nil)
	body := c.get(t, "owner-token", "/admin/entities/"+fid(11).String(), "")
	wantOwn(t, body, control, "SEO settings", "Shown in search results. About 60 characters.",
		"A short summary for search results. About 155 characters.", "Use this title exactly as written",
		"Empty uses the SEO description.", "Choose from library", "Custom JSON-LD (added alongside)",
		"Canonical address", "Breadcrumb title", "Primary term", "Hide from sitemap (page stays indexable)",
		"Maximum snippet length", "Maximum image preview", "Search result preview", "Search checks",
		"SEO score", "Share card preview")
	for _, h := range []string{"Search", "Social", "Schema", "Advanced"} {
		wantAt(t, body, "data-hm-seo-panel-h>", h, "</h4>")
	}
	wantAt(t, body, "<strong>", "Title", "</strong>:")
	wantAt(t, body, "<strong>", "Description", "</strong>:")
	plain := html.UnescapeString(body) // fid(11) is a service: a type's own name is data, as is
	for _, want := range []string{
		i18n.Format(P("Ask search engines not to list this {noun}"), i18n.A("noun", "service")),
		i18n.Format(P(`Don't add "{suffix}"`), i18n.A("suffix", " | "+P("Site name"))),
		i18n.Format(P("Print the default WebPage data for this {noun}, or not."), i18n.A("noun", "service")),
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q", want)
		}
	}
	summary := regexp.QuoteMeta(P("{pass} of {n} checks pass"))
	summary = strings.NewReplacer(`\{pass\}`, `\d+`, `\{n\}`, `\d+`).Replace(summary)
	if !regexp.MustCompile(summary).MatchString(plain) {
		t.Errorf("the summary is not the pseudo text %q", summary)
	}

	r := newBlogRig(t)
	pseudoDefault(t, r.rig)
	page := r.get(t, "owner-token", r.path(), "")
	noun := "post"
	for _, want := range []string{
		i18n.Format(P("The phrase this {noun} should rank for. The checks below look for it."), i18n.A("noun", P(noun))),
		i18n.Format(P("Lists this {noun} for AI assistants that read /llms.txt."), i18n.A("noun", P(noun))),
		P("Crawler version"), P("Save with the switch on to preview it."), P("Answerability (AEO)"),
		P("How easily an assistant can quote this page."),
	} {
		if !strings.Contains(html.UnescapeString(page), want) {
			t.Errorf("blog editor: missing %q", want)
		}
	}
	wantAt(t, page, `for="seo_keyword">`, "Focus keyword", "</label>")

	f := r.form(t)
	f.Set("seo_keyword", "go servers")
	rec := r.do("POST", r.path()+"/analyze", "owner-token", f, map[string]string{"HX-Request": "true", "HX-Target": "be-panel"})
	if rec.Code != 200 {
		t.Fatalf("analyze: %d", rec.Code)
	}
	frag := rec.Body.String()
	wantAt(t, frag, `<h5 class="hm-bp__h">`, "Search result preview", "</h5>")
	wantAt(t, frag, `<span class="hm-visually-hidden">`, "SEO score", "</span>")
	wantAt(t, frag, `hm-bp__word">`, "Good", "</span>")
	wantAt(t, frag, "<strong>", "Keyword in title", "</strong>:")
}

func TestSEOPanelBuilderFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	r := newBSEORig(t, seoPreviewHTML)
	pseudoDefault(t, r.rig)
	rec := r.do("GET", r.url(r.page, "/builder/seo"), "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	body := html.UnescapeString(rec.Body.String())
	for _, want := range []string{
		P("Page checks unavailable right now. Try Re-analyse."),
		i18n.Format(P("Ask search engines not to list this {noun}"), i18n.A("noun", P("page"))),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}
