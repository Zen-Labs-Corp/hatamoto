package admin

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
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
		want := buildPanel(adminEnglish(), in, "post")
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

	// The messages after the names: one of the pseudo forms of the SERP and
	// keyword templates, with numbers.
	plainFrag := html.UnescapeString(frag)
	isPseudo := func(msg, prefix string) bool {
		for code, tmpl := range seopanel.MessageTemplates() {
			if strings.HasPrefix(code, prefix) && pseudoMessageRE(tmpl).MatchString(msg) {
				return true
			}
		}
		return false
	}
	for _, line := range []struct{ name, prefix string }{
		{"Title", "title."}, {"Description", "description."}, {"Keyword in title", "keyword-title."},
	} {
		m := regexp.MustCompile(`<strong>` + regexp.QuoteMeta(P(line.name)) + `</strong>: ([^<]*)</span>`).FindStringSubmatch(plainFrag)
		if m == nil {
			t.Errorf("%s: no list line", line.name)
		} else if !isPseudo(m[1], line.prefix) {
			t.Errorf("%s: %q is not a pseudo %s* message", line.name, m[1], line.prefix)
		}
	}
	// A counter shows its message unless the length passes.
	for _, c := range []struct{ id, prefix string }{{"seo-title-count", "title."}, {"seo-description-count", "description."}} {
		m := regexp.MustCompile(`id="` + c.id + `"[^>]*>.*?<span class="hm-be__count-msg">([^<]*)</span>`).FindStringSubmatch(plainFrag)
		if m == nil {
			t.Errorf("%s: no counter message", c.id)
		} else if !isPseudo(m[1], c.prefix) {
			t.Errorf("%s: %q is not a pseudo %s* message", c.id, m[1], c.prefix)
		}
	}
}

// pseudoMessageRE matches the pseudo form of a message template whatever its
// numbers are.
func pseudoMessageRE(tmpl string) *regexp.Regexp {
	re := regexp.QuoteMeta(i18ntest.Pseudo(tmpl))
	return regexp.MustCompile(`^` + regexp.MustCompile(`\\\{[a-z]+\\\}`).ReplaceAllString(re, `\d+`) + `$`)
}

// TestSEOCheckMessageIDs pins the message ids: one per seopanel code, named by
// the code, English equal to seopanel's template, a plural exactly when the
// template shows a count.
func TestSEOCheckMessageIDs(t *testing.T) {
	t.Parallel()
	templates := seopanel.MessageTemplates()
	if len(seoCheckMessages) != len(templates) {
		t.Errorf("%d message ids, %d seopanel codes", len(seoCheckMessages), len(templates))
	}
	for code, tmpl := range templates {
		id, ok := seoCheckMessages[code]
		if !ok {
			t.Errorf("code %q has no message id", code)
			continue
		}
		if want := "admin.seo.msg_" + strings.NewReplacer("-", "_", ".", "_").Replace(code); id != want {
			t.Errorf("code %q: id %q, want %q", code, id, want)
		}
		e, ok := i18n.Admin().Lookup(id)
		if !ok {
			t.Errorf("%s: not in the catalog", id)
			continue
		}
		if e.Text != tmpl {
			t.Errorf("%s: catalog %q, seopanel %q", id, e.Text, tmpl)
		}
		if plural := strings.Contains(tmpl, "{n}"); plural != (len(e.Plural) > 0) {
			t.Errorf("%s: plural entry %v, template has {n} %v", id, len(e.Plural) > 0, plural)
		} else if plural && e.Plural["one"] != e.Text {
			t.Errorf("%s: one form %q differs from %q", id, e.Plural["one"], e.Text)
		}
	}
}

// TestSEOCheckMessages: English equals seopanel's message for every check and
// both length lines; the pseudo pack words each with the same numbers.
func TestSEOCheckMessages(t *testing.T) {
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
		{},
		{Title: strings.Repeat("t", 70), MetaDescription: strings.Repeat("d", 200), Content: "<h1>Big</h1><p>words</p>"},
	}
	type line struct {
		code string
		args map[string]int
		en   string
		got  func(l i18n.Localizer) string
	}
	for _, in := range inputs {
		raw := seopanel.Build(in)
		for _, l := range []i18n.Localizer{adminEnglish(), pl} {
			p := buildPanel(l, in, "post")
			lines := []line{
				{raw.SERP.TitleCode, serpArgs(raw.SERP.TitleCode, raw.SERP.TitleLen), raw.SERP.TitleMsg, nil},
				{raw.SERP.DescCode, serpArgs(raw.SERP.DescCode, raw.SERP.DescLen), raw.SERP.DescMsg, nil},
			}
			got := []string{p.SERP.TitleMsg, p.SERP.DescMsg}
			for i, set := range [][]seoCheck{raw.SEO, raw.Answer} {
				mine := [][]seoCheck{p.SEO, p.Answer}[i]
				for j, c := range set {
					lines = append(lines, line{c.Code, c.Args, c.Message, nil})
					got = append(got, mine[j].Message)
				}
			}
			for i, ln := range lines {
				if l.Locale() == adminEnglish().Locale() {
					if got[i] != ln.en {
						t.Errorf("%s: English %q, seopanel %q", ln.code, got[i], ln.en)
					}
					continue
				}
				e, ok := i18n.Admin().Lookup(seoCheckMessages[ln.code])
				if !ok {
					t.Fatalf("%s: no catalog entry", ln.code)
				}
				var args []i18n.Arg
				for k, v := range ln.args {
					args = append(args, i18n.A(k, strconv.Itoa(v)))
				}
				if want := i18n.Format(P(e.Text), args...); got[i] != want {
					t.Errorf("%s: pseudo %q, want %q", ln.code, got[i], want)
				}
				if got[i] == ln.en {
					t.Errorf("%s: pseudo equals English %q", ln.code, got[i])
				}
			}
		}
	}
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

