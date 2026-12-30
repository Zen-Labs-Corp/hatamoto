package seopanel

import (
	"os"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/seo"
)

func TestSEOPanelScore(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		p    Panel
		want int
	}{
		"no checks":  {Panel{}, 0},
		"all pass":   {Panel{Pass: 4, Total: 4}, 100},
		"all fail":   {Panel{Fail: 4, Total: 4}, 0},
		"half":       {Panel{Pass: 1, Fail: 1, Total: 2}, 50},
		"warn half":  {Panel{Warn: 2, Total: 2}, 50},
		"rounds up":  {Panel{Pass: 1, Warn: 1, Fail: 1, Total: 3}, 50},
		"rounds 2/3": {Panel{Pass: 2, Fail: 1, Total: 3}, 67},
	} {
		if got := tc.p.Score(); got != tc.want {
			t.Errorf("%s: Score() = %d, want %d", name, got, tc.want)
		}
	}
}

func TestSEOPanelScoreFollowsTheChecks(t *testing.T) {
	t.Parallel()

	p := Build(Input{Title: "Go", Slug: "go", Content: "<p>short</p>"})
	if want := (200*p.Pass + 100*p.Warn + p.Total) / (2 * p.Total); p.Score() != want || p.Score() < 0 || p.Score() > 100 {
		t.Errorf("Score() = %d from %d/%d/%d of %d", p.Score(), p.Pass, p.Warn, p.Fail, p.Total)
	}
	if again := Build(Input{Title: "Go", Slug: "go", Content: "<p>short</p>"}); again.Score() != p.Score() {
		t.Error("the score is not deterministic")
	}
}

func TestSEOPanelMetaOnlySkipsBodyChecks(t *testing.T) {
	t.Parallel()

	in := Input{Title: "Go servers in production: a guide", Slug: "go-servers", Keyword: "Go servers", Content: "<h2>Go servers</h2><p>Go servers are fast.</p>"}
	full := Build(in)
	in.Mode = ModeMetaOnly
	meta := Build(in)

	if len(meta.Answer) != 0 || len(meta.SEO) >= len(full.SEO) {
		t.Fatalf("meta-only kept body checks: %d answer, %d search (full: %d)", len(meta.Answer), len(meta.SEO), len(full.SEO))
	}
	for _, c := range meta.SEO {
		switch c.ID {
		case "keyword-title", "keyword-description", "keyword-slug":
		default:
			t.Errorf("meta-only ran the %q check", c.ID)
		}
	}
	if meta.Total != 2+len(meta.SEO) {
		t.Errorf("Total = %d, want %d", meta.Total, 2+len(meta.SEO))
	}
}

func TestSEOPanelPreviewUsesTheResolver(t *testing.T) {
	t.Parallel()

	set := seo.Defaults()
	set.Types = map[string]seo.TypeTemplates{"doc": {Title: "%title% %sep% Docs", Description: "About %title%."}}
	in := Input{Title: "Install", Slug: "install", SEO: &set, SchemaSlug: "doc", SiteName: "Example"}
	p := Build(in)

	want := seo.Resolve(&set, in.ResolverInput())
	if p.SERP.Title != want.Title || p.SERP.Title != "Install | Docs" {
		t.Errorf("preview title = %q, resolver = %q", p.SERP.Title, want.Title)
	}
	if p.SERP.Description != "About Install." {
		t.Errorf("preview description = %q, want the type template", p.SERP.Description)
	}

	in.MetaTitle, in.MetaDescription = "Hand written", "My own."
	p = Build(in)
	if p.SERP.Title != "Hand written | Example" || p.SERP.Description != "My own." {
		t.Errorf("hand-written values = %q / %q", p.SERP.Title, p.SERP.Description)
	}
}

func TestSEOPanelPreviewTitleExact(t *testing.T) {
	t.Parallel()

	set := seo.Defaults()
	in := Input{Title: "Team", MetaTitle: "About Our Team", Slug: "team", SEO: &set, SiteName: "Site"}
	if got := Build(in).SERP.Title; got != "About Our Team | Site" {
		t.Errorf("suffixed title = %q", got)
	}
	in.MetaTitleExact = true
	if got := Build(in).SERP.Title; got != "About Our Team" {
		t.Errorf("exact title = %q", got)
	}
}

func TestFromAttrsTitleExact(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		v    any
		want bool
	}{{true, true}, {"true", true}, {false, false}, {"yes", false}, {nil, false}} {
		if got := FromAttrs(map[string]any{"meta_title_exact": tt.v}).TitleExact; got != tt.want {
			t.Errorf("%v -> %v, want %v", tt.v, got, tt.want)
		}
	}
}

func TestSEOPanelChecksMeasureTheTypedTitle(t *testing.T) {
	t.Parallel()

	set := seo.Defaults()
	typed := strings.Repeat("a", 50)
	in := Input{Title: typed, Slug: "x", SEO: &set, SchemaSlug: "doc", SiteName: "A Rather Long Site Name", Keyword: "Rather"}
	p := Build(in)
	if p.SERP.TitleLen != 50 || p.SERP.TitleStatus != CheckPass {
		t.Errorf("title length = %d (%s), want 50 pass", p.SERP.TitleLen, p.SERP.TitleStatus)
	}
	if want := typed + " | A Rather Long Site Name"; p.SERP.Title != want {
		t.Errorf("preview title = %q, want %q", p.SERP.Title, want)
	}
	for _, c := range p.SEO {
		if c.ID == "keyword-title" && c.Status != CheckFail {
			t.Errorf("keyword in the site name only passed the title check: %+v", c)
		}
	}
}

func TestSEOPanelCheckCopyIsKindNeutral(t *testing.T) {
	t.Parallel()

	for _, content := range []string{"<p>Short.</p>", strings.Repeat("<p>word </p>", 5)} {
		p := Build(Input{Title: "About", Slug: "about", Content: content, SchemaSlug: "page", BaseURL: "https://example.test", Path: "/about", InLLMs: true})
		for _, c := range append(append([]Check{}, p.SEO...), p.Answer...) {
			if strings.Contains(strings.ToLower(c.Message), "post") {
				t.Errorf("check %q says post: %q", c.ID, c.Message)
			}
		}
	}
}

func TestSEOPanelPreviewKinds(t *testing.T) {
	t.Parallel()

	set := seo.Defaults()
	set.Home = "Home: %sitename% - %tagline%"
	set.Taxonomy = map[string]string{"category": "Category %term% %sep% %sitename%", "archive": "Archive %archive% %sep% %sitename%"}
	base := Input{Title: "Welcome", Slug: "welcome", SEO: &set, SiteName: "Example", Tagline: "Fast"}

	home := base
	home.Home = true
	if got := Build(home).SERP.Title; got != "Home: Example - Fast" {
		t.Errorf("home preview = %q, want the Home template", got)
	}

	term := base
	term.Kind, term.TermKind, term.Term = seo.KindTaxonomy, "category", "Guides"
	if got := Build(term).SERP.Title; got != "Category Guides | Example" {
		t.Errorf("term preview = %q, want the taxonomy template", got)
	}

	arch := term
	arch.TermKind = "archive"
	if got := Build(arch).SERP.Title; got != "Archive Guides | Example" {
		t.Errorf("%%archive%% preview = %q, want the term name", got)
	}
	if got := term.ResolverInput().Vars.Archive; got != "Guides" {
		t.Errorf("Vars.Archive = %q, want Guides", got)
	}
	if got := base.ResolverInput().Vars.Archive; got != "" {
		t.Errorf("single Vars.Archive = %q, want empty", got)
	}

	if got := base.ResolverInput().Kind; got != seo.KindSingle {
		t.Errorf("default kind = %q, want single", got)
	}
}