// TestBuilderSEOErrorsFollowUserLanguage: every refusal and failure page of
// the builder SEO routes reads the pack (heading and body).
func TestBuilderSEOErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	r := newBSEORig(t, seoPreviewHTML)
	pseudoDefault(t, r.rig)
	// Full-page requests: an htmx request gets a toast header instead of a page.
	analyze := func(doc string) *httptest.ResponseRecorder {
		return r.do("POST", r.url(r.page, "/builder/analyze"), "owner-token", url.Values{"doc": {doc}, "seo_title": {"A title"}}, nil)
	}
	check := func(name string, rec *httptest.ResponseRecorder, status int, texts ...string) {
		t.Helper()
		if rec.Code != status {
			t.Errorf("%s: status %d, want %d", name, rec.Code, status)
		}
		body := html.UnescapeString(rec.Body.String())
		for _, en := range texts {
			if !strings.Contains(body, P(en)) {
				t.Errorf("%s: missing pseudo %q", name, en)
			}
		}
	}

	check("block", r.do("GET", r.url(r.block, "/builder/seo"), "owner-token", nil, nil), 404, "No SEO", "Only pages have SEO settings.")
	check("malformed doc", analyze(`{"v":2,"nodes":[{"id":"x","t":"nope"}]}`), 422, "Invalid page")
	// Over the route's own cap, under the global form cap.
	check("too large", analyze(strings.Repeat("a", 3*builder.MaxBytes+analyzeFormSlack)), 413, "Too large", "This page is too large to analyse.")
	bad := httptest.NewRequest("POST", r.url(r.page, "/builder/analyze"), strings.NewReader("doc=%zz"))
	bad.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	bad.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	r.addFetchMeta(bad, "owner-token", nil)
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, bad)
	check("bad request", rec, 400, "Bad request", "The request could not be read.")

	preview := r.a.deps.Content.Preview
	r.a.deps.Content.Preview = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	check("preview fails", analyze(stageDoc), 502, "No preview", "The page could not be rendered for analysis.")
	r.a.deps.Content.Preview = preview

	r.a.deps.Content.Preview = nil
	check("no preview", analyze(stageDoc), 404, "No preview", "The page preview is not available.")

	// The 500 page needs a request body jsonx cannot encode, which no rig
	// makes: pin its text and the log text it keeps.
	l := pseudoL(t)
	if got, want := l.T(msgSEOBuilderAnalyseFailed), P("The page could not be analysed."); got != want {
		t.Errorf("analyse failed: %q, want %q", got, want)
	}
	if got := strings.TrimSuffix(adminEnglish().T(msgSEOBuilderAnalyseFailed), "."); got != "The page could not be analysed" {
		t.Errorf("log text %q", got)
	}
}

// TestSEOViewTitlesFollowUserLanguage: the page title of the builder drawer and
// of the analyze routes reads the pack.
func TestSEOViewTitlesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	title := func(en string) string { return "<title>" + P(en) + " · Hatamoto</title>" }

	r := newBSEORig(t, seoPreviewHTML)
	pseudoDefault(t, r.rig)
	rec := r.do("GET", r.url(r.page, "/builder/seo"), "owner-token", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), title("SEO")) {
		t.Errorf("builder drawer: %d, title missing %q", rec.Code, title("SEO"))
	}
	rec = r.do("POST", r.url(r.page, "/builder/analyze"), "owner-token", url.Values{"doc": {stageDoc}, "seo_title": {"A title"}}, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), title("Search checks")) {
		t.Errorf("builder analyze: %d, title missing %q", rec.Code, title("Search checks"))
	}

	c, _ := pseudoEditorRig(t, nil)
	rec = c.do("POST", "/admin/entities/"+fid(11).String()+"/analyze", "owner-token", url.Values{"name": {"Alpha service"}, "slug": {"alpha"}}, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), title("Search checks")) {
		t.Errorf("entity analyze: %d, title missing %q", rec.Code, title("Search checks"))
	}

	b := newBlogRig(t)
	pseudoDefault(t, b.rig)
	rec = b.do("POST", b.path()+"/analyze", "owner-token", b.form(t), nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), title("Search and answer checks")) {
		t.Errorf("blog analyze: %d, title missing %q", rec.Code, title("Search and answer checks"))
	}
}