func TestSEOPanelShareCard(t *testing.T) {
	t.Parallel()

	set := seo.Defaults()
	set.Social.Image = "/media/site.png"
	set.Social.Types = map[string]seo.SocialType{"doc": {Title: "%title% %sep% Docs", Image: "/media/docs.png"}}
	base := Input{Title: "Guide", MetaDescription: "Meta words.", BaseURL: "https://example.test", Slug: "guide", Path: "/guide", Social: true, SEO: &set, SchemaSlug: "doc", SiteName: "Example"}

	c := Build(base).Card
	if !c.Show || c.Title != "Guide | Docs" || c.Description != "Meta words." || c.Image != "https://example.test/media/docs.png" || c.Site != "Example" {
		t.Errorf("template card = %+v", c)
	}

	hand := base
	hand.OGTitle, hand.OGDescription, hand.OGImage = " Mine ", "Mine too", "https://cdn.example.test/e.png"
	if c := Build(hand).Card; c.Title != "Mine" || c.Description != "Mine too" || c.Image != "https://cdn.example.test/e.png" {
		t.Errorf("hand-written card = %+v", c)
	}

	site := base
	site.SchemaSlug = "page"
	if c := Build(site).Card; c.Title != "Guide | Example" || c.Image != "https://example.test/media/site.png" {
		t.Errorf("site default card = %+v", c)
	}

	logo := base
	logo.SchemaSlug, logo.LogoURL = "page", "/media/logo.png"
	logo.SEO = func() *seo.Settings { d := seo.Defaults(); return &d }()
	if c := Build(logo).Card; c.Title != "Guide | Example" || c.Image != "https://example.test/media/logo.png" {
		t.Errorf("logo fallback card = %+v", c)
	}
	logo.LogoURL = "/media/logo.svg"
	if c := Build(logo).Card; c.Image != "" {
		t.Errorf("svg logo card image = %q, want none", c.Image)
	}

	term := base
	term.Social = false
	if Build(term).Card.Show {
		t.Error("a form without social fields gets no card")
	}
}

func TestFromAttrs(t *testing.T) {
	t.Parallel()

	got := FromAttrs(map[string]any{
		"meta_title": "T", "meta_description": "D", "canonical_url": "https://example.test/x", "og_image": "/i.png",
		"og_title": "OT", "og_description": "OD", "schema_type": "Course", "custom_jsonld": "{}",
		"hide_from_sitemap": "true", "breadcrumb_title": "B", "primary_term": "t1",
		"seo": map[string]any{"robots": "noindex, nofollow, noarchive, nosnippet, max-snippet:40, max-image-preview:large"},
	})
	want := Attrs{Title: "T", Description: "D", Canonical: "https://example.test/x", OGImage: "/i.png", OGTitle: "OT", OGDescription: "OD",
		NoIndex: true, SchemaType: "Course", CustomJSONLD: "{}", HideFromSitemap: true, BreadcrumbTitle: "B", PrimaryTerm: "t1",
		NoFollow: true, NoArchive: true, NoSnippet: true, MaxSnippet: "40", MaxImagePreview: "large"}
	if got != want {
		t.Errorf("FromAttrs = %+v, want %+v", got, want)
	}
	if !FromAttrs(map[string]any{"no_index": true}).NoIndex || FromAttrs(map[string]any{}).NoIndex {
		t.Error("no_index is the only other way to ask for noindex")
	}
}

func TestBodyProperty(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ schema, want string }{
		"content":  {`{"properties":{"content":{"type":"string"}}}`, "content"},
		"body":     {`{"properties":{"body":{"type":"string"}}}`, "body"},
		"both":     {`{"properties":{"body":{"type":"string"},"content":{"type":"string"}}}`, "content"},
		"not text": {`{"properties":{"content":{"type":"object"}}}`, ""},
		"none":     {`{"type":"object"}`, ""},
		"invalid":  {`{`, ""},
	} {
		if got := BodyProperty(&entity.EntitySchema{Schema: []byte(tc.schema)}); got != tc.want {
			t.Errorf("%s: BodyProperty = %q, want %q", name, got, tc.want)
		}
	}
}

// messageCases reach every message variant of the panel; the expected text is
// pinned so the message table can never drift from what the panel printed
// before codes existed.
func messageCases() []struct {
	name string
	in   Input
} {
	words := func(n int, w string) string { return strings.TrimSpace(strings.Repeat(w+" ", n)) }
	faq := `<div class="faq"><div class="faq-item"><h3 class="faq-q">Is it?</h3><div class="faq-a"><p>Yes.</p></div></div></div>`
	base := "https://example.test"
	type tc = struct {
		name string
		in   Input
	}
	return []tc{
		{name: "empty", in: Input{}},
		{name: "weak", in: Input{
			Title: strings.Repeat("t", 40), MetaDescription: strings.Repeat("d", 50), Keyword: "gopher", Slug: "other",
			Content: `<h2>Plain heading</h2><p>five words only here ok</p><img src="a.png" alt="x"><img src="b.png">`,
		}},
		{name: "stuffed", in: Input{
			Title: strings.Repeat("t", 69) + " gopher", MetaDescription: "gopher " + strings.Repeat("d", 200), Keyword: "gopher", Slug: "gopher", BaseURL: base,
			InLLMs: true, Published: true,
			Content: `<p>` + words(70, "gopher") + `</p><h2>gopher</h2><img src="a.png" alt="x"><a href="/x">in</a><a href="` + base + `/y">in</a><a href="https://other.example/">out</a>` + faq + `<p>` + words(650, "word") + `</p>`,
		}},
		{name: "balanced", in: Input{
			Title: strings.Repeat("t", 55), MetaDescription: strings.Repeat("d", 140), Keyword: "gopher", Slug: "gopher",
			InLLMs:  true,
			Content: `<p>` + words(20, "A gopher is a small rodent.") + `</p><h2>What is it?</h2><p>A rodent.</p><h4>Why?</h4><p>` + words(70, "long") + `</p><p>` + words(300, "cat sat") + ` gopher</p>`,
		}},
		{name: "h1", in: Input{
			Title: "Short", InLLMs: true,
			Content: `<h1>Big</h1><h2>What is it?</h2><p>A rodent.</p><p>` + words(40, "see the cat run") + `</p>`,
		}},
		{name: "hard", in: Input{
			Content: `<p>` + words(40, "internationalization responsibilities unconditionally") + `</p>`,
		}},
		{name: "fair", in: Input{
			Content: `<p>Another quiet morning arrived over the sleepy village near the river.</p><p>` + words(40, "Another quiet morning arrived over the sleepy village near the river.") + `</p>`,
		}},
		{name: "long", in: Input{
			Content: `<p>` + words(700, "plain words") + `</p>`,
		}},
	}
}

func TestCheckMessagesUnchanged(t *testing.T) {
	for _, c := range messageCases() {
		p := Build(c.in)
		got := []string{"serp.title: " + p.SERP.TitleMsg, "serp.description: " + p.SERP.DescMsg}
		for _, ch := range append(append([]Check{}, p.SEO...), p.Answer...) {
			got = append(got, ch.ID+": "+ch.Message)
		}
		if os.Getenv("DUMP") != "" {
			for _, g := range got {
				t.Logf("%s\t%q,", c.name, g)
			}
			continue
		}
		if want := messageWant[c.name]; strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s: messages changed\n got: %q\nwant: %q", c.name, got, want)
		}
	}
}

// messageWant is what the panel printed for messageCases before message codes.
var messageWant = map[string][]string{
	"empty": {
		"serp.title: Add a title.",
		"serp.description: No description. Write one of 120 to 160 characters.",
		"keyword: No focus keyword set. Enter the phrase this entry should rank for.",
		"headings: A short entry needs no subheadings.",
		"image-alt: No images. A picture helps readers and search results.",
		"links-internal: No links to other pages of your site.",
		"links-external: No links to other sites. Cite a source where you can.",
		"length: 0 words. Entries under 300 words rarely rank.",
		"question-headings: No subheading is phrased as a question. Assistants quote the answer under the question people ask.",
		"direct-answers: Add a question heading, then answer it in a sentence or two.",
		"faq: No FAQ block. Add one with / then FAQ to publish FAQPage structured data.",
		"llms: This entry is left out of /llms.txt. Tick the box in the sidebar to list it.",
	},
	"weak": {
		"serp.title: Title could be longer (40 characters). Aim for 50 to 60.",
		"serp.description: Description is short (50 characters). Aim for 120 to 160.",
		"keyword-title: The keyword is not in the title.",
		"keyword-intro: The keyword is not in the first paragraph.",
		"keyword-description: The keyword is not in the description.",
		"keyword-slug: The keyword is not in the address.",
		"keyword-heading: The keyword is not in any subheading.",
		"keyword-density: The keyword does not appear in the text.",
		"headings: 1 subheadings in order.",
		"image-alt: 1 of 2 images have no description (alt text).",
		"links-internal: No links to other pages of your site.",
		"links-external: No links to other sites. Cite a source where you can.",
		"length: 7 words. Entries under 300 words rarely rank.",
		"question-headings: No subheading is phrased as a question. Assistants quote the answer under the question people ask.",
		"direct-answers: Add a question heading, then answer it in a sentence or two.",
		"lead: The first paragraph is very short. Open with a one or two sentence summary.",
		"faq: No FAQ block. Add one with / then FAQ to publish FAQPage structured data.",
		"llms: This entry is left out of /llms.txt. Tick the box in the sidebar to list it.",
	},
	"stuffed": {
		"serp.title: Title may be cut off in results (76 characters). Keep it under 60.",
		"serp.description: Description may be cut off (207 characters). Keep it under 160.",
		"keyword-title: The keyword is in the title.",
		"keyword-intro: The keyword is in the first paragraph.",
		"keyword-description: The keyword is in the description.",
		"keyword-slug: The keyword is in the address.",
		"keyword-heading: The keyword is in a subheading.",
		"keyword-density: The keyword appears 71 times: that reads as stuffing. Use it naturally.",
		"headings: 1 subheadings in order.",
		"image-alt: All 1 images have a description.",
		"links-internal: 2 links to your own pages.",
		"links-external: 1 links to other sites.",
		"length: 724 words (about 4 minutes to read).",
		"readability: Reading ease 0: hard going. Use shorter sentences and words.",
		"question-headings: No subheading is phrased as a question. Assistants quote the answer under the question people ask.",
		"direct-answers: Add a question heading, then answer it in a sentence or two.",
		"lead: The first paragraph is 70 words. Open with a summary of 60 words or fewer.",
		"faq: 1 questions in FAQ blocks are published as FAQPage structured data.",
		"llms: This entry is listed in /llms.txt.",
	},
	"balanced": {
		"serp.title: Title is 55 characters: a good length.",
		"serp.description: Description is 140 characters: a good length.",
		"keyword-title: The keyword is not in the title.",
		"keyword-intro: The keyword is in the first paragraph.",
		"keyword-description: The keyword is not in the description.",
		"keyword-slug: The keyword is in the address.",
		"keyword-heading: The keyword is not in any subheading.",
		"keyword-density: The keyword appears 21 times.",
		"headings: A heading jumps from H2 to H4. Do not skip levels.",
		"image-alt: No images. A picture helps readers and search results.",
		"links-internal: No links to other pages of your site.",
		"links-external: No links to other sites. Cite a source where you can.",
		"length: 797 words (about 4 minutes to read).",
		"readability: Reading ease 84: easy to read.",
		"question-headings: 2 subheadings are questions.",
		"direct-answers: 1 of 2 questions are not followed by a short paragraph (60 words or fewer).",
		"lead: The first paragraph is 120 words. Open with a summary of 60 words or fewer.",
		"faq: No FAQ block. Add one with / then FAQ to publish FAQPage structured data.",
		"llms: This entry will be listed in /llms.txt once it is published.",
	},
	"h1": {
		"serp.title: Title is too short (5 characters). Aim for 50 to 60.",
		"serp.description: No description. Write one of 120 to 160 characters.",
		"keyword: No focus keyword set. Enter the phrase this entry should rank for.",
		"headings: The body has an H1. The title is already the page's H1: use H2 and below.",
		"image-alt: No images. A picture helps readers and search results.",
		"links-internal: No links to other pages of your site.",
		"links-external: No links to other sites. Cite a source where you can.",
		"length: 166 words. Entries under 300 words rarely rank.",
		"readability: Reading ease 66: easy to read.",
		"question-headings: 1 subheadings are questions.",
		"direct-answers: Every question is answered in a short paragraph (60 words or fewer) right under it.",
		"lead: The first paragraph is very short. Open with a one or two sentence summary.",
		"faq: No FAQ block. Add one with / then FAQ to publish FAQPage structured data.",
		"llms: This entry will be listed in /llms.txt once it is published.",
	},
	"hard": {
		"serp.title: Add a title.",
		"serp.description: No description. Write one of 120 to 160 characters.",
		"keyword: No focus keyword set. Enter the phrase this entry should rank for.",
		"headings: A short entry needs no subheadings.",
		"image-alt: No images. A picture helps readers and search results.",
		"links-internal: No links to other pages of your site.",
		"links-external: No links to other sites. Cite a source where you can.",
		"length: 120 words. Entries under 300 words rarely rank.",
		"readability: Reading ease 0: hard going. Use shorter sentences and words.",
		"question-headings: No subheading is phrased as a question. Assistants quote the answer under the question people ask.",
		"direct-answers: Add a question heading, then answer it in a sentence or two.",
		"lead: The first paragraph is 120 words. Open with a summary of 60 words or fewer.",
		"faq: No FAQ block. Add one with / then FAQ to publish FAQPage structured data.",
		"llms: This entry is left out of /llms.txt. Tick the box in the sidebar to list it.",
	},
	"fair": {
		"serp.title: Add a title.",
		"serp.description: No description. Write one of 120 to 160 characters.",
		"keyword: No focus keyword set. Enter the phrase this entry should rank for.",
		"headings: No subheadings. Break a long entry up with H2 headings.",
		"image-alt: No images. A picture helps readers and search results.",
		"links-internal: No links to other pages of your site.",
		"links-external: No links to other sites. Cite a source where you can.",
		"length: 451 words. 600 or more covers a topic better.",
		"readability: Reading ease 42: fairly difficult.",
		"question-headings: No subheading is phrased as a question. Assistants quote the answer under the question people ask.",
		"direct-answers: Add a question heading, then answer it in a sentence or two.",
		"lead: The entry opens with a short summary.",
		"faq: No FAQ block. Add one with / then FAQ to publish FAQPage structured data.",
		"llms: This entry is left out of /llms.txt. Tick the box in the sidebar to list it.",
	},
	"long": {
		"serp.title: Add a title.",
		"serp.description: No description. Write one of 120 to 160 characters.",
		"keyword: No focus keyword set. Enter the phrase this entry should rank for.",
		"headings: No subheadings. Break a long entry up with H2 headings.",
		"image-alt: No images. A picture helps readers and search results.",
		"links-internal: No links to other pages of your site.",
		"links-external: No links to other sites. Cite a source where you can.",
		"length: 1400 words (about 7 minutes to read).",
		"readability: Reading ease 0: hard going. Use shorter sentences and words.",
		"question-headings: No subheading is phrased as a question. Assistants quote the answer under the question people ask.",
		"direct-answers: Add a question heading, then answer it in a sentence or two.",
		"lead: The first paragraph is 1400 words. Open with a summary of 60 words or fewer.",
		"faq: No FAQ block. Add one with / then FAQ to publish FAQPage structured data.",
		"llms: This entry is left out of /llms.txt. Tick the box in the sidebar to list it.",
	},
}

func TestCheckCodes(t *testing.T) {
	templates := MessageTemplates()
	seen := map[string]bool{}
	placeholders := func(tmpl string) []string {
		var out []string
		for {
			i := strings.Index(tmpl, "{")
			if i < 0 {
				return out
			}
			j := strings.Index(tmpl[i:], "}")
			out = append(out, tmpl[i+1:i+j])
			tmpl = tmpl[i+j+1:]
		}
	}
	verify := func(where, code string, args map[string]int, msg string) {
		seen[code] = true
		tmpl, ok := templates[code]
		if !ok {
			t.Errorf("%s: code %q is not in MessageTemplates", where, code)
			return
		}
		if msg != fill(tmpl, args) {
			t.Errorf("%s: %q is not the template %q filled with %v", where, msg, tmpl, args)
		}
		ph := placeholders(tmpl)
		if len(ph) != len(args) {
			t.Errorf("%s: %q has placeholders %v, Args %v", where, code, ph, args)
		}
		for _, k := range ph {
			if _, ok := args[k]; !ok {
				t.Errorf("%s: %q misses arg %q", where, code, k)
			}
		}
	}
	for _, c := range messageCases() {
		p := Build(c.in)
		if !strings.HasPrefix(p.SERP.TitleCode, "title.") || !strings.HasPrefix(p.SERP.DescCode, "description.") {
			t.Errorf("%s: SERP codes %q, %q", c.name, p.SERP.TitleCode, p.SERP.DescCode)
		}
		// The SERP count is TitleLen / DescLen; the *.empty messages show none.
		serpArgs := func(code string, n int) map[string]int {
			if strings.HasSuffix(code, ".empty") {
				return map[string]int{}
			}
			return map[string]int{"n": n}
		}
		verify(c.name+" title", p.SERP.TitleCode, serpArgs(p.SERP.TitleCode, p.SERP.TitleLen), p.SERP.TitleMsg)
		verify(c.name+" description", p.SERP.DescCode, serpArgs(p.SERP.DescCode, p.SERP.DescLen), p.SERP.DescMsg)
		for _, ch := range append(append([]Check{}, p.SEO...), p.Answer...) {
			if !strings.HasPrefix(ch.Code, ch.ID+".") {
				t.Errorf("%s: code %q does not start with the check ID %q", c.name, ch.Code, ch.ID)
			}
			verify(c.name+" "+ch.ID, ch.Code, ch.Args, ch.Message)
		}
	}
	for code := range templates {
		if !seen[code] {
			t.Errorf("no case reaches %q", code)
		}
	}
}
